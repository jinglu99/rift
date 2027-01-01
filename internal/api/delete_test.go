package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/tasks"
	"rift/internal/terminal"
)

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"commit", "-qm", "first", "--allow-empty"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func TestDeleteTaskEndpoint(t *testing.T) {
	e := setup(t)
	done := e.create(t, "hi", "d1")
	e.wait(t, done.ID, protocol.TaskIdle)
	busy := e.create(t, "[[slow]]", "d2")
	e.wait(t, busy.ID, protocol.TaskRunning)
	waiting := e.create(t, "[[bash ls]]", "d3")
	e.wait(t, waiting.ID, protocol.TaskWaiting)
	background := e.create(t, "[[longtask bash 20000 bg]]", "d4")
	e.wait(t, background.ID, protocol.TaskIdle)

	for _, c := range []struct {
		name, path string
		code       int
		text       string
		ec         protocol.ErrorCode
	}{
		{"unknown task", "/v1/tasks/t_nope", 404, "任务不存在", ""},
		{"running", "/v1/tasks/" + busy.ID, 409, "正在运行", ""},
		{"waiting", "/v1/tasks/" + waiting.ID + "?stop_background=1", 409, "等你处理", ""},
		{"work in the background", "/v1/tasks/" + background.ID, 409, "后台", protocol.ErrorBackgroundRunning},
	} {
		var er protocol.ErrorResponse
		if code := e.do(t, "DELETE", c.path, nil, &er); code != c.code || !strings.Contains(er.Error, c.text) || er.Code != c.ec {
			t.Errorf("%s: %d %+v, want %d %q", c.name, code, er, c.code, c.ec)
		}
	}
	for _, path := range []string{"/v1/tasks/" + done.ID, "/v1/tasks/" + background.ID + "?stop_background=1"} {
		var got map[string]any
		if code := e.do(t, "DELETE", path, nil, &got); code != 200 || len(got) != 0 {
			t.Errorf("delete %s: %d %v, want nothing to say about folders", path, code, got)
		}
		if code := e.do(t, "DELETE", path, nil, nil); code != 404 {
			t.Errorf("delete %s again: %d", path, code)
		}
	}
	var left []protocol.Task
	e.do(t, "GET", "/v1/tasks", nil, &left)
	want := []string{busy.ID, waiting.ID}
	slices.Sort(want)
	if got := ids(left); !slices.Equal(got, want) {
		t.Errorf("tasks left: %v, want %v", got, want)
	}
}

func TestDeleteTaskWithItsWorktree(t *testing.T) {
	e := setup(t)
	gitInit(t, e.workdir)
	create := func(branch string) protocol.Task {
		var task protocol.Task
		if code := e.do(t, "POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: branch, Worktree: &protocol.NewWorktree{Branch: branch}}, &task); code != 200 {
			t.Fatalf("create: %d", code)
		}
		e.wait(t, task.ID, protocol.TaskIdle)
		if err := os.WriteFile(filepath.Join(task.Workdir, "new.txt"), []byte("没提交"), 0o600); err != nil {
			t.Fatal(err)
		}
		return task
	}
	for i, c := range []struct {
		query string
		want  *protocol.FolderOutcome
		stays bool
	}{
		{"", nil, true},
		{"?keep_dirty=1", nil, true},
		{"?delete_worktree=1&keep_dirty=1", &protocol.FolderOutcome{State: protocol.FolderKept, Reason: "里面有没提交的改动"}, true},
		{"?delete_worktree=1", &protocol.FolderOutcome{State: protocol.FolderDeleted}, false},
	} {
		task := create(fmt.Sprintf("rift/t%d", i))
		var got protocol.DeleteTaskResponse
		if code := e.do(t, "DELETE", "/v1/tasks/"+task.ID+c.query, nil, &got); code != 200 {
			t.Fatalf("%s: %d", c.query, code)
		}
		if (got.Worktree == nil) != (c.want == nil) || got.Worktree != nil && *got.Worktree != *c.want {
			t.Errorf("%q: worktree %+v, want %+v", c.query, got.Worktree, c.want)
		}
		if _, err := os.Stat(task.Workdir); (err == nil) != c.stays {
			t.Errorf("%q: folder there: %v", c.query, err == nil)
		}
	}
}

func TestPinEndpoint(t *testing.T) {
	e := setup(t)
	task := e.create(t, "hi", "p1")
	e.wait(t, task.ID, protocol.TaskIdle)
	var got protocol.Task
	if code := e.do(t, "PUT", "/v1/tasks/"+task.ID+"/pinned", protocol.SetPinnedRequest{Pinned: true}, &got); code != 200 || got.PinnedAt == "" {
		t.Fatalf("pin: %d %+v", code, got)
	}
	got = protocol.Task{}
	if code := e.do(t, "PUT", "/v1/tasks/"+task.ID+"/pinned", protocol.SetPinnedRequest{}, &got); code != 200 || got.ID != task.ID || got.PinnedAt != "" {
		t.Fatalf("unpin: %d %+v", code, got)
	}
	if code := e.do(t, "PUT", "/v1/tasks/"+task.ID+"/pinned", `{"pinned":"yes"}`, nil); code != 400 {
		t.Errorf("bad request: %d", code)
	}
	if code := e.do(t, "PUT", "/v1/tasks/t_nope/pinned", protocol.SetPinnedRequest{Pinned: true}, nil); code != 404 {
		t.Errorf("unknown task: %d", code)
	}
}

// The owner may delete anybody's task on their device, someone it is shared with only their own, and nobody but the
// owner a worktree. Only whoever made a task pins it.
func TestSharedUserDeletesAndPinsOnlyTheirOwn(t *testing.T) {
	r := newSharedRig(t)
	create := func(as, dir, cid string) string {
		task, code := r.create(t, as, dir, "hi", cid)
		if code != 200 {
			t.Fatalf("create as %s: %d", as, code)
		}
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			var got protocol.Task
			r.do(t, "owner", "GET", "/v1/tasks/"+task.ID, nil, &got)
			if got.Status == protocol.TaskIdle {
				return task.ID
			}
			if time.Now().After(deadline) {
				t.Fatalf("status %s", got.Status)
			}
		}
	}
	mine, amys, hers := create("owner", r.workdir, "o1"), create("amy", r.share, "a1"), create("amy", r.share, "a2")
	pin := protocol.SetPinnedRequest{Pinned: true}
	seen := protocol.SetSeenRequest{SeenAt: "2026-12-24T08:00:00Z"}
	for _, c := range []struct {
		name, as, method, path string
		body                   any
		code                   int
	}{
		{"nobody deletes", "blank", "DELETE", "/v1/tasks/" + mine, nil, 403},
		{"amy deletes the owner's", "amy", "DELETE", "/v1/tasks/" + mine, nil, 404},
		{"amy pins the owner's", "amy", "PUT", "/v1/tasks/" + mine + "/pinned", pin, 404},
		{"the owner pins amy's", "owner", "PUT", "/v1/tasks/" + amys + "/pinned", pin, 403},
		{"amy looks at the owner's", "amy", "PUT", "/v1/tasks/" + mine + "/seen", seen, 404},
		{"the owner looks at amy's", "owner", "PUT", "/v1/tasks/" + amys + "/seen", seen, 403},
		{"amy looks at her own", "amy", "PUT", "/v1/tasks/" + amys + "/seen", seen, 200},
		{"no time", "amy", "PUT", "/v1/tasks/" + amys + "/seen", protocol.SetSeenRequest{SeenAt: "x"}, 400},
		{"nobody looks", "blank", "PUT", "/v1/tasks/" + mine + "/seen", seen, 403},
		{"amy deletes a worktree", "amy", "DELETE", "/v1/tasks/" + amys + "?delete_worktree=1", nil, 403},
		{"amy pins her own", "amy", "PUT", "/v1/tasks/" + amys + "/pinned", pin, 200},
		{"amy deletes her own", "amy", "DELETE", "/v1/tasks/" + amys, nil, 200},
		{"the owner deletes amy's", "owner", "DELETE", "/v1/tasks/" + hers, nil, 200},
		{"the owner pins their own", "owner", "PUT", "/v1/tasks/" + mine + "/pinned", pin, 200},
	} {
		if code := r.do(t, c.as, c.method, c.path, c.body, nil); code != c.code {
			t.Errorf("%s: %d, want %d", c.name, code, c.code)
		}
	}
	var left []protocol.Task
	r.do(t, "owner", "GET", "/v1/tasks", nil, &left)
	if got := ids(left); !slices.Equal(got, []string{mine}) {
		t.Errorf("tasks left: %v", got)
	}
}

// follow opens the event stream as `as` and hands over its frames.
func (r *sharedRig) follow(t *testing.T, as, query string) <-chan sseItem {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", r.srv.URL+"/v1/events"+query, nil)
	req.Header.Set("X-Test-As", as)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	items := make(chan sseItem, 1024)
	go readSSE(t, resp.Body, items)
	return items
}

// until collects frames up to and including the first one that satisfies stop.
func until(t *testing.T, items <-chan sseItem, what string, stop func(sseItem) bool) []sseItem {
	t.Helper()
	var got []sseItem
	timeout := time.After(10 * time.Second)
	for {
		select {
		case it, ok := <-items:
			if !ok {
				t.Fatalf("the stream ended before %s; got %+v", what, got)
			}
			got = append(got, it)
			if stop(it) {
				return got
			}
		case <-timeout:
			t.Fatalf("no %s; got %+v", what, got)
		}
	}
}

func named(name string) func(sseItem) bool { return func(it sseItem) bool { return it.name == name } }

// Whoever could see a task hears that it was deleted, and nobody else; synced marks the end of the snapshots, so a
// client that was away knows which of its tasks are gone.
func TestEventStreamTellsOfDeletions(t *testing.T) {
	r := newSharedRig(t)
	mine, code := r.create(t, "owner", r.workdir, "主人的", "o1")
	amys, code2 := r.create(t, "amy", r.share, "她的", "a1")
	if code != 200 || code2 != 200 {
		t.Fatalf("create: %d %d", code, code2)
	}
	owner, amy := r.follow(t, "owner", "?since="+mine.ID+":0"), r.follow(t, "amy", "")
	first := until(t, owner, "synced", named("synced"))
	var snaps []string
	for _, it := range first[:len(first)-1] {
		if it.name != "task" {
			t.Errorf("%q came before synced", it.name)
		}
		var task protocol.Task
		_ = json.Unmarshal([]byte(it.data), &task)
		snaps = append(snaps, task.ID)
	}
	slices.Sort(snaps)
	want := []string{mine.ID, amys.ID}
	slices.Sort(want)
	if !slices.Equal(snaps, want) || first[len(first)-1].data != "{}" {
		t.Errorf("snapshots before synced: %v, want %v; synced carries %q", snaps, want, first[len(first)-1].data)
	}
	until(t, owner, "the history asked for", named("event"))
	if got := until(t, amy, "synced", named("synced")); len(got) != 2 {
		t.Errorf("amy got %d frames up to synced, want her one task and synced", len(got))
	}

	for _, d := range []struct{ as, id string }{{"owner", mine.ID}, {"amy", amys.ID}} {
		for deadline := time.Now().Add(10 * time.Second); r.do(t, d.as, "DELETE", "/v1/tasks/"+d.id, nil, nil) != 200; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s could not delete %s", d.as, d.id)
			}
		}
	}
	removed := func(items []sseItem) []string {
		var ids []string
		for _, it := range items {
			if it.name == "removed" {
				var got protocol.TaskRemoved
				if err := json.Unmarshal([]byte(it.data), &got); err != nil {
					t.Error(err)
				}
				ids = append(ids, got.ID)
			}
		}
		return ids
	}
	last := func(it sseItem) bool { return it.name == "removed" && strings.Contains(it.data, amys.ID) }
	if got := removed(until(t, owner, "amy's deletion", last)); !slices.Equal(got, []string{mine.ID, amys.ID}) {
		t.Errorf("the owner heard of %v", got)
	}
	if got := removed(until(t, amy, "her own deletion", last)); !slices.Equal(got, []string{amys.ID}) {
		t.Errorf("amy heard of %v, want only her own task", got)
	}
}

// deletingWriter deletes a task once the snapshots are out, right before its history would be replayed.
type deletingWriter struct {
	*httptest.ResponseRecorder
	once   bool
	delete func()
}

func (w *deletingWriter) Flush() {
	if !w.once {
		w.once = true
		w.delete()
	}
}

func TestEventStreamOutlivesATaskDeletedDuringReplay(t *testing.T) {
	h, m, workdir, _ := streamRig(t, 50*time.Millisecond)
	ctx := context.Background()
	var ids []string
	for _, cid := range []string{"c1", "c2"} {
		task, err := m.Create(ctx, protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: cid})
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if got, err := m.Task(ctx, task.ID); err != nil || got.Status == protocol.TaskIdle {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("never idle")
			}
		}
		ids = append(ids, task.ID)
	}
	// Snapshots and replays go newest first, so the deleted task's turn comes before the other's.
	kept, doomed := ids[0], ids[1]
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	w := &deletingWriter{ResponseRecorder: httptest.NewRecorder(), delete: func() {
		if _, err := m.Delete(ctx, doomed, tasks.DeleteOptions{}); err != nil {
			t.Error(err)
		}
		// Only now: on a busy machine the process of the deleted task takes longer to end than the stream is watched.
		time.AfterFunc(400*time.Millisecond, cancel)
	}}
	h.ServeHTTP(w, asOwner(httptest.NewRequest("GET", "/v1/events?since="+kept+":0,"+doomed+":0", nil).WithContext(sctx)))
	got := w.Body.String()
	if !strings.Contains(got, `"task_id":"`+kept+`"`) || strings.Contains(got, `"task_id":"`+doomed+`"`) {
		t.Errorf("want only the other task's history:\n%s", got)
	}
	if !strings.Contains(got, "event: removed\ndata: {\"id\":\""+doomed+"\"}\n\n") {
		t.Errorf("no word of the deletion:\n%s", got)
	}
}

func TestTerminalEndsWhenTaskIsDeleted(t *testing.T) {
	r := newTermRig(t, terminal.Options{})
	srv := r.server(t, local)
	id := r.task(t)
	w, _, err := dialTerm(t, srv.URL+"/v1/tasks/"+id+"/terminal", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.send(t, "echo SH=$$\n")
	sh, _ := strconv.Atoi(w.until(t, `SH=(\d+)`)[1])
	deadline := time.Now().Add(15 * time.Second)
	for {
		req, _ := http.NewRequest("DELETE", srv.URL+"/v1/tasks/"+id, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("delete: %d", resp.StatusCode)
		}
		time.Sleep(50 * time.Millisecond)
	}
	waitGone(t, sh)
}
