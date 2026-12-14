// Package integration runs the real riftd binary against fake agent CLIs.
package integration

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestRiftdInfoOverLocalSocket(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "riftd")
	if out, err := exec.Command("go", "build", "-o", bin, "rift/cmd/riftd").CombinedOutput(); err != nil {
		t.Fatalf("build riftd: %v\n%s", err, out)
	}

	// macOS caps unix socket paths at 104 bytes; t.TempDir is too deep.
	dir, err := os.MkdirTemp("", "rift")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "riftd.sock")

	fakes, err := filepath.Abs("../fake-agents")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "up", "--socket", socket)
	cmd.Env = []string{"PATH=" + fakes + ":/usr/bin:/bin", "HOME=" + dir, "USER=tester"}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })

	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	var resp *http.Response
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err = client.Get("http://riftd/v1/info")
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("riftd never answered: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	var info protocol.Info
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Owner != "tester" || info.Protocol != protocol.Version {
		t.Fatalf("info = %+v", info)
	}
	want := map[protocol.AgentKind]string{protocol.AgentClaudeCode: "9.9.9-fake", protocol.AgentAntigravity: "9.9.8-fake"}
	if len(info.Agents) != len(want) {
		t.Fatalf("agents = %+v", info.Agents)
	}
	for _, a := range info.Agents {
		if !a.Installed || a.Version != want[a.Kind] {
			t.Fatalf("agent %s = %+v, want version %q", a.Kind, a, want[a.Kind])
		}
	}

	st, err := os.Stat(socket)
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("socket mode = %o, want 600", perm)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("riftd exited with %v after SIGTERM", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("riftd did not exit after SIGTERM")
	}
}
