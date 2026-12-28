package integration

import (
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"testing"

	"rift/internal/protocol"
)

// TestKeepAwake: on a Mac the switch holds the system awake at once, again after a restart, and not a moment longer
// than riftd lives, even when it is killed. Elsewhere the switch is neither offered nor taken (decision 0211).
func TestKeepAwake(t *testing.T) {
	r := newRiftd(t)
	var got protocol.DeviceSettings
	if code := r.do("GET", "/v1/device-settings", nil, &got); code != http.StatusOK {
		t.Fatalf("read the settings: %d", code)
	}
	if runtime.GOOS != "darwin" {
		if got.KeepAwake != nil {
			t.Fatalf("offered on %s", runtime.GOOS)
		}
		if code := r.do("PUT", "/v1/device-settings", protocol.DeviceSettings{KeepAwake: new(true)}, nil); code != http.StatusBadRequest {
			t.Fatalf("switch it on where it cannot be: %d", code)
		}
		return
	}
	if got.KeepAwake == nil || *got.KeepAwake {
		t.Fatalf("default = %v", got.KeepAwake)
	}
	awake := func(pid int) bool {
		return exec.Command("pgrep", "-f", fmt.Sprintf("^/usr/bin/caffeinate -s -w %d$", pid)).Run() == nil
	}
	put := func(on bool) {
		t.Helper()
		if code := r.do("PUT", "/v1/device-settings", protocol.DeviceSettings{KeepAwake: &on}, nil); code != http.StatusOK {
			t.Fatalf("switch to %v: %d", on, code)
		}
	}
	pid := r.cmd.Process.Pid
	if awake(pid) {
		t.Fatal("kept awake before it was asked for")
	}
	put(true)
	eventually(t, "the Mac is kept awake", func() bool { return awake(pid) })
	r.kill()
	eventually(t, "a killed riftd lets go", func() bool { return !awake(pid) })
	r.start()
	pid = r.cmd.Process.Pid
	eventually(t, "it is kept awake again after a restart", func() bool { return awake(pid) })
	put(false)
	eventually(t, "switching it off lets go", func() bool { return !awake(pid) })
}
