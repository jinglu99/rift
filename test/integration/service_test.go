package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestServiceInstallDryRun(t *testing.T) {
	b := buildRiftd(t, "")
	bin, err := filepath.EvalSymlinks(b.bin)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := exec.Command(b.bin, append([]string{"service"}, args...)...)
		cmd.Env = []string{"HOME=" + home, "USER=tester", "PATH=/agents/bin:/usr/bin:/bin", "ANTHROPIC_API_KEY=sk-should-not-leak"}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := run("install", "--dry-run", "--name", "box")
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if err == nil {
			t.Fatalf("unsupported system accepted:\n%s", out)
		}
		return
	}
	if err != nil {
		t.Fatalf("install --dry-run: %v\n%s", err, out)
	}
	want := map[string][]string{
		"darwin": {"写入 " + filepath.Join(home, "Library/LaunchAgents/dev.rift.riftd.plist"), "<string>" + bin + "</string>",
			"<string>up</string>\n\t\t<string>--name</string>\n\t\t<string>box</string>", "<string>/agents/bin:/usr/bin:/bin</string>", "运行 launchctl bootstrap gui/"},
		"linux": {"写入 " + filepath.Join(home, ".config/systemd/user/riftd.service"), "ExecStart=" + bin + " up --name box",
			"Environment=PATH=/agents/bin:/usr/bin:/bin", "运行 systemctl --user enable riftd.service\n运行 systemctl --user restart riftd.service"},
	}[runtime.GOOS]
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("dry run missing %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "sk-should-not-leak") {
		t.Fatalf("service file carries the environment:\n%s", out)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatalf("dry run wrote into HOME: %v", entries)
	}

	if out, err := run("uninstall", "--dry-run"); err != nil || !strings.Contains(out, "删除 ") {
		t.Fatalf("uninstall --dry-run: %v\n%s", err, out)
	}
	if out, err := run("restart"); err == nil {
		t.Fatalf("unknown service command accepted:\n%s", out)
	}
}
