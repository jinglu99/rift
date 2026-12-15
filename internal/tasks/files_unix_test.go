//goos: unix

package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

// promptly fails the test when a call to riftd does not answer: opening a pipe would wait forever.
func promptly(t *testing.T, call func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- call() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("riftd did not answer within 5s")
		return nil
	}
}

// Files that are neither regular files nor folders show up as "other" and are never opened.
func TestFilesOfOtherKinds(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.workdir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Readme.md", "# one")
	write("readME.md", "# two")
	// On a disk that ignores letter case the second name is the same file as the first.
	first, err := os.ReadFile(filepath.Join(e.workdir, "Readme.md"))
	if err != nil {
		t.Fatal(err)
	}
	both := string(first) == "# one"
	if err := syscall.Mkfifo(filepath.Join(e.workdir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(e.workdir, "zeta"), 0o700); err != nil {
		t.Fatal(err)
	}

	var list protocol.DirListing
	if err := promptly(t, func() error {
		var err error
		list, err = e.m.ListFiles(ctx, task.ID, "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, en := range list.Entries {
		got = append(got, en.Name+":"+string(en.Kind))
	}
	// Folders come first whatever they are called; names that differ only in letter case keep a stable order.
	want := "zeta:dir pipe:other Readme.md:file"
	if both {
		want = "zeta:dir pipe:other Readme.md:file readME.md:file"
	}
	if strings.Join(got, " ") != want {
		t.Fatalf("entries %v, want %s", got, want)
	}

	for _, rel := range []string{"pipe", "Readme.md"} {
		var content protocol.FileContent
		var ue *UserError
		err := promptly(t, func() error {
			var err error
			content, err = e.m.ReadFile(ctx, task.ID, rel)
			return err
		})
		switch {
		case rel != "pipe":
			if err != nil || content.Kind != protocol.FileText || !strings.HasPrefix(content.Text, "# ") {
				t.Fatalf("read %s: %+v %v", rel, content, err)
			}
		case !errors.As(err, &ue) || ue.Msg != "这种文件不能预览":
			t.Fatalf("read %s: %v", rel, err)
		}
	}
	// Listing the pipe itself is refused the same way instead of waiting for a writer.
	var ue *UserError
	if _, err := e.m.ListFiles(ctx, task.ID, "pipe"); !errors.As(err, &ue) || ue.Msg != "这种文件不能预览" {
		t.Fatalf("list a pipe: %v", err)
	}
}
