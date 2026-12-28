package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/update"
)

func wholeRelease(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range append(packages("0.1.5"), others("0.1.5")...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("content of "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func newKey(t *testing.T) (seed string, pub ed25519.PublicKey) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "key")
	var out bytes.Buffer
	if err := keygen(file, &out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if pub, err = update.PublicKey(strings.TrimSpace(out.String())); err != nil {
		t.Fatalf("keygen printed %q: %v", out.String(), err)
	}
	return string(b), pub
}

func TestPackages(t *testing.T) {
	got := packages("0.1.5")
	slices.Sort(got)
	want := []string{"rift-0.1.5-android-arm64.apk", "rift-0.1.5-macos-arm64.zip", "riftd-darwin-arm64", "riftd-linux-amd64", "riftd-linux-arm64"}
	if !slices.Equal(got, want) {
		t.Fatalf("packages = %v", got)
	}
}

func TestKeygenThenManifest(t *testing.T) {
	seed, pub := newKey(t)
	dir := wholeRelease(t)
	if err := writeManifest(dir, "0.1.5", seed, pub); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, update.ManifestName))
	sig, _ := os.ReadFile(filepath.Join(dir, update.SignatureName))
	m, err := update.Parse(raw, sig, pub)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.1.5" || len(m.Files) != 5 {
		t.Fatalf("manifest = %+v", m)
	}
	for name, f := range m.Files {
		content := "content of " + name
		sum := sha256.Sum256([]byte(content))
		if f.Size != int64(len(content)) || f.SHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("%s = %+v", name, f)
		}
	}
}

func TestManifestNeedsEveryPackage(t *testing.T) {
	seed, pub := newKey(t)
	for _, name := range append(packages("0.1.5"), "install.sh", "SHA256SUMS", "rift-server-linux-amd64", "rift-server-linux-arm64", "rift-server-darwin-arm64", "rift-0.1.5-macos-arm64.dmg") {
		for what, spoil := range map[string]func(string) error{
			"missing": os.Remove,
			"empty":   func(p string) error { return os.Truncate(p, 0) },
		} {
			dir := wholeRelease(t)
			if err := spoil(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			err := writeManifest(dir, "0.1.5", seed, pub)
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s %s: err = %v", name, what, err)
			}
			if _, err := os.Stat(filepath.Join(dir, update.ManifestName)); !os.IsNotExist(err) {
				t.Errorf("%s %s: a manifest was written", name, what)
			}
		}
	}
}

func TestManifestRefusesAKeyTheAppsDoNotTrust(t *testing.T) {
	seed, pub := newKey(t)
	_, other := newKey(t)
	dir := wholeRelease(t)
	for name, c := range map[string]struct {
		seed    string
		trusted ed25519.PublicKey
	}{
		"another key": {seed, other}, "no key": {"", pub}, "damaged key": {strings.TrimSpace(seed)[:20], pub},
	} {
		err := writeManifest(dir, "0.1.5", c.seed, c.trusted)
		if err == nil {
			t.Fatalf("%s: signed", name)
		}
		if s := strings.TrimSpace(c.seed); s != "" && strings.Contains(err.Error(), s) {
			t.Errorf("%s: the private key is in the error", name)
		}
		if _, err := os.Stat(filepath.Join(dir, update.ManifestName)); !os.IsNotExist(err) {
			t.Errorf("%s: a manifest was written", name)
		}
	}
}

func TestManifestRefusesAVersionTheAppsWouldNotTake(t *testing.T) {
	seed, pub := newKey(t)
	dir := t.TempDir()
	for _, name := range append(packages("v0.1.5"), others("v0.1.5")...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeManifest(dir, "v0.1.5", seed, pub); err == nil {
		t.Fatal("signed v0.1.5")
	}
}

func TestKeygenKeepsAnExistingKey(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	var out bytes.Buffer
	if err := keygen(file, &out); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(file)
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", st.Mode())
	}
	if strings.Contains(out.String(), strings.TrimSpace(string(before))) {
		t.Error("the private key was printed")
	}
	if err := keygen(file, &out); err == nil {
		t.Error("an existing key was replaced")
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
		t.Error("the key changed")
	}
}

// What the workflow does with drafts is only seen at a release; this keeps its order from being undone by an edit.
func TestReleaseStaysADraftUntilSigned(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	yml := string(b)
	for _, line := range strings.Split(yml, "\n") {
		if strings.Contains(line, "gh release create") || strings.Contains(line, "gh release upload") {
			t.Errorf("does not go through scripts/release-draft.sh: %s", line)
		}
	}
	_, publish, ok := strings.Cut(yml, "\n  publish:\n")
	if !ok || !strings.Contains(publish, "needs: [release, desktop-mac, android]") {
		t.Fatal("publish does not wait for every package")
	}
	signed, shown := strings.Index(publish, "rift-release manifest"), strings.Index(publish, "--draft=false")
	if strings.Count(yml, "--draft=false") != 1 || signed < 0 || shown < signed {
		t.Error("the release is public before its manifest is signed")
	}
	checked := strings.Index(publish, "scripts/apk-cert-check.sh release/rift-*-android-arm64.apk previous/rift-*-android-arm64.apk")
	if checked < 0 || signed < checked {
		t.Error("the uploaded Android app is not compared with the previous release before the manifest is signed")
	}
}

// Test packages may come from Linux, the release's Mac app may not (decision 0196).
func TestReleaseMacAppIsBuiltOnAMac(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, job, ok := strings.Cut(string(b), "\n  desktop-mac:\n")
	if !ok {
		t.Fatal("no desktop-mac job")
	}
	job, _, _ = strings.Cut(job, "\n  android:\n")
	for _, want := range []string{"runs-on: macos-", "make desktop-mac-dmg", "rift-*-macos-arm64.zip", "rift-*-macos-arm64.dmg"} {
		if !strings.Contains(job, want) {
			t.Errorf("desktop-mac lacks %q", want)
		}
	}
}
