package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tailnet"
	"rift/internal/tasks"
	"rift/internal/terminal"
	"rift/internal/token"
	"rift/internal/workdirs"
)

// termRig is one riftd with tasks and terminals; starts counts shells actually launched.
type termRig struct {
	tm      *tasks.Manager
	terms   *terminal.Manager
	wd      *workdirs.List
	svc     Services
	workdir string
	dbPath  string
	starts  atomic.Int32
	tasks   atomic.Int32
	logMu   sync.Mutex
	logs    strings.Builder
}

func newTermRig(t *testing.T, opt terminal.Options) *termRig {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := &termRig{workdir: filepath.Join(home, "proj"), dbPath: filepath.Join(home, "riftd.db")}
	os.Mkdir(r.workdir, 0o700)
	r.workdir, _ = filepath.EvalSymlinks(r.workdir)
	st, err := store.Open(context.Background(), r.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if r.wd, err = workdirs.Open(filepath.Join(home, "config.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.wd.Add(r.workdir); err != nil {
		t.Fatal(err)
	}
	if r.tm, err = tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: r.wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}}); err != nil {
		t.Fatal(err)
	}
	opt.Shell, opt.ShellArgs = "/bin/bash", []string{"--noprofile", "--norc", "+H", "-i"}
	opt.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "PS1=$ ", "BASH_SILENCE_DEPRECATION_WARNING=1"}
	opt.Start = func(cmd *exec.Cmd, size *pty.Winsize) (*os.File, error) {
		r.starts.Add(1)
		return pty.StartWithAttrs(cmd, size, &syscall.SysProcAttr{Setsid: true, Setctty: true})
	}
	opt.Logf = func(format string, args ...any) {
		r.logMu.Lock()
		defer r.logMu.Unlock()
		fmt.Fprintf(&r.logs, format+"\n", args...)
	}
	r.terms = terminal.New(opt)
	r.svc = Services{Tasks: r.tm, Workdirs: r.wd, Terminals: r.terms, Heartbeat: 50 * time.Millisecond}
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { r.terms.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("terminals still running 15s after Close")
		}
		r.tm.Close()
		st.Close()
	})
	return r
}

func (r *termRig) task(t *testing.T) string {
	t.Helper()
	task, err := r.tm.Create(context.Background(), protocol.CreateTaskRequest{Workdir: r.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hello", ClientMsgID: fmt.Sprintf("c%d", r.tasks.Add(1))})
	if err != nil {
		t.Fatal(err)
	}
	return task.ID
}

func (r *termRig) server(t *testing.T, wrap func(http.Handler) http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(wrap(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, r.svc)))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	return srv
}

func (r *termRig) tlsServer(t *testing.T, srvKey ed25519.PrivateKey, wrap func(http.Handler) http.Handler) string {
	t.Helper()
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler:     wrap(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, r.svc)),
		ConnContext: peerlink.ConnContext,
	}
	go func() { _ = srv.Serve(peerlink.NewTLSListener(rawLn, peerlink.ServerTLS(srvKey, nil))) }()
	t.Cleanup(func() { _ = srv.Close() })
	return rawLn.Addr().String()
}

func (r *termRig) logText() string {
	r.logMu.Lock()
	defer r.logMu.Unlock()
	return r.logs.String()
}

func local(h http.Handler) http.Handler { return auth.Local(h) }

// wsConn is a test client that keeps terminal bytes and control messages apart.
type wsConn struct {
	c     *websocket.Conn
	out   bytes.Buffer
	ctrl  []protocol.TerminalMessage
	ended error
}

func dialTerm(t *testing.T, url string, h http.Header) (*wsConn, *http.Response, error) {
	return dialTermWithClient(t, url, h, nil)
}

func dialTermWithClient(t *testing.T, url string, h http.Header, hc *http.Client) (*wsConn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	wsURL := strings.Replace(url, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	c, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: h, HTTPClient: hc})
	if err != nil {
		return nil, resp, err
	}
	w := &wsConn{c: c}
	t.Cleanup(func() { c.CloseNow() })
	return w, resp, nil
}

func (w *wsConn) next(t *testing.T) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	typ, data, err := w.c.Read(ctx)
	if err != nil {
		w.ended = err
		return false
	}
	if typ == websocket.MessageBinary {
		w.out.Write(data)
		return true
	}
	var m protocol.TerminalMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("bad control message %q", data)
	}
	w.ctrl = append(w.ctrl, m)
	return true
}

func (w *wsConn) until(t *testing.T, re string) []string {
	t.Helper()
	rx := regexp.MustCompile(re)
	for {
		if m := rx.FindStringSubmatch(w.out.String()); m != nil {
			return m
		}
		if !w.next(t) {
			t.Fatalf("connection ended (%v) before %q; got %q", w.ended, re, w.out.String())
		}
	}
}

func (w *wsConn) send(t *testing.T, s string) {
	t.Helper()
	if err := w.c.Write(context.Background(), websocket.MessageBinary, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

func (w *wsConn) control(t *testing.T, m protocol.TerminalMessage) {
	t.Helper()
	b, _ := json.Marshal(m)
	if err := w.c.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("process %d still running", pid)
}

func TestTerminalForOwner(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	id := r.task(t)
	srv := r.server(t, local)
	w, _, err := dialTerm(t, srv.URL+"/v1/tasks/"+id+"/terminal?cols=100&rows=30", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !w.next(t) || len(w.ctrl) != 1 || w.ctrl[0].Type != protocol.TerminalHello || !strings.HasPrefix(w.ctrl[0].SessionID, "term_") {
		t.Fatalf("first message = %+v", w.ctrl)
	}
	w.send(t, "echo \"CWD=$(pwd)\" S=$(stty size); echo SH=$$; echo SECRET\"\"_TERM_9d2b\n")
	w.until(t, regexp.QuoteMeta("CWD="+r.workdir)+` S=30 100`)
	sh, _ := strconv.Atoi(w.until(t, `SH=(\d+)`)[1])
	w.until(t, `SECRET_TERM_9d2b`)

	w.control(t, protocol.TerminalMessage{Type: protocol.TerminalResize, Cols: 132, Rows: 43})
	w.send(t, "echo Z=$(stty size)\n")
	w.until(t, `Z=43 132`)

	w.control(t, protocol.TerminalMessage{Type: protocol.TerminalClose})
	for w.next(t) {
	}
	if last := w.ctrl[len(w.ctrl)-1]; last.Type != protocol.TerminalExit {
		t.Fatalf("no exit message: %+v", w.ctrl)
	}
	waitGone(t, sh)

	// Terminal content stays out of logs, the task's events and SQLite.
	if logs := r.logText(); strings.Contains(logs, "SECRET") || !strings.Contains(logs, "task="+id+" opened") {
		t.Fatalf("logs = %q", logs)
	}
	evs, err := r.tm.Events(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if b, _ := json.Marshal(ev); bytes.Contains(b, []byte("SECRET")) {
			t.Fatalf("event has terminal content: %s", b)
		}
	}
	for _, f := range []string{r.dbPath, r.dbPath + "-wal"} {
		b, err := os.ReadFile(f)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("SECRET")) || bytes.Contains(b, []byte("_TERM_9d2b")) {
			t.Fatalf("%s has terminal content", f)
		}
	}
}

func TestTerminalReattachKeepsShell(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	id := r.task(t)
	srv := r.server(t, local)
	url := srv.URL + "/v1/tasks/" + id + "/terminal"
	w, _, err := dialTerm(t, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.send(t, "echo SH=$$\n")
	sh := w.until(t, `SH=(\d+)`)[1]
	hello := w.ctrl[0]
	w.c.Close(websocket.StatusNormalClosure, "")

	w2, _, err := dialTerm(t, url+"?session="+hello.SessionID, nil)
	if err != nil {
		t.Fatal(err)
	}
	w2.until(t, `SH=`+sh)
	if h := w2.ctrl[0]; h.SessionID != hello.SessionID || h.Restarted {
		t.Fatalf("reattach hello = %+v", h)
	}
	if n := r.starts.Load(); n != 1 {
		t.Fatalf("started %d shells", n)
	}

	// A second window takes the terminal over; the first is told not to reconnect.
	w3, _, err := dialTerm(t, url+"?session="+hello.SessionID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for w2.next(t) {
	}
	if websocket.CloseStatus(w2.ended) != statusReplaced {
		t.Fatalf("replaced client closed with %v", w2.ended)
	}
	w3.send(t, "echo STILL\"\"HERE\n")
	w3.until(t, `STILLHERE`)
}

func TestTerminalRefusals(t *testing.T) {
	r := newTermRig(t, terminal.Options{MaxTotal: 1})
	id := r.task(t)
	other := r.task(t)
	srv := r.server(t, local)
	upgrade := http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Sec-Websocket-Version": {"13"}, "Sec-Websocket-Key": {"dGhlIHNhbXBsZSBub25jZQ=="}}
	get := func(path string, h http.Header) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Header = h.Clone()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var e protocol.ErrorResponse
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return resp.StatusCode, e.Error
	}
	if code, _ := get("/v1/tasks/"+id+"/terminal", http.Header{}); code != http.StatusUpgradeRequired {
		t.Fatalf("plain GET = %d", code)
	}
	if code, _ := get("/v1/tasks/t_missing/terminal", upgrade); code != http.StatusNotFound {
		t.Fatalf("unknown task = %d", code)
	}
	if _, _, err := dialTerm(t, srv.URL+"/v1/tasks/"+id+"/terminal", nil); err != nil {
		t.Fatal(err)
	}
	if code, msg := get("/v1/tasks/"+other+"/terminal", upgrade); code != http.StatusTooManyRequests || msg == "" {
		t.Fatalf("over the limit = %d %q", code, msg)
	}
	if _, err := r.wd.Remove(r.workdir); err != nil {
		t.Fatal(err)
	}
	if code, msg := get("/v1/tasks/"+other+"/terminal", upgrade); code != http.StatusConflict || !strings.Contains(msg, "项目目录") {
		t.Fatalf("project gone = %d %q", code, msg)
	}
	if n := r.starts.Load(); n != 1 {
		t.Fatalf("started %d shells, want 1", n)
	}

	for _, c := range []struct {
		path string
		want int
	}{{"/v1/tasks/t_missing/terminal/close", 404}, {"/v1/tasks/" + other + "/terminal/close", 204}} {
		resp, err := http.Post(srv.URL+c.path, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Fatalf("POST %s = %d, want %d", c.path, resp.StatusCode, c.want)
		}
	}
}

func TestTerminalClosePostEndsShell(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	id := r.task(t)
	srv := r.server(t, local)
	w, _, err := dialTerm(t, srv.URL+"/v1/tasks/"+id+"/terminal", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.send(t, "sleep 1000 & echo JOB=$!; echo SH=$$\n")
	job, _ := strconv.Atoi(w.until(t, `JOB=(\d+)`)[1])
	sh, _ := strconv.Atoi(w.until(t, `SH=(\d+)`)[1])
	w.c.Close(websocket.StatusNormalClosure, "")
	resp, err := http.Post(srv.URL+"/v1/tasks/"+id+"/terminal/close", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitGone(t, sh)
	waitGone(t, job)
}

// Shared users (decision 0058) and anyone else who is not the owner never get a shell.
func TestTerminalDeniedToNonOwner(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	id := r.task(t)
	guest := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			h.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{UserID: "u_guest", Device: "nG"})))
		})
	}
	srv := r.server(t, guest)
	_, resp, err := dialTerm(t, srv.URL+"/v1/tasks/"+id+"/terminal", nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("guest dial = %v %v", resp, err)
	}
	var e protocol.ErrorResponse
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if e.Error != terminalOwnerMsg {
		t.Fatalf("guest error = %q", e.Error)
	}
	post, err := http.Post(srv.URL+"/v1/tasks/"+id+"/terminal/close", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	post.Body.Close()
	if post.StatusCode != http.StatusForbidden {
		t.Fatalf("guest close = %d", post.StatusCode)
	}
	if n := r.starts.Load(); n != 0 {
		t.Fatalf("a guest started %d shells", n)
	}
}

type remoteTrust struct {
	pub    ed25519.PublicKey
	priv   ed25519.PrivateKey
	srvKey ed25519.PrivateKey
	cliKey ed25519.PrivateKey
	cfg    auth.RemoteConfig
}

// newRemoteTrust trusts u_owner as the owner and shares workdir with u_shared.
func newRemoteTrust(t *testing.T, workdir string) remoteTrust {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srvKey, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cliKey, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return remoteTrust{pub: pub, priv: priv, srvKey: srvKey, cliKey: cliKey, cfg: auth.RemoteConfig{
		WhoIs: func(context.Context, string) (tailnet.Peer, error) {
			return tailnet.Peer{NodeID: "nA", Tags: []string{protocol.TagDevice}}, nil
		},
		Trust: func() (auth.Trust, bool) {
			return auth.Trust{Pubkey: pub, Owner: "u_owner",
				Shares: map[string]auth.Share{"u_shared": {Name: "shared", Workdirs: []string{workdir}}}}, true
		},
	}}
}

func (rt remoteTrust) token(user string) string {
	now := time.Now()
	return token.Sign(rt.priv, token.Claims{
		User:     user,
		Device:   "d_" + user,
		Node:     "nA",
		Key:      token.KeyHash(rt.cliKey.Public().(ed25519.PublicKey)),
		IssuedAt: now.Unix(),
		Expires:  now.Add(time.Hour).Unix(),
	})
}

func TestTerminalOnTailnetNeedsOwnerToken(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	id := r.task(t)
	trust := newRemoteTrust(t, r.workdir)
	r.svc.Remote = true
	addr := r.tlsServer(t, trust.srvKey, func(h http.Handler) http.Handler { return auth.Remote(trust.cfg, h) })
	hc := &http.Client{Transport: &http.Transport{
		DialTLSContext: func(ctx context.Context, network, a string) (net.Conn, error) {
			raw, err := (&net.Dialer{}).DialContext(ctx, network, a)
			if err != nil {
				return nil, err
			}
			tc := tls.Client(raw, peerlink.ClientTLS(trust.cliKey, trust.srvKey.Public().(ed25519.PublicKey), nil))
			if err := tc.HandshakeContext(ctx); err != nil {
				_ = raw.Close()
				return nil, err
			}
			return tc, nil
		},
	}}
	url := "https://" + addr + "/v1/tasks/" + id + "/terminal"

	for name, h := range map[string]http.Header{
		"no token":   nil,
		"bad token":  {"Authorization": {"Rift not-a-token"}},
		"other user": {"Authorization": {"Rift " + trust.token("u_other")}},
		// A shared user passes auth.Remote for the shared project, but the terminal is the owner's only.
		"shared user": {"Authorization": {"Rift " + trust.token("u_shared")}},
	} {
		if _, resp, err := dialTermWithClient(t, url, h, hc); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: %v %v", name, resp, err)
		}
		post, _ := http.NewRequest(http.MethodPost, url+"/close", nil)
		post.Header = h.Clone()
		resp, err := hc.Do(post)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s close = %d", name, resp.StatusCode)
		}
	}
	if n := r.starts.Load(); n != 0 {
		t.Fatalf("rejected callers started %d shells", n)
	}

	w, _, err := dialTermWithClient(t, url, http.Header{"Authorization": {"Rift " + trust.token("u_owner")}}, hc)
	if err != nil {
		t.Fatal(err)
	}
	w.send(t, "echo OK\"\"REMOTE\n")
	w.until(t, `OKREMOTE`)
}

// The desktop reaches another device's terminal through this riftd's /v1/devices/{id}/ forwarding.
func TestTerminalThroughForwarding(t *testing.T) {
	remote := newTermRig(t, terminal.Options{})
	id := remote.task(t)
	trust := newRemoteTrust(t, remote.workdir)
	remote.svc.Remote = true
	addr := remote.tlsServer(t, trust.srvKey, func(h http.Handler) http.Handler { return auth.Remote(trust.cfg, h) })

	forward := func(t *testing.T, user string) *httptest.Server {
		dir := devices.NewDirectory(nil)
		dir.Online(protocol.Info{DeviceID: "d_B", Protocol: protocol.Version}, devices.Meta{Mine: true, Path: protocol.PathDirect})
		d := peerlink.NewDialer(peerlink.DialerOptions{
			Key: trust.cliKey,
			DialTailnet: func(ctx context.Context, _ string, _ int) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
			},
		})
		d.SetTargets([]peerlink.Target{{
			DeviceID:      "d_B",
			Pubkey:        peerlink.EncodePubkey(trust.srvKey.Public().(ed25519.PublicKey)),
			NodeID:        "nB",
			TailnetOnline: true,
			TailnetDirect: true,
		}}, true, true, true)
		rt := d.Transport(func(context.Context) (string, error) { return trust.token(user), nil })
		srv := httptest.NewServer(auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} },
			Services{Joined: func() Joined { return Joined{Devices: dir, Proxy: devices.Proxy(dir, rt, nil)} }})))
		t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
		return srv
	}

	// The desktop's own Authorization header is dropped; only this riftd's token for a non-owner reaches the device.
	lsrv := forward(t, "u_shared")
	h := http.Header{"Authorization": {"Rift " + trust.token("u_owner")}}
	if _, resp, err := dialTerm(t, lsrv.URL+"/v1/devices/d_B/v1/tasks/"+id+"/terminal", h); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("forwarded with a non-owner token: %v %v", resp, err)
	}
	if n := remote.starts.Load(); n != 0 {
		t.Fatalf("forwarded non-owner started %d shells", n)
	}

	lsrv = forward(t, "u_owner")
	w, _, err := dialTerm(t, lsrv.URL+"/v1/devices/d_B/v1/tasks/"+id+"/terminal?cols=90&rows=20", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.send(t, "echo \"CWD=$(pwd)\" S=$(stty size)\n")
	w.until(t, regexp.QuoteMeta("CWD="+remote.workdir)+` S=20 90`)
	w.control(t, protocol.TerminalMessage{Type: protocol.TerminalResize, Cols: 70, Rows: 15})
	w.send(t, "echo Z=$(stty size)\n")
	w.until(t, `Z=15 70`)
}

// archive posts to path until the task has finished and can be archived.
func archive(t *testing.T, url, body string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		resp, err := http.Post(url, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("archive %s: %d", url, resp.StatusCode)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestTerminalEndsWhenTaskIsArchived(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	srv := r.server(t, local)
	shell := func(id string) (sh, job int) {
		w, _, err := dialTerm(t, srv.URL+"/v1/tasks/"+id+"/terminal", nil)
		if err != nil {
			t.Fatal(err)
		}
		w.send(t, "sleep 1000 & echo JOB=$!; echo SH=$$\n")
		job, _ = strconv.Atoi(w.until(t, `JOB=(\d+)`)[1])
		sh, _ = strconv.Atoi(w.until(t, `SH=(\d+)`)[1])
		w.c.Close(websocket.StatusNormalClosure, "")
		return sh, job
	}
	one, two := r.task(t), r.task(t)
	sh1, job1 := shell(one)
	sh2, job2 := shell(two)

	archive(t, srv.URL+"/v1/tasks/"+one+"/archive", "")
	waitGone(t, sh1)
	waitGone(t, job1)
	if err := syscall.Kill(sh2, 0); err != nil {
		t.Fatalf("archiving one task ended another's terminal: %v", err)
	}

	archive(t, srv.URL+"/v1/tasks/archive", fmt.Sprintf(`{"workdir":%q}`, r.workdir))
	waitGone(t, sh2)
	waitGone(t, job2)
}

// pump reads a terminal connection without pause, as the desktop app does, so heartbeats get answered.
type pump struct {
	mu    sync.Mutex
	out   bytes.Buffer
	ended error
}

func (p *pump) run(c *websocket.Conn) {
	for {
		typ, data, err := c.Read(context.Background())
		p.mu.Lock()
		if err != nil {
			p.ended = err
			p.mu.Unlock()
			return
		}
		if typ == websocket.MessageBinary {
			p.out.Write(data)
		}
		p.mu.Unlock()
	}
}

func (p *pump) await(t *testing.T, re string) {
	t.Helper()
	rx := regexp.MustCompile(re)
	deadline := time.Now().Add(10 * time.Second)
	for {
		p.mu.Lock()
		found, ended, out := rx.MatchString(p.out.String()), p.ended, p.out.String()
		p.mu.Unlock()
		if found {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("nothing matches %q; output %q, ended %v", re, out, ended)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A client that keeps reading answers the heartbeats and keeps its terminal; one that stops reading is closed.
func TestTerminalHeartbeat(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	r.svc.TerminalPing = 30 * time.Millisecond
	id := r.task(t)
	srv := r.server(t, local)
	url := srv.URL + "/v1/tasks/" + id + "/terminal"

	healthy, _, err := dialTerm(t, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	hp := &pump{}
	go hp.run(healthy.c)
	healthy.send(t, "echo READY\n")
	hp.await(t, `READY`)
	time.Sleep(300 * time.Millisecond)
	healthy.send(t, "echo STILL\"\"_HERE\n")
	hp.await(t, `STILL_HERE`)
	hp.mu.Lock()
	ended := hp.ended
	hp.mu.Unlock()
	if ended != nil {
		t.Fatalf("a client that answered the heartbeats was closed: %v", ended)
	}
	healthy.c.Close(websocket.StatusNormalClosure, "")

	quiet, _, err := dialTerm(t, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !quiet.next(t) || quiet.ctrl[0].Type != protocol.TerminalHello {
		t.Fatalf("first message = %+v", quiet.ctrl)
	}
	// Nothing is read from here on, so the heartbeats go unanswered and riftd lets the connection go.
	time.Sleep(500 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	readErr := error(nil)
	for readErr == nil {
		_, _, readErr = quiet.c.Read(ctx)
	}
	// Reading again cannot bring it back: answering the missed heartbeats now finds the connection gone.
	if errors.Is(readErr, context.DeadlineExceeded) {
		t.Fatal("a client that stopped reading kept its terminal")
	}
}

// Control messages the terminal cannot use are ignored, and it still works afterwards.
func TestTerminalIgnoresUnusableMessages(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	id := r.task(t)
	srv := r.server(t, local)
	w, _, err := dialTerm(t, srv.URL+"/v1/tasks/"+id+"/terminal?cols=100&rows=30", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []protocol.TerminalMessage{
		{Type: protocol.TerminalResize, Cols: 0, Rows: 10},
		{Type: protocol.TerminalResize, Cols: 100000, Rows: 10},
		{Type: "nonsense", Cols: 50, Rows: 10},
	} {
		w.control(t, m)
	}
	if err := w.c.Write(context.Background(), websocket.MessageText, []byte("not json")); err != nil {
		t.Fatal(err)
	}
	w.send(t, "echo S=$(stty size) OK\n")
	w.until(t, `S=30 100 OK`)
}

func TestTerminalReportsAShellThatCannotStart(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	broken := terminal.New(terminal.Options{Shell: filepath.Join(t.TempDir(), "no-such-shell")})
	t.Cleanup(broken.Close)
	r.svc.Terminals = broken
	id := r.task(t)
	srv := r.server(t, local)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/tasks/"+id+"/terminal", nil)
	req.Header = http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Sec-Websocket-Version": {"13"}, "Sec-Websocket-Key": {"dGhlIHNhbXBsZSBub25jZQ=="}}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var e protocol.ErrorResponse
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(e.Error, "no-such-shell") {
		t.Fatalf("shell that cannot start = %d %q", resp.StatusCode, e.Error)
	}
	if n := r.starts.Load(); n != 0 {
		t.Fatalf("started %d shells", n)
	}
}

// The owner can stop the account's other devices and the web from opening terminals on this device (decision 0111). A
// terminal that is already open stays, new ones are refused, and on the device itself nothing changes.
func TestTerminalFromOtherDevicesCanBeTurnedOff(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	id := r.task(t)
	trust := newRemoteTrust(t, r.workdir)
	settings := &fakeSettings{}
	r.svc.Remote, r.svc.DeviceSettings = true, settings
	addr := r.tlsServer(t, trust.srvKey, func(h http.Handler) http.Handler { return auth.Remote(trust.cfg, h) })
	hc := &http.Client{Transport: &http.Transport{
		DialTLSContext: func(ctx context.Context, network, a string) (net.Conn, error) {
			raw, err := (&net.Dialer{}).DialContext(ctx, network, a)
			if err != nil {
				return nil, err
			}
			tc := tls.Client(raw, peerlink.ClientTLS(trust.cliKey, trust.srvKey.Public().(ed25519.PublicKey), nil))
			if err := tc.HandshakeContext(ctx); err != nil {
				_ = raw.Close()
				return nil, err
			}
			return tc, nil
		},
	}}
	url := "https://" + addr + "/v1/tasks/" + id + "/terminal"
	owner := http.Header{"Authorization": {"Rift " + trust.token("u_owner")}}

	// On by default: the owner's other device opens a terminal.
	w, _, err := dialTermWithClient(t, url, owner, hc)
	if err != nil {
		t.Fatal(err)
	}
	w.send(t, "echo OPEN\n")
	w.until(t, `OPEN`)

	off := false
	if _, err := settings.Update(protocol.DeviceSettings{RemoteTerminal: &off}); err != nil {
		t.Fatal(err)
	}
	if _, resp, err := dialTermWithClient(t, url, owner, hc); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("terminal from another device after it was turned off: %v %v", resp, err)
	}
	post, _ := http.NewRequest(http.MethodPost, url+"/close", nil)
	post.Header = owner.Clone()
	resp, err := hc.Do(post)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("close from another device after it was turned off = %d", resp.StatusCode)
	}
	if n := r.starts.Load(); n != 1 {
		t.Fatalf("refused calls started shells: %d", n)
	}
	// What was open before stays open.
	w.send(t, "echo STILL\n")
	w.until(t, `STILL`)

	// On the device itself the owner goes on as before.
	svc := r.svc
	svc.Remote = false
	local := httptest.NewServer(auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, svc)))
	t.Cleanup(func() { local.CloseClientConnections(); local.Close() })
	here, _, err := dialTerm(t, local.URL+"/v1/tasks/"+id+"/terminal", nil)
	if err != nil {
		t.Fatalf("terminal on the device itself: %v", err)
	}
	here.send(t, "echo HERE\n")
	here.until(t, `HERE`)
	resp, err = http.Post(local.URL+"/v1/tasks/"+id+"/terminal/close", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("close on the device itself = %d", resp.StatusCode)
	}
}
