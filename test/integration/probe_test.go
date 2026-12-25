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
func startFakeAnthropic(t *testing.T, key string, models string, flags ...string) (url, seen string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-anthropic")
	if out, err := exec.Command("go", "build", "-o", bin, "rift/test/fake-anthropic").CombinedOutput(); err != nil {
		t.Fatalf("build fake-anthropic: %v\n%s", err, out)
	}
	seen = filepath.Join(dir, "seen.txt")
	cmd := exec.Command(bin, append([]string{"--key", key, "--models", models, "--seen", seen}, flags...)...)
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

// TestProviderThatTakesOneCredential: a gateway refusing the key in both headers says what to change; with one header
// chosen it lists, tests and serves a task (decision 0189).
func TestProviderThatTakesOneCredential(t *testing.T) {
	const key, model = "sk-one-secret", "claude-sonnet-fake"
	up, seen := startFakeAnthropic(t, key, model, "--one-credential")
	r := prepareRiftd(t, buildRiftd(t, "rifttest"), []string{"--name", "desk"})
	r.start()

	form := protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: up, APIKey: key, Model: model}
	var e protocol.ErrorResponse
	if code := r.do("POST", "/v1/providers/models", form, &e); code != 502 || !strings.Contains(e.Error, "密钥发送方式") || !strings.Contains(e.Error, "conflicting credentials") {
		t.Fatalf("both headers = %d %+v", code, e)
	}
	form.KeyHeader = protocol.KeyHeaderAPIKey
	var models protocol.ProviderModelsResponse
	if code := r.do("POST", "/v1/providers/models", form, &models); code != 200 || len(models.Models) != 1 {
		t.Fatalf("one header = %d %+v", code, models)
	}
	var view protocol.ProviderView
	if code := r.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: form.Kind, Name: "本地网关", BaseURL: up,
		Models: models.Models, KeyHeader: form.KeyHeader, APIKey: key}, &view); code != 200 || view.Provider.KeyHeader != form.KeyHeader {
		t.Fatalf("create = %d %+v", code, view.Provider)
	}

	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[apimessage]]", ClientMsgID: "one1", ProviderID: view.Provider.ID, Model: model}, &task); code/100 != 2 {
		t.Fatalf("create task = %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if got := lastText(r.events(task.ID)); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("model request = %q", got)
	}
	if b, err := os.ReadFile(seen); err != nil || strings.TrimSpace(string(b)) != key {
		t.Fatalf("keys that arrived = %q %v", b, err)
	}
}
