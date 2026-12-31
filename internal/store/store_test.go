package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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

// Pages for clients leave raw output out and still hold limit events, so a short page means the end.
func TestClientEventsSkipRaw(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		ev := protocol.Event{TaskID: "a", Type: protocol.EventTextDelta, Text: fmt.Sprint(i)}
		if i%2 == 0 {
			ev = protocol.Event{TaskID: "a", Type: protocol.EventRaw, Raw: []byte(`{"type":"system"}`)}
		}
		if _, err := s.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.ClientEvents(ctx, "a", 0, 2)
	if err != nil || len(page) != 2 || page[0].Seq != 2 || page[1].Seq != 4 {
		t.Fatalf("first page %+v %v", page, err)
	}
	if rest, _ := s.ClientEvents(ctx, "a", 4, 2); len(rest) != 1 || rest[0].Seq != 6 {
		t.Fatalf("last page %+v", rest)
	}
	if all, _ := s.Events(ctx, "a", 0, 0); len(all) != 6 {
		t.Fatalf("raw output must stay stored: %d events", len(all))
	}
}

// The pieces of a reply or thought whose whole text follows are left out, but for the first, which says where it began.
func TestClientEventsLeaveOutRepeatedDeltas(t *testing.T) {
	const (
		text, think         = protocol.EventTextDelta, protocol.EventThinkingDelta
		wholeText, wholeThk = protocol.EventAssistantText, protocol.EventThinking
	)
	type ev = protocol.Event
	sub := func(typ protocol.EventType) ev { return ev{Type: typ, ParentToolUseID: "agent1"} }
	cases := []struct {
		name  string
		evs   []ev
		since int64
		limit int
		want  []int64
	}{
		{"finished thought and reply", []ev{{Type: think}, {Type: think}, {Type: think}, {Type: wholeThk}, {Type: text}, {Type: text}, {Type: wholeText}, {Type: protocol.EventTurnDone}}, 0, 0, []int64{1, 4, 5, 7, 8}},
		{"still streaming", []ev{{Type: text}, {Type: text}, {Type: wholeText}, {Type: text}, {Type: text}}, 0, 0, []int64{1, 3, 4, 5}},
		{"interrupted before the whole text", []ev{{Type: text}, {Type: text}, {Type: protocol.EventStatus, Status: protocol.TaskInterrupted}, {Type: protocol.EventUserMessage}, {Type: text}, {Type: text}, {Type: wholeText}}, 0, 0, []int64{1, 2, 3, 4, 5, 7}},
		{"message sent while it streams", []ev{{Type: text}, {Type: text}, {Type: protocol.EventUserMessage}, {Type: wholeText}}, 0, 0, []int64{1, 2, 3, 4}},
		{"tool call in between", []ev{{Type: text}, {Type: text}, {Type: protocol.EventToolCall}, {Type: wholeText}}, 0, 0, []int64{1, 2, 3, 4}},
		{"sub-agent streams alongside", []ev{{Type: text}, sub(text), {Type: text}, sub(text), sub(wholeText), {Type: text}}, 0, 0, []int64{1, 2, 3, 5, 6}},
		{"from the middle of a reply", []ev{{Type: text}, {Type: text}, {Type: text}, {Type: text}, {Type: wholeText}}, 2, 0, []int64{3, 5}},
		{"limit counts what is left", []ev{{Type: think}, {Type: think}, {Type: wholeThk}, {Type: text}, {Type: text}, {Type: wholeText}}, 0, 3, []int64{1, 3, 4}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
			if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
				t.Fatal(err)
			}
			for _, e := range tc.evs {
				e.TaskID = "a"
				if _, err := s.AppendEvent(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.ClientEvents(ctx, "a", tc.since, tc.limit)
			if err != nil {
				t.Fatal(err)
			}
			seqs := []int64{}
			for _, e := range got {
				seqs = append(seqs, e.Seq)
			}
			if !slices.Equal(seqs, tc.want) {
				t.Fatalf("got %v, want %v", seqs, tc.want)
			}
			if all, _ := s.Events(ctx, "a", 0, 0); len(all) != len(tc.evs) {
				t.Fatalf("all of it must stay stored: %d events", len(all))
			}
		})
	}
}

// ClientEventsBefore takes the latest page before a seq, using the same visible-event rules as ClientEvents.
func TestClientEventsBefore(t *testing.T) {
	const (
		text, think         = protocol.EventTextDelta, protocol.EventThinkingDelta
		wholeText, wholeThk = protocol.EventAssistantText, protocol.EventThinking
	)
	type ev = protocol.Event
	cases := []struct {
		name   string
		evs    []ev
		before int64
		limit  int
		want   []int64
	}{
		{"latest with raw and deltas", []ev{
			{Type: text}, {Type: protocol.EventRaw, Raw: []byte(`{"type":"system"}`)}, {Type: text}, {Type: text}, {Type: text}, {Type: text},
		}, 0, 2, []int64{1, 6}},
		{"before a seq excludes it", []ev{{Type: think}, {Type: think}, {Type: wholeThk}, {Type: text}, {Type: text}, {Type: wholeText}, {Type: protocol.EventTurnDone}}, 6, 2, []int64{3, 4}},
		{"page ends at the whole reply", []ev{{Type: think}, {Type: think}, {Type: wholeThk}, {Type: text}, {Type: text}, {Type: wholeText}, {Type: protocol.EventTurnDone}}, 0, 2, []int64{6, 7}},
		{"before the whole reply keeps only the first delta", []ev{{Type: think}, {Type: think}, {Type: wholeThk}, {Type: text}, {Type: text}, {Type: wholeText}, {Type: protocol.EventTurnDone}}, 5, 10, []int64{1, 3, 4}},
		{"short page", []ev{{Type: protocol.EventUserMessage}, {Type: protocol.EventAssistantText}}, 0, 10, []int64{1, 2}},
		{"empty window", []ev{{Type: protocol.EventUserMessage}, {Type: protocol.EventAssistantText}}, 1, 10, nil},
		{"empty task", nil, 0, 10, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
			if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
				t.Fatal(err)
			}
			for _, e := range tc.evs {
				e.TaskID = "a"
				if _, err := s.AppendEvent(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.ClientEventsBefore(ctx, "a", tc.before, tc.limit, false)
			if err != nil {
				t.Fatal(err)
			}
			seqs := []int64{}
			for _, e := range got {
				seqs = append(seqs, e.Seq)
			}
			if !slices.Equal(seqs, tc.want) {
				t.Fatalf("got %v, want %v", seqs, tc.want)
			}
		})
	}
}

// A reply or thought still being written counts as one event of a page however many deltas it came in, or a page would be
// a few words of it.
func TestClientEventsBeforeJoinsDeltas(t *testing.T) {
	const text, think = protocol.EventTextDelta, protocol.EventThinkingDelta
	type ev = protocol.Event
	type got struct {
		Seq  int64
		Text string
	}
	long := []ev{{Type: protocol.EventUserMessage, Text: "问"}, {Type: think, Text: "a"}, {Type: think, Text: "b"}, {Type: think, Text: "c"},
		{Type: text, Text: "d"}, {Type: text, Text: "e"}, {Type: text, Text: "f"}, {Type: text, Text: "g"}}
	cases := []struct {
		name   string
		evs    []ev
		before int64
		limit  int
		want   []got
	}{
		{"latest", long, 0, 1, []got{{5, "d"}, {8, "efg"}}},
		{"page before the run", long, 5, 1, []got{{2, "a"}, {4, "bc"}}},
		{"runs count as one each", long, 0, 3, []got{{1, "问"}, {2, "a"}, {4, "bc"}, {5, "d"}, {8, "efg"}}},
		{"only what is before", long, 7, 1, []got{{5, "d"}, {6, "e"}}},
		{"each agent on its own", []ev{{Type: protocol.EventToolCall, ToolUseID: "s"}, {Type: think, Text: "a"}, {Type: think, Text: "b"},
			{Type: think, Text: "x", ParentToolUseID: "s"}, {Type: think, Text: "y", ParentToolUseID: "s"}, {Type: think, Text: "z", ParentToolUseID: "s"}},
			0, 2, []got{{2, "a"}, {3, "b"}, {4, "x"}, {6, "yz"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
			if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
				t.Fatal(err)
			}
			for _, e := range tc.evs {
				e.TaskID = "a"
				if _, err := s.AppendEvent(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			evs, err := s.ClientEventsBefore(ctx, "a", tc.before, tc.limit, false)
			if err != nil {
				t.Fatal(err)
			}
			var page []got
			for _, e := range evs {
				page = append(page, got{e.Seq, e.Text})
			}
			if !slices.Equal(page, tc.want) {
				t.Fatalf("got %v, want %v", page, tc.want)
			}
		})
	}
}

// What still holds from before the page comes with it, marked: the queue, and what started the runs in the background.
func TestClientEventsBeforeCarries(t *testing.T) {
	type ev = protocol.Event
	call := func(id, parent string) ev {
		return ev{Type: protocol.EventToolCall, ToolUseID: id, ParentToolUseID: parent}
	}
	started := func(id string, bg bool) ev {
		return ev{Type: protocol.EventTaskStarted, ToolUseID: id, Background: bg}
	}
	finished := func(id string) ev { return ev{Type: protocol.EventTaskFinished, ToolUseID: id} }
	queue := func(texts ...string) ev {
		e := ev{Type: protocol.EventQueue}
		for _, q := range texts {
			e.Queue = append(e.Queue, protocol.QueuedMessage{ID: q, Text: q})
		}
		return e
	}
	say := ev{Type: protocol.EventAssistantText, Text: "答"}
	cases := []struct {
		name  string
		evs   []ev
		carry bool
		want  []int64
	}{
		{"queue", []ev{queue("a"), queue("a", "b"), say, say, say}, true, []int64{2}},
		{"queue on the page", []ev{queue("a"), say, say, queue("b")}, true, nil},
		{"emptied queue", []ev{queue("a"), queue(), say, say, say}, true, nil},
		{"background run", []ev{call("s", ""), started("s", true), say, say, say}, true, []int64{1, 2}},
		{"moved to the background on the page", []ev{call("s", ""), started("s", false), say, say, started("s", true)}, true, []int64{1}},
		{"over", []ev{call("s", ""), started("s", true), finished("s"), say, say, say}, true, nil},
		{"over on the page", []ev{call("s", ""), started("s", true), say, say, finished("s")}, true, nil},
		{"not in the background", []ev{call("s", ""), started("s", false), say, say, say}, true, nil},
		{"with the sub-agents it is part of", []ev{call("a", ""), call("x", ""), call("b", "a"), call("s", "b"), started("s", true), say, say, say}, true, []int64{1, 3, 4, 5}},
		{"not asked for", []ev{queue("a"), call("s", ""), started("s", true), say, say, say}, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
			if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
				t.Fatal(err)
			}
			for _, e := range tc.evs {
				e.TaskID = "a"
				if _, err := s.AppendEvent(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			evs, err := s.ClientEventsBefore(ctx, "a", 0, 3, tc.carry)
			if err != nil {
				t.Fatal(err)
			}
			var carried, page []int64
			for _, e := range evs {
				if e.Carried {
					carried = append(carried, e.Seq)
				} else {
					page = append(page, e.Seq)
				}
			}
			if n := int64(len(tc.evs)); !slices.Equal(carried, tc.want) || !slices.Equal(page, []int64{n - 2, n - 1, n}) {
				t.Fatalf("carried %v with page %v, want %v", carried, page, tc.want)
			}
		})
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

func TestOneQueuedMessageTakesThePlaceOfOthers(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	from := []protocol.MessageFrom{{TaskID: "b", Said: []string{"要蓝色"}}}
	for _, id := range []string{"q1", "q2", "q3", "q4"} {
		if _, err := s.EnqueueFrom(ctx, "a", id, id, from, protocol.AttachmentRef{ID: "at_" + id}); err != nil {
			t.Fatal(err)
		}
	}
	list := func() (out []string) {
		q, err := s.Queue(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range q {
			out = append(out, x.ID+" "+x.Text+" "+x.Attachments[0].ID)
		}
		return out
	}
	was := list()
	one := protocol.QueuedMessage{ID: "q5", Text: "合起来", From: from, Attachments: []protocol.AttachmentRef{{ID: "at_all"}}}
	for _, ids := range [][]string{{"q2", "q9"}, {"q9", "q2"}} {
		if err := s.ReplaceQueued(ctx, "a", ids, one); !errors.Is(err, ErrNotFound) || !slices.Equal(list(), was) {
			t.Fatalf("one was gone: %v, queued %q", err, list())
		}
	}
	if err := s.ReplaceQueued(ctx, "b", []string{"q2"}, one); !errors.Is(err, ErrNotFound) {
		t.Fatalf("through another task: %v", err)
	}
	if err := s.ReplaceQueued(ctx, "a", []string{"q2", "q4"}, one); err != nil {
		t.Fatal(err)
	}
	if want := []string{was[0], "q5 合起来 at_all", was[2]}; !slices.Equal(list(), want) {
		t.Fatalf("queued %q, want %q", list(), want)
	}
	if q, err := s.Queued(ctx, "a", "q5"); err != nil || !slices.Equal(q.From[0].Said, []string{"要蓝色"}) {
		t.Fatalf("%+v %v", q, err)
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

// Changing what is not there fails the same way reading it does.
func TestChangesToWhatIsNotThere(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if _, err := s.CreateTask(ctx, newTask("t_a")); err != nil {
		t.Fatal(err)
	}
	for _, archived := range []bool{true, false} {
		if _, err := s.SetArchived(ctx, "t_nope", archived); !errors.Is(err, ErrNotFound) {
			t.Errorf("SetArchived(t_nope, %v): %v", archived, err)
		}
	}
	if err := s.EditQueued(ctx, "t_a", "q_nope", "text"); !errors.Is(err, ErrNotFound) {
		t.Errorf("EditQueued on a message that is not queued: %v", err)
	}
	if q, err := s.Queued(ctx, "t_a", "q_nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Queued on a message that is not queued = %+v %v", q, err)
	}
	if _, err := s.Dequeue(ctx, "t_a", "q_nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Dequeue on a message that is not queued: %v", err)
	}
	if err := s.AssignAttachments(ctx, []string{"a_nope"}, "t_a"); err != ErrNotFound {
		t.Errorf("AssignAttachments on an unknown attachment: %v", err)
	}
	if err := s.AssignAttachments(ctx, nil, "t_a"); err != nil {
		t.Errorf("AssignAttachments with nothing: %v", err)
	}
}

// An attachment belongs to one task; the store can tell whether a task's conversation or queue still quotes it.
func TestAttachmentRecords(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	for _, id := range []string{"t_a", "t_b"} {
		if _, err := s.CreateTask(ctx, newTask(id)); err != nil {
			t.Fatal(err)
		}
	}
	staged := func(id string) AttachmentRecord {
		t.Helper()
		r := AttachmentRecord{AttachmentRef: protocol.AttachmentRef{ID: id, Name: id + ".txt", MIME: "text/plain", Size: 3, Kind: protocol.AttachmentFile},
			OwnerKey: "owner", DiskName: id + "-disk"}
		got, err := s.CreateAttachment(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		if got.CreatedAt == "" {
			t.Fatalf("CreateAttachment(%s) left created_at empty", id)
		}
		return got
	}
	first, second := staged("a_1"), staged("a_2")
	if got, err := s.Attachment(ctx, "a_1"); err != nil || got.TaskID != "" || got.DiskName != "a_1-disk" {
		t.Fatalf("staged record = %+v %v", got, err)
	}
	// Staging moves are all or nothing: when one is already taken, none of them moves.
	if err := s.AssignAttachments(ctx, []string{"a_1"}, "t_a"); err != nil {
		t.Fatal(err)
	}
	if err := s.AssignAttachments(ctx, []string{"a_2", "a_1"}, "t_b"); err != ErrNotFound {
		t.Fatalf("assign with a taken attachment = %v", err)
	}
	if got, _ := s.Attachment(ctx, "a_2"); got.TaskID != "" {
		t.Fatalf("a_2 moved although the batch failed: %+v", got)
	}
	if err := s.AssignAttachments(ctx, []string{"a_2"}, "t_a"); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"a_1", "a_2"} {
		if used, err := s.AttachmentReferenced(ctx, "t_a", id); err != nil || used {
			t.Fatalf("%s counted as used before any message: %v %v", id, used, err)
		}
	}
	if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "t_a", Type: protocol.EventUserMessage, Text: "看", Attachments: []protocol.AttachmentRef{first.AttachmentRef}}); err != nil {
		t.Fatal(err)
	}
	if q, err := s.Enqueue(ctx, "t_a", "q_1", "等下", second.AttachmentRef); err != nil || q.Attachments[0].ID != "a_2" {
		t.Fatalf("enqueue with an attachment = %+v %v", q, err)
	}
	for _, tc := range []struct {
		task, att string
		want      bool
	}{
		{"t_a", "a_1", true}, {"t_a", "a_2", true}, {"t_b", "a_1", false}, {"t_a", "a_9", false},
	} {
		if used, err := s.AttachmentReferenced(ctx, tc.task, tc.att); err != nil || used != tc.want {
			t.Errorf("AttachmentReferenced(%s, %s) = %v %v, want %v", tc.task, tc.att, used, err, tc.want)
		}
	}
	// Reading back the queued message keeps its attachment; once sent, only the conversation keeps it.
	if q, err := s.Queued(ctx, "t_a", "q_1"); err != nil || len(q.Attachments) != 1 {
		t.Fatalf("Queued = %+v %v", q, err)
	}
	sent, err := s.Dequeue(ctx, "t_a", "q_1")
	if err != nil || len(sent.Attachments) != 1 || sent.Attachments[0].Name != "a_2.txt" {
		t.Fatalf("Dequeue = %+v %v", sent, err)
	}
	if used, _ := s.AttachmentReferenced(ctx, "t_a", "a_2"); used {
		t.Fatal("a withdrawn message still counts as using its attachment")
	}
	if err := s.DeleteAttachment(ctx, "a_2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Attachment(ctx, "a_2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted attachment = %v", err)
	}
	// Only attachments never claimed are up for the staging sweep, and only once they are old.
	late := staged("a_3")
	if old, err := s.ExpiredStagingAttachments(ctx, s.now().Add(-time.Hour)); err != nil || len(old) != 0 {
		t.Fatalf("expired right after upload: %+v %v", old, err)
	}
	old, err := s.ExpiredStagingAttachments(ctx, s.now().Add(time.Hour))
	if err != nil || len(old) != 1 || old[0].ID != late.ID {
		t.Fatalf("expired = %+v %v", old, err)
	}
}

// A migration that fails leaves the database at the version it had, so the fixed migration can be run next time.
func TestFailedMigrationLeavesTheDatabaseWhereItWas(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "accounts.db")
	first := "CREATE TABLE devices (id TEXT PRIMARY KEY)"
	_, err := OpenSQLite(ctx, path, []string{first, "ALTER TABLE missing ADD COLUMN name TEXT"}, "test")
	if err == nil || !strings.Contains(err.Error(), "migration 2:") {
		t.Fatalf("failing migration = %v", err)
	}
	db, err := OpenSQLite(ctx, path, []string{first, "INSERT INTO devices (id) VALUES ('d_1')"}, "test")
	if err != nil {
		t.Fatalf("open after a failed migration: %v", err)
	}
	defer db.Close()
	var v, n int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil || v != 2 {
		t.Fatalf("schema version = %d, %v; want 2", v, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM devices").Scan(&n); err != nil || n != 1 {
		t.Fatalf("devices = %d, %v; the first migration's table or the second migration's row is missing", n, err)
	}
}

// A store cannot be opened where its file cannot be made, and the error says that it is the database.
func TestStoreWhereItsFileCannotBeMade(t *testing.T) {
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "file", "not-a-folder", "rifttd.db")); err == nil {
		t.Fatal("opened a store under a path that is not a folder")
	}
}

// Once the database is closed every method says so instead of answering with something that looks real.
func TestAClosedStoreReportsErrors(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	task := newTask("t_1")
	for name, call := range map[string]func() error{
		"create task":  func() error { _, err := s.CreateTask(ctx, task); return err },
		"update task":  func() error { _, err := s.UpdateTask(ctx, task); return err },
		"archive task": func() error { _, err := s.SetArchived(ctx, "t_1", true); return err },
		"read task":    func() error { _, err := s.Task(ctx, "t_1"); return err },
		"delete tasks": func() error { return s.DeleteAll(ctx) },
		"delete task":  func() error { return s.DeleteTask(ctx, "t_1", KeptDir{}) },
		"pin task":     func() error { _, err := s.SetPinned(ctx, "t_1", true); return err },
		"seen task":    func() error { _, err := s.SetSeen(ctx, "t_1", "", ""); return err },
		"fork init":    func() error { _, err := s.ForkInit(ctx, "t_1"); return err },
		"kept folders": func() error { _, err := s.KeptDirs(ctx); return err },
		"drop kept":    func() error { return s.DropKeptDir(ctx, "/x") },
		"list tasks":   func() error { _, err := s.Tasks(ctx); return err },
		"append event": func() error {
			_, err := s.AppendEvent(ctx, protocol.Event{TaskID: "t_1", Type: protocol.EventStatus})
			return err
		},
		"list events":          func() error { _, err := s.Events(ctx, "t_1", 0, 10); return err },
		"claim message":        func() error { _, err := s.ClaimClientMsg(ctx, "t_1", "m_1"); return err },
		"release message":      func() error { return s.ReleaseClientMsg(ctx, "t_1", "m_1") },
		"enqueue":              func() error { _, err := s.Enqueue(ctx, "t_1", "q_1", "hi"); return err },
		"note a stop":          func() error { return s.SetStop(ctx, "t_1", Stop{}) },
		"forget a stop":        func() error { return s.ClearStop(ctx, "t_1") },
		"list stops":           func() error { _, err := s.Stops(ctx); return err },
		"queue shown paused":   func() error { _, err := s.QueueShownPaused(ctx, "t_1"); return err },
		"list queue":           func() error { _, err := s.Queue(ctx, "t_1"); return err },
		"read queued":          func() error { _, err := s.Queued(ctx, "t_1", "q_1"); return err },
		"edit queued":          func() error { return s.EditQueued(ctx, "t_1", "q_1", "x") },
		"word to come":         func() error { _, err := s.WordToCome(ctx, "t_1"); return err },
		"rest elsewhere":       func() error { return s.AwayRests(ctx, "t_1") },
		"dequeue":              func() error { _, err := s.Dequeue(ctx, "t_1", "q_1"); return err },
		"add side question":    func() error { _, err := s.AddSideQuestion(ctx, "t_1", "sq_1", "在吗"); return err },
		"finish side question": func() error { return s.FinishSideQuestion(ctx, "sq_1", "在", "") },
		"fail side questions":  func() error { _, err := s.FailPendingSideQuestions(ctx, "结束了"); return err },
		"list side questions":  func() error { _, err := s.SideQuestions(ctx, "t_1"); return err },
		"create attachment":    func() error { _, err := s.CreateAttachment(ctx, AttachmentRecord{ID: "a_1"}); return err },
		"read attachment":      func() error { _, err := s.Attachment(ctx, "a_1"); return err },
		"assign attachments":   func() error { return s.AssignAttachments(ctx, []string{"a_1"}, "t_1") },
		"delete attachment":    func() error { return s.DeleteAttachment(ctx, "a_1") },
		"expired attachments":  func() error { _, err := s.ExpiredStagingAttachments(ctx, time.Now()); return err },
		"attachment referenced": func() error {
			_, err := s.AttachmentReferenced(ctx, "t_1", "a_1")
			return err
		},
		"search tasks": func() error { _, err := s.SearchTasks(ctx, "", "词", nil, 10); return err },
	} {
		if err := call(); err == nil {
			t.Errorf("%s on a closed store gave no error", name)
		}
	}
}

func TestAgentHomeSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rift.db")
	s := open(t, path)
	task := newTask("agy")
	task.Agent = protocol.AgentAntigravity
	if _, err := s.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	task.AgentHome = "/data/agents/agy"
	if _, err := s.UpdateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	s.Close()
	got, err := open(t, path).Task(ctx, "agy")
	if err != nil || got.AgentHome != "/data/agents/agy" {
		t.Fatalf("agent home %q, %v", got.AgentHome, err)
	}
}

func TestActiveAtMovesWithInputAndAnswersOnly(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	clock := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	made, err := s.CreateTask(ctx, newTask("a"))
	if err != nil || made.ActiveAt != made.CreatedAt {
		t.Fatalf("created %+v %v", made, err)
	}
	for _, c := range []struct {
		name  string
		ev    protocol.Event
		moves bool
	}{
		{"message", protocol.Event{Type: protocol.EventUserMessage}, true},
		{"started", protocol.Event{Type: protocol.EventStatus, Status: protocol.TaskRunning}, false},
		{"output", protocol.Event{Type: protocol.EventTextDelta}, false},
		{"tool", protocol.Event{Type: protocol.EventToolResult}, false},
		{"sub-agent done", protocol.Event{Type: protocol.EventTurnDone, ParentToolUseID: "x"}, false},
		{"asks", protocol.Event{Type: protocol.EventPermissionRequest}, false},
		{"allowed", protocol.Event{Type: protocol.EventPermissionResolved, Reason: protocol.ResolvedByUser}, false},
		{"question answered", protocol.Event{Type: protocol.EventPermissionResolved, Answers: map[string]any{"q": "a"}}, true},
		{"renamed", protocol.Event{Type: protocol.EventTitle}, false},
		{"turn done", protocol.Event{Type: protocol.EventTurnDone}, true},
		{"idle", protocol.Event{Type: protocol.EventStatus, Status: protocol.TaskIdle}, false},
		{"failed", protocol.Event{Type: protocol.EventStatus, Status: protocol.TaskError}, true},
		{"stopped", protocol.Event{Type: protocol.EventStatus, Status: protocol.TaskInterrupted}, true},
		{"queue emptied", protocol.Event{Type: protocol.EventQueue}, false},
	} {
		before, _ := s.Task(ctx, "a")
		clock = clock.Add(time.Minute)
		c.ev.TaskID = "a"
		ev, err := s.AppendEvent(ctx, c.ev)
		if err != nil {
			t.Fatal(err)
		}
		want := before.ActiveAt
		if c.moves {
			want = ev.TS
		}
		if got, _ := s.Task(ctx, "a"); got.ActiveAt != want || got.UpdatedAt != ev.TS {
			t.Errorf("%s: active_at %s, want %s", c.name, got.ActiveAt, want)
		}
	}

	// A queued message counts from when it was sent, and not again when another one is taken out.
	sent := clock.Add(time.Minute)
	for _, later := range []time.Duration{time.Minute, time.Hour} {
		clock = clock.Add(later)
		if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "a", Type: protocol.EventQueue,
			Queue: []protocol.QueuedMessage{{ID: "q", CreatedAt: sent.Format(time.RFC3339Nano)}}}); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Task(ctx, "a"); got.ActiveAt != sent.Format(time.RFC3339Nano) {
			t.Fatalf("queued: active_at %s, want %s", got.ActiveAt, sent)
		}
	}
	// Changing its settings leaves it where it is.
	before, _ := s.Task(ctx, "a")
	clock = clock.Add(time.Minute)
	if got, err := s.UpdateTask(ctx, before); err != nil || got.ActiveAt != before.ActiveAt {
		t.Fatalf("updated: %+v %v", got, err)
	}
}

// Tasks from before active_at get it from their events.
func TestActiveAtIsFilledInForOldTasks(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	db, err := OpenSQLite(ctx, path, migrations[:16], "riftd")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"talked", "silent"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO tasks (id, title, agent, workdir, permission_mode, status, agent_session_id, model, created_at, updated_at) VALUES (?,'t','claude-code','/a','ask','idle','s','','1','9')`, id); err != nil {
			t.Fatal(err)
		}
	}
	for i, data := range []string{
		`{"type":"user_message","ts":"2"}`, `{"type":"turn_done","ts":"3"}`,
		`{"type":"turn_done","ts":"4","parent_tool_use_id":"x"}`, `{"type":"title","ts":"5"}`,
	} {
		if _, err := db.ExecContext(ctx, `INSERT INTO events VALUES ('talked', ?, ?)`, i+1, data); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s := open(t, path)
	for id, want := range map[string]string{"talked": "3", "silent": "9"} {
		if got, err := s.Task(ctx, id); err != nil || got.ActiveAt != want {
			t.Errorf("%s: active_at %q %v, want %s", id, got.ActiveAt, err, want)
		}
	}
}

func TestSetTitleLeavesTheTimesAlone(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "a", Type: protocol.EventUserMessage, Text: "看下这个"}); err != nil {
		t.Fatal(err)
	}
	before, err := s.Task(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	got, err := s.SetTitle(ctx, "a", "修登录")
	want := before
	want.Title = "修登录"
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v %v\nwant %+v", got, err, want)
	}
	if _, err := s.SetTitle(ctx, "missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing task = %v", err)
	}
}

func TestRenamedAndTalk(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	for _, id := range []string{"a", "b"} {
		if _, err := s.CreateTask(ctx, newTask(id)); err != nil {
			t.Fatal(err)
		}
	}
	for _, typ := range []protocol.EventType{protocol.EventUserMessage, protocol.EventToolCall, protocol.EventTextDelta, protocol.EventAssistantText,
		protocol.EventTurnDone, protocol.EventRewound, protocol.EventStatus} {
		if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "a", Type: typ, Text: string(typ)}); err != nil {
			t.Fatal(err)
		}
	}
	if yes, err := s.Renamed(ctx, "a"); err != nil || yes {
		t.Fatalf("renamed before any rename: %v %v", yes, err)
	}
	if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: "a", Type: protocol.EventTitle, Text: "新名字"}); err != nil {
		t.Fatal(err)
	}
	if yes, err := s.Renamed(ctx, "a"); err != nil || !yes {
		t.Fatalf("renamed: %v %v", yes, err)
	}
	if yes, err := s.Renamed(ctx, "b"); err != nil || yes {
		t.Fatalf("another task renamed: %v %v", yes, err)
	}
	talk, err := s.Talk(ctx, "a")
	var got []string
	for _, ev := range talk {
		got = append(got, ev.Text)
	}
	if err != nil || strings.Join(got, " ") != "user_message assistant_text turn_done rewound" {
		t.Fatalf("talk = %v %v", got, err)
	}
}

func TestOpenKeepsToAFolderWithOddCharacters(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a#b?c%20d 中")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), filepath.Join(dir, "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat(filepath.Join(dir, "x.db")); err != nil {
		t.Fatalf("the database is not where it was asked for: %v", err)
	}
	if es, _ := os.ReadDir(root); len(es) != 1 {
		t.Fatalf("something was written beside the folder: %v", es)
	}
}

func TestCutOffIsKept(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, protocol.Task{ID: "t_1", Status: protocol.TaskRunning}); err != nil {
		t.Fatal(err)
	}
	task, _ := s.Task(ctx, "t_1")
	if task.CutOff != nil {
		t.Fatalf("a new task was cut off: %+v", task.CutOff)
	}
	want := protocol.CutOff{ID: "cut_1", Cause: protocol.CutSleep, At: "2026-12-28T00:00:00Z", Break: "b", HeldQueue: true}
	task.Status, task.CutOff = protocol.TaskInterrupted, &want
	task, err = s.UpdateTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	want.Later = true
	got, err := s.SetCutOff(ctx, "t_1", &want)
	if err != nil || got.CutOff == nil || *got.CutOff != want || got.UpdatedAt != task.UpdatedAt {
		t.Fatalf("%+v %v", got, err)
	}
	s.Close()
	if s, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if all, err := s.Tasks(ctx); err != nil || len(all) != 1 || all[0].CutOff == nil || *all[0].CutOff != want {
		t.Fatalf("read again: %+v %v", all, err)
	}
	if got, err := s.SetCutOff(ctx, "t_1", nil); err != nil || got.CutOff != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.SetCutOff(ctx, "t_2", nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

// Older versions left the database to whatever the system gives a new file.
func TestTheDatabaseIsItsUsersAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "riftd.db")
	modes := func(when string) {
		t.Helper()
		for _, p := range []string{path, path + "-wal", path + "-shm"} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
				t.Errorf("%s: %s: %v %v", when, filepath.Base(p), fi, err)
			}
		}
	}
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	modes("new")
	task, err := s.CreateTask(context.Background(), protocol.Task{ID: "t_1", Title: "留着"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Opened again beside the first, as its side files are gone once the last one closes.
	again, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	defer s.Close()
	modes("from before")
	if got, err := again.Tasks(context.Background()); err != nil || len(got) != 1 || got[0].Title != task.Title {
		t.Errorf("tasks %+v, %v", got, err)
	}
}

// What bosses said before their unread answers were counted counts as read.
func TestOldAnswersOfABossCountAsRead(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	at := slices.IndexFunc(migrations, func(m string) bool { return strings.Contains(m, "ADD COLUMN unread") })
	db, err := OpenSQLite(ctx, path, migrations[:at], "riftd")
	if err != nil {
		t.Fatal(err)
	}
	const then = "2026-12-28T01:02:03Z"
	for id, role := range map[string]string{"t_boss": "boss", "t_work": ""} {
		if _, err := db.ExecContext(ctx, `INSERT INTO tasks (id, title, agent, workdir, permission_mode, status, agent_session_id, model, created_at, updated_at, role)
			VALUES (?, 'x', 'claude-code', '/w', 'ask', 'idle', '', '', ?, ?, ?)`, id, then, then, role); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, want := range map[string]string{"t_boss": then, "t_work": ""} {
		if got, err := s.Task(ctx, id); err != nil || got.ReadTo != want || got.Unread != 0 {
			t.Errorf("%s: read to %q, %d unread, %v; want %q", id, got.ReadTo, got.Unread, err, want)
		}
	}
}

func TestAgentSpoke(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	for i, c := range []struct {
		ev   protocol.Event
		want bool
	}{
		{protocol.Event{Type: protocol.EventUserMessage, Text: "hi"}, false},
		{protocol.Event{Type: protocol.EventError, Text: "gone"}, false},
		{protocol.Event{Type: protocol.EventNotice, Text: "n"}, false},
		{protocol.Event{Type: protocol.EventTurnDone, IsError: true}, false},
		{protocol.Event{Type: protocol.EventTurnDone}, true},
		{protocol.Event{Type: protocol.EventAssistantText, Text: "hi"}, true},
		{protocol.Event{Type: protocol.EventToolCall, Tool: "Bash"}, true},
	} {
		id := fmt.Sprint("t", i)
		if _, err := s.CreateTask(ctx, newTask(id)); err != nil {
			t.Fatal(err)
		}
		c.ev.TaskID = id
		if _, err := s.AppendEvent(ctx, c.ev); err != nil {
			t.Fatal(err)
		}
		if got, err := s.AgentSpoke(ctx, id); err != nil || got != c.want {
			t.Errorf("%s is_error=%v: %v %v, want %v", c.ev.Type, c.ev.IsError, got, err, c.want)
		}
	}
}
