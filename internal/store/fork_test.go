package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"rift/internal/protocol"
)

func TestCreateForkCopiesHistoryUpToTheTurn(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	if _, err := s.CreateTask(ctx, newTask("src")); err != nil {
		t.Fatal(err)
	}
	att := protocol.AttachmentRef{ID: "a_old", Name: "shot.png", MIME: "image/png", Size: 3, Kind: protocol.AttachmentImage}
	if _, err := s.CreateAttachment(ctx, AttachmentRecord{AttachmentRef: att, TaskID: "src", DiskName: "d1.png"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []protocol.Event{
		{Type: protocol.EventUserMessage, Text: "看图", Attachments: []protocol.AttachmentRef{att}},
		{Type: protocol.EventAssistantText, Text: "见 ![图](rift-attachment://a_old)"},
		{Type: protocol.EventTurnDone, AgentMsgID: "m1"},
		{Type: protocol.EventUserMessage, Text: "分叉之后"},
	} {
		ev.TaskID = "src"
		if _, err := s.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}

	fork := newTask("dst")
	fork.ForkedFromTaskID, fork.ForkedFromSeq = "src", 3
	fork.WorktreeOf, fork.Branch = "/w", "rift/x"
	got, err := s.CreateFork(ctx, fork, Fork{SourceID: "src", UpTo: 3, SessionID: "s-src", At: "m1",
		Attachments: map[string]string{"a_old": "a_new"}, Note: "原任务"})
	if err != nil {
		t.Fatal(err)
	}
	if got.LastSeq != 4 || got.ForkedFromTaskID != "src" || got.Branch != "rift/x" || got.WorktreeOf != "/w" {
		t.Fatalf("fork = %+v", got)
	}

	s.Close()
	s = open(t, path)
	evs, err := s.Events(ctx, "dst", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 4 {
		t.Fatalf("events = %+v", evs)
	}
	if evs[0].TaskID != "dst" || evs[0].Seq != 1 || evs[0].Attachments[0].ID != "a_new" {
		t.Errorf("first = %+v", evs[0])
	}
	if evs[1].Text != "见 ![图](rift-attachment://a_new)" {
		t.Errorf("text = %q", evs[1].Text)
	}
	if evs[2].AgentMsgID != "m1" || evs[3].Type != protocol.EventForked || evs[3].Text != "原任务" || evs[3].TS == "" {
		t.Errorf("tail = %+v %+v", evs[2], evs[3])
	}
	rec, err := s.Attachment(ctx, "a_new")
	if err != nil || rec.TaskID != "dst" || rec.DiskName != "d1.png" || rec.Name != "shot.png" {
		t.Errorf("attachment = %+v, %v", rec, err)
	}
	if old, err := s.Attachment(ctx, "a_old"); err != nil || old.TaskID != "src" {
		t.Errorf("source attachment = %+v, %v", old, err)
	}
	hits, err := s.SearchTasks(ctx, "", "看图", nil, 10)
	if err != nil || len(hits) != 2 {
		t.Errorf("search = %+v, %v", hits, err)
	}
	session, at, err := s.PendingFork(ctx, "dst")
	if err != nil || session != "s-src" || at != "m1" {
		t.Errorf("pending = %q %q %v", session, at, err)
	}
	if err := s.ClearPendingFork(ctx, "dst"); err != nil {
		t.Fatal(err)
	}
	if session, _, _ := s.PendingFork(ctx, "dst"); session != "" {
		t.Errorf("pending after clear = %q", session)
	}
	// The new task continues numbering after the copy.
	next, err := s.AppendEvent(ctx, protocol.Event{TaskID: "dst", Type: protocol.EventUserMessage, Text: "新的"})
	if err != nil || next.Seq != 5 {
		t.Errorf("next = %+v, %v", next, err)
	}
}

func TestCreateForkFailsWhole(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if _, err := s.CreateTask(ctx, newTask("src")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "src", Type: protocol.EventTurnDone}); err != nil {
		t.Fatal(err)
	}
	// An attachment the map does not cover makes the copy fail, leaving no task behind.
	att := protocol.AttachmentRef{ID: "a_1", Name: "f", MIME: "text/plain", Kind: protocol.AttachmentFile}
	if _, err := s.CreateAttachment(ctx, AttachmentRecord{AttachmentRef: att, TaskID: "src", DiskName: "f"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "src", Type: protocol.EventUserMessage, Attachments: []protocol.AttachmentRef{att}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFork(ctx, newTask("dst"), Fork{SourceID: "src", UpTo: 2}); err == nil {
		t.Fatal("fork with an unmapped attachment succeeded")
	}
	if _, err := s.Task(ctx, "dst"); !errors.Is(err, ErrNotFound) {
		t.Errorf("task after failed fork: %v", err)
	}
	if _, err := s.CreateFork(ctx, newTask("dst"), Fork{SourceID: "nope", UpTo: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("fork of a missing task: %v", err)
	}
	if _, err := s.CreateFork(ctx, newTask("dst"), Fork{SourceID: "src", UpTo: 9}); !errors.Is(err, ErrNotFound) {
		t.Errorf("fork past the end: %v", err)
	}
}

func TestSetContextKeepsTheTaskInPlace(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	created, err := s.CreateTask(ctx, newTask("a"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.SetContext(ctx, "a", 81234, 200000)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContextTokens != 81234 || got.ContextMaxTokens != 200000 || got.UpdatedAt != created.UpdatedAt {
		t.Errorf("task = %+v", got)
	}
	if _, err := s.SetContext(ctx, "nope", 1, 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing task: %v", err)
	}
}

func TestSetPendingFork(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if _, err := s.CreateTask(ctx, newTask("t1")); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"m2", ""} {
		if err := s.SetPendingFork(ctx, "t1", "s-old", at); err != nil {
			t.Fatal(err)
		}
		if session, got, err := s.PendingFork(ctx, "t1"); err != nil || session != "s-old" || got != at {
			t.Errorf("pending = %q %q %v, want s-old %q", session, got, err, at)
		}
	}
	if err := s.SetPendingFork(ctx, "nope", "s", "m"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing task: %v", err)
	}
}
