package integration

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// buildTestEdition builds riftd as the test edition (decision 0156).
func buildTestEdition(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "riftd")
	if out, err := exec.Command("go", "build", "-tags", "rifttest", "-ldflags", "-X main.variantName=test", "-o", bin, "rift/cmd/riftd").CombinedOutput(); err != nil {
		t.Fatalf("build test edition: %v\n%s", err, out)
	}
	return bin
}

// Both editions run for one user without any arguments, as their services start them, and see nothing of each other.
func TestEditionsRunSideBySide(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	r := prepareRiftd(t, b, nil)
	home := r.home()
	start := func(bin, dataDir string) func(method, path string, body string, out any) int {
		t.Helper()
		cmd := exec.Command(bin, "up")
		cmd.Env, cmd.Stderr = r.env, os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
		hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(home, dataDir, "riftd.sock"))
		}}}
		do := func(method, path, body string, out any) int {
			req, _ := http.NewRequest(method, "http://riftd"+path, strings.NewReader(body))
			resp, err := hc.Do(req)
			if err != nil {
				return 0
			}
			defer resp.Body.Close()
			if out != nil {
				_ = json.NewDecoder(resp.Body).Decode(out)
			}
			return resp.StatusCode
		}
		eventually(t, dataDir+" answers", func() bool { return do("GET", "/v1/info", "", nil) == 200 })
		return do
	}
	release := start(b.bin, ".rift")
	test := start(buildTestEdition(t), ".rift-test")

	proj := filepath.Join(home, "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(protocol.WorkdirRequest{Path: proj})
	if code := test("POST", "/v1/workdirs", string(body), nil); code != 200 {
		t.Fatalf("add workdir = %d", code)
	}
	var mine, other []string
	if test("GET", "/v1/workdirs", "", &mine); len(mine) != 1 {
		t.Fatalf("test edition's workdirs = %v", mine)
	}
	if release("GET", "/v1/workdirs", "", &other); len(other) != 0 {
		t.Fatalf("the release edition got the test edition's workdirs: %v", other)
	}
	for _, c := range []struct {
		do   func(method, path, body string, out any) int
		want string
	}{{release, "Rift"}, {test, "Rift-test"}} {
		var chats, trees struct{ Path string }
		c.do("GET", "/v1/chat-root", "", &chats)
		c.do("GET", "/v1/worktree-root", "", &trees)
		if chats.Path != filepath.Join(home, c.want, "chats") || trees.Path != filepath.Join(home, c.want, "worktrees") {
			t.Errorf("%s keeps chats in %s and worktrees in %s", c.want, chats.Path, trees.Path)
		}
	}
}

func TestUnknownEditionDoesNotStart(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "riftd")
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.variantName=staging", "-o", bin, "rift/cmd/riftd").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	if out, err := exec.Command(bin, "version").CombinedOutput(); err == nil || !strings.Contains(string(out), "RIFT_APP_VARIANT") {
		t.Fatalf("staging = %v\n%s", err, out)
	}
}

// The test edition's install script leaves an installed release edition, its login and its service alone.
func TestInstallScriptOfTheTestEdition(t *testing.T) {
	text, err := os.ReadFile("../../deploy/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	pinned := strings.Replace(string(text), "\nRIFT_VARIANT=\n", "\nRIFT_VARIANT=test\n", 1)
	if pinned == string(text) {
		t.Fatal("install.sh has no RIFT_VARIANT= line")
	}
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(pinned), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := buildTestEdition(t)
	r := prepareRiftd(t, riftdBuild{bin: bin}, nil)
	installed := filepath.Join(r.home(), ".local", "bin", "riftd")
	account := filepath.Join(r.home(), ".rift", "account.json")
	for _, f := range []string{installed, account} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("release"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	release := fakeRelease(t, bin, "")
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("sh", append([]string{script}, args...)...)
		cmd.Env = append(r.env, "RIFT_DOWNLOAD_URL="+release, "RIFT_NO_SERVICE=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("install: %v\n%s", err, out)
		}
		return string(out)
	}
	// The release edition's login does not count as the test edition's.
	if out := run(); !strings.Contains(out, "还没有登录") || !strings.Contains(out, "riftd-test login") {
		t.Fatalf("install without a login:\n%s", out)
	}
	base := startRelayOnlyServer(t)
	desk := prepareRiftd(t, buildRiftd(t, ""), nil)
	desk.start()
	login(t, desk, base)
	var lc protocol.LoginCodeResponse
	if c := desk.do("POST", "/v1/account/server/login-codes", nil, &lc); c != 200 {
		t.Fatalf("login code = %d", c)
	}
	run("--login", lc.Link, "--name", "box")
	if _, err := os.Stat(filepath.Join(r.home(), ".rift-test", "account.json")); err != nil {
		t.Fatalf("test edition is not logged in: %v", err)
	}
	for _, f := range []string{installed, account} {
		if got, err := os.ReadFile(f); err != nil || string(got) != "release" {
			t.Fatalf("%s = %q %v", f, got, err)
		}
	}

	cmd := exec.Command(filepath.Join(r.home(), ".local", "bin", "riftd-test"), "service", "install", "--dry-run")
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	want := map[string]string{"darwin": "/Library/LaunchAgents/dev.rift.riftd.test.plist\n", "linux": "/.config/systemd/user/riftd-test.service\n"}[runtime.GOOS]
	if err != nil || !strings.Contains(string(out), want) || !strings.Contains(string(out), "/bin/riftd-test") {
		t.Fatalf("service install --dry-run: %v\n%s", err, out)
	}
}
