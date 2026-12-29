package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/terminal"
)

func TestAgentLoginTerminal(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	script := "#!/bin/sh\n" +
		`[ "$*" = "auth login" ] || { echo "wrong args: $*"; exit 9; }` + "\n" +
		// Without it Claude Code can sit on a non-essential request and never show the link.
		`[ "$CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC" = 1 ] || { echo "non-essential traffic on"; exit 8; }` + "\n" +
		`echo "PID=$$"; printf 'Paste code here if prompted > '; read c; echo "signed in with $c"` + "\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	terms := terminal.New(terminal.Options{Env: []string{"PATH=/usr/bin:/bin", "HOME=" + home}, Logf: func(string, ...any) {}})
	t.Cleanup(terms.Close)
	var mu sync.Mutex
	var done []protocol.AgentKind
	svc := Services{Terminals: terms, Installer: &fakeInstaller{}, LoginDone: func(k protocol.AgentKind) {
		mu.Lock()
		done = append(done, k)
		mu.Unlock()
	}}
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	srv := httptest.NewServer(auth.Local(Handler(info, svc)))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	loginDone := func(n int) []protocol.AgentKind {
		deadline := time.Now().Add(5 * time.Second)
		for {
			mu.Lock()
			got := append([]protocol.AgentKind(nil), done...)
			mu.Unlock()
			if len(got) >= n || time.Now().After(deadline) {
				return got
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	w, _, err := dialTerm(t, srv.URL+"/v1/agents/claude-code/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.until(t, `Paste code here if prompted > `)
	w.send(t, "c0de\n")
	w.until(t, `signed in with c0de`)
	for w.next(t) {
	}
	if last := w.ctrl[len(w.ctrl)-1]; last.Type != protocol.TerminalExit || last.Code != 0 {
		t.Fatalf("no exit message: %+v", w.ctrl)
	}
	if got := loginDone(1); len(got) != 1 || got[0] != protocol.AgentClaudeCode {
		t.Fatalf("login done = %v", got)
	}

	// Leaving before the code is pasted ends the login command; nothing waits on a closed window.
	w, _, err = dialTerm(t, srv.URL+"/v1/agents/claude-code/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(w.until(t, `PID=(\d+)`)[1])
	w.c.Close(websocket.StatusNormalClosure, "")
	waitGone(t, pid)
	if got := loginDone(2); len(got) != 2 {
		t.Fatalf("login done after leaving = %v", got)
	}

	upgrade := http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Sec-Websocket-Version": {"13"}, "Sec-Websocket-Key": {"dGhlIHNhbXBsZSBub25jZQ=="}}
	get := func(h http.Handler, path string, who *auth.Principal) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header = upgrade.Clone()
		if who != nil {
			req = req.WithContext(auth.WithPrincipal(req.Context(), *who))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var e protocol.ErrorResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		return rec.Code, e.Error
	}
	local := auth.Local(Handler(info, svc))
	remote := Handler(info, Services{Remote: true, Terminals: terms, Installer: &fakeInstaller{}})
	amy := &auth.Principal{UserID: "u_amy", Device: "nAmy", Workdirs: []string{"/tmp"}}
	for _, c := range []struct {
		name string
		h    http.Handler
		path string
		who  *auth.Principal
		code int
		msg  string
	}{
		{"shared user", remote, "/v1/agents/claude-code/login", amy, http.StatusForbidden, "设备主人"},
		{"unknown agent", local, "/v1/agents/codex/login", nil, http.StatusBadRequest, "不认识的 Agent"},
		{"not installed", local, "/v1/agents/agy/login", nil, http.StatusConflict, "还没安装"},
		// Installed, but the processor cannot run it: the login would only crash.
		{"processor", auth.Local(Handler(info, Services{Terminals: terms, Installer: &fakeInstaller{unsupported: "这台设备的处理器不支持 Claude Code"}})),
			"/v1/agents/claude-code/login", nil, http.StatusConflict, "处理器不支持"},
	} {
		if code, msg := get(c.h, c.path, c.who); code != c.code || !strings.Contains(msg, c.msg) {
			t.Fatalf("%s = %d %q", c.name, code, msg)
		}
	}
}

// OAuth login never carries an address the computer's own environment sets for the agent, with or without a startup
// script (decision 0071).
func TestAgentLoginLeavesOutTheAddress(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("ANTHROPIC_BASE_URL", "http://example.invalid")
	t.Setenv("KEPT", "kept")
	script := "#!/bin/sh\necho \"ADDRESS=[$ANTHROPIC_BASE_URL] $KEPT\"\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	terms := terminal.New(terminal.Options{Logf: func(string, ...any) {}})
	t.Cleanup(terms.Close)
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	srv := httptest.NewServer(auth.Local(Handler(info, Services{Terminals: terms, Installer: &fakeInstaller{}})))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	w, _, err := dialTerm(t, srv.URL+"/v1/agents/claude-code/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.until(t, `ADDRESS=\[(.*?)\] (\w*)`); got[1] != "" || got[2] != "kept" {
		t.Errorf("the login is given %q", got[0])
	}
}
