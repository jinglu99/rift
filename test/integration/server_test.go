package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server/tsapi/tsapitest"
)

const testVersion = "0.0.0-it"

var joinRE = regexp.MustCompile(`--join '([^']+)'`)

// joinArg extracts "<server url>#<code>" from a join command.
func joinArg(t *testing.T, cmd string) string {
	t.Helper()
	m := joinRE.FindStringSubmatch(cmd)
	if m == nil {
		t.Fatalf("no join argument in %q", cmd)
	}
	return m[1]
}

func buildVersioned(t *testing.T, pkg, name string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.version="+testVersion, "-o", bin, pkg).CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", name, err, out)
	}
	return bin
}

// runVersion bounds the call: a binary without a version subcommand would start serving instead.
func runVersion(t *testing.T, bin string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	if err != nil {
		t.Fatalf("%s version: %v", filepath.Base(bin), err)
	}
	return strings.TrimSpace(string(out))
}

func TestRiftServerVersionAndHealth(t *testing.T) {
	bin := buildVersioned(t, "rift/cmd/rift-server", "rift-server")

	if got := runVersion(t, bin); got != testVersion {
		t.Fatalf("version = %q, want %q", got, testVersion)
	}

	ts := tsapitest.New(`{}`)
	defer ts.Close()
	data := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	base := "http://" + addr

	out, err := exec.Command(bin, "init", "--admin", "jinglu", "--data-dir", data, "--public-url", base).CombinedOutput()
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	// A release build points new devices at its own release.
	if !strings.Contains(string(out), "curl -fsSL https://github.com/jinglu99/rift/releases/download/v"+testVersion+"/install.sh | sh -s -- --join ") {
		t.Fatalf("init output = %q", out)
	}
	_, code, ok := strings.Cut(joinArg(t, string(out)), base+"#")
	if !ok || code == "" {
		t.Fatalf("init output = %q", out)
	}

	cmd := exec.Command(bin, "serve", "--addr", addr, "--data-dir", data, "--public-url", base)
	cmd.Env = append(os.Environ(), "TS_OAUTH_CLIENT_ID="+tsapitest.ClientID, "TS_OAUTH_CLIENT_SECRET="+tsapitest.ClientSecret, "TS_API_URL="+ts.URL)
	var logs bytes.Buffer
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(base + "/healthz")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || string(body) != "ok\n" {
				t.Fatalf("healthz = %d %q", resp.StatusCode, body)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("rift-server never answered: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	resp, err := http.Post(base+"/v1/join", "application/json", strings.NewReader(`{"code":"`+code+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var join protocol.JoinResponse
	_ = json.NewDecoder(resp.Body).Decode(&join)
	resp.Body.Close()
	if resp.StatusCode != 200 || join.UserName != "jinglu" || len(ts.Keys()) != 1 {
		t.Fatalf("join = %d %+v keys=%d", resp.StatusCode, join, len(ts.Keys()))
	}

	resp, err = http.Get(base + "/v1/devices")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("devices without credential = %d, want 401", resp.StatusCode)
	}

	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(string(ts.Policy()), "tag:rift-device"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("serve did not write the tailnet policy: %s", ts.Policy())
		}
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("rift-server exited with %v after SIGTERM", err)
	}
	for _, secret := range []string{code, join.DeviceCredential, join.AuthKey, tsapitest.ClientSecret} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("rift-server log contains a secret:\n%s", logs.String())
		}
	}
}

func TestRiftdVersionFromLdflags(t *testing.T) {
	bin := buildVersioned(t, "rift/cmd/riftd", "riftd")
	if got := runVersion(t, bin); got != testVersion {
		t.Fatalf("version = %q, want %q", got, testVersion)
	}
}
