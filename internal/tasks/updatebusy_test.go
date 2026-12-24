package tasks

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (e *env) waitBusy(t *testing.T, want protocol.UpdateBusy) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got, err := e.m.Busy(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got == want {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("busy = %+v, want %+v", got, want)
		}
	}
}

func TestBusyCountsTasksAndWhatTheyLeaveRunning(t *testing.T) {
	e := setup(t)
	e.waitBusy(t, protocol.UpdateBusy{})
	ch, stop := e.m.Subscribe(1000)
	defer stop()
	task := e.create(t, protocol.PermissionAll, "[[longtask agent 10000]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	if err := e.m.BackgroundStep(context.Background(), task.ID, started.ToolUseID); err != nil {
		t.Fatal(err)
	}
	e.waitBackground(t, ch, task.ID, 1)
	e.wait(t, task.ID, protocol.TaskIdle)
	e.waitBusy(t, protocol.UpdateBusy{Background: 1})
	// While its task runs a turn it is part of that.
	e.send(t, task.ID, "[[slow 3000]]")
	e.waitBusy(t, protocol.UpdateBusy{Tasks: 1})
	e.wait(t, task.ID, protocol.TaskIdle)
	if err := e.m.StopStep(context.Background(), task.ID, started.ToolUseID); err != nil {
		t.Fatal(err)
	}
	e.waitBusy(t, protocol.UpdateBusy{})
}

func TestBusyCountsATaskWaitingForTheUser(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash go test ./...]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
	e.waitBusy(t, protocol.UpdateBusy{Tasks: 1})
	if err := e.m.Interrupt(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.waitBusy(t, protocol.UpdateBusy{})
}

func TestBusyCountsSideQuestions(t *testing.T) {
	e := setup(t)
	e.opt.SideTimeout = 500 * time.Millisecond
	e.m.Close()
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAll, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.m.AskSide(context.Background(), task.ID, "[[slowanswer]]"); err != nil {
		t.Fatal(err)
	}
	if got, err := e.m.Busy(context.Background()); err != nil || got != (protocol.UpdateBusy{SideQuestions: 1}) {
		t.Fatalf("busy = %+v, %v", got, err)
	}
	e.waitBusy(t, protocol.UpdateBusy{})
}

func TestBusyCountsDownloadsButNotFailedOnes(t *testing.T) {
	e, urls := groupEnv(t, "a")
	for range maxClones {
		e.m.cloneSlot <- struct{}{}
	}
	if _, err := e.m.AddRepos(context.Background(), protocol.AddReposRequest{Name: "dev", URLs: append(urls, "file:///nowhere/b.git")}); err != nil {
		t.Fatal(err)
	}
	e.waitBusy(t, protocol.UpdateBusy{Clones: 2})
	for range maxClones {
		<-e.m.cloneSlot
	}
	e.waitBusy(t, protocol.UpdateBusy{})
}

// Checking out a big repository takes a while, and the task is in no list until it is done.
func TestBusyCountsATaskThatIsStillBeingMade(t *testing.T) {
	e, _ := worktreeEnv(t)
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	at := e.turnEnds(t, src.ID)[0]
	for name, begin := range map[string]func() error{
		"created": func() error {
			_, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/new"}, false)
			return err
		},
		"forked": func() error {
			_, err := e.m.Fork(context.Background(), Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: "f_busy", Worktree: &protocol.ForkWorktree{Branch: "rift/f"}})
			return err
		},
	} {
		started, goOn := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "go")
		hook := "#!/bin/sh\ntouch '" + started + "'\nwhile [ ! -e '" + goOn + "' ]; do sleep 0.02; done\n"
		if err := os.WriteFile(filepath.Join(e.workdir, ".git", "hooks", "post-checkout"), []byte(hook), 0o700); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- begin() }()
		for end := time.Now().Add(30 * time.Second); !exists(t, started); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: the worktree was never begun", name)
			}
		}
		got, err := e.m.Busy(context.Background())
		writeFile(t, goOn, "")
		if err != nil || got != (protocol.UpdateBusy{Tasks: 1}) {
			t.Errorf("%s: busy = %+v, %v", name, got, err)
		}
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		e.waitBusy(t, protocol.UpdateBusy{})
	}
}
