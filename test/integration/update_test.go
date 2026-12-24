package integration

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/service"
	"rift/internal/update"
	"rift/internal/variant"
)

// releasesPage serves version as the newest release, its riftd for every platform being content.
func releasesPage(t *testing.T, key ed25519.PrivateKey, version, content string) (url string, hits *atomic.Int64) {
	t.Helper()
	sum := sha256.Sum256([]byte(content))
	m := update.Manifest{Version: version, Files: map[string]update.File{}}
	for _, p := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "arm64"}} {
		m.Files[update.Asset(protocol.ManagedByScript, p[0], p[1], version)] = update.File{Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	hits = new(atomic.Int64)
	mux := http.NewServeMux()
	serve := func(path string, b []byte) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); _, _ = w.Write(b) })
	}
	serve("/latest/download/"+update.ManifestName, raw)
	serve("/latest/download/"+update.SignatureName, update.Sign(raw, key))
	for name := range m.Files {
		serve("/download/v"+version+"/"+name, []byte(content))
	}
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL, hits
}

// registerService writes the login service's file for r, as the install script leaves it, without touching the
// computer's real services.
func registerService(t *testing.T, r *riftd) {
	t.Helper()
	v, err := variant.Named("")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := service.Options{Variant: v, GOOS: runtime.GOOS, UID: os.Getuid()}.InstallSteps(service.Spec{Binary: r.bin, Args: []string{"up"}, Path: "/usr/bin:/bin", Home: r.home()})
	if err != nil {
		t.Skip(err)
	}
	for _, s := range steps {
		if s.File == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(s.File), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.File, s.Content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// buildUpdating builds riftd as version, following url and looking every so often whether it is idle.
func buildUpdating(t *testing.T, b riftdBuild, version, url string, pub ed25519.PublicKey, every string) riftdBuild {
	t.Helper()
	b.bin = filepath.Join(t.TempDir(), "riftd")
	flags := "-X main.version=" + version + " -X main.updateURL=" + url + " -X main.updateEvery=" + every + " -X main.updateKey=" + base64.StdEncoding.EncodeToString(pub)
	if msg, err := exec.Command("go", "build", "-ldflags", flags, "-o", b.bin, "rift/cmd/riftd").CombinedOutput(); err != nil {
		t.Fatalf("build riftd: %v\n%s", err, msg)
	}
	return b
}

// installedRiftd starts version 0.1.4 as the install script leaves it, with package as the riftd of release 0.1.5.
func installedRiftd(t *testing.T, content func(b riftdBuild, pub ed25519.PublicKey) string) *riftd {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := buildRiftd(t, "")
	url, _ := releasesPage(t, priv, "0.1.5", content(b, pub))
	r := prepareRiftd(t, buildUpdating(t, b, "0.1.4", url, pub, "100ms"), nil)
	registerService(t, r)
	return r
}

func realRelease(t *testing.T) func(b riftdBuild, pub ed25519.PublicKey) string {
	return func(b riftdBuild, pub ed25519.PublicKey) string {
		t.Helper()
		next := buildUpdating(t, b, "0.1.5", "", pub, "1h")
		// macOS scans a new program before its first run; not within riftd's own limit (decision 0132).
		if v := runVersion(t, next.bin); v != "0.1.5" {
			t.Fatalf("built %s", v)
		}
		content, err := os.ReadFile(next.bin)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
}

// patiently is eventually for what may well take longer than that, like running a new program, which a busy Mac takes
// its time to scan first.
func patiently(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting: %s", what)
		}
	}
}

// answers asks without failing the test, since riftd is away for a moment while it restarts.
func (r *riftd) answers(path string, out any) bool {
	resp, err := r.client.Get("http://riftd" + path)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(out) == nil
}

func (r *riftd) becomes(version string) {
	r.t.Helper()
	patiently(r.t, "riftd "+version, func() bool {
		var info protocol.Info
		return r.answers("/v1/info", &info) && info.RiftdVersion == version
	})
	// No service manager runs here, so that something answers at all means riftd went on as the new program by itself.
	if v := runVersion(r.t, r.bin); v != version {
		r.t.Errorf("the installed program is %s", v)
	}
}

func (r *riftd) taskIs(id string, want protocol.TaskStatus) {
	r.t.Helper()
	eventually(r.t, "task "+string(want), func() bool {
		var task protocol.Task
		return r.answers("/v1/tasks/"+id, &task) && task.Status == want
	})
}

func TestRiftdUpdatesItselfOnceItsTaskIsDone(t *testing.T) {
	r := installedRiftd(t, realRelease(t))
	r.start()
	proj := t.TempDir()
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != http.StatusOK {
		t.Fatalf("add project = %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, Prompt: "[[bash go test ./...]]", PermissionMode: protocol.PermissionAsk, ClientMsgID: "c1"}, &task); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create = %d", code)
	}
	r.taskIs(task.ID, protocol.TaskWaiting)
	var st protocol.UpdateStatus
	eventually(t, "the update waits for the task", func() bool {
		return r.answers("/v1/update", &st) && st.State == protocol.UpdateWaiting && st.Busy != nil && st.Busy.Tasks == 1
	})
	time.Sleep(time.Second)
	var info protocol.Info
	if !r.answers("/v1/info", &info) || info.RiftdVersion != "0.1.4" {
		t.Fatalf("cut its task off: %+v", info)
	}
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/interrupt", nil, nil); code >= 300 {
		t.Fatalf("interrupt = %d", code)
	}
	r.becomes("0.1.5")
	r.taskIs(task.ID, protocol.TaskInterrupted)
	var dirs []string
	if !r.answers("/v1/workdirs", &dirs) || len(dirs) != 1 {
		t.Fatalf("projects after the update = %v", dirs)
	}
}

func TestRiftdUpdatesOnRequest(t *testing.T) {
	r := installedRiftd(t, realRelease(t))
	if err := os.MkdirAll(filepath.Join(r.home(), ".rift"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.home(), ".rift", "device-settings.json"), []byte(`{"auto_update":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.start()
	var st protocol.UpdateStatus
	eventually(t, "the new release is ready", func() bool { return r.answers("/v1/update", &st) && st.State == protocol.UpdateReady })
	time.Sleep(time.Second)
	if v := runVersion(t, r.bin); v != "0.1.4" {
		t.Fatalf("set to manual, updated to %s", v)
	}
	if code := r.do("POST", "/v1/update/install", nil, &st); code != http.StatusAccepted || st.State != protocol.UpdateInstalling || st.Latest != "0.1.5" {
		t.Fatalf("install = %d %+v", code, st)
	}
	r.becomes("0.1.5")
	var set protocol.DeviceSettings
	if !r.answers("/v1/device-settings", &set) || set.AutoUpdate == nil || *set.AutoUpdate {
		t.Fatalf("settings after the update = %+v", set)
	}
}

// An agent can leave a process behind that keeps its output open, and closing the agent waits for that. Nobody is there
// to put an end to it as a service manager would, and until the restart the device is gone from the owner's list.
func TestRiftdRestartsThoughAnAgentLeftSomethingBehind(t *testing.T) {
	r := installedRiftd(t, realRelease(t))
	dir := t.TempDir()
	fakes, _, _ := strings.Cut(strings.TrimPrefix(r.env[0], "PATH="), ":")
	script := "#!/bin/sh\n[ \"$1\" = --version ] || sleep 300 &\nexec " + filepath.Join(fakes, "claude") + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.env[0] = "PATH=" + dir + ":" + strings.TrimPrefix(r.env[0], "PATH=")
	if err := os.MkdirAll(filepath.Join(r.home(), ".rift"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.home(), ".rift", "device-settings.json"), []byte(`{"auto_update":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.start()
	proj := t.TempDir()
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != http.StatusOK {
		t.Fatalf("add project = %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, Prompt: "你好", PermissionMode: protocol.PermissionAll, ClientMsgID: "c1"}, &task); code != http.StatusOK {
		t.Fatalf("create = %d", code)
	}
	r.taskIs(task.ID, protocol.TaskIdle)
	var st protocol.UpdateStatus
	patiently(t, "the new release is ready", func() bool {
		return r.answers("/v1/update", &st) && st.State == protocol.UpdateReady && st.Busy == nil
	})
	if code := r.do("POST", "/v1/update/install", nil, nil); code != http.StatusAccepted {
		t.Fatalf("install = %d", code)
	}
	r.becomes("0.1.5")
	r.taskIs(task.ID, protocol.TaskIdle)
}

func TestRiftdStaysWhenTheNewOneDoesNotRun(t *testing.T) {
	r := installedRiftd(t, func(riftdBuild, ed25519.PublicKey) string { return "#!/bin/sh\nexit 1\n" })
	r.start()
	var st protocol.UpdateStatus
	patiently(t, "the update fails", func() bool { return r.answers("/v1/update", &st) && st.State == protocol.UpdateFailed })
	if st.Error != "新版本在这台设备上运行不了" {
		t.Fatalf("status = %+v", st)
	}
	if v := runVersion(t, r.bin); v != "0.1.4" {
		t.Fatalf("the program is now %s", v)
	}
	if code := r.do("POST", "/v1/update/install", nil, nil); code != http.StatusInternalServerError {
		t.Fatalf("install = %d", code)
	}
	if code := r.do("GET", "/v1/info", nil, nil); code != http.StatusOK {
		t.Fatalf("info = %d", code)
	}
}

func TestRiftdDownloadsANewRelease(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := buildRiftd(t, "")
	url, hits := releasesPage(t, priv, "0.1.5", "the new riftd")
	// Never looks at whether it is idle, so what it downloaded stays where it is.
	released, local := buildUpdating(t, b, "0.1.4", url, pub, "1h"), buildUpdating(t, b, "0.1.4", "", pub, "1h")

	for name, c := range map[string]struct {
		b          riftdBuild
		registered bool
	}{"started by hand": {released, false}, "not a release build": {local, true}} {
		r := prepareRiftd(t, c.b, nil)
		if c.registered {
			registerService(t, r)
		}
		r.start()
		var st protocol.UpdateStatus
		if code := r.do("POST", "/v1/update/check", nil, &st); code != http.StatusAccepted || st.State != protocol.UpdateOff || st.Version != "0.1.4" {
			t.Errorf("%s: %d %+v", name, code, st)
		}
		if hits.Load() != 0 {
			t.Errorf("%s: asked the releases page", name)
		}
	}

	r := prepareRiftd(t, released, nil)
	registerService(t, r)
	r.start()
	var st protocol.UpdateStatus
	eventually(t, "the new release is downloaded", func() bool {
		return r.do("GET", "/v1/update", nil, &st) == 200 && st.State == protocol.UpdateWaiting
	})
	if st.Latest != "0.1.5" || filepath.Dir(st.File) != filepath.Join(r.home(), ".rift", "update") {
		t.Fatalf("status = %+v", st)
	}
	if got, err := os.ReadFile(st.File); err != nil || string(got) != "the new riftd" {
		t.Fatalf("package = %q, %v", got, err)
	}
	if now := runVersion(t, r.bin); now != "0.1.4" {
		t.Fatalf("riftd replaced itself with %s", now)
	}
}
