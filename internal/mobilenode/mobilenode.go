// Package mobilenode is the Rift node inside the phone app: it logs in, joins the tailnet as a client,
// discovers devices and forwards the app's requests to them through a loopback port (decision 0025).
package mobilenode

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"rift/internal/account"
	"rift/internal/api"
	"rift/internal/devices"
	"rift/internal/discovery"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
	"rift/internal/tailnet"
)

// dialTimeout is short because a request right after the app resumes can sit on a dead path (prototype C).
const dialTimeout = 3 * time.Second

type Options struct {
	// DataDir holds account.json and the tailnet state; it must be private to the app.
	DataDir  string
	Name     string
	Platform string
	// NewNetwork returns a fresh tailnet whose state lives in stateDir.
	NewNetwork func(stateDir string) tailnet.Network
	// HTTP reaches rift-server; nil uses the default client.
	HTTP *http.Client
}

// online is what exists while the phone is logged in.
type online struct {
	dir      *devices.Directory
	rt       http.RoundTripper
	delegate devices.Delegate
	disc     *discovery.Discoverer
	ctx      context.Context
}

type Node struct {
	url    string
	secret string
	acct   *account.Manager
	srv    *http.Server

	mu  sync.Mutex
	cur *online
}

// Start serves the loopback API and comes back online with a saved login, if there is one.
func Start(ctx context.Context, o Options) (*Node, error) {
	secret, err := newSecret()
	if err != nil {
		return nil, err
	}
	n := &Node{secret: secret}
	acct, err := account.Open(ctx, account.Options{
		DataDir: o.DataDir, Name: o.Name, Platform: o.Platform, Kind: protocol.KindPhone,
		NewNetwork: o.NewNetwork, HTTP: o.HTTP,
		Start:   n.online,
		Stopped: func(bool) { n.set(nil) },
	})
	if err != nil {
		return nil, err
	}
	n.acct = acct
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		acct.Close()
		return nil, fmt.Errorf("listen on loopback: %w", err)
	}
	n.url = "http://" + ln.Addr().String()
	n.srv = &http.Server{Handler: n.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = n.srv.Serve(ln) }()
	return n, nil
}

func (n *Node) set(o *online) {
	n.mu.Lock()
	n.cur = o
	n.mu.Unlock()
}

func (n *Node) get() *online {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.cur
}

func (n *Node) online(s *account.Session) error {
	saved := s.Client.Saved()
	var rt http.RoundTripper
	closeIdle := func() {
		if c, ok := rt.(interface{ CloseIdleConnections() }); ok {
			c.CloseIdleConnections()
		}
	}
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key:  s.Key,
		Pins: s.Pins,
		DialTailnet: func(ctx context.Context, nodeID string, port int) (net.Conn, error) {
			nw := s.Network()
			if nw == nil {
				return nil, errors.New("tailnet 未连接")
			}
			ctx, cancel := context.WithTimeout(ctx, dialTimeout)
			defer cancel()
			return nw.Dial(ctx, nodeID, port)
		},
		DialRelay: func(ctx context.Context, deviceID string) (net.Conn, error) {
			if !s.ServerInfo().Relay {
				return nil, errors.New("服务端未开启中转")
			}
			return relay.Dial(ctx, s.Client.HTTP(), saved.ServerURL, saved.DeviceCredential, deviceID)
		},
		OnSwitchToDirect: func(string) { closeIdle() },
	})
	rt = dialer.Transport(s.Client.Token)
	o := &online{dir: devices.NewDirectory(nil), rt: rt, ctx: s.Ctx, delegate: s.Client.CreateDelegation}
	o.disc = &discovery.Discoverer{
		SelfDeviceID: saved.DeviceID,
		Net:          s.Network,
		ServerCapabilities: func() (bool, bool) {
			return s.ServerInfo().Tailnet, s.TryDirect()
		},
		Changes: s.Changes(),
		Server:  s.Client,
		Dialer:  dialer,
		Dir:     o.dir,
		Client:  &http.Client{Transport: rt, Timeout: 30 * time.Second},
	}
	n.set(o)
	go o.disc.Run(s.Ctx)
	return nil
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// URL is the loopback address the app's screens talk to.
func (n *Node) URL() string { return n.url }

// Secret must accompany every loopback request as `Authorization: Local <secret>`.
func (n *Node) Secret() string { return n.secret }

// Resume drops pooled tailnet connections and refreshes the device list after the app returns to the foreground.
func (n *Node) Resume() {
	o := n.get()
	if o == nil {
		return
	}
	if c, ok := o.rt.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
	go o.disc.Refresh(o.ctx)
	if s := n.acct.Session(); s != nil {
		go n.acct.RefreshNow(s)
	}
}

// Close stops serving and leaves the tailnet, keeping the login for the next start.
func (n *Node) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := n.srv.Shutdown(ctx)
	n.acct.Close()
	return err
}

// handler serves the account, the device list and forwarding; other apps on the phone can reach the port, so every request needs the secret.
func (n *Node) handler() http.Handler {
	mux := http.NewServeMux()
	api.MountAccount(mux, n.acct)
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		o := n.get()
		if o == nil {
			writeJSON(w, http.StatusOK, []protocol.Device{})
			return
		}
		writeJSON(w, http.StatusOK, o.dir.List())
	})
	mux.HandleFunc("/v1/devices/{id}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		o := n.get()
		if o == nil {
			writeJSON(w, http.StatusConflict, protocol.ErrorResponse{Error: "还没有登录"})
			return
		}
		// React Native adds the loopback address to every WebSocket, and the device takes only its own host for one.
		r.Header.Del("Origin")
		devices.Proxy(o.dir, o.rt, o.delegate).ServeHTTP(w, r)
	})
	want := []byte("Local " + n.secret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			writeJSON(w, http.StatusUnauthorized, protocol.ErrorResponse{Error: "请求没有带上正确的密钥"})
			return
		}
		p := r.URL.Path
		if strings.HasPrefix(p, "/v1/devices") || strings.HasPrefix(p, "/v1/account") || p == "/v1/login" || p == "/v1/logout" {
			mux.ServeHTTP(w, r)
			return
		}
		writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Error: "手机上没有这个接口"})
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
