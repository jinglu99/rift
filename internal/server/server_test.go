package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server/tsapi"
	"rift/internal/server/tsapi/tsapitest"
	"rift/internal/store"
	"rift/internal/token"
)

type rig struct {
	s   *Server
	ts  *tsapitest.Server
	dir string
	now time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	if _, err := EnsurePolicy(context.Background(), tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)); err != nil {
		t.Fatal(err)
	}
	r := &rig{ts: ts, dir: t.TempDir(), now: time.Unix(1_800_000_000, 0)}
	r.open(t)
	return r
}

func (r *rig) open(t *testing.T) {
	t.Helper()
	s, err := Open(context.Background(), Options{
		DataDir: r.dir, PublicURL: "http://srv.test/", DownloadURL: "https://dl.test/v1/",
		Keys: tsapi.New(r.ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil),
		Now:  func() time.Time { return r.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	r.s = s
}

func code(t *testing.T, cmd string) string {
	t.Helper()
	rest, ok := strings.CutPrefix(cmd, "curl -fsSL https://dl.test/v1/install.sh | sh -s -- --join 'http://srv.test#")
	c, quoted := strings.CutSuffix(rest, "'")
	if !ok || !quoted || c == "" || strings.ContainsAny(c, "' ") {
		t.Fatalf("command = %q", cmd)
	}
	return c
}

// joined returns a registered device credential for a fresh admin device.
func (r *rig) joined(t *testing.T, node string) string {
	t.Helper()
	ctx := context.Background()
	jc, err := r.s.Init(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := r.s.Join(ctx, code(t, jc.Command))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Register(ctx, resp.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: node, Name: node, Platform: "linux/amd64"}); err != nil {
		t.Fatal(err)
	}
	return resp.DeviceCredential
}

func TestInitAndSigningKey(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.s.Init(ctx, ""); err == nil {
		t.Fatal("init without admin name succeeded")
	}
	a, err := r.s.Init(ctx, "jinglu")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.s.Init(ctx, "someone-else")
	if err != nil {
		t.Fatal(err)
	}
	if code(t, a.Command) == code(t, b.Command) {
		t.Fatal("second init reused the join code")
	}
	var users int
	_ = r.s.db.QueryRow(`SELECT count(*) FROM users`).Scan(&users)
	if users != 1 {
		t.Fatalf("users = %d, want 1", users)
	}
	st, err := os.Stat(filepath.Join(r.dir, "signing.key"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("signing key: %v %v", st, err)
	}
	pub := r.s.Pubkey()
	r.s.Close()
	r.open(t)
	if r.s.Pubkey() != pub {
		t.Fatal("signing key changed across restarts")
	}
}

func TestJoinConsumesCodeOnce(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	jc, _ := r.s.Init(ctx, "admin")
	c := code(t, jc.Command)
	resp, err := r.s.Join(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if resp.UserName != "admin" || resp.DeviceCredential == "" || resp.ServerPubkey != r.s.Pubkey() {
		t.Fatalf("join = %+v", resp)
	}
	keys := r.ts.Keys()
	if len(keys) != 1 || keys[0].Key != resp.AuthKey || !keys[0].Preauthorized || keys[0].Reusable || !slices.Equal(keys[0].Tags, []string{protocol.TagDevice}) {
		t.Fatalf("keys = %+v", keys)
	}
	if _, err := r.s.Join(ctx, c); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("second join err = %v", err)
	}
	if len(r.ts.Keys()) != 1 {
		t.Fatal("rejected join still issued a tailnet key")
	}
}

func TestJoinRejects(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	jc, _ := r.s.Init(ctx, "admin")
	c := code(t, jc.Command)
	for _, bad := range []string{"", "forged", c + "x"} {
		if _, err := r.s.Join(ctx, bad); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("join(%q) err = %v", bad, err)
		}
	}
	r.now = r.now.Add(JoinCodeTTL + time.Second)
	if _, err := r.s.Join(ctx, c); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired join err = %v", err)
	}
	if len(r.ts.Keys()) != 0 {
		t.Fatal("rejected joins issued tailnet keys")
	}
}

func TestJoinKeepsCodeWhenTailscaleFails(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	jc, _ := r.s.Init(ctx, "admin")
	c := code(t, jc.Command)
	r.ts.FailKeys(true)
	if _, err := r.s.Join(ctx, c); err == nil || errors.Is(err, ErrUnauthorized) {
		t.Fatalf("join with Tailscale down err = %v", err)
	}
	r.ts.FailKeys(false)
	if _, err := r.s.Join(ctx, c); err != nil {
		t.Fatalf("retry after Tailscale recovered: %v", err)
	}
}

func TestSecretsStoredAsHashes(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	jc, _ := r.s.Init(ctx, "admin")
	c := code(t, jc.Command)
	resp, _ := r.s.Join(ctx, c)
	r.s.Close()
	for _, f := range []string{"server.db", "server.db-wal"} {
		b, _ := os.ReadFile(filepath.Join(r.dir, f))
		for _, secret := range []string{c, resp.DeviceCredential, resp.AuthKey} {
			if bytes.Contains(b, []byte(secret)) {
				t.Fatalf("%s contains a plaintext secret", f)
			}
		}
	}
}

func TestRegisterTokenDevices(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	cred := r.joined(t, "nA")

	tok, err := r.s.Token(ctx, cred)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(r.s.Pubkey())
	claims, err := token.Verify(ed25519.PublicKey(raw), tok.Token, r.now)
	if err != nil || claims.Device != "nA" || claims.Expires != r.now.Add(TokenTTL).Unix() {
		t.Fatalf("claims = %+v %v", claims, err)
	}

	jc, err := r.s.JoinCommand(ctx, cred, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.s.Join(ctx, code(t, jc.Command))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Token(ctx, second.DeviceCredential); !errors.Is(err, ErrNotJoined) {
		t.Fatalf("token before register err = %v", err)
	}
	if err := r.s.Register(ctx, second.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nB", Name: "box", Platform: "linux/arm64"}); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Register(ctx, second.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nB", Name: "box2", Platform: "linux/arm64"}); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if err := r.s.Register(ctx, second.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nC", Name: "x"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("rebinding credential err = %v", err)
	}
	if err := r.s.Register(ctx, second.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "", Name: "x"}); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("empty node err = %v", err)
	}

	devs, err := r.s.Devices(ctx, cred)
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 || devs[0].DeviceID != "nA" || devs[1].Name != "box2" {
		t.Fatalf("devices = %+v", devs)
	}
	for _, bad := range []string{"", "nope"} {
		if _, err := r.s.Devices(ctx, bad); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("devices(%q) err = %v", bad, err)
		}
		if _, err := r.s.Token(ctx, bad); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("token(%q) err = %v", bad, err)
		}
		if _, err := r.s.JoinCommand(ctx, bad, ""); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("join command(%q) err = %v", bad, err)
		}
	}
}

func TestRegisterRejectsOtherUsersDevice(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.joined(t, "nA")
	if _, err := r.s.db.Exec(`INSERT INTO users VALUES ('u_other', 'other', 0, 'x')`); err != nil {
		t.Fatal(err)
	}
	jc, _ := r.s.newJoinCode(ctx, "u_other", "")
	other, err := r.s.Join(ctx, code(t, jc.Command))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Register(ctx, other.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nA", Name: "steal"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("register other user's node err = %v", err)
	}
	if devs, _ := r.s.Devices(ctx, other.DeviceCredential); len(devs) != 0 {
		t.Fatalf("other user sees %+v", devs)
	}
}

func TestHTTP(t *testing.T) {
	r := newRig(t)
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	jc, _ := r.s.Init(context.Background(), "admin")

	do := func(method, path, cred string, body any) (int, []byte) {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, &b)
		if cred != "" {
			req.Header.Set("Authorization", "Bearer "+cred)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.Bytes()
	}

	if st, _ := do("POST", "/v1/join", "", protocol.JoinRequest{Code: "forged"}); st != 401 {
		t.Fatalf("forged join = %d", st)
	}
	st, body := do("POST", "/v1/join", "", protocol.JoinRequest{Code: code(t, jc.Command)})
	var join protocol.JoinResponse
	if st != 200 || json.Unmarshal(body, &join) != nil {
		t.Fatalf("join = %d %s", st, body)
	}
	if st, _ := do("POST", "/v1/token", join.DeviceCredential, nil); st != 409 {
		t.Fatalf("token before register = %d", st)
	}
	if st, _ := do("POST", "/v1/devices/register", join.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nA", Name: "mac"}); st != 200 {
		t.Fatalf("register = %d", st)
	}
	if st, _ := do("POST", "/v1/devices/register", join.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nZ", Name: "mac"}); st != 409 {
		t.Fatalf("rebind = %d", st)
	}
	if st, _ := do("POST", "/v1/devices/register", join.DeviceCredential, protocol.RegisterDeviceRequest{}); st != 400 {
		t.Fatalf("empty register = %d", st)
	}
	if st, _ := do("POST", "/v1/token", join.DeviceCredential, nil); st != 200 {
		t.Fatalf("token = %d", st)
	}
	if st, body := do("GET", "/v1/devices", join.DeviceCredential, nil); st != 200 || !strings.Contains(string(body), `"device_id":"nA"`) {
		t.Fatalf("devices = %d %s", st, body)
	}
	if st, body := do("POST", "/v1/join-codes", join.DeviceCredential, nil); st != 200 || !strings.Contains(string(body), "install.sh | sh -s -- --join") {
		t.Fatalf("join-codes = %d %s", st, body)
	}
	if st, body := do("POST", "/v1/join-codes", join.DeviceCredential, protocol.JoinCommandRequest{Kind: protocol.JoinKindClient}); st != 200 || !strings.Contains(string(body), `"link":"rift://join?`) {
		t.Fatalf("client join-codes = %d %s", st, body)
	}
	if st, _ := do("POST", "/v1/join-codes", join.DeviceCredential, protocol.JoinCommandRequest{Kind: "printer"}); st != 400 {
		t.Fatalf("unknown kind join-codes = %d", st)
	}
	for _, p := range []string{"/v1/devices"} {
		if st, _ := do("GET", p, "", nil); st != 401 {
			t.Fatalf("%s without credential = %d", p, st)
		}
	}
	if st, _ := do("POST", "/v1/join", "", "not an object"); st != 400 {
		t.Fatalf("bad body = %d", st)
	}
	if st, body := do("GET", "/v1/pubkey", "", nil); st != 200 || !strings.Contains(string(body), r.s.Pubkey()) {
		t.Fatalf("pubkey = %d %s", st, body)
	}
}

func linkCode(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "rift" || u.Host != "join" || u.Query().Get("server") != "http://srv.test" || u.Query().Get("code") == "" {
		t.Fatalf("link = %q", link)
	}
	return u.Query().Get("code")
}

func TestClientJoinCode(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	cred := r.joined(t, "nA")

	jc, err := r.s.JoinCommand(ctx, cred, protocol.JoinKindClient)
	if err != nil {
		t.Fatal(err)
	}
	if jc.Command != "" {
		t.Fatalf("client join command = %q, want only a link", jc.Command)
	}
	join, err := r.s.Join(ctx, linkCode(t, jc.Link))
	if err != nil {
		t.Fatal(err)
	}
	if tags := tsapitest.TagsFromKey(join.AuthKey); !slices.Equal(tags, []string{protocol.TagClient}) {
		t.Fatalf("client key tags = %v", tags)
	}
	// A phone registers to get identity tokens, but it is never offered as a device to run tasks on.
	if err := r.s.Register(ctx, join.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nP", Name: "phone", Platform: "android/arm64"}); err != nil {
		t.Fatal(err)
	}
	tok, err := r.s.Token(ctx, join.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(r.s.Pubkey())
	if claims, err := token.Verify(ed25519.PublicKey(raw), tok.Token, r.now); err != nil || claims.Device != "nP" {
		t.Fatalf("phone claims = %+v %v", claims, err)
	}
	other, _ := r.s.JoinCommand(ctx, cred, protocol.JoinKindClient)
	phone2, err := r.s.Join(ctx, linkCode(t, other.Link))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Register(ctx, phone2.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nA", Name: "renamed"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("phone taking over a device err = %v", err)
	}
	for _, c := range []string{cred, join.DeviceCredential} {
		devs, err := r.s.Devices(ctx, c)
		if err != nil || len(devs) != 1 || devs[0].DeviceID != "nA" {
			t.Fatalf("devices = %+v %v", devs, err)
		}
	}

	dev, err := r.s.JoinCommand(ctx, cred, "")
	if err != nil || dev.Link != "" {
		t.Fatalf("default join command = %+v %v", dev, err)
	}
	devJoin, err := r.s.Join(ctx, code(t, dev.Command))
	if err != nil {
		t.Fatal(err)
	}
	if tags := tsapitest.TagsFromKey(devJoin.AuthKey); !slices.Equal(tags, []string{protocol.TagDevice}) {
		t.Fatalf("device key tags = %v", tags)
	}
	if _, err := r.s.JoinCommand(ctx, cred, "printer"); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("unknown kind err = %v", err)
	}
}

func TestUpgradeKeepsOldCodesAsDevices(t *testing.T) {
	ctx := context.Background()
	ts := tsapitest.New(`{}`)
	defer ts.Close()
	if _, err := EnsurePolicy(ctx, tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	old, err := store.OpenSQLite(ctx, filepath.Join(dir, "server.db"), migrations[:1], "rift-server")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO users VALUES ('u1', 'admin', 1, 'x');
		INSERT INTO join_codes VALUES (?, 'u1', ?, NULL)`, hash("oldcode"), time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	old.Close()

	r := &rig{ts: ts, dir: dir, now: time.Now()}
	r.open(t)
	join, err := r.s.Join(ctx, "oldcode")
	if err != nil {
		t.Fatal(err)
	}
	if tags := tsapitest.TagsFromKey(join.AuthKey); !slices.Equal(tags, []string{protocol.TagDevice}) {
		t.Fatalf("old code key tags = %v", tags)
	}
	if err := r.s.Register(ctx, join.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nOld", Name: "old"}); err != nil {
		t.Fatal(err)
	}
	if devs, err := r.s.Devices(ctx, join.DeviceCredential); err != nil || len(devs) != 1 {
		t.Fatalf("devices after upgrade = %+v %v", devs, err)
	}
}

func TestJoinCommandShape(t *testing.T) {
	cases := []struct{ name, version, want string }{
		{"release pins its own version", "0.2.0", "https://github.com/jinglu99/rift/releases/download/v0.2.0"},
		{"dev build uses latest", "dev", "https://github.com/jinglu99/rift/releases/latest/download"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DefaultDownloadURL(c.version); got != c.want {
				t.Fatalf("DefaultDownloadURL(%q) = %q", c.version, got)
			}
		})
	}
	if got := shellQuote("http://a'b#c"); got != `'http://a'\''b#c'` {
		t.Fatalf("shellQuote = %s", got)
	}
}
