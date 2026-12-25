package peerlink

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
)

func mustKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	k, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pubOf(k ed25519.PrivateKey) ed25519.PublicKey {
	return k.Public().(ed25519.PublicKey)
}

func pairTLS(t *testing.T, srvCfg, cliCfg *tls.Config) (srvState, cliState tls.ConnectionState, srvErr, cliErr error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		raw, err := ln.Accept()
		if err != nil {
			srvErr = err
			return
		}
		defer raw.Close()
		sc := tls.Server(raw, srvCfg)
		srvErr = sc.Handshake()
		srvState = sc.ConnectionState()
		if srvErr == nil {
			// Read one byte so the server processes TLS 1.3 client Finished/alert before closing.
			var buf [1]byte
			_, _ = sc.Read(buf[:])
		}
		_ = sc.Close()
	}()
	raw, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	cc := tls.Client(raw, cliCfg)
	cliErr = cc.Handshake()
	cliState = cc.ConnectionState()
	if cliErr == nil {
		_, _ = cc.Write([]byte("x"))
	}
	_ = cc.Close()
	<-done
	return
}

func TestMutualTLS13Hardening(t *testing.T) {
	srvKey := mustKey(t)
	cliKey := mustKey(t)

	// 1. Happy path: TLS 1.3, ALPN rift/1, X25519MLKEM768, Ed25519 peer pubkeys, no resumption.
	srvState, cliState, srvErr, cliErr := pairTLS(t, ServerTLS(srvKey, nil), ClientTLS(cliKey, pubOf(srvKey), nil))
	if srvErr != nil || cliErr != nil {
		t.Fatalf("handshake failed: srv=%v cli=%v", srvErr, cliErr)
	}
	if srvState.Version != tls.VersionTLS13 || cliState.Version != tls.VersionTLS13 {
		t.Fatalf("versions = %x / %x", srvState.Version, cliState.Version)
	}
	if srvState.NegotiatedProtocol != ALPN || cliState.NegotiatedProtocol != ALPN {
		t.Fatalf("ALPN = %q / %q", srvState.NegotiatedProtocol, cliState.NegotiatedProtocol)
	}
	if cliState.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("curve = %v, want X25519MLKEM768", cliState.CurveID)
	}
	if got, ok := PeerPubkey(&srvState); !ok || !bytes.Equal(got, pubOf(cliKey)) {
		t.Fatalf("server PeerPubkey mismatch: ok=%v", ok)
	}
	if got, ok := PeerPubkey(&cliState); !ok || !bytes.Equal(got, pubOf(srvKey)) {
		t.Fatalf("client PeerPubkey mismatch: ok=%v", ok)
	}

	// 2. Second handshake never resumes and runs VerifyConnection again.
	var verifyCalls atomic.Int32
	cCfg := ClientTLS(cliKey, pubOf(srvKey), nil)
	origVerify := cCfg.VerifyConnection
	cCfg.VerifyConnection = func(cs tls.ConnectionState) error {
		verifyCalls.Add(1)
		return origVerify(cs)
	}
	for range 2 {
		_, st, sErr, cErr := pairTLS(t, ServerTLS(srvKey, nil), cCfg)
		if sErr != nil || cErr != nil {
			t.Fatalf("handshake: srv=%v cli=%v", sErr, cErr)
		}
		if st.DidResume {
			t.Fatal("session resumption must be disabled")
		}
	}
	if verifyCalls.Load() != 2 {
		t.Fatalf("verifyCalls = %d, want 2", verifyCalls.Load())
	}

	// 3. TLS 1.2 peer rejected.
	tls12 := ClientTLS(cliKey, pubOf(srvKey), nil)
	tls12.MinVersion = tls.VersionTLS12
	tls12.MaxVersion = tls.VersionTLS12
	if _, _, sErr, cErr := pairTLS(t, ServerTLS(srvKey, nil), tls12); sErr == nil && cErr == nil {
		t.Fatal("TLS 1.2 client must be rejected")
	}

	// 4. Client without certificate rejected by server.
	noCert := ClientTLS(cliKey, pubOf(srvKey), nil)
	noCert.GetClientCertificate = nil
	if _, _, sErr, _ := pairTLS(t, ServerTLS(srvKey, nil), noCert); sErr == nil {
		t.Fatal("client without cert must be rejected")
	}

	// 5. ALPN mismatch rejected.
	badALPN := ClientTLS(cliKey, pubOf(srvKey), nil)
	badALPN.NextProtos = []string{"other/1"}
	if _, _, sErr, cErr := pairTLS(t, ServerTLS(srvKey, nil), badALPN); sErr == nil && cErr == nil {
		t.Fatal("ALPN mismatch must be rejected")
	}

	// 6. RSA and ECDSA certificates rejected.
	for _, kind := range []string{"rsa", "ecdsa"} {
		t.Run("non-ed25519-"+kind, func(t *testing.T) {
			cert := nonEd25519Cert(t, kind)
			badSrv := ServerTLS(srvKey, nil)
			badSrv.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return cert, nil }
			if _, _, _, cErr := pairTLS(t, badSrv, ClientTLS(cliKey, pubOf(srvKey), nil)); cErr == nil {
				t.Fatalf("%s cert must be rejected", kind)
			}
		})
	}

	// 7. Two-certificate chain rejected.
	caKey := mustKey(t)
	chainCert := twoCertChain(t, caKey, srvKey)
	chainSrv := ServerTLS(srvKey, nil)
	chainSrv.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return chainCert, nil }
	if _, _, _, cErr := pairTLS(t, chainSrv, ClientTLS(cliKey, pubOf(srvKey), nil)); cErr == nil {
		t.Fatal("multi-cert chain must be rejected")
	}
}

func TestWrongPubkeySendsZeroHTTPBytes(t *testing.T) {
	srvKey := mustKey(t)
	wrongKey := mustKey(t)
	cliKey := mustKey(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var httpReached atomic.Bool
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpReached.Store(true)
			w.WriteHeader(200)
		}),
	}
	defer srv.Close()
	go func() { _ = srv.Serve(tls.NewListener(ln, ServerTLS(srvKey, nil))) }()

	var rawSeen bytes.Buffer
	d := NewDialer(DialerOptions{
		Key: cliKey,
		DialRelay: func(ctx context.Context, _ string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
			if err != nil {
				return nil, err
			}
			return &tapConn{Conn: c, written: &rawSeen}, nil
		},
	})
	// Tell client to expect wrongKey while server actually presents srvKey.
	d.SetTargets([]Target{{DeviceID: "d_srv", Pubkey: EncodePubkey(pubOf(wrongKey)), RelayOnline: true}}, false, false, false)

	client := &http.Client{Transport: d.Transport(func(context.Context) (string, error) { return "SECRET_TOKEN_XYZ", nil })}
	resp, err := client.Get("https://d_srv/v1/info")
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected mismatch handshake error")
	}
	if httpReached.Load() {
		t.Fatal("HTTP handler was reached despite pubkey mismatch")
	}
	if strings.Contains(rawSeen.String(), "SECRET_TOKEN_XYZ") {
		t.Fatal("token leaked on wire before pubkey verification")
	}
}

type tapConn struct {
	net.Conn
	written *bytes.Buffer
}

func (c *tapConn) Write(p []byte) (int, error) {
	c.written.Write(p)
	return c.Conn.Write(p)
}

func TestKeyPermissionsAndPinning(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "device.key")
	k := mustKey(t)
	if err := SaveKey(keyPath, k); err != nil {
		t.Fatal(err)
	}
	got, err := LoadKey(keyPath)
	if err != nil || !bytes.Equal(got, k) {
		t.Fatalf("LoadKey = %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(keyPath, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadKey(keyPath); err == nil {
			t.Fatal("LoadKey must reject 0644 key file")
		}
	}

	pinsPath := filepath.Join(dir, "peers.json")
	ps, err := OpenPins(pinsPath)
	if err != nil {
		t.Fatal(err)
	}
	pub1 := EncodePubkey(pubOf(k))
	pub2 := EncodePubkey(pubOf(mustKey(t)))
	if err := ps.CheckOrPin("d1", pub1); err != nil {
		t.Fatal(err)
	}
	// Reload from disk and confirm pin persists and rejects changes.
	ps2, err := OpenPins(pinsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := ps2.CheckOrPin("d1", pub1); err != nil {
		t.Fatalf("same key failed: %v", err)
	}
	if err := ps2.CheckOrPin("d1", pub2); !errors.Is(err, ErrIdentityChanged) {
		t.Fatalf("changed key err = %v, want ErrIdentityChanged", err)
	}
}

// TestInsecureSkipVerifyAlwaysHasVerifyConnection scans every non-test Go file in this package (decision 0048).
func TestInsecureSkipVerifyAlwaysHasVerifyConnection(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	found := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			var hasSkip, hasVerify bool
			for _, elt := range cl.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				id, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				if id.Name == "InsecureSkipVerify" {
					hasSkip = true
				}
				if id.Name == "VerifyConnection" {
					hasVerify = true
				}
			}
			if hasSkip {
				found++
				if !hasVerify {
					t.Errorf("%s: InsecureSkipVerify set without VerifyConnection", e.Name())
				}
			}
			return true
		})
	}
	if found == 0 {
		t.Fatal("expected at least one verified ClientTLS config")
	}
}

func TestPathSelectionRaceCooldownAndProbe(t *testing.T) {
	srvKey := mustKey(t)
	cliKey := mustKey(t)
	pub := EncodePubkey(pubOf(srvKey))

	var (
		clock    atomic.Int64
		tsBlock  atomic.Bool
		tsDelay  atomic.Int64
		tsDials  atomic.Int32
		rlyDials atomic.Int32
		switched atomic.Int32
	)
	// The server's goroutines read it too.
	clock.Store(1_800_000_000)
	nowFn := func() time.Time { return time.Unix(clock.Load(), 0) }

	// Spin up a real mutual TLS 1.3 HTTP echo server.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	})}
	defer srv.Close()
	go func() { _ = srv.Serve(tls.NewListener(ln, ServerTLS(srvKey, nowFn))) }()

	d := NewDialer(DialerOptions{
		Key: cliKey,
		DialTailnet: func(ctx context.Context, _ string, _ int) (net.Conn, error) {
			tsDials.Add(1)
			if delay := time.Duration(tsDelay.Load()); delay > 0 {
				select {
				case <-time.After(delay):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			if tsBlock.Load() {
				return nil, errors.New("tsnet unreachable")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
		},
		DialRelay: func(ctx context.Context, _ string) (net.Conn, error) {
			rlyDials.Add(1)
			return (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
		},
		Now:              nowFn,
		DirectGrace:      40 * time.Millisecond,
		DirectCooldown:   30 * time.Second,
		ProbeBase:        60 * time.Second,
		ProbeMax:         5 * time.Minute,
		OnSwitchToDirect: func(string) { switched.Add(1) },
	})
	d.SetTargets([]Target{{DeviceID: "d1", Pubkey: pub, NodeID: "n1", TailnetOnline: true, TailnetDirect: true, RelayOnline: true}}, true, true, true)

	// 1. tsnet available and fast -> uses direct.
	c, err := d.DialTLSContext(context.Background(), "tcp", "d1:443")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if got := d.Path("d1"); got != protocol.PathDirect || tsDials.Load() != 1 || rlyDials.Load() != 0 {
		t.Fatalf("path=%s ts=%d relay=%d", got, tsDials.Load(), rlyDials.Load())
	}

	// 2. tsnet hangs past DirectGrace -> relay wins the race.
	tsDelay.Store(int64(500 * time.Millisecond))
	c, err = d.DialTLSContext(context.Background(), "tcp", "d1:443")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if got := d.Path("d1"); got != protocol.PathServerRelay || rlyDials.Load() != 1 {
		t.Fatalf("expected relay win, path=%s relay=%d", got, rlyDials.Load())
	}

	// 3. During cooldown -> goes straight to relay without dialing tsnet.
	tsDelay.Store(0)
	beforeTS := tsDials.Load()
	c, err = d.DialTLSContext(context.Background(), "tcp", "d1:443")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if tsDials.Load() != beforeTS {
		t.Fatalf("tsnet was dialed during cooldown")
	}

	// 4. After cooldown -> requires 2 consecutive ProbeDirect successes to switch back.
	clock.Add(31)
	if d.ProbeDirect(context.Background(), "d1") {
		t.Fatal("first probe must not switch yet")
	}
	if d.Path("d1") != protocol.PathServerRelay {
		t.Fatalf("path after 1 probe = %s", d.Path("d1"))
	}
	if !d.ProbeDirect(context.Background(), "d1") {
		t.Fatal("second consecutive probe must switch back to direct")
	}
	if d.Path("d1") != protocol.PathDirect || switched.Load() != 1 {
		t.Fatalf("after 2 probes: path=%s switched=%d", d.Path("d1"), switched.Load())
	}

	// 5. Server without tailnet -> never dials tsnet.
	beforeTS = tsDials.Load()
	d.SetTargets([]Target{{DeviceID: "d1", Pubkey: pub, NodeID: "n1", TailnetOnline: true, TailnetDirect: true, RelayOnline: true}}, false, false, true)
	c, err = d.DialTLSContext(context.Background(), "tcp", "d1:443")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if tsDials.Load() != beforeTS || d.Path("d1") != protocol.PathServerRelay {
		t.Fatalf("no-tailnet mode dialed tsnet: path=%s", d.Path("d1"))
	}

	// 6. The tailnet comes up only now. Relay was the only way then, not a choice after a failure, and its connection is
	// used again for as long as it is busy, so nothing but a probe would ever find the direct way.
	d.SetTargets([]Target{{DeviceID: "d1", Pubkey: pub, NodeID: "n1", TailnetOnline: true, TailnetDirect: true, RelayOnline: true}}, true, true, true)
	d.ResetCooldowns()
	d.ProbeDirect(context.Background(), "d1")
	if !d.ProbeDirect(context.Background(), "d1") || d.Path("d1") != protocol.PathDirect || switched.Load() != 2 {
		t.Fatalf("stuck on relay once the tailnet was up: path=%s switched=%d", d.Path("d1"), switched.Load())
	}
	// On the direct way there is nothing to look for.
	beforeTS = tsDials.Load()
	if d.ProbeDirect(context.Background(), "d1") || tsDials.Load() != beforeTS {
		t.Fatal("probed for the direct way while on it")
	}
}

func nonEd25519Cert(t *testing.T, kind string) *tls.Certificate {
	t.Helper()
	var priv any
	var pub any
	var err error
	if kind == "rsa" {
		k, e := rsa.GenerateKey(rand.Reader, 2048)
		priv, pub, err = k, &k.PublicKey, e
	} else {
		k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		priv, pub, err = k, &k.PublicKey, e
	}
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
}

func twoCertChain(t *testing.T, caKey, leafKey ed25519.PrivateKey) *tls.Certificate {
	t.Helper()
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, pubOf(caKey), caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, pubOf(leafKey), caKey)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{leafDER, caDER}, PrivateKey: leafKey}
}

func TestDelegatedTargetSurvivesDeviceListRefresh(t *testing.T) {
	srvKey := mustKey(t)
	var relayed []string
	d := NewDialer(DialerOptions{
		Key: mustKey(t),
		DialRelay: func(_ context.Context, id string) (net.Conn, error) {
			relayed = append(relayed, id)
			return nil, errors.New("relay attempted")
		},
	})
	d.AddDelegated(Target{DeviceID: "d_G", Pubkey: EncodePubkey(pubOf(srvKey)), RelayOnline: true})
	// The account's own list never includes the delegated device; refreshing it must not forget the device.
	d.SetTargets([]Target{{DeviceID: "d_mine", Pubkey: EncodePubkey(pubOf(mustKey(t))), RelayOnline: true}}, false, false, false)
	if _, err := d.DialTLSContext(context.Background(), "tcp", "d_G:7443"); err == nil || !strings.Contains(err.Error(), "relay attempted") {
		t.Fatalf("dial delegated = %v", err)
	}
	if _, err := d.DialTLSContext(context.Background(), "tcp", "d_other:7443"); err == nil || !strings.Contains(err.Error(), "未知设备") {
		t.Fatalf("dial unknown = %v", err)
	}
	if len(relayed) != 1 || relayed[0] != "d_G" {
		t.Fatalf("relayed = %v", relayed)
	}
}

// Without an identity token nothing is sent: the peer would only refuse it.
func TestTransportStopsWithoutAToken(t *testing.T) {
	dialed := false
	d := NewDialer(DialerOptions{
		Key: mustKey(t),
		DialRelay: func(context.Context, string) (net.Conn, error) {
			dialed = true
			return nil, errors.New("dialed")
		},
	})
	d.SetTargets([]Target{{DeviceID: "d_B", Pubkey: EncodePubkey(pubOf(mustKey(t))), RelayOnline: true}}, false, false, false)
	_, err := d.Transport(func(context.Context) (string, error) { return "", errors.New("拿不到身份令牌") }).
		RoundTrip(httptest.NewRequest(http.MethodGet, "https://d_B:7443/v1/info", nil))
	if err == nil || !strings.Contains(err.Error(), "身份令牌") || dialed {
		t.Fatalf("request without a token = %v, dialed = %v", err, dialed)
	}
}

// A relayed model request can take minutes before its first byte and then stream for as long as it lasts: the stream
// transport waits for the answer without a header timeout and keeps the connection, unlike the ordinary one.
func TestStreamTransportWaitsAndKeepsConnections(t *testing.T) {
	tok := func(context.Context) (string, error) { return "tok", nil }
	d := NewDialer(DialerOptions{Key: mustKey(t)})
	st := d.StreamTransport(tok).(tokenTransport)
	if st.reads != st.writes || st.writes.ResponseHeaderTimeout != 0 || st.writes.DisableKeepAlives {
		t.Fatalf("stream transport: same for reads and writes %v, header timeout %v, keep-alives disabled %v",
			st.reads == st.writes, st.writes.ResponseHeaderTimeout, st.writes.DisableKeepAlives)
	}
	plain := d.Transport(tok).(tokenTransport)
	if plain.reads.ResponseHeaderTimeout == 0 || plain.writes.ResponseHeaderTimeout == 0 {
		t.Fatal("the ordinary transport lost its header timeouts")
	}
}
