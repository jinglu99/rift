package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestPurge(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	done := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, done.ID, protocol.TaskIdle)
	waiting := e.create(t, protocol.PermissionAsk, "[[bash go test ./...]]")
	e.wait(t, waiting.ID, protocol.TaskWaiting)

	if err := e.m.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if list, err := e.m.Tasks(ctx); err != nil || len(list) != 0 {
		t.Fatalf("tasks after purge = %+v %v", list, err)
	}
	if _, err := e.m.Task(ctx, waiting.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("purged task err = %v", err)
	}
	if evs, err := e.st.Events(ctx, done.ID, 0, 0); err != nil || len(evs) != 0 {
		t.Fatalf("events after purge = %d %v", len(evs), err)
	}
	// A restarted riftd sees nothing either.
	if list, _ := e.newManager(t).Tasks(ctx); len(list) != 0 {
		t.Fatalf("tasks after restart = %+v", list)
	}
	fresh := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, fresh.ID, protocol.TaskIdle)
}

// sharedEnv shares a directory outside the owner's whitelist with u_amy while *granted is true.
func sharedEnv(t *testing.T) (e *env, share string, granted *atomic.Bool) {
	t.Helper()
	e = setup(t)
	share = filepath.Join(filepath.Dir(e.workdir), "Rift", "amy")
	if err := os.MkdirAll(share, 0o700); err != nil {
		t.Fatal(err)
	}
	granted = &atomic.Bool{}
	granted.Store(true)
	e.m.Close()
	e.opt.Shared = func(uid string) ([]string, bool) {
		if uid != "u_amy" || !granted.Load() {
			return nil, false
		}
		return []string{share}, true
	}
	e.m = e.newManager(t)
	return e, share, granted
}

func (e *env) createAs(by Creator, dir string, mode protocol.PermissionMode, prompt string) (protocol.Task, error) {
	msgN++
	return e.m.CreateAs(context.Background(), by, protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
		PermissionMode: mode, Prompt: prompt, ClientMsgID: fmt.Sprint("c", msgN)})
}

func TestSharedUserWorkdirs(t *testing.T) {
	e, share, granted := sharedEnv(t)
	ctx := context.Background()
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	var ue *UserError
	for _, c := range []struct {
		name string
		by   Creator
		dir  string
	}{
		{"amy in the owner's directory", amy, e.workdir},
		{"someone not shared with", Creator{UserID: "u_bob", Name: "Bob"}, share},
		{"owner in amy's directory", Creator{}, share},
	} {
		if _, err := e.createAs(c.by, c.dir, protocol.PermissionAuto, "hi"); !errors.As(err, &ue) {
			t.Fatalf("%s: err = %v, want refused", c.name, err)
		}
	}

	task, err := e.createAs(amy, share, protocol.PermissionAuto, "[[read "+filepath.Join(e.workdir, "secret")+"]]")
	if err != nil || task.CreatedBy != "u_amy" || task.CreatedByName != "Amy" {
		t.Fatalf("create as amy = %+v %v", task, err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != protocol.DecisionDeny {
		t.Fatalf("reading the owner's directory = %+v, want denied", res)
	}
	if got, _ := e.st.Task(ctx, task.ID); got.CreatedBy != "u_amy" {
		t.Fatalf("stored task = %+v", got)
	}
	inside, err := e.createAs(amy, share, protocol.PermissionAuto, "[[read "+filepath.Join(share, "notes.md")+"]]")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, inside.ID, protocol.TaskIdle)
	if res := find(e.events(t, inside.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != protocol.DecisionAllow {
		t.Fatalf("reading the shared directory = %+v, want allowed", res)
	}

	if _, err := e.m.CommandsAs(ctx, amy, protocol.AgentClaudeCode, e.workdir); !errors.As(err, &ue) {
		t.Fatalf("commands in the owner's directory as amy: %v", err)
	}
	if _, err := e.m.CommandsAs(ctx, amy, protocol.AgentClaudeCode, share); err != nil {
		t.Fatalf("commands in the shared directory: %v", err)
	}

	// Once the share is revoked the same request is refused, without a restart.
	granted.Store(false)
	if _, err := e.createAs(amy, share, protocol.PermissionAuto, "hi"); !errors.As(err, &ue) {
		t.Fatalf("create after revoke: %v", err)
	}
}

func TestInterruptOthers(t *testing.T) {
	e, share, _ := sharedEnv(t)
	amy, err := e.createAs(Creator{UserID: "u_amy", Name: "Amy"}, share, protocol.PermissionAsk, "[[slow]]")
	if err != nil {
		t.Fatal(err)
	}
	mine := e.create(t, protocol.PermissionAsk, "[[slow]]")
	for _, id := range []string{amy.ID, mine.ID} {
		deadline := time.Now().Add(5 * time.Second)
		for len(find(e.events(t, id), protocol.EventTextDelta)) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("no streaming text")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	e.m.InterruptOthers(context.Background(), func(uid string) bool { return uid == "u_amy" })
	e.wait(t, amy.ID, protocol.TaskInterrupted)
	if got, _ := e.m.Task(context.Background(), mine.ID); got.Status != protocol.TaskRunning {
		t.Fatalf("owner's task = %s, want still running", got.Status)
	}
	e.m.InterruptOthers(context.Background(), func(string) bool { return true })
	// An interrupt lands within a few milliseconds with the fake agent; give a wrong one time to show.
	time.Sleep(300 * time.Millisecond)
	if got, _ := e.m.Task(context.Background(), mine.ID); got.Status != protocol.TaskRunning {
		t.Fatalf("owner's task after interrupting everyone else = %s", got.Status)
	}
}

// A shared user's agent runs as the owner's system user, so anything that is not a confined file tool is refused.
func TestSharedUserCannotRunCommands(t *testing.T) {
	e, share, _ := sharedEnv(t)
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	for _, mode := range []protocol.PermissionMode{protocol.PermissionAll, protocol.PermissionAsk} {
		task, err := e.createAs(amy, share, mode, "[[bash cat ~/.rift/account.json]]")
		if err != nil {
			t.Fatal(err)
		}
		e.wait(t, task.ID, protocol.TaskIdle)
		if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != protocol.DecisionDeny || res[0].Reason != protocol.ResolvedByPolicy {
			t.Fatalf("%s: bash as amy = %+v, want denied by policy", mode, res)
		}
	}
	mine := e.create(t, protocol.PermissionAll, "[[bash go test ./...]]")
	e.wait(t, mine.ID, protocol.TaskIdle)
	if res := find(e.events(t, mine.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != protocol.DecisionAllow {
		t.Fatalf("owner's bash = %+v, want allowed", res)
	}
}

// Questions and plans only ask the user, so a shared user still gets them.
func TestSharedUserGetsQuestionsAndPlans(t *testing.T) {
	e, share, _ := sharedEnv(t)
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	for _, prompt := range []string{"[[ask]]", "[[plan]]"} {
		task, err := e.createAs(amy, share, protocol.PermissionAll, prompt)
		if err != nil {
			t.Fatal(err)
		}
		e.wait(t, task.ID, protocol.TaskWaiting)
		if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 0 {
			t.Fatalf("%s: resolved by policy = %+v", prompt, res)
		}
	}
}
