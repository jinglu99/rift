package integration

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"rift/internal/protocol"
)

// lockedBuffer collects riftd's log while the test reads it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// startFakeAnthropic builds and starts test/fake-anthropic; seen is the file listing the key of each answered request.
func startFakeAnthropic(t *testing.T, key string, models string) (url, seen string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-anthropic")
	if out, err := exec.Command("go", "build", "-o", bin, "rift/test/fake-anthropic").CombinedOutput(); err != nil {
		t.Fatalf("build fake-anthropic: %v\n%s", err, out)
	}
	seen = filepath.Join(dir, "seen.txt")
	cmd := exec.Command(bin, "--key", key, "--models", models, "--seen", seen)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("fake-anthropic URL: %v", err)
	}
	return strings.TrimSpace(line), seen
}

// TestProviderProbeThroughRiftd lists and tests a provider from the form and from a saved provider, over the local socket.
func TestProviderProbeThroughRiftd(t *testing.T) {
	const key, wrong = "sk-int-probe-key", "sk-int-wrong-key"
	fake, _ := startFakeAnthropic(t, key, "fake-a,fake-b,fake-c")
	base := startRelayOnlyServer(t)
	r := prepareRiftd(t, buildRiftd(t, ""), []string{"--name", "desk"})
	var logs lockedBuffer
	r.stderr = &logs
	r.start()
	login(t, r, base)

	form := protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: fake, APIKey: key}
	var models protocol.ProviderModelsResponse
	if code := r.do("POST", "/v1/providers/models", form, &models); code != 200 || len(models.Models) != 3 ||
		models.Models[2].ID != "fake-c" || models.Models[0].Name != "FAKE-A" {
		t.Fatalf("models = %d %+v", code, models)
	}
	bad := form
	bad.APIKey = wrong
	var e protocol.ErrorResponse
	if code := r.do("POST", "/v1/providers/models", bad, &e); code != 502 || !strings.Contains(e.Error, "密钥被拒绝") {
		t.Fatalf("wrong key list = %d %+v", code, e)
	}

	test := func(req protocol.ProbeProviderRequest) protocol.ProviderTestResult {
		t.Helper()
		var res protocol.ProviderTestResult
		if code := r.do("POST", "/v1/providers/test", req, &res); code != 200 {
			t.Fatalf("test %+v = %d", req, code)
		}
		return res
	}
	form.Model = "fake-b"
	if res := test(form); !res.OK || res.LatencyMS <= 0 {
		t.Fatalf("test = %+v", res)
	}
	bad.Model = "fake-b"
	if res := test(bad); res.OK || res.Reason != protocol.TestKeyRejected {
		t.Fatalf("wrong key test = %+v", res)
	}
	form.Model = "fake-zz"
	if res := test(form); res.OK || res.Reason != protocol.TestModelNotFound {
		t.Fatalf("unknown model test = %+v", res)
	}

	var view protocol.ProviderView
	if code := r.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "假网关", BaseURL: fake,
		Models: []protocol.ModelInfo{{ID: "fake-a"}}, APIKey: key}, &view); code != 200 {
		t.Fatalf("create provider = %d", code)
	}
	saved := protocol.ProbeProviderRequest{ProviderID: view.Provider.ID, Kind: protocol.ProviderAnthropic, BaseURL: fake, Model: "fake-a"}
	if res := test(saved); !res.OK {
		t.Fatalf("saved key test = %+v", res)
	}
	moved := saved
	moved.BaseURL = fake + "/elsewhere"
	if code := r.do("POST", "/v1/providers/test", moved, &e); code != 400 || !strings.Contains(e.Error, "改了服务地址") {
		t.Fatalf("saved key to a new address = %d %+v", code, e)
	}

	// The key never typed into a save must be nowhere on disk or in the log.
	if strings.Contains(logs.String(), wrong) || strings.Contains(logs.String(), key) {
		t.Fatalf("a key reached riftd's log:\n%s", logs.String())
	}
	_ = filepath.Walk(r.home(), func(path string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || fi.Mode()&os.ModeSocket != 0 {
			return nil
		}
		b, _ := os.ReadFile(path)
		if bytes.Contains(b, []byte(wrong)) {
			t.Fatalf("the probed key was written to %s", path)
		}
		return nil
	})
}
