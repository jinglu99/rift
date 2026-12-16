package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func agentState(t *testing.T, r *riftd, kind protocol.AgentKind) protocol.AgentInfo {
	t.Helper()
	var info protocol.Info
	if c := r.do("GET", "/v1/info", nil, &info); c != 200 {
		t.Fatalf("info = %d", c)
	}
	for _, a := range info.Agents {
		if a.Kind == kind {
			return a
		}
	}
	return protocol.AgentInfo{Kind: kind}
}

// TestInstallAgent: a device without Claude Code installs it from the install script, and finds it in ~/.local/bin
// even though the service's PATH lacks that directory (decision 0095).
func TestInstallAgent(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	scripts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/claude.sh" {
			http.NotFound(w, req)
			return
		}
		fmt.Fprintf(w, "set -e\nmkdir -p \"$HOME/.local/bin\"\ncp %q \"$HOME/.local/bin/claude\"\necho 装好了\n", filepath.Join(b.fakes, "claude"))
	}))
	defer scripts.Close()
	r := prepareRiftd(t, b, []string{"--install-from", scripts.URL})
	r.env[0] = "PATH=/usr/bin:/bin"
	r.start()

	if a := agentState(t, r, protocol.AgentClaudeCode); a.Installed {
		t.Fatalf("installed before installing: %+v", a)
	}
	var st protocol.AgentInstallState
	if c := r.do("POST", "/v1/agents/claude-code/install", nil, &st); c != 200 || st.Status != protocol.InstallRunning {
		t.Fatalf("start = %d %+v", c, st)
	}
	deadline := time.Now().Add(20 * time.Second)
	for st.Status == protocol.InstallRunning {
		if time.Now().After(deadline) {
			t.Fatalf("still installing: %+v", st)
		}
		time.Sleep(100 * time.Millisecond)
		r.do("GET", "/v1/agents/claude-code/install", nil, &st)
	}
	if st.Status != protocol.InstallDone || st.Output != "装好了\n" {
		t.Fatalf("finished = %+v", st)
	}
	if a := agentState(t, r, protocol.AgentClaudeCode); !a.Installed || !a.LoggedIn {
		t.Fatalf("after install = %+v", a)
	}

	// agy has no script on this server: the failure says so and offers the command to run by hand.
	if c := r.do("POST", "/v1/agents/agy/install", nil, &st); c != 200 {
		t.Fatalf("start agy = %d", c)
	}
	for st.Status == protocol.InstallRunning {
		time.Sleep(100 * time.Millisecond)
		r.do("GET", "/v1/agents/agy/install", nil, &st)
	}
	if st.Status != protocol.InstallFailed || st.ManualCommand != "curl -fsSL "+scripts.URL+"/agy.sh | bash" {
		t.Fatalf("agy = %+v", st)
	}
	if c := r.do("POST", "/v1/agents/codex/install", nil, nil); c != 400 {
		t.Fatalf("unknown agent = %d", c)
	}
}

// A release riftd installs only from the official scripts: --install-from does not exist there.
func TestReleaseBuildHasNoInstallSource(t *testing.T) {
	b := buildRiftd(t, "")
	// If the flag were accepted riftd would start: give it a scratch HOME and socket, and stop it soon.
	home, err := os.MkdirTemp("", "rift")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.bin, "up", "--socket", filepath.Join(home, "s"), "--data-dir", home, "--no-tailnet", "--install-from", "https://example.com")
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "flag provided but not defined: -install-from") {
		t.Fatalf("release riftd took --install-from: %v\n%s", err, out)
	}
}
