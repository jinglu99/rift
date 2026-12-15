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
	shared := newTask("a")
	shared.CreatedBy, shared.CreatedByName = "u_amy", "Amy"
	if _, err := s.CreateTask(ctx, shared); err != nil {
		t.Fatal(err)
	}
	chat := newTask("c")
	chat.Chat = true
	if _, err := s.CreateTask(ctx, chat); err != nil {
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
	if err != nil || task.LastSeq != 3 || task.AgentSessionID != "s-a" || task.CreatedBy != "u_amy" || task.CreatedByName != "Amy" {
		t.Fatalf("task %+v err %v", task, err)
	}
	if task.Chat {
		t.Fatalf("project task came back as a chat: %+v", task)
	}
	if c, err := s.Task(ctx, "c"); err != nil || !c.Chat {
		t.Fatalf("chat %+v err %v", c, err)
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

func TestQueueKeepsOrderEditsAndSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	for _, q := range []struct{ task, id, text string }{{"a", "q1", "一"}, {"b", "q2", "别的任务"}, {"a", "q3", "三"}, {"a", "q4", "四"}} {
		if _, err := s.Enqueue(ctx, q.task, q.id, q.text); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.EditQueued(ctx, "a", "q1", "一改"); err != nil {
		t.Fatal(err)
	}
	if err := s.EditQueued(ctx, "b", "q1", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("edit through another task: %v", err)
	}
	if q, err := s.Dequeue(ctx, "a", "q3"); err != nil || q.Text != "三" {
		t.Fatalf("dequeue: %+v %v", q, err)
	}
	if _, err := s.Dequeue(ctx, "a", "q3"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second dequeue: %v", err)
	}
	if err := s.EditQueued(ctx, "a", "q3", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("edit after dequeue: %v", err)
	}
	s.Close()

	s = open(t, path)
	q, err := s.Queue(ctx, "a")
	if err != nil || len(q) != 2 || q[0].ID != "q1" || q[0].Text != "一改" || q[1].ID != "q4" || q[0].CreatedAt == "" {
		t.Fatalf("queue after reopen: %+v %v", q, err)
	}
	if q, _ := s.Queue(ctx, "c"); q == nil || len(q) != 0 {
		t.Fatalf("empty queue: %#v", q)
	}
}

func TestSideQuestions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	for _, id := range []string{"a", "b"} {
		if _, err := s.CreateTask(ctx, newTask(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddSideQuestion(ctx, "t_missing", "sq_0", "孤儿"); err == nil {
		t.Fatal("side question for a missing task was stored")
	}
	q1, err := s.AddSideQuestion(ctx, "a", "sq_1", "第一个")
	if err != nil || q1.Status != protocol.SideQuestionPending || q1.CreatedAt == "" {
		t.Fatalf("add: %+v %v", q1, err)
	}
	if _, err := s.AddSideQuestion(ctx, "a", "sq_2", "第二个"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSideQuestion(ctx, "b", "sq_3", "别的任务"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSideQuestion(ctx, "sq_1", "回答", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSideQuestion(ctx, "sq_nope", "", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finish missing = %v", err)
	}
	s.Close()

	s = open(t, path)
	n, err := s.FailPendingSideQuestions(ctx, "riftd 重启")
	if err != nil || n != 2 {
		t.Fatalf("fail pending = %d %v", n, err)
	}
	got, err := s.SideQuestions(ctx, "a")
	if err != nil || len(got) != 2 {
		t.Fatalf("list: %+v %v", got, err)
	}
	if got[0].ID != "sq_1" || got[0].Status != protocol.SideQuestionAnswered || got[0].Answer != "回答" || got[0].AnsweredAt == "" {
		t.Fatalf("first %+v", got[0])
	}
	if got[1].ID != "sq_2" || got[1].Status != protocol.SideQuestionFailed || got[1].Error != "riftd 重启" {
		t.Fatalf("second %+v", got[1])
	}
	if err := s.FinishSideQuestion(ctx, "sq_2", "太晚了", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finishing a settled question = %v", err)
	}
	if empty, err := s.SideQuestions(ctx, "t_none"); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty list = %#v %v", empty, err)
	}
}

func TestPlanModeIsStoredAndSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	planning := newTask("a")
	planning.PlanMode = true
	if got, err := s.CreateTask(ctx, planning); err != nil || !got.PlanMode {
		t.Fatalf("create: %+v %v", got, err)
	}
	if _, err := s.CreateTask(ctx, newTask("b")); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open(t, path)
	if got, _ := s.Task(ctx, "a"); !got.PlanMode {
		t.Fatalf("a after reopen: %+v", got)
	}
	if got, _ := s.Task(ctx, "b"); got.PlanMode {
		t.Fatalf("b after reopen: %+v", got)
	}
	planning.PlanMode = false
	if got, err := s.UpdateTask(ctx, planning); err != nil || got.PlanMode {
		t.Fatalf("update: %+v %v", got, err)
	}
}
