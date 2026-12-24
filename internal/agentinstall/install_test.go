package agentinstall

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

const claude = protocol.AgentClaudeCode

// installer writes a runnable fake into ~/.local/bin, the way the official scripts do.
const installer = `set -e
mkdir -p "$HOME/.local/bin"
printf '#!/bin/sh\necho 1.0.0\n' > "$HOME/.local/bin/rift-fake-cli"
chmod +x "$HOME/.local/bin/rift-fake-cli"
echo installed`

type rig struct {
	m    *Manager
	srv  *httptest.Server
	done chan protocol.AgentKind
	home string
}

func setup(t *testing.T, routes map[string]string, tweak ...func(*Options)) *rig {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(body, "redirect:") {
			http.Redirect(w, r, strings.TrimPrefix(body, "redirect:"), http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	done := make(chan protocol.AgentKind, 4)
	opt := Options{
		Scripts: map[protocol.AgentKind]string{
			claude:                    srv.URL + "/claude.sh",
			protocol.AgentAntigravity: srv.URL + "/agy.sh",
		},
		Commands: map[protocol.AgentKind]string{claude: "rift-fake-cli", protocol.AgentAntigravity: "rift-fake-agy"},
		HTTP:     srv.Client(),
		Bash:     "/bin/bash",
		Timeout:  5 * time.Second,
		OnDone:   func(k protocol.AgentKind) { done <- k },
	}
	for _, f := range tweak {
		f(&opt)
	}
	m := New(opt)
	t.Cleanup(m.Close)
	return &rig{m: m, srv: srv, done: done, home: home}
}

func (r *rig) wait(t *testing.T, kind protocol.AgentKind) protocol.AgentInstallState {
	t.Helper()
	select {
	case k := <-r.done:
		if k != kind {
			t.Fatalf("done for %s, want %s", k, kind)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("install never finished")
	}
	return r.m.State(kind)
}

func TestInstall(t *testing.T) {
	cases := []struct {
		name   string
		routes map[string]string
		status protocol.InstallStatus
		err    string
		manual bool
		output string
	}{
		{"installs and finds the command", map[string]string{"/claude.sh": installer}, protocol.InstallDone, "", false, "installed"},
		{"installer missing", map[string]string{}, protocol.InstallFailed, "这台设备下载不了安装脚本", true, ""},
		{"installer fails", map[string]string{"/claude.sh": "echo boom >&2; exit 3"}, protocol.InstallFailed, "安装脚本出错退出（退出码 3）", false, "boom"},
		{"command still missing", map[string]string{"/claude.sh": "echo ok"}, protocol.InstallFailed, "装完了，但还是找不到 rift-fake-cli", false, "ok"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := setup(t, tc.routes)
			st, err := r.m.Start(context.Background(), claude)
			if err != nil {
				t.Fatal(err)
			}
			if st.Status != protocol.InstallRunning || st.StartedAt == "" {
				t.Fatalf("started = %+v", st)
			}
			got := r.wait(t, claude)
			if got.Status != tc.status || !strings.Contains(got.Error, tc.err) || got.EndedAt == "" {
				t.Fatalf("state = %+v", got)
			}
			if tc.err == "" && got.Error != "" {
				t.Fatalf("error on success: %q", got.Error)
			}
			if tc.manual != (got.ManualCommand == "curl -fsSL "+r.srv.URL+"/claude.sh | bash") {
				t.Fatalf("manual = %q", got.ManualCommand)
			}
			if !strings.Contains(got.Output, tc.output) {
				t.Fatalf("output = %q", got.Output)
			}
		})
	}
}

func TestInstallOneAtATime(t *testing.T) {
	r := setup(t, map[string]string{"/claude.sh": "sleep 1; " + installer})
	if _, err := r.m.Start(context.Background(), claude); err != nil {
		t.Fatal(err)
	}
	again, err := r.m.Start(context.Background(), claude)
	if err != nil || again.Status != protocol.InstallRunning {
		t.Fatalf("same agent again = %+v, %v", again, err)
	}
	if n := r.m.Running(); n != 1 {
		t.Fatalf("%d running", n)
	}
	var busy *BusyError
	if _, err := r.m.Start(context.Background(), protocol.AgentAntigravity); !errors.As(err, &busy) || busy.Running != claude {
		t.Fatalf("other agent = %v", err)
	}
	if !strings.Contains(busy.Error(), "正在安装 Claude Code") {
		t.Fatalf("busy says %q", busy.Error())
	}
	r.wait(t, claude)
	if n := r.m.Running(); n != 0 {
		t.Fatalf("%d running after it ended", n)
	}
	if st := r.m.State(protocol.AgentAntigravity); st.Status != protocol.InstallIdle || st.Agent != protocol.AgentAntigravity {
		t.Fatalf("agy = %+v", st)
	}
}

func TestInstallRefusals(t *testing.T) {
	r := setup(t, nil)
	if _, err := r.m.Start(context.Background(), "codex"); !errors.Is(err, ErrUnknownAgent) {
		t.Fatalf("unknown agent = %v", err)
	}
	plain := New(Options{Scripts: map[protocol.AgentKind]string{claude: "http://127.0.0.1:1/claude.sh"}, Commands: map[protocol.AgentKind]string{claude: "x"}})
	defer plain.Close()
	if _, err := plain.Start(context.Background(), claude); err == nil {
		t.Fatal("an http installer address was accepted")
	}
}

func TestInstallOutputKeepsTheTail(t *testing.T) {
	r := setup(t, map[string]string{"/claude.sh": "head -c 200000 /dev/zero | tr '\\0' a; echo; echo TAIL; " + installer})
	if _, err := r.m.Start(context.Background(), claude); err != nil {
		t.Fatal(err)
	}
	got := r.wait(t, claude)
	if len(got.Output) > maxOutput || !strings.Contains(got.Output, "TAIL") {
		t.Fatalf("output %d bytes, tail kept = %v", len(got.Output), strings.Contains(got.Output, "TAIL"))
	}
}

func TestInstallTimesOut(t *testing.T) {
	r := setup(t, map[string]string{"/claude.sh": "sleep 30"})
	r.m.opt.Timeout = 300 * time.Millisecond
	if _, err := r.m.Start(context.Background(), claude); err != nil {
		t.Fatal(err)
	}
	if got := r.wait(t, claude); got.Status != protocol.InstallFailed || !strings.Contains(got.Error, "超时") {
		t.Fatalf("state = %+v", got)
	}
}

func TestInstallRefusesARedirectToAnotherHost(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(installer))
	}))
	defer other.Close()
	r := setup(t, map[string]string{"/claude.sh": "redirect:" + other.URL + "/x.sh"})
	if _, err := r.m.Start(context.Background(), claude); err != nil {
		t.Fatal(err)
	}
	if got := r.wait(t, claude); got.Status != protocol.InstallFailed || got.ManualCommand == "" {
		t.Fatalf("state = %+v", got)
	}
}

// The official Claude Code address answers with a redirect to downloads.claude.ai; a host listed for the agent is followed.
func TestInstallFollowsARedirectToAListedHost(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(installer))
	}))
	defer other.Close()
	host := strings.TrimPrefix(other.URL, "https://")
	r := setup(t, map[string]string{"/claude.sh": "redirect:" + other.URL + "/x.sh"}, func(o *Options) {
		o.Redirects = map[protocol.AgentKind][]string{claude: {host}}
	})
	if _, err := r.m.Start(context.Background(), claude); err != nil {
		t.Fatal(err)
	}
	if got := r.wait(t, claude); got.Status != protocol.InstallDone {
		t.Fatalf("state = %+v", got)
	}
}

func TestOfficialClaudeRedirectIsAllowed(t *testing.T) {
	if !slices.Contains(OfficialRedirects[protocol.AgentClaudeCode], "downloads.claude.ai") {
		t.Fatalf("redirects = %v", OfficialRedirects)
	}
}
