package remoteagent

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/protocol"
)

func textEntry(s string) LogEntry {
	return LogEntry{Kind: EntryEvent, Event: &protocol.Event{Type: protocol.EventAssistantText, Text: s}}
}

func texts(entries []LogEntry) []string {
	var out []string
	for _, e := range entries {
		if e.Event != nil {
			out = append(out, e.Event.Text)
		}
	}
	return out
}

func TestEventLogCursorResumesWithoutLossOrDuplicates(t *testing.T) {
	l, err := OpenEventLog(filepath.Join(t.TempDir(), "run.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, s := range []string{"one", "two", "three"} {
		if _, err := l.Append(textEntry(s)); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	// A tiny byte budget stops after the first whole line, like a poll cut short.
	first, cur, closed, err := l.Read(ctx, 0, 1, 0)
	if err != nil || closed {
		t.Fatalf("read = %v closed=%v", err, closed)
	}
	if got := texts(first); len(got) != 1 || got[0] != "one" {
		t.Fatalf("first page = %v", got)
	}
	rest, cur2, _, err := l.Read(ctx, cur, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(rest); len(got) != 2 || got[0] != "two" || got[1] != "three" {
		t.Fatalf("second page = %v", got)
	}
	// Re-reading from an old cursor after a dropped response replays exactly the same entries.
	again, cur3, _, _ := l.Read(ctx, cur, 0, 0)
	if got := texts(again); len(got) != 2 || cur3 != cur2 {
		t.Fatalf("replay = %v cursor %d want %d", got, cur3, cur2)
	}
	none, cur4, _, _ := l.Read(ctx, cur2, 0, 0)
	if len(none) != 0 || cur4 != cur2 {
		t.Fatalf("at end = %v cursor %d", none, cur4)
	}
}

func TestEventLogReadWaitsForAppendAndClose(t *testing.T) {
	l, err := OpenEventLog(filepath.Join(t.TempDir(), "run.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = l.Append(textEntry("late"))
	}()
	got, cur, closed, err := l.Read(context.Background(), 0, 0, 5*time.Second)
	if err != nil || closed || len(got) != 1 || got[0].Event.Text != "late" {
		t.Fatalf("waited read = %v %v %v", got, closed, err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = l.Close()
	}()
	start := time.Now()
	got, _, closed, err = l.Read(context.Background(), cur, 0, 5*time.Second)
	if err != nil || !closed || len(got) != 0 {
		t.Fatalf("read after close = %v %v %v", got, closed, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("close did not wake the waiting reader")
	}
	if _, err := l.Append(textEntry("after")); err != nil {
		t.Fatal(err)
	}
	got, _, _, _ = l.Read(context.Background(), cur, 0, 0)
	if len(got) != 0 {
		t.Fatalf("append after close was logged: %v", texts(got))
	}
}
