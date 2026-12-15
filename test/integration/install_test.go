package integration

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// fakeRelease serves bin as this platform's riftd asset; sums overrides SHA256SUMS when non-empty.
func fakeRelease(t *testing.T, bin, sums string) string {
	t.Helper()
	dir := t.TempDir()
	asset := fmt.Sprintf("riftd-%s-%s", runtime.GOOS, runtime.GOARCH)
	b, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, asset), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if sums == "" {
		sums = fmt.Sprintf("%x  %s\n", sha256.Sum256(b), asset)
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	return srv.URL
}

func runInstall(t *testing.T, r *riftd, release, tn string, args ...string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("../../deploy/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{script}, args...)...)
	cmd.Env = append(r.env, "RIFT_DOWNLOAD_URL="+release, "RIFT_NO_SERVICE=1", "RIFT_FAKE_TAILNET="+tn)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallScript(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })
	desk := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk"})
	desk.start()
	login(t, desk, base)
	code := func() string {
		var lc protocol.LoginCodeResponse
		if c := desk.do("POST", "/v1/account/server/login-codes", nil, &lc); c != 200 {
			t.Fatalf("login code = %d", c)
		}
		return lc.Link
	}

	t.Run("checksum mismatch installs nothing", func(t *testing.T) {
		r := prepareRiftd(t, b, nil)
		asset := fmt.Sprintf("riftd-%s-%s", runtime.GOOS, runtime.GOARCH)
		release := fakeRelease(t, b.bin, strings.Repeat("0", 64)+"  "+asset+"\n")
		out, err := runInstall(t, r, release, tn, "--login", code())
		if err == nil || !strings.Contains(out, "校验不通过") {
			t.Fatalf("install = %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(r.home(), ".local", "bin", "riftd")); !os.IsNotExist(err) {
			t.Fatalf("binary installed despite bad checksum: %v", err)
		}
	})

	t.Run("login installs and comes online", func(t *testing.T) {
		r := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
		out, err := runInstall(t, r, fakeRelease(t, b.bin, ""), tn, "--login", code(), "--name", "box")
		if err != nil {
			t.Fatalf("install: %v\n%s", err, out)
		}
		r.bin = filepath.Join(r.home(), ".local", "bin", "riftd")
		r.start()
		var info protocol.Info
		if code := r.do("GET", "/v1/info", nil, &info); code != 200 || info.Name != "box" || info.Owner != adminLogin || info.DeviceID == "" {
			t.Fatalf("info = %d %+v (server %s)", code, info, base)
		}
	})
}
