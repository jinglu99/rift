package tasks

import (
	"context"
	"testing"

	"rift/internal/protocol"
)

func TestUnreadAnswersOfABoss(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	id := h.boss.ID
	unread := func(id string) int {
		t.Helper()
		got, err := h.m.Task(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return got.Unread
	}
	set := func(req protocol.SetSeenRequest) int {
		t.Helper()
		got, err := h.m.SetSeen(ctx, id, req)
		if err != nil {
			t.Fatal(err)
		}
		return got.Unread
	}
	say := func(text string) {
		t.Helper()
		h.send(t, id, text)
		h.wait(t, id, protocol.TaskIdle)
	}
	if n := unread(id); n != 1 {
		t.Fatalf("%d after its first answer", n)
	}
	// However much it says and does in a turn, that is one answer.
	say("[[steps 1]]")
	say("再说一句")
	if n := unread(id); n != 3 {
		t.Fatalf("%d after three answers", n)
	}
	said := find(h.events(t, id), protocol.EventTurnDone)
	if n := set(protocol.SetSeenRequest{ReadTo: said[0].TS}); n != 2 {
		t.Fatalf("%d after reading the first", n)
	}
	// Another client that is behind takes nothing back.
	if n := set(protocol.SetSeenRequest{ReadTo: said[0].TS}); n != 2 {
		t.Fatalf("%d after reading the first again", n)
	}
	// It left before the end: having had it open does not count for all of it.
	now, err := h.m.Task(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if n := set(protocol.SetSeenRequest{SeenAt: now.UpdatedAt, ReadTo: said[1].TS}); n != 1 {
		t.Fatalf("%d after reading the second", n)
	}
	h.m.Close()
	h.m = h.newManager(t)
	if n := unread(id); n != 1 {
		t.Fatalf("%d after a restart", n)
	}
	// A client from before this has read what it has seen.
	say("还有")
	if now, err = h.m.Task(ctx, id); err != nil || now.Unread != 2 {
		t.Fatalf("%d %v after one more", now.Unread, err)
	}
	h.m.Close()
	h.m = h.newManager(t)
	if n := set(protocol.SetSeenRequest{ReadTo: now.UpdatedAt}); n != 0 {
		t.Fatalf("%d after reading all", n)
	}
	if _, err := h.m.SetSeen(ctx, id, protocol.SetSeenRequest{ReadTo: "yesterday"}); !isUserError(err) {
		t.Fatalf("not a time: %v", err)
	}
	// Any other task has no such number.
	other := h.begin(t, protocol.PermissionAuto, "做事", lineage{})
	h.wait(t, other.ID, protocol.TaskIdle)
	if n := unread(other.ID); n != 0 {
		t.Fatalf("%d for a task that is no boss", n)
	}
}

func TestAClientThatKnowsNoReadToHasReadWhatItSaw(t *testing.T) {
	h := newHub(t)
	now, err := h.m.Task(context.Background(), h.boss.ID)
	if err != nil || now.Unread != 1 {
		t.Fatalf("%d %v", now.Unread, err)
	}
	got, err := h.m.SetSeen(context.Background(), h.boss.ID, protocol.SetSeenRequest{SeenAt: now.UpdatedAt})
	if err != nil || got.Unread != 0 {
		t.Fatalf("%d %v", got.Unread, err)
	}
}
