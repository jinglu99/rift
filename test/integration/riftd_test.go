// Package integration runs the real riftd binary against fake agent CLIs.
package integration

import (
	"encoding/json"
	"os"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestRiftdInfoOverLocalSocket(t *testing.T) {
	r := newRiftd(t)
	resp, err := r.client.Get("http://riftd/v1/info")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var info protocol.Info
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.Owner != "tester" || info.Protocol != protocol.MinVersion || info.ProtocolLatest != protocol.Version {
		t.Fatalf("info = %+v", info)
	}
	if l := info.Load; l.MemTotalGB <= 0 || l.MemUsedGB <= 0 || l.Disk <= 0 || l.RunningTasks != 0 {
		t.Fatalf("load = %+v", l)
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

	st, err := os.Stat(r.socket)
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("socket mode = %o, want 600", perm)
	}

	cmd := r.cmd
	r.cmd = nil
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
		_ = cmd.Process.Kill()
		t.Fatal("riftd did not exit after SIGTERM")
	}
}
