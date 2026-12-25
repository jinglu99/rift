package agy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// startTitles starts a session of a signed-in user whose own settings let agy run anything, with temporary folders in tmp.
func startTitles(t *testing.T) (s agent.Session, home, tmp string) {
	t.Helper()
	home, tmp = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", tmp)
	own := filepath.Join(home, ".gemini", "antigravity-cli")
	write(t, filepath.Join(own, tokenFile), `{"token":"t"}`)
	write(t, filepath.Join(own, "settings.json"), `{"permissions":{"allow":["command(*)"]}}`)
	s, err := (&Adapter{Bin: fakeAgyBin}).Start(context.Background(), agent.SessionSpec{Workdir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, home, tmp
}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "rift-agy-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestTitle(t *testing.T) {
	s, home, tmp := startTitles(t)
	got, err := s.(agent.Titler).Title(context.Background(), "用户：[[title 修登录]]")
	if err != nil || got != "修登录" {
		t.Fatalf("title = %q %v", got, err)
	}
	log, err := os.ReadFile(filepath.Join(home, ".fakeagy", "titles.log"))
	if err != nil || strings.TrimSpace(string(log)) != "gemini-4-flash plan" {
		t.Fatalf("asked with model and mode %q %v", log, err)
	}
	if left := leftovers(t, tmp); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if _, err := s.(agent.Titler).Title(context.Background(), "没有标题"); !errors.Is(err, agent.ErrNoAnswer) {
		t.Fatalf("no title = %v", err)
	}
	// The conversation itself goes on untouched.
	if err := s.Send(context.Background(), agent.UserInput{Text: "你好"}); err != nil {
		t.Fatal(err)
	}
	if text := lastAssistant(until(t, s, protocol.EventTurnDone)); text != "agy收到：你好" {
		t.Fatalf("next turn = %q", text)
	}
}

func TestTitleHomeHasOnlyTheLogin(t *testing.T) {
	_, home, _ := startTitles(t)
	dir := t.TempDir()
	if err := titleHome(dir, home); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(filepath.Join(dir, "antigravity-cli"))
	if err != nil || len(ents) != 1 || ents[0].Name() != tokenFile {
		t.Fatalf("home has %v %v", ents, err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "antigravity-cli", tokenFile)); err != nil || target != filepath.Join(home, ".gemini", "antigravity-cli", tokenFile) {
		t.Fatalf("login = %q %v", target, err)
	}
	if err := titleHome(t.TempDir(), t.TempDir()); !errors.Is(err, errNoLogin) {
		t.Fatalf("not signed in = %v", err)
	}
}

func TestTitleStopsAtTool(t *testing.T) {
	s, _, tmp := startTitles(t)
	if got, err := s.(agent.Titler).Title(context.Background(), "用户：[[titletool]] [[title 修登录]]"); !errors.Is(err, errTitleTool) {
		t.Fatalf("title = %q %v", got, err)
	}
	if left := leftovers(t, tmp); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestTitleEndsWithSession(t *testing.T) {
	s, home, tmp := startTitles(t)
	done := make(chan error, 1)
	go func() {
		_, err := s.(agent.Titler).Title(context.Background(), "[[titlehang]]")
		done <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(home, ".fakeagy", "titles.log")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the title was never asked for")
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, agent.ErrClosed) {
			t.Fatalf("ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the title went on after its session closed")
	}
	if left := leftovers(t, tmp); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestPushedTitleIsAnEvent(t *testing.T) {
	s, _, _ := startTitles(t)
	if err := s.Send(context.Background(), agent.UserInput{Text: "[[push 修登录]]"}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range until(t, s, protocol.EventTurnDone) {
		if ev.Type == protocol.EventTitle {
			got = append(got, ev.Text)
		}
	}
	if len(got) != 1 || got[0] != "修登录" {
		t.Fatalf("titles = %q", got)
	}
}
