package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkdirCommand(t *testing.T) {
	r := newRiftd(t)
	run := func(args ...string) (string, error) {
		cmd := exec.Command(r.bin, append(append([]string{"workdir"}, args...), "--socket", r.socket)...)
		cmd.Env = r.env
		cmd.Dir = r.home()
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(proj)
	if err != nil {
		t.Fatal(err)
	}

	if out, err := run("add", "proj"); err != nil || !strings.Contains(out, real) {
		t.Fatalf("add relative path = %v %q", err, out)
	}
	if out, err := run("list"); err != nil || strings.TrimSpace(out) != real {
		t.Fatalf("list = %v %q", err, out)
	}
	if out, err := run("add", filepath.Join(r.home(), "missing")); err == nil || !strings.Contains(out, "目录不存在") {
		t.Fatalf("add missing dir = %v %q", err, out)
	}
	if out, err := run("remove", real); err != nil || strings.Contains(out, real) {
		t.Fatalf("remove = %v %q", err, out)
	}
	if out, err := run("list"); err != nil || strings.TrimSpace(out) != "（还没有工作目录）" {
		t.Fatalf("list after remove = %v %q", err, out)
	}

	r.kill()
	if out, err := run("list"); err == nil || !strings.Contains(out, "riftd 没有运行") {
		t.Fatalf("list with riftd stopped = %v %q", err, out)
	}
}
