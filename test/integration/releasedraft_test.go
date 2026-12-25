package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeReleases is a gh that keeps its releases for one tag as files: draft.1, draft.2, … or public.
const fakeReleases = `#!/bin/sh
echo "$*" >>"$STATE/log"
found=$(ls "$STATE" | grep -E '^(public|draft)' | sort -r | head -1)
case "$1 $2" in
"release view") [ -n "$found" ] || { echo "release not found" >&2; exit 1; }
	case "$found" in public) echo false ;; *) echo true ;; esac ;;
"release delete") rm "$STATE/$found" ;;
"release create") : >"$STATE/draft.new" ;;
"release upload") ;;
*) echo "unexpected: $*" >&2; exit 2 ;;
esac
`

const goodNotes = "## 新增功能\n\n- 任务标题自动更新\n\n## 修复的问题\n\n- 无\n"

func releaseDraft(t *testing.T, state []string, args ...string) (left []string, calls string, err error) {
	t.Helper()
	return releaseDraftWithNotes(t, goodNotes, state, args...)
}

func releaseDraftWithNotes(t *testing.T, notes string, state []string, args ...string) (left []string, calls string, err error) {
	t.Helper()
	dir, bin, repo := t.TempDir(), t.TempDir(), t.TempDir()
	if notes != "" {
		if err := os.MkdirAll(filepath.Join(repo, "docs/releases"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "docs/releases/v0.1.5.md"), []byte(notes), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script, err := filepath.Abs("../../scripts/release-draft.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeReleases), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range state {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(script, args...)
	cmd.Dir = repo
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "STATE=" + dir, "RIFT_RELEASE_WAIT=0"}
	out, err := cmd.CombinedOutput()
	t.Logf("%v: %s", args, out)
	log, _ := os.ReadFile(filepath.Join(dir, "log"))
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.Name() != "log" {
			left = append(left, e.Name())
		}
	}
	return left, string(log), err
}

// Running the release job again must neither leave two drafts nor touch what people already download.
func TestReleaseDraftStartsOver(t *testing.T) {
	for name, state := range map[string][]string{"first run": nil, "left half uploaded": {"draft.1"}, "left twice": {"draft.1", "draft.2"}} {
		left, calls, err := releaseDraft(t, state, "create", "v0.1.5", "a", "b")
		if err != nil || strings.Join(left, " ") != "draft.new" || !strings.Contains(calls, "release create v0.1.5 a b --draft") || !strings.Contains(calls, "--notes-file docs/releases/v0.1.5.md") {
			t.Errorf("%s: left %v, err %v, calls:\n%s", name, left, err, calls)
		}
	}
	if left, calls, err := releaseDraft(t, []string{"public"}, "create", "v0.1.5", "a"); err == nil || strings.Join(left, " ") != "public" || strings.Contains(calls, "delete") || strings.Contains(calls, "create") {
		t.Errorf("public: left %v, err %v, calls:\n%s", left, err, calls)
	}
}

func TestReleaseUploadsOnlyToADraft(t *testing.T) {
	if _, calls, err := releaseDraft(t, []string{"draft.1"}, "upload", "v0.1.5", "a.zip"); err != nil || !strings.Contains(calls, "release upload v0.1.5 a.zip --clobber") {
		t.Errorf("draft: err %v, calls:\n%s", err, calls)
	}
	for name, state := range map[string][]string{"public": {"public"}, "nothing": nil} {
		if _, calls, err := releaseDraft(t, state, "upload", "v0.1.5", "a.zip"); err == nil || strings.Contains(calls, "upload") {
			t.Errorf("%s: err %v, calls:\n%s", name, err, calls)
		}
	}
}

func TestReleaseNeedsNotes(t *testing.T) {
	if _, calls, err := releaseDraft(t, nil, "check", "v0.1.5"); err != nil || calls != "" {
		t.Errorf("good notes: err %v, calls:\n%s", err, calls)
	}
	for name, notes := range map[string]string{
		"no file":        "",
		"no fixes":       "## 新增功能\n\n- 任务标题自动更新\n",
		"no features":    "## 修复的问题\n\n- 不再崩溃\n",
		"empty features": "## 新增功能\n\n## 修复的问题\n\n- 不再崩溃\n",
		"empty fixes":    "## 新增功能\n\n- 任务标题自动更新\n\n## 修复的问题\n\n",
	} {
		if _, _, err := releaseDraftWithNotes(t, notes, nil, "check", "v0.1.5"); err == nil {
			t.Errorf("%s: check passed", name)
		}
		if left, calls, err := releaseDraftWithNotes(t, notes, []string{"draft.1"}, "create", "v0.1.5", "a"); err == nil || strings.Join(left, " ") != "draft.1" || calls != "" {
			t.Errorf("%s: left %v, err %v, calls:\n%s", name, left, err, calls)
		}
	}
}
