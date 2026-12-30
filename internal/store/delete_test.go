package store

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// taskTables lists every table with a task_id column, so one added later is checked without touching the test.
func taskTables(t *testing.T, s *Store) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT m.name FROM sqlite_master m JOIN pragma_table_info(m.name) c ON c.name = 'task_id' WHERE m.type = 'table' ORDER BY m.name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		out = append(out, name)
	}
	return out
}

func rowsOf(t *testing.T, s *Store, id string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, table := range taskTables(t, s) {
		var n int
		if err := s.db.QueryRow(`SELECT count(*) FROM `+table+` WHERE task_id=?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		out[table] = n
	}
	return out
}

// fill gives task id one row in every table that keeps something about a task, all of it containing word.
func fill(t *testing.T, s *Store, id, word string) {
	t.Helper()
	ctx := context.Background()
	task := newTask(id)
	task.Title = "标题 " + word
	if _, err := s.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []protocol.Event{user("问 " + word), say("答 " + word), {Type: protocol.EventToolResult, Text: "输出 " + word}} {
		ev.TaskID = id
		if _, err := s.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ClaimClientMsg(ctx, id, "m_"+id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enqueue(ctx, id, "q_"+id, "排队 "+word); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSideQuestion(ctx, id, "sq_"+id, "旁问 "+word); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSideQuestion(ctx, "sq_"+id, "旁答 "+word, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetCard(ctx, id, protocol.TaskCard{Doing: "在做 " + word}); err != nil {
		t.Fatal(err)
	}
	// Two rounds: a report settles what is owed, and both tables must hold something.
	for range 2 {
		if err := s.SetOwed(ctx, id); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.Report(ctx, id, false, Copy{ParentID: id, From: protocol.MessageFrom{TaskID: id, Kind: protocol.MessageDone}, Text: "报告 " + word}); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if err := s.SetOwed(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStop(ctx, id, Stop{ByTask: id, Title: "停下 " + word}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutAway(ctx, Away{TaskID: id, ParentID: id, DeviceID: "d", Title: "别处 " + word}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutAsk(ctx, Ask{ID: "ask_" + id, Out: true, Category: "work", Other: "personal", TaskID: id, Title: "阿满 " + word, Open: true}, "", protocol.MessageFrom{}, ""); err != nil {
		t.Fatal(err)
	}
	for _, st := range []protocol.TodoState{protocol.TodoDoing, protocol.TodoDone} {
		if _, err := s.AddTodo(ctx, protocol.Todo{ID: "todo_" + string(st) + id, Title: "一件事", State: st, TaskID: id, Result: "改好了"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateAttachment(ctx, AttachmentRecord{TaskID: id, DiskName: "d",
		AttachmentRef: protocol.AttachmentRef{ID: "a_" + id, Name: word + ".txt", MIME: "text/plain", Size: 1, Kind: protocol.AttachmentFile}}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteTaskLeavesNothingOfItBehind(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	// A character nothing else uses: it would also show up in what the search index keeps of the text.
	fill(t, s, "gone", "龘靐齉")
	fill(t, s, "stay", "留下来")
	for table, n := range rowsOf(t, s, "gone") {
		if n == 0 {
			t.Fatalf("the test puts nothing into %s, so it could not tell whether deleting a task empties it", table)
		}
	}
	before := rowsOf(t, s, "stay")

	if err := s.DeleteTask(ctx, "gone", KeptDir{}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Task(ctx, "gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("read a deleted task: %v", err)
	}
	for table, n := range rowsOf(t, s, "gone") {
		if n != 0 {
			t.Errorf("%s still has %d rows of the deleted task", table, n)
		}
	}
	if after := rowsOf(t, s, "stay"); !reflect.DeepEqual(after, before) {
		t.Errorf("the other task's rows changed from %v to %v", before, after)
	}
	if hits, err := s.SearchTasks(ctx, "", "龘靐齉", nil, 10); err != nil || len(hits) != 0 {
		t.Errorf("search still finds the deleted text: %v %v", ids(hits), err)
	}
	if hits, err := s.SearchTasks(ctx, "", "留下来", nil, 10); err != nil || !slices.Equal(ids(hits), []string{"stay"}) {
		t.Errorf("search for the other task: %v %v", ids(hits), err)
	}
	// What it was doing is to be done again; what it had done stays done.
	for id, want := range map[string][2]string{"todo_doinggone": {"next", ""}, "todo_donegone": {"done", "改好了"}} {
		if x, err := s.Todo(ctx, id); err != nil || string(x.State) != want[0] || x.Result != want[1] || x.TaskID != "" {
			t.Errorf("%+v %v", x, err)
		}
	}
	// Deleted means gone from the disk too, not only from what queries return.
	if in := onDisk(t, path, "龘"); len(in) != 0 {
		t.Errorf("text of the deleted task is still in %v", in)
	}
	if in := onDisk(t, path, "留下来"); !slices.Contains(in, "riftd.db") {
		t.Errorf("the other task's text is only in %v, so looking for text in the files proves nothing", in)
	}
}

// onDisk lists the database's files that contain text.
func onDisk(t *testing.T, path, text string) []string {
	t.Helper()
	var in []string
	for _, name := range []string{path, path + "-wal"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(text)) {
			in = append(in, filepath.Base(name))
		}
	}
	return in
}

// Switching to another account starts empty, and what is written after that can be searched and deleted for good again.
func TestDeleteAllStartsOver(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	fill(t, s, "a", "上个账号")
	fill(t, s, "b", "上个账号")
	if err := s.DeleteAll(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		for table, n := range rowsOf(t, s, id) {
			if n != 0 {
				t.Errorf("%s still has %d rows of task %s", table, n, id)
			}
		}
	}
	if hits, err := s.SearchTasks(ctx, "", "上个账号", nil, 10); err != nil || len(hits) != 0 {
		t.Errorf("search still finds the text of the last account: %v %v", ids(hits), err)
	}

	fill(t, s, "new", "龘靐齉")
	if hits, err := s.SearchTasks(ctx, "", "龘靐齉", nil, 10); err != nil || !slices.Equal(ids(hits), []string{"new"}) {
		t.Errorf("search for the new task: %v %v", ids(hits), err)
	}
	if err := s.DeleteTask(ctx, "new", KeptDir{}); err != nil {
		t.Fatal(err)
	}
	if in := onDisk(t, path, "龘"); len(in) != 0 {
		t.Errorf("text of a task deleted since is still in %v", in)
	}
}

func TestDeleteTaskThatIsNotThere(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if err := s.DeleteTask(ctx, "nope", KeptDir{Path: "/chats/x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete an unknown task: %v", err)
	}
	if dirs, err := s.KeptDirs(ctx); err != nil || len(dirs) != 0 {
		t.Fatalf("a failed delete kept %v, %v", dirs, err)
	}
}

func TestKeptDirs(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	for _, id := range []string{"first", "fork", "tree"} {
		if _, err := s.CreateTask(ctx, newTask(id)); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []struct {
		id   string
		keep KeptDir
	}{
		{"first", KeptDir{Path: "/chats/a", Maker: "first"}},
		// The fork does not know who made the folder; that must not wipe out what is known.
		{"fork", KeptDir{Path: "/chats/a"}},
		{"tree", KeptDir{Path: "/trees/b"}},
	} {
		if err := s.DeleteTask(ctx, d.id, d.keep); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s = open(t, path)
	got, err := s.KeptDirs(ctx)
	if want := []KeptDir{{Path: "/chats/a", Maker: "first"}, {Path: "/trees/b"}}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("kept %v %v, want %v", got, err, want)
	}
	if err := s.DropKeptDir(ctx, "/chats/a"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.KeptDirs(ctx); err != nil || !slices.Equal(got, []KeptDir{{Path: "/trees/b"}}) {
		t.Fatalf("after dropping one: %v %v", got, err)
	}
	if in := onDisk(t, path, "/chats/a"); len(in) != 0 {
		t.Errorf("the folder that is gone is still named in %v", in)
	}
}

// Whether a fork runs the init script before its first message is read off its source; once that is deleted, only
// what the store wrote down can tell.
func TestDeletingTheSourceRemembersWhichForksRunTheInitScript(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	src := newTask("src")
	src.Workdir, src.WorktreeOf = "/trees/src", "/w"
	add := func(id, from, workdir string) {
		t.Helper()
		f := newTask(id)
		f.ForkedFromTaskID, f.Workdir, f.WorktreeOf = from, workdir, "/w"
		if _, err := s.CreateTask(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateTask(ctx, src); err != nil {
		t.Fatal(err)
	}
	add("own-worktree", "src", "/trees/new")
	add("same-worktree", "src", "/trees/src")
	add("of-another-task", "other", "/trees/other")
	if err := s.DeleteTask(ctx, "src", KeptDir{}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"own-worktree": true, "same-worktree": false, "of-another-task": false} {
		if got, err := s.ForkInit(ctx, id); err != nil || got != want {
			t.Errorf("ForkInit(%s) = %v %v, want %v", id, got, err, want)
		}
	}
}

// An upload can finish after its task was deleted; it must not come back as a row nothing will ever clean up.
func TestAttachmentOfADeletedTaskIsRefused(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	if _, err := s.CreateTask(ctx, newTask("a")); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTask(ctx, "a", KeptDir{}); err != nil {
		t.Fatal(err)
	}
	rec := AttachmentRecord{AttachmentRef: protocol.AttachmentRef{ID: "a_1", Name: "n", MIME: "text/plain", Kind: protocol.AttachmentFile}, TaskID: "a", DiskName: "d"}
	if _, err := s.CreateAttachment(ctx, rec); !errors.Is(err, ErrNotFound) {
		t.Fatalf("attachment of a deleted task: %v", err)
	}
	if _, err := s.Attachment(ctx, "a_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("its record: %v", err)
	}
	rec.TaskID = ""
	if _, err := s.CreateAttachment(ctx, rec); err != nil {
		t.Fatalf("a staged upload has no task yet: %v", err)
	}
}

func TestSetPinned(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s := open(t, path)
	made, err := s.CreateTask(ctx, newTask("a"))
	if err != nil || made.PinnedAt != "" {
		t.Fatalf("new task %+v %v", made, err)
	}
	pinned, err := s.SetPinned(ctx, "a", true)
	if err != nil || pinned.PinnedAt == "" || pinned.UpdatedAt != made.UpdatedAt {
		t.Fatalf("pinned %+v %v; want a pin time and updated_at %s", pinned, err, made.UpdatedAt)
	}
	// Everything else that changes a task leaves the pin where it is.
	if got, err := s.SetArchived(ctx, "a", true); err != nil || got.PinnedAt != pinned.PinnedAt {
		t.Fatalf("archived %+v %v", got, err)
	}
	if got, err := s.UpdateTask(ctx, newTask("a")); err != nil || got.PinnedAt != pinned.PinnedAt {
		t.Fatalf("updated %+v %v", got, err)
	}
	s.Close()
	s = open(t, path)
	if got, err := s.Task(ctx, "a"); err != nil || got.PinnedAt != pinned.PinnedAt {
		t.Fatalf("after reopening %+v %v", got, err)
	}
	if got, err := s.SetPinned(ctx, "a", false); err != nil || got.PinnedAt != "" {
		t.Fatalf("unpinned %+v %v", got, err)
	}
	if _, err := s.SetPinned(ctx, "nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pin an unknown task: %v", err)
	}
}

// Another account is taking over: nothing of the last one's conversations may be left in any of the files.
func TestDeleteAllLeavesTheDisk(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	task, err := s.CreateTask(ctx, protocol.Task{ID: "t_1", Title: "title-to-forget", Agent: protocol.AgentClaudeCode, Workdir: "/x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendEvent(ctx, protocol.Event{TaskID: task.ID, Type: protocol.EventUserMessage, Text: "words-to-forget"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAll(ctx); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(path + "*")
	for _, f := range files {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), "to-forget") {
			t.Errorf("%s still has it", filepath.Base(f))
		}
	}
}
