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
	"sync/atomic"
	"testing"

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

func TestRiftdDownloadsANewRelease(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := buildRiftd(t, "")
	url, hits := releasesPage(t, priv, "0.1.5", "the new riftd")
	build := func(url string) riftdBuild {
		t.Helper()
		out := b
		out.bin = filepath.Join(t.TempDir(), "riftd")
		flags := "-X main.version=0.1.4 -X main.updateURL=" + url + " -X main.updateKey=" + base64.StdEncoding.EncodeToString(pub)
		if msg, err := exec.Command("go", "build", "-ldflags", flags, "-o", out.bin, "rift/cmd/riftd").CombinedOutput(); err != nil {
			t.Fatalf("build riftd: %v\n%s", err, msg)
		}
		return out
	}
	released, local := build(url), build("")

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
		if code := r.do("POST", "/v1/update/check", nil, &st); code != http.StatusAccepted || st != (protocol.UpdateStatus{State: protocol.UpdateOff}) {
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
		return r.do("GET", "/v1/update", nil, &st) == 200 && st.State == protocol.UpdateReady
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
