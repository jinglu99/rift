package claude

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/protocol"
)

func sendAs(t *testing.T, s agent.Session, id, text string) {
	t.Helper()
	if err := s.Send(context.Background(), agent.UserInput{ID: id, Text: text}); err != nil {
		t.Fatal(err)
	}
	until(t, s, protocol.EventTurnDone)
}

func TestBuildEnvTurnsOnFileCheckpoints(t *testing.T) {
	base := []string{"PATH=/usr/bin", checkpointEnv + "=0"}
	for _, spec := range []agent.SessionSpec{{}, {CustomProvider: true, Env: []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:1", "ANTHROPIC_API_KEY=k"}}} {
		env, err := BuildEnv(base, spec)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, kv := range env {
			if strings.HasPrefix(kv, checkpointEnv+"=") {
				got = append(got, kv)
			}
		}
		if !slices.Equal(got, []string{checkpointEnv + "=1"}) {
			t.Fatalf("custom=%v: %v", spec.CustomProvider, got)
		}
	}
}

// Claude Code keeps a checkpoint under the uuid riftd sends with each message, and puts the files back to it; the
// checkpoints stay with the conversation across --resume.
func TestRewindFiles(t *testing.T) {
	home := t.TempDir()
	wd := t.TempDir()
	s := start(t, home, agent.SessionSpec{SessionID: "rw", Workdir: wd})
	sendAs(t, s, "u1", "[[edit a.txt one]]")
	sendAs(t, s, "u2", "[[edit a.txt two]]")
	sendAs(t, s, "u3", "[[edit b.txt bee]]")
	r := s.(agent.FileRewinder)

	dry, err := r.RewindFiles(context.Background(), "u2", true)
	a, b := filepath.Join(wd, "a.txt"), filepath.Join(wd, "b.txt")
	if err != nil || !dry.CanRewind || !slices.Equal(dry.Files, []string{a, b}) || dry.Insertions != 2 || dry.Deletions != 1 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if got, _ := os.ReadFile(a); string(got) != "two" {
		t.Fatalf("a dry run changed a.txt to %q", got)
	}
	_ = s.Close()

	s = start(t, home, agent.SessionSpec{SessionID: "rw", Workdir: wd, Resume: true})
	r = s.(agent.FileRewinder)
	if res, err := r.RewindFiles(context.Background(), "u2", false); err != nil || !res.CanRewind {
		t.Fatalf("rewind: %+v %v", res, err)
	}
	if got, _ := os.ReadFile(a); string(got) != "one" {
		t.Fatalf("a.txt = %q", got)
	}
	if _, err := os.Stat(b); !os.IsNotExist(err) {
		t.Fatalf("b.txt should be gone: %v", err)
	}

	for _, dryRun := range []bool{true, false} {
		res, err := r.RewindFiles(context.Background(), "nope", dryRun)
		if err != nil || res.CanRewind || res.Reason != "Claude Code 没有这条消息的文件快照" {
			t.Fatalf("unknown message dry=%v: %+v %v", dryRun, res, err)
		}
	}
}

func TestRewindReason(t *testing.T) {
	for in, want := range map[string]string{
		"File rewinding is not enabled.":                               "Claude Code 没有打开文件快照",
		"Failed to rewind: No file checkpoint found for this message.": "Claude Code 没有这条消息的文件快照",
		"":     "Claude Code 不能恢复这些文件",
		"boom": "Claude Code 不能恢复这些文件：boom",
	} {
		if got := rewindReason(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
