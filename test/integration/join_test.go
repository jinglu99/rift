package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// runJoin runs `riftd join` with r's environment and returns its combined output.
func runJoin(t *testing.T, r *riftd, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(r.bin, append([]string{"join"}, args...)...)
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestJoinThenUp(t *testing.T) {
	base, join := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })

	stranger := prepareRiftd(t, b, nil)
	if out, err := runJoin(t, stranger, base+"#not-a-code", "--fake-tailnet", tn); err == nil {
		t.Fatalf("join with a bad code succeeded: %s", out)
	}
	if _, err := os.Stat(filepath.Join(stranger.home(), ".rift", "identity.json")); !os.IsNotExist(err) {
		t.Fatalf("failed join left an identity: %v", err)
	}

	r := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
	if out, err := runJoin(t, r, join, "--fake-tailnet", tn, "--name", "box"); err != nil {
		t.Fatalf("join: %v\n%s", err, out)
	}
	r.start()
	var info protocol.Info
	if code := r.do("GET", "/v1/info", nil, &info); code != 200 || info.DeviceID == "" || info.Owner != "jinglu" || info.Name != "box" {
		t.Fatalf("info after join = %d %+v", code, info)
	}

	var jc protocol.JoinCommandResponse
	r.do("POST", "/v1/devices/join-command", nil, &jc)
	r.kill()
	out, err := runJoin(t, r, joinArg(t, jc.Command), "--fake-tailnet", tn)
	if err == nil || !strings.Contains(out, "已经加入过") {
		t.Fatalf("second join = %v %s, want refused", err, out)
	}
}
