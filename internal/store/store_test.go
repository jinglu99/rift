package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"rift/internal/protocol"
)

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func newTask(id string) protocol.Task {
	return protocol.Task{ID: id, Title: "t", Agent: protocol.AgentClaudeCode, Workdir: "/w",
		PermissionMode: protocol.PermissionAsk, Status: protocol.TaskRunning, AgentSessionID: "s-" + id}
}

func TestTaskAndEventsSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		ev, err := s.AppendEvent(ctx, protocol.Event{TaskID: "a", Type: protocol.EventTextDelta, Text: fmt.Sprint(i)})
		if err != nil {
			t.Fatal(err)
		}
		if ev.Seq != int64(i+1) || ev.TS == "" {
			t.Fatalf("event %d: %+v", i, ev)
		}
	}
	s.Close()

	s = open(t, path)
	task, err := s.Task(ctx, "a")
	if err != nil || task.LastSeq != 3 || task.AgentSessionID != "s-a" {
		t.Fatalf("task %+v err %v", task, err)
	}
	evs, err := s.Events(ctx, "a", 1, 0)
	if err != nil || len(evs) != 2 || evs[0].Seq != 2 || evs[1].Text != "2" || evs[0].TaskID != "a" {
		t.Fatalf("since 1: %+v %v", evs, err)
	}
	if evs, _ := s.Events(ctx, "a", 0, 1); len(evs) != 1 || evs[0].Seq != 1 {
		t.Fatalf("limit: %+v", evs)
	}
	if evs, _ := s.Events(ctx, "a", 3, 0); len(evs) != 0 {
		t.Fatalf("nothing after last: %+v", evs)
	}
}

func TestSeqIsPerTaskAndGapFreeUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	for _, id := range []string{"a", "b"} {
		if _, err := s.CreateTask(ctx, newTask(id)); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: []string{"a", "b"}[i%2], Type: protocol.EventStatus}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, id := range []string{"a", "b"} {
		evs, err := s.Events(ctx, id, 0, 0)
		if err != nil || len(evs) != 20 {
			t.Fatalf("%s: %d events, %v", id, len(evs), err)
		}
		for i, ev := range evs {
			if ev.Seq != int64(i+1) {
				t.Fatalf("%s: seq %d at %d", id, ev.Seq, i)
			}
		}
	}
}

func TestNotFoundAndUpdate(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if _, err := s.Task(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Task: %v", err)
	}
	if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "nope", Type: protocol.EventStatus}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AppendEvent: %v", err)
	}
	if _, err := s.UpdateTask(ctx, newTask("nope")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateTask: %v", err)
	}
	if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, newTask("a")); err == nil {
		t.Fatal("duplicate id accepted")
	}
	up := newTask("a")
	up.Status, up.LastError, up.LastSeq = protocol.TaskError, "坏了", 99
	got, err := s.UpdateTask(ctx, up)
	if err != nil || got.Status != protocol.TaskError || got.LastError != "坏了" || got.LastSeq != 0 {
		t.Fatalf("update: %+v %v", got, err)
	}
	list, err := s.Tasks(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v %v", list, err)
	}
}

func TestClaimClientMsg(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	for _, tc := range []struct {
		task, id string
		want     bool
	}{{"a", "m1", true}, {"a", "m1", false}, {"b", "m1", true}, {"a", "m2", true}} {
		got, err := s.ClaimClientMsg(ctx, tc.task, tc.id)
		if err != nil || got != tc.want {
			t.Fatalf("%v: got %v %v", tc, got, err)
		}
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(ctx, path); err == nil {
		t.Fatal("opened a database from a newer riftd")
	}
}
