package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/account"
	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

var fakeBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakeclaude")
	if err != nil {
		panic(err)
	}
	fakeBin = filepath.Join(dir, "claude")
	if out, err := exec.Command("go", "build", "-o", fakeBin, "rift/test/fake-agents/fakeclaude").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("build fakeclaude: %v\n%s", err, out))
	}
	// macOS checks a new executable on its first run, which under a busy make check can outlast the
	// 10s limit for listing commands; pay for it here, outside any test.
	if out, err := exec.Command(fakeBin, "--version").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("run fakeclaude: %v\n%s", err, out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestInfoReturnsDeviceInfo(t *testing.T) {
	h := Handler(func(*http.Request) protocol.Info {
		return protocol.Info{Name: "gpu-box", Protocol: protocol.Version}
	}, Services{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/info", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got protocol.Info
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "gpu-box" || got.Protocol != protocol.Version {
		t.Fatalf("got %+v", got)
	}
}

func TestInfoRejectsOtherMethods(t *testing.T) {
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/info", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

type env struct {
	srv     *httptest.Server
	workdir string
	st      *store.Store
}

func setup(t *testing.T) *env {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	workdir := filepath.Join(home, "proj")
	os.Mkdir(workdir, 0o700)
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(workdir); err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home,
		WorktreeRoot: filepath.Join(home, "Rift", "worktrees")})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} },
		Services{Tasks: m, Workdirs: wd, Heartbeat: 50 * time.Millisecond})))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close(); m.Close(); st.Close() })
	return &env{srv: srv, workdir: workdir, st: st}
}

// do sends body (marshalled unless it is already a string) and decodes the reply into out.
func (e *env) do(t *testing.T, method, path string, body, out any) int {
	t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		r = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, r)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func (e *env) create(t *testing.T, prompt, cid string) protocol.Task {
	t.Helper()
	var task protocol.Task
	if code := e.do(t, "POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: cid}, &task); code != http.StatusOK {
		t.Fatalf("create: %d", code)
	}
	return task
}

func (e *env) wait(t *testing.T, id string, want protocol.TaskStatus) protocol.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var task protocol.Task
		e.do(t, "GET", "/v1/tasks/"+id, nil, &task)
		if task.Status == want {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %s, want %s", task.Status, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAnsweringQuestions(t *testing.T) {
	e := setup(t)
	task := e.create(t, "[[ask]]", "c1")
	e.wait(t, task.ID, protocol.TaskWaiting)
	var evs []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &evs)
	var rid string
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionRequest {
			rid = ev.RequestID
		}
	}
	perm := "/v1/tasks/" + task.ID + "/permissions/" + rid
	for _, tc := range []struct {
		name    string
		answers map[string]any
		want    int
	}{
		{"approve without answers", nil, 400},
		{"unknown question", map[string]any{"用哪种数据库？": "SQLite", "要哪些功能？": "登录", "别的？": "x"}, 400},
		{"list for single choice", map[string]any{"用哪种数据库？": []any{"SQLite", "Postgres"}, "要哪些功能？": "登录"}, 400},
		{"too long", map[string]any{"用哪种数据库？": strings.Repeat("x", 2001), "要哪些功能？": "登录"}, 400},
		{"answered", map[string]any{"用哪种数据库？": "SQLite", "要哪些功能？": []any{"登录", "搜索"}}, 200},
	} {
		var got map[string]any
		if code := e.do(t, "POST", perm, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, Answers: tc.answers}, &got); code != tc.want {
			t.Fatalf("%s: status %d, want %d (%v)", tc.name, code, tc.want, got)
		}
	}
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestTaskEndpoints(t *testing.T) {
	e := setup(t)
	task := e.create(t, "[[bash go test ./...]]", "c1")
	e.wait(t, task.ID, protocol.TaskWaiting)
	var evs []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &evs)
	var rid string
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionRequest {
			rid = ev.RequestID
		}
	}
	perm := "/v1/tasks/" + task.ID + "/permissions/" + rid

	cases := []struct {
		name, method, path string
		body               any
		want               int
		errText            string
	}{
		{"message while waiting", "POST", "/v1/tasks/" + task.ID + "/messages", protocol.SendMessageRequest{Text: "hi", ClientMsgID: "m1"}, 409, "等待审批"},
		{"unknown task", "GET", "/v1/tasks/t_nope", nil, 404, "任务不存在"},
		{"events of unknown task", "GET", "/v1/tasks/t_nope/events", nil, 404, "任务不存在"},
		{"bad since", "GET", "/v1/tasks/" + task.ID + "/events?since=-1", nil, 400, "since"},
		{"bad json", "POST", "/v1/tasks", "{", 400, "请求格式"},
		{"workdir outside allowlist", "POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: "/etc", Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "x", ClientMsgID: "c2"}, 400, "/etc"},
		{"bad decision", "POST", perm, protocol.PermissionDecisionRequest{Decision: "maybe"}, 400, "decision"},
		{"unknown request", "POST", "/v1/tasks/" + task.ID + "/permissions/nope", protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, 404, ""},
		{"bad mode", "PUT", "/v1/tasks/" + task.ID + "/permission_mode", protocol.SetPermissionModeRequest{PermissionMode: "yolo"}, 400, "档位"},
		{"empty title", "PUT", "/v1/tasks/" + task.ID + "/title", protocol.SetTitleRequest{Title: "  "}, 400, "不能为空"},
		{"title of unknown task", "PUT", "/v1/tasks/t_nope/title", protocol.SetTitleRequest{Title: "x"}, 404, "任务不存在"},
		{"archive while waiting", "POST", "/v1/tasks/" + task.ID + "/archive", nil, 409, "等你处理"},
		{"archive unknown task", "POST", "/v1/tasks/t_nope/archive", nil, 404, "任务不存在"},
		{"unarchive unknown task", "POST", "/v1/tasks/t_nope/unarchive", nil, 404, "任务不存在"},
		{"archive project without a path", "POST", "/v1/tasks/archive", protocol.ArchiveTasksRequest{}, 400, "项目路径"},
		{"plan of unknown task", "POST", "/v1/tasks/t_nope/plan", protocol.SetPlanModeRequest{Plan: true}, 404, "任务不存在"},
		{"plan bad json", "POST", "/v1/tasks/" + task.ID + "/plan", "{", 400, "请求格式"},
		{"relative workdir", "POST", "/v1/workdirs", protocol.WorkdirRequest{Path: "proj"}, 400, ""},
		{"answers on a command", "POST", perm, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, Answers: map[string]any{"q": "a"}}, 400, "回答"},
		{"approve", "POST", perm, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, 200, ""},
		{"approve again", "POST", perm, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}, 409, "已经处理过"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			if code := e.do(t, tc.method, tc.path, tc.body, &got); code != tc.want {
				t.Fatalf("status %d, want %d (%v)", code, tc.want, got)
			}
			if msg, _ := got["error"].(string); !strings.Contains(msg, tc.errText) {
				t.Fatalf("error %q, want it to mention %q", msg, tc.errText)
			}
		})
	}
	var conflict protocol.PermissionDecisionResponse
	e.do(t, "POST", perm, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}, &conflict)
	if conflict.Decision != protocol.DecisionAllow || conflict.Reason != protocol.ResolvedByUser {
		t.Fatalf("409 body %+v", conflict)
	}

	e.wait(t, task.ID, protocol.TaskIdle)
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/interrupt", nil, nil); code != 409 {
		t.Fatalf("interrupt idle: %d", code)
	}
	for range 2 {
		if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "again", ClientMsgID: "dup"}, nil); code != 202 {
			t.Fatalf("message: %d", code)
		}
	}
	// A turn that starts while plan mode is on asks to leave it and waits; the modes below are switched on an idle task.
	e.wait(t, task.ID, protocol.TaskIdle)
	var updated protocol.Task
	if code := e.do(t, "PUT", "/v1/tasks/"+task.ID+"/permission_mode", protocol.SetPermissionModeRequest{PermissionMode: protocol.PermissionAuto}, &updated); code != 200 || updated.PermissionMode != protocol.PermissionAuto {
		t.Fatalf("mode: %d %+v", code, updated)
	}
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/plan", protocol.SetPlanModeRequest{Plan: true}, &updated); code != 200 || !updated.PlanMode {
		t.Fatalf("plan: %d %+v", code, updated)
	}
	var off protocol.Task
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/plan", protocol.SetPlanModeRequest{Plan: false}, &off); code != 200 || off.PlanMode || off.ID != task.ID {
		t.Fatalf("plan off: %d %+v", code, off)
	}
	if code := e.do(t, "PUT", "/v1/tasks/"+task.ID+"/title", protocol.SetTitleRequest{Title: " 新名字 "}, &updated); code != 200 || updated.Title != "新名字" {
		t.Fatalf("title: %d %+v", code, updated)
	}
	var list []protocol.Task
	e.do(t, "GET", "/v1/tasks", nil, &list)
	if len(list) != 1 || list[0].ID != task.ID || list[0].Title != "新名字" {
		t.Fatalf("list %+v", list)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/archive", nil, &updated); code != 200 || !updated.Archived {
		t.Fatalf("archive: %d %+v", code, updated)
	}
	e.do(t, "GET", "/v1/tasks", nil, &list)
	if len(list) != 1 || !list[0].Archived {
		t.Fatalf("list after archive %+v", list)
	}
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/unarchive", nil, &updated); code != 200 || updated.Archived {
		t.Fatalf("unarchive: %d %+v", code, updated)
	}
	var bulk protocol.ArchiveTasksResponse
	if code := e.do(t, "POST", "/v1/tasks/archive", protocol.ArchiveTasksRequest{Workdir: task.Workdir}, &bulk); code != 200 || len(bulk.TaskIDs) != 1 || bulk.TaskIDs[0] != task.ID {
		t.Fatalf("archive project: %d %+v", code, bulk)
	}
	var limited []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+task.ID+"/events?since=2&limit=3", nil, &limited)
	if len(limited) != 3 || limited[0].Seq != 3 {
		t.Fatalf("since/limit %+v", limited)
	}
}

func TestTaskEventsBefore(t *testing.T) {
	e := setup(t)
	task := e.create(t, "你好", "c1")
	e.wait(t, task.ID, protocol.TaskIdle)
	var all []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &all)
	if len(all) < 3 {
		t.Fatalf("task events too few: %d", len(all))
	}
	var tail []protocol.Event
	if code := e.do(t, "GET", "/v1/tasks/"+task.ID+"/events?before=0&limit=2", nil, &tail); code != 200 {
		t.Fatalf("latest page status %d", code)
	}
	if len(tail) != 2 || tail[0].Seq != all[len(all)-2].Seq || tail[1].Seq != all[len(all)-1].Seq {
		t.Fatalf("latest page seqs %v, all ends %v", seqs(tail), seqs(all[len(all)-2:]))
	}
	before := all[len(all)-2].Seq
	var older []protocol.Event
	if code := e.do(t, "GET", fmt.Sprintf("/v1/tasks/%s/events?before=%d&limit=100", task.ID, before), nil, &older); code != 200 {
		t.Fatalf("older page status %d", code)
	}
	want := []int64{}
	for _, ev := range all {
		if ev.Seq < before {
			want = append(want, ev.Seq)
		}
	}
	if !slices.Equal(seqs(older), want) {
		t.Fatalf("older page %v, want %v", seqs(older), want)
	}
	for _, c := range []struct {
		name, query string
		want        int
		errText     string
	}{
		{"since and before", "?since=1&before=0&limit=2", 400, "before"},
		{"zero limit", "?before=0&limit=0", 400, "limit"},
		{"negative limit", "?before=0&limit=-1", 400, "limit"},
		{"bad before", "?before=abc&limit=2", 400, "before"},
		{"negative before", "?before=-1&limit=2", 400, "before"},
		{"empty before", "?before=&limit=2", 400, "before"},
	} {
		var got map[string]string
		if code := e.do(t, "GET", "/v1/tasks/"+task.ID+"/events"+c.query, nil, &got); code != c.want || !strings.Contains(got["error"], c.errText) {
			t.Fatalf("%s: status %d body %v", c.name, code, got)
		}
	}
}

func seqs(evs []protocol.Event) []int64 {
	out := make([]int64, len(evs))
	for i, ev := range evs {
		out[i] = ev.Seq
	}
	return out
}

func TestWorkdirEndpoints(t *testing.T) {
	e := setup(t)
	extra := t.TempDir()
	var list []string
	if code := e.do(t, "POST", "/v1/workdirs", protocol.WorkdirRequest{Path: extra}, &list); code != 200 || len(list) != 2 {
		t.Fatalf("add: %d %v", code, list)
	}
	if code := e.do(t, "DELETE", "/v1/workdirs", protocol.WorkdirRequest{Path: extra}, &list); code != 200 || len(list) != 1 {
		t.Fatalf("remove: %d %v", code, list)
	}
	e.do(t, "GET", "/v1/workdirs", nil, &list)
	if len(list) != 1 {
		t.Fatalf("list %v", list)
	}
}

func TestChatRootEndpoints(t *testing.T) {
	e := setup(t)
	var got protocol.ChatRoot
	if code := e.do(t, "GET", "/v1/chat-root", nil, &got); code != 200 || !got.Default {
		t.Fatalf("get default: %d %+v", code, got)
	}
	def := got.Path
	moved := t.TempDir()
	if code := e.do(t, "PUT", "/v1/chat-root", protocol.SetChatRootRequest{Path: moved}, &got); code != 200 || got.Path != moved || got.Default {
		t.Fatalf("set: %d %+v", code, got)
	}
	if code := e.do(t, "GET", "/v1/chat-root", nil, &got); code != 200 || got.Path != moved {
		t.Fatalf("get after set: %d %+v", code, got)
	}
	for _, bad := range []string{"rel", filepath.Join(moved, "missing")} {
		var er protocol.ErrorResponse
		if code := e.do(t, "PUT", "/v1/chat-root", protocol.SetChatRootRequest{Path: bad}, &er); code != 400 || er.Error == "" {
			t.Fatalf("set %q: %d %+v", bad, code, er)
		}
	}
	if code := e.do(t, "PUT", "/v1/chat-root", protocol.SetChatRootRequest{}, &got); code != 200 || got.Path != def || !got.Default {
		t.Fatalf("reset: %d %+v", code, got)
	}
}

func TestWorktreeRootEndpoints(t *testing.T) {
	e := setup(t)
	var got protocol.WorktreeRoot
	if code := e.do(t, "GET", "/v1/worktree-root", nil, &got); code != 200 || !got.Default || got.Path == "" {
		t.Fatalf("get default: %d %+v", code, got)
	}
	def := got.Path
	moved := t.TempDir()
	if code := e.do(t, "PUT", "/v1/worktree-root", protocol.SetWorktreeRootRequest{Path: moved}, &got); code != 200 || got.Path != moved || got.Default {
		t.Fatalf("set: %d %+v", code, got)
	}
	for _, bad := range []string{"rel", filepath.Join(moved, "missing"), e.workdir} {
		var er protocol.ErrorResponse
		if code := e.do(t, "PUT", "/v1/worktree-root", protocol.SetWorktreeRootRequest{Path: bad}, &er); code != 400 || er.Error == "" {
			t.Fatalf("set %q: %d %+v", bad, code, er)
		}
	}
	if code := e.do(t, "GET", "/v1/worktree-root", nil, &got); code != 200 || got.Path != moved {
		t.Fatalf("get after refusals: %d %+v", code, got)
	}
	if code := e.do(t, "PUT", "/v1/worktree-root", protocol.SetWorktreeRootRequest{}, &got); code != 200 || got.Path != def || !got.Default {
		t.Fatalf("reset: %d %+v", code, got)
	}
}

func TestWorktreeOptionsEndpoint(t *testing.T) {
	e := setup(t)
	var opts protocol.WorktreeOptions
	if code := e.do(t, "GET", "/v1/worktree-options?workdir="+url.QueryEscape(e.workdir), nil, &opts); code != 200 || opts.OK || opts.Reason != "任务目录不是 git 仓库" {
		t.Fatalf("options: %d %+v", code, opts)
	}
	var er protocol.ErrorResponse
	if code := e.do(t, "GET", "/v1/worktree-options?workdir="+url.QueryEscape(filepath.Dir(e.workdir)), nil, &er); code != 400 || er.Error == "" {
		t.Fatalf("outside the allowlist: %d %+v", code, er)
	}
	if code := e.do(t, "POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "一", ClientMsgID: "wt1", Worktree: &protocol.NewWorktree{Branch: "rift/a"}}, &er); code != 400 || er.Error != "任务目录不是 git 仓库" {
		t.Fatalf("create in a worktree of a folder without git: %d %+v", code, er)
	}
}

type sseItem struct {
	name string
	data string
}

func readSSE(t *testing.T, body io.Reader, out chan<- sseItem) {
	sc := bufio.NewScanner(body)
	var cur sseItem
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == ": ping":
			out <- sseItem{name: "ping"}
		case strings.HasPrefix(line, "event: "):
			cur.name = line[7:]
		case strings.HasPrefix(line, "data: "):
			cur.data = line[6:]
		case line == "" && cur.name != "":
			out <- cur
			cur = sseItem{}
		}
	}
	close(out)
}

func TestEventStreamReplaysThenFollows(t *testing.T) {
	e := setup(t)
	task := e.create(t, "hello", "c1")
	e.wait(t, task.ID, protocol.TaskIdle)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/v1/events?since="+task.ID+":2", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	items := make(chan sseItem, 1024)
	go readSSE(t, resp.Body, items)

	var stored []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &stored)
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "more", ClientMsgID: "m1"}, nil); code != 202 {
		t.Fatalf("message %d", code)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	var all []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &all)

	var seqs []int64
	sawTask, sawPing := false, false
	timeout := time.After(10 * time.Second)
	for int64(len(seqs)) < all[len(all)-1].Seq-2 || !sawPing {
		select {
		case it, ok := <-items:
			if !ok {
				t.Fatal("stream ended")
			}
			switch it.name {
			case "ping":
				sawPing = true
			case "task":
				sawTask = true
			case "event":
				var ev protocol.Event
				json.Unmarshal([]byte(it.data), &ev)
				seqs = append(seqs, ev.Seq)
			}
		case <-timeout:
			t.Fatalf("got seqs %v ping %v", seqs, sawPing)
		}
	}
	for i, s := range seqs {
		if s != int64(i+3) {
			t.Fatalf("seqs %v: want 3..%d without gaps or repeats", seqs, all[len(all)-1].Seq)
		}
	}
	if !sawTask || len(stored) >= len(all) {
		t.Fatalf("task notice %v, stored %d of %d", sawTask, len(stored), len(all))
	}
}

func TestEventStreamOfTasksOnly(t *testing.T) {
	e := setup(t)
	task := e.create(t, "hello", "c1")
	e.wait(t, task.ID, protocol.TaskIdle)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/v1/events?only=tasks", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	items := make(chan sseItem, 1024)
	go readSSE(t, resp.Body, items)
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "more", ClientMsgID: "m1"}, nil); code != 202 {
		t.Fatalf("message %d", code)
	}
	var seen []protocol.TaskStatus
	timeout := time.After(10 * time.Second)
	for {
		select {
		case it := <-items:
			if it.name == "event" {
				t.Fatalf("got an event: %s", it.data)
			}
			if it.name != "task" {
				continue
			}
			var got protocol.Task
			json.Unmarshal([]byte(it.data), &got)
			seen = append(seen, got.Status)
			if got.Status == protocol.TaskIdle && slices.Contains(seen, protocol.TaskRunning) {
				return
			}
		case <-timeout:
			t.Fatalf("saw %v", seen)
		}
	}
}

// A new connection lists every task first and replays history only for tasks named in since (decision 0095).
func TestEventStreamReplaysOnlyListedTasks(t *testing.T) {
	e := setup(t)
	a := e.create(t, "hello", "c1")
	e.wait(t, a.ID, protocol.TaskIdle)
	b := e.create(t, "world", "c2")
	e.wait(t, b.ID, protocol.TaskIdle)
	var bOld protocol.Task
	e.do(t, "GET", "/v1/tasks/"+b.ID, nil, &bOld)
	var aEvents []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+a.ID+"/events", nil, &aEvents)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/v1/events?since="+a.ID+":0", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	items := make(chan sseItem, 1024)
	go readSSE(t, resp.Body, items)
	if code := e.do(t, "POST", "/v1/tasks/"+b.ID+"/messages", protocol.SendMessageRequest{Text: "more", ClientMsgID: "m1"}, nil); code != 202 {
		t.Fatalf("message %d", code)
	}

	tasks := map[string]bool{}
	var aSeqs []int64
	timeout := time.After(10 * time.Second)
	for bLive := false; !bLive; {
		select {
		case it, ok := <-items:
			if !ok {
				t.Fatal("stream ended")
			}
			switch it.name {
			case "task":
				var tk protocol.Task
				json.Unmarshal([]byte(it.data), &tk)
				tasks[tk.ID] = true
			case "event":
				var ev protocol.Event
				json.Unmarshal([]byte(it.data), &ev)
				if !tasks[a.ID] || !tasks[b.ID] {
					t.Fatalf("event %s before every task was listed", it.data)
				}
				switch {
				case ev.TaskID == a.ID:
					aSeqs = append(aSeqs, ev.Seq)
				case ev.Seq <= bOld.LastSeq:
					t.Fatalf("replayed history of a task not in since: %s", it.data)
				default:
					bLive = true
				}
			}
		case <-timeout:
			t.Fatalf("no live event of %s; tasks %v", b.ID, tasks)
		}
	}
	if len(aSeqs) != len(aEvents) || aSeqs[len(aSeqs)-1] != aEvents[len(aEvents)-1].Seq {
		t.Fatalf("replayed %v of %s, want its %d events", aSeqs, a.ID, len(aEvents))
	}
}

// Raw agent output no client shows stays stored but is neither replayed nor pushed live.
func TestEventStreamSkipsRaw(t *testing.T) {
	e := setup(t)
	task := e.create(t, "[[unknown]]", "c1")
	e.wait(t, task.ID, protocol.TaskIdle)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/v1/events?since="+task.ID+":0", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	items := make(chan sseItem, 1024)
	go readSSE(t, resp.Body, items)

	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "[[unknown]]", ClientMsgID: "m1"}, nil); code != 202 {
		t.Fatalf("message %d", code)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	stored, err := e.st.Events(context.Background(), task.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var raws int
	var last int64
	for _, ev := range stored {
		if ev.Type == protocol.EventRaw {
			raws++
		} else {
			last = ev.Seq
		}
	}
	if raws != 2 {
		t.Fatalf("stored %d raw events, want one per turn", raws)
	}
	var page []protocol.Event
	e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &page)
	if slices.ContainsFunc(page, func(ev protocol.Event) bool { return ev.Type == protocol.EventRaw }) || page[len(page)-1].Seq != last {
		t.Fatalf("paged %+v, want no raw events, ending at %d", page, last)
	}

	timeout := time.After(10 * time.Second)
	for seen := int64(0); seen < last; {
		select {
		case it, ok := <-items:
			if !ok {
				t.Fatal("stream ended")
			}
			if it.name != "event" {
				continue
			}
			var ev protocol.Event
			json.Unmarshal([]byte(it.data), &ev)
			if ev.Type == protocol.EventRaw {
				t.Fatalf("stream sent raw event %s", it.data)
			}
			seen = ev.Seq
		case <-timeout:
			t.Fatal("stream did not reach the last event")
		}
	}
}

// A long history travels compressed to whoever can read that, and says the same either way.
func TestTaskHistoryIsCompressed(t *testing.T) {
	e := setup(t)
	task := e.create(t, strings.Repeat("很长的一段话。", 200), "c1")
	e.wait(t, task.ID, protocol.TaskIdle)
	get := func(accept string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", e.srv.URL+"/v1/tasks/"+task.ID+"/events", nil)
		req.Header.Set("Accept-Encoding", accept)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, b
	}
	plain, want := get("identity")
	if enc := plain.Header.Get("Content-Encoding"); enc != "" || plain.StatusCode != 200 {
		t.Fatalf("plain: %d %q", plain.StatusCode, enc)
	}
	packed, body := get("gzip, deflate, br")
	if packed.Header.Get("Content-Encoding") != "gzip" || packed.Header.Get("Vary") != "Accept-Encoding" || len(body) >= len(want)/2 {
		t.Fatalf("compressed: %v, %d of %d bytes", packed.Header, len(body), len(want))
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(zr); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("unpacked differs: %v", err)
	}
}

func TestEventStreamRejectsBadSince(t *testing.T) {
	e := setup(t)
	var got protocol.ErrorResponse
	if code := e.do(t, "GET", "/v1/events?since=abc", nil, &got); code != 400 || got.Error == "" {
		t.Fatalf("%d %+v", code, got)
	}
}

func TestDevicesEndpoints(t *testing.T) {
	self := func(*http.Request) protocol.Info { return protocol.Info{DeviceID: "nSelf", Name: "mac"} }
	call := func(h http.Handler, method, path string) (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec.Code, rec.Body.String()
	}

	h := Handler(self, Services{})
	code, body := call(h, "GET", "/v1/devices")
	var list []protocol.Device
	if err := json.Unmarshal([]byte(body), &list); code != 200 || err != nil || len(list) != 1 || !list[0].Local || !list[0].Mine || !list[0].Online || list[0].Info.Name != "mac" {
		t.Fatalf("logged out = %d %s", code, body)
	}

	dir := devices.NewDirectory(nil)
	dir.Offline(protocol.Info{DeviceID: "nB", Name: "box"}, devices.Meta{Kind: protocol.KindServer, OwnerName: "Bob"}, "")
	h = Handler(self, Services{Joined: fixed(Joined{Devices: dir})})
	_, body = call(h, "GET", "/v1/devices")
	list = nil
	_ = json.Unmarshal([]byte(body), &list)
	if len(list) != 2 || list[1].Info.DeviceID != "nB" || list[1].Local || list[1].OwnerName != "Bob" || list[1].Kind != protocol.KindServer {
		t.Fatalf("logged in = %s", body)
	}
}

type fakeAccount struct {
	status   protocol.LocalAccount
	err      error
	got      []protocol.LocalLoginRequest
	logouts  int
	forwards []string
}

func (f *fakeAccount) Status() protocol.LocalAccount { return f.status }
func (f *fakeAccount) Login(_ context.Context, req protocol.LocalLoginRequest) error {
	f.got = append(f.got, req)
	if f.err == nil {
		f.status = protocol.LocalAccount{LoggedIn: true, ServerURL: req.ServerURL}
	}
	return f.err
}
func (f *fakeAccount) Logout(context.Context) error {
	f.logouts++
	if f.err == nil {
		f.status = protocol.LocalAccount{}
	}
	return f.err
}
func (f *fakeAccount) SetTryDirect(_ context.Context, on bool) error {
	if f.err == nil {
		f.status.TryDirect = on
	}
	return f.err
}
func (f *fakeAccount) Forward(w http.ResponseWriter, r *http.Request, rest string) {
	f.forwards = append(f.forwards, r.Method+" "+rest)
	w.WriteHeader(http.StatusAccepted)
}

func TestAccountEndpoints(t *testing.T) {
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	call := func(h http.Handler, method, path, body string) (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	const secret = "hunter2 secret"
	cases := []struct {
		name     string
		err      error
		status   int
		contains string
	}{
		{"logs in", nil, 200, `"logged_in":true`},
		{"bad password", &account.Error{Status: 401, Msg: "登录名或密码不对"}, 401, "登录名或密码不对"},
		{"already logged in", account.ErrLoggedIn, 409, "已经登录"},
		{"switch needs confirmation", &account.Error{Status: 409, Msg: "换账号会清空", SwitchFrom: "alice"}, 409, `"switch_from":"alice"`},
		{"unexpected", fmt.Errorf("boom %s", secret), 500, "操作失败"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &fakeAccount{err: c.err}
			h := Handler(info, Services{Account: a})
			code, body := call(h, "POST", "/v1/login", `{"server_url":"https://srv","login":"me","password":"`+secret+`"}`)
			if code != c.status || !strings.Contains(body, c.contains) || strings.Contains(body, "hunter2") {
				t.Fatalf("= %d %s, want %d containing %q", code, body, c.status, c.contains)
			}
			if len(a.got) != 1 || a.got[0].Password != secret || a.got[0].Login != "me" {
				t.Fatalf("login got %+v", a.got)
			}
		})
	}

	a := &fakeAccount{}
	h := Handler(info, Services{Account: a})
	if code, _ := call(h, "POST", "/v1/login", `{"login":`); code != 400 || len(a.got) != 0 {
		t.Fatalf("bad body = %d", code)
	}
	if code, body := call(h, "GET", "/v1/account", ""); code != 200 || !strings.Contains(body, `"logged_in":false`) {
		t.Fatalf("account = %d %s", code, body)
	}
	a.status.LoggedIn = true
	if code, body := call(h, "POST", "/v1/logout", ""); code != 200 || a.logouts != 1 || !strings.Contains(body, `"logged_in":false`) {
		t.Fatalf("logout = %d %s", code, body)
	}
	a.err = account.ErrNotLoggedIn
	if code, _ := call(h, "POST", "/v1/logout", ""); code != 409 {
		t.Fatalf("logout when logged out = %d", code)
	}
	if code, _ := call(h, "DELETE", "/v1/account/server/devices/d1", ""); code != 202 || !slices.Equal(a.forwards, []string{"DELETE devices/d1"}) {
		t.Fatalf("forward = %d %v", code, a.forwards)
	}
	a.err = nil
	if code, body := call(h, "PUT", "/v1/account/direct", `{"try_direct":true}`); code != 200 || !strings.Contains(body, `"try_direct":true`) {
		t.Fatalf("direct on = %d %s", code, body)
	}
	if code, body := call(h, "PUT", "/v1/account/direct", `{"try_direct":false}`); code != 200 || a.status.TryDirect || strings.Contains(body, `"try_direct":true`) {
		t.Fatalf("direct off = %d %s", code, body)
	}

	if code, _ := call(Handler(info, Services{}), "POST", "/v1/login", `{}`); code != 404 {
		t.Fatalf("login without account service = %d", code)
	}
}

func TestRemoteHandlerHasNoOwnerRoutes(t *testing.T) {
	proxied := false
	wd, err := workdirs.Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := &fakeAccount{}
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{
		Remote: true, Workdirs: wd, Tasks: &tasks.Manager{}, Account: a,
		Joined: fixed(Joined{
			Devices: devices.NewDirectory(nil),
			Proxy:   http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxied = true }),
		}),
	})
	for _, c := range []struct{ method, path string }{
		{"GET", "/v1/devices"},
		{"GET", "/v1/devices/nB/v1/info"},
		{"GET", "/v1/account"},
		{"POST", "/v1/login"},
		{"POST", "/v1/logout"},
		{"GET", "/v1/account/server/devices"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(httptest.NewRequest(c.method, c.path, strings.NewReader(`{"path":"/tmp"}`))))
		if rec.Code/100 == 2 || proxied || len(a.got)+a.logouts+len(a.forwards) != 0 {
			t.Fatalf("remote %s %s = %d proxied=%v account=%+v", c.method, c.path, rec.Code, proxied, a)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, asOwner(httptest.NewRequest("GET", "/v1/workdirs", nil)))
	if rec.Code != 200 {
		t.Fatalf("remote GET workdirs = %d", rec.Code)
	}
}

func asOwner(r *http.Request) *http.Request {
	return r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}))
}

func fixed(j Joined) func() Joined { return func() Joined { return j } }

func TestJoinedIsReadPerRequest(t *testing.T) {
	var cur Joined
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Joined: func() Joined { return cur }})
	call := func(method, path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec.Code
	}
	if c := call("GET", "/v1/devices/nB/v1/info"); c != 404 {
		t.Fatalf("before login: proxy %d", c)
	}
	proxied := false
	cur = Joined{
		Devices: devices.NewDirectory(nil),
		Proxy:   http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { proxied = true; w.WriteHeader(204) }),
	}
	if c := call("GET", "/v1/devices/nB/v1/info"); c != 204 || !proxied {
		t.Fatalf("after login: proxy %d proxied=%v", c, proxied)
	}
}

func TestCommandsEndpoint(t *testing.T) {
	e := setup(t)
	q := func(agent, dir string) string {
		return "/v1/commands?" + url.Values{"agent": {agent}, "workdir": {dir}}.Encode()
	}
	var list []protocol.SlashCommand
	if code := e.do(t, "GET", q("claude-code", e.workdir), nil, &list); code != 200 || len(list) != 4 || list[2].ArgumentHint != "[pr-number]" {
		t.Fatalf("%d %+v", code, list)
	}
	fresh := filepath.Join(e.workdir, "fresh")
	if err := os.Mkdir(fresh, 0o700); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, agent, dir, init string
		want                   int
	}{
		{"outside the whitelist", "claude-code", filepath.Dir(e.workdir), "", 400},
		{"no workdir", "claude-code", "", "", 400},
		{"unknown agent", "gpt", e.workdir, "", 400},
		{"claude fails", "claude-code", fresh, "error", 502},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("FAKE_CLAUDE_INIT", c.init)
			var er protocol.ErrorResponse
			if code := e.do(t, "GET", q(c.agent, c.dir), nil, &er); code != c.want || er.Error == "" {
				t.Fatalf("%d %+v", code, er)
			}
		})
	}
}

func TestQueueEndpoints(t *testing.T) {
	e := setup(t)
	task := e.create(t, "[[bash ls]]", "c1")
	e.wait(t, task.ID, protocol.TaskWaiting)
	base := "/v1/tasks/" + task.ID
	queue := func(text, cid string) string {
		var resp protocol.SendMessageResponse
		if code := e.do(t, "POST", base+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: cid, Mode: protocol.SendQueue}, &resp); code != 202 || resp.Queued == nil {
			t.Fatalf("queue %q: %d %+v", text, code, resp)
		}
		return resp.Queued.ID
	}
	a, b := queue("a", "q1"), queue("b", "q2")
	cases := []struct {
		name, method, path string
		body               any
		want               int
		errText            string
	}{
		{"bad mode", "POST", base + "/messages", protocol.SendMessageRequest{Text: "x", ClientMsgID: "q3", Mode: "later"}, 400, "mode"},
		{"steer while waiting", "POST", base + "/messages", protocol.SendMessageRequest{Text: "x", ClientMsgID: "q4", Mode: protocol.SendSteer}, 409, "等待审批"},
		{"edit", "PUT", base + "/queue/" + a, protocol.EditQueuedRequest{Text: "a2"}, 200, ""},
		{"empty edit", "PUT", base + "/queue/" + a, protocol.EditQueuedRequest{Text: " "}, 400, "不能为空"},
		{"edit in unknown task", "PUT", "/v1/tasks/t_nope/queue/" + a, protocol.EditQueuedRequest{Text: "x"}, 404, "任务不存在"},
		{"steer queued while waiting", "POST", base + "/queue/" + a + "/steer", nil, 409, "等待审批"},
		{"withdraw", "DELETE", base + "/queue/" + b, nil, 200, ""},
		{"withdraw again", "DELETE", base + "/queue/" + b, nil, 409, "已经发出或撤回"},
		{"edit withdrawn", "PUT", base + "/queue/" + b, protocol.EditQueuedRequest{Text: "x"}, 409, "已经发出或撤回"},
		{"resume when not paused", "POST", base + "/queue/resume", nil, 202, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			if code := e.do(t, tc.method, tc.path, tc.body, &got); code != tc.want {
				t.Fatalf("status %d, want %d (%v)", code, tc.want, got)
			}
			if msg, _ := got["error"].(string); !strings.Contains(msg, tc.errText) {
				t.Fatalf("error %q, want it to mention %q", msg, tc.errText)
			}
		})
	}
	var evs []protocol.Event
	e.do(t, "GET", base+"/events", nil, &evs)
	rid := ""
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionRequest {
			rid = ev.RequestID
		}
	}
	if code := e.do(t, "POST", base+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	// Poll the events, not the queue: an edit that lands before the send would change what gets sent.
	sentTexts := func() []string {
		e.do(t, "GET", base+"/events", nil, &evs)
		var sent []string
		for _, ev := range evs {
			if ev.Type == protocol.EventUserMessage {
				sent = append(sent, ev.Text)
			}
		}
		return sent
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(sentTexts()) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("queued message never sent")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code := e.do(t, "PUT", base+"/queue/"+a, protocol.EditQueuedRequest{Text: "too late"}, nil); code != 409 {
		t.Fatalf("edit after send: %d, want 409", code)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if sent := sentTexts(); !slices.Equal(sent, []string{"[[bash ls]]", "a2"}) {
		t.Fatalf("sent %q", sent)
	}
}

func (e *env) startedStep(t *testing.T, id string) protocol.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var evs []protocol.Event
		e.do(t, "GET", "/v1/tasks/"+id+"/events", nil, &evs)
		for _, ev := range evs {
			if ev.Type == protocol.EventTaskStarted {
				return ev
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no task_started")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStepEndpoints(t *testing.T) {
	e := setup(t)
	running := e.create(t, "[[longtask bash 10000]]", "c1")
	step := e.startedStep(t, running.ID)
	refusing := e.create(t, "[[longtask agent 10000 nocontrol]]", "c2")
	refused := e.startedStep(t, refusing.ID)
	base := "/v1/tasks/" + running.ID + "/steps/"
	cases := []struct {
		name, path string
		want       int
		errText    string
	}{
		{"unknown task", "/v1/tasks/t_nope/steps/" + step.ToolUseID + "/stop", 404, "任务不存在"},
		{"unknown step", base + "toolu_nope/stop", 404, "找不到这一步"},
		{"unknown step background", base + "toolu_nope/background", 404, "找不到这一步"},
		{"claude refuses stop", "/v1/tasks/" + refusing.ID + "/steps/" + refused.ToolUseID + "/stop", 502, "stop_task is not supported"},
		{"claude refuses background", "/v1/tasks/" + refusing.ID + "/steps/" + refused.ToolUseID + "/background", 502, "background_tasks is not supported"},
		{"background", base + step.ToolUseID + "/background", 200, ""},
		{"background again", base + step.ToolUseID + "/background", 400, "已经在后台"},
		{"stop", base + step.ToolUseID + "/stop", 200, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			if code := e.do(t, "POST", tc.path, nil, &got); code != tc.want {
				t.Fatalf("status %d, want %d (%v)", code, tc.want, got)
			}
			if msg, _ := got["error"].(string); !strings.Contains(msg, tc.errText) {
				t.Fatalf("error %q, want it to mention %q", msg, tc.errText)
			}
		})
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var got map[string]any
		code := e.do(t, "POST", base+step.ToolUseID+"/stop", nil, &got)
		if code == 409 {
			if msg, _ := got["error"].(string); !strings.Contains(msg, "已经结束") {
				t.Fatalf("409 error %q", msg)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stop of a stopped step: %d %v", code, got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestProjectEndpoints(t *testing.T) {
	e := setup(t)
	t.Setenv("SHELL", "/bin/sh")
	gitInit(t, e.workdir)
	if out, err := exec.Command("git", "-C", e.workdir, "config", "remote.origin.url", "https://t:ghp_secret@github.com/Make/Site.git").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	real, _ := filepath.EvalSymlinks(e.workdir)
	var list []protocol.Project
	if code := e.do(t, "GET", "/v1/projects", nil, &list); code != 200 || len(list) != 1 || list[0].Name != "proj" || !list[0].DefaultName ||
		list[0].Repo != "github.com/make/site" || list[0].Group.Mode != protocol.GroupAuto {
		t.Fatalf("list %d %+v", code, list)
	}
	var p protocol.Project
	if code := e.do(t, "PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: e.workdir, Name: "网站", InitScript: "exit 4"}, &p); code != 200 || p.Name != "网站" || p.Path != real {
		t.Fatalf("update %d %+v", code, p)
	}
	for _, c := range []struct {
		name string
		req  protocol.UpdateProjectRequest
		want int
	}{
		{"blank name", protocol.UpdateProjectRequest{Path: e.workdir, Name: "  "}, 400},
		{"long name", protocol.UpdateProjectRequest{Path: e.workdir, Name: strings.Repeat("字", 41)}, 400},
		{"not a project", protocol.UpdateProjectRequest{Path: filepath.Dir(e.workdir), Name: "x"}, 404},
		{"grouped with nothing", protocol.UpdateProjectRequest{Path: e.workdir, Group: &protocol.ProjectGroup{Mode: protocol.GroupWith}}, 400},
	} {
		var er protocol.ErrorResponse
		if code := e.do(t, "PUT", "/v1/projects", c.req, &er); code != c.want || er.Error == "" {
			t.Errorf("%s: %d %+v", c.name, code, er)
		}
	}
	if code := e.do(t, "PUT", "/v1/projects", "{", nil); code != 400 {
		t.Fatalf("bad body %d", code)
	}
	with := protocol.ProjectGroup{Mode: protocol.GroupWith, DeviceID: "d_B", Path: "/srv/site"}
	if code := e.do(t, "PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: e.workdir, Name: "网站", InitScript: "exit 4", Group: &with}, &p); code != 200 || p.Group != with {
		t.Fatalf("group %d %+v", code, p)
	}

	task := e.create(t, "先跑脚本", "p1")
	got := e.wait(t, task.ID, protocol.TaskError)
	var er protocol.ErrorResponse
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "hi", ClientMsgID: "p2"}, &er); code != 409 {
		t.Fatalf("send before retry %d %+v", code, er)
	}
	if strings.Contains(got.LastError, "exit 4") {
		t.Fatalf("script leaked into last_error: %q", got.LastError)
	}
	e.do(t, "PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: e.workdir, Name: "", InitScript: "true"}, &p)
	if !p.DefaultName {
		t.Fatalf("restore default %+v", p)
	}
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/init-script/retry", nil, nil); code != 202 {
		t.Fatalf("retry %d", code)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/init-script/retry", nil, &er); code != 409 {
		t.Fatalf("second retry %d", code)
	}
	if code := e.do(t, "POST", "/v1/tasks/t_nope/init-script/retry", nil, &er); code != 404 {
		t.Fatalf("missing task retry %d", code)
	}
	e.do(t, "GET", "/v1/projects", nil, &list)
	if list[0].LastUsedAt == "" || list[0].Group != with {
		t.Fatalf("last used %+v", list)
	}
}

// Without a principal (a listener that skipped auth) the owner-only routes refuse.
func TestProjectRoutesNeedTheOwner(t *testing.T) {
	wd, err := workdirs.Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, remote := range []bool{false, true} {
		h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Remote: remote, Workdirs: wd, Tasks: &tasks.Manager{}})
		for _, c := range []struct{ method, path string }{
			{"GET", "/v1/projects"},
			{"PUT", "/v1/projects"},
			{"POST", "/v1/tasks/t_1/init-script/retry"},
		} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader(`{"path":"/tmp","name":"x"}`)))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("remote=%v %s %s = %d", remote, c.method, c.path, rec.Code)
			}
		}
	}
}

func TestStepOutputEndpoint(t *testing.T) {
	e := setup(t)
	bg := e.create(t, "[[longtask bash 10000 bg]]", "o1")
	step := e.startedStep(t, bg.ID)
	refusing := e.create(t, "[[longtask bash 10000 nocontrol]]", "o2")
	refused := e.startedStep(t, refusing.ID)
	var out protocol.StepOutput
	if code := e.do(t, "GET", "/v1/tasks/"+bg.ID+"/steps/"+step.ToolUseID+"/output", nil, &out); code != 200 || !strings.HasPrefix(out.Output, "第 1 行") {
		t.Fatalf("output: %d %+v", code, out)
	}
	for _, tc := range []struct {
		name, path string
		want       int
		errText    string
	}{
		{"unknown task", "/v1/tasks/t_nope/steps/" + step.ToolUseID + "/output", 404, "任务不存在"},
		{"unknown step", "/v1/tasks/" + bg.ID + "/steps/toolu_nope/output", 404, "找不到这一步"},
		{"claude refuses", "/v1/tasks/" + refusing.ID + "/steps/" + refused.ToolUseID + "/output", 502, "not available on this connection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			if code := e.do(t, "GET", tc.path, nil, &got); code != tc.want {
				t.Fatalf("status %d, want %d (%v)", code, tc.want, got)
			}
			if msg, _ := got["error"].(string); !strings.Contains(msg, tc.errText) {
				t.Fatalf("error %q, want %q", msg, tc.errText)
			}
		})
	}
}

func TestContextEndpoint(t *testing.T) {
	e := setup(t)
	task := e.create(t, "你好", "c1")
	path := "/v1/tasks/" + task.ID + "/context"
	deadline := time.Now().Add(10 * time.Second)
	for {
		var u protocol.ContextUsage
		if code := e.do(t, "GET", path, nil, &u); code != 200 {
			t.Fatalf("context: %d", code)
		}
		if u.Tokens == 21500 {
			if !u.Live || u.MaxTokens != 200000 || len(u.Categories) != 4 {
				t.Fatalf("context = %+v", u)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never read: %+v", u)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code := e.do(t, "GET", "/v1/tasks/t_nope/context", nil, nil); code != 404 {
		t.Fatalf("unknown task: %d", code)
	}
	rec := httptest.NewRecorder()
	reply(rec, http.StatusOK, nil, tasks.ErrContextUnsupported)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Claude Code") {
		t.Fatalf("unsupported: %d %s", rec.Code, rec.Body)
	}
}

func TestForkEndpoint(t *testing.T) {
	e := setup(t)
	task := e.create(t, "你好", "c1")
	var end int64
	deadline := time.Now().Add(10 * time.Second)
	for end == 0 {
		var evs []protocol.Event
		e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &evs)
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnDone {
				end = ev.Seq
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the first turn never ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
	path := "/v1/tasks/" + task.ID + "/fork"
	var f protocol.Task
	if code := e.do(t, "POST", path, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "f1"}, &f); code != 200 || f.ForkedFromTaskID != task.ID || f.ForkedFromSeq != end {
		t.Fatalf("fork: %d %+v", code, f)
	}
	for _, tc := range []struct {
		name string
		path string
		req  protocol.ForkTaskRequest
		code int
	}{
		{"same client id", path, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "f1"}, 409},
		{"not a turn end", path, protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "f2"}, 400},
		{"unknown task", "/v1/tasks/t_nope/fork", protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "f3"}, 404},
	} {
		if code := e.do(t, "POST", tc.path, tc.req, nil); code != tc.code {
			t.Errorf("%s: %d, want %d", tc.name, code, tc.code)
		}
	}
	var opts protocol.ForkOptions
	if code := e.do(t, "GET", "/v1/tasks/"+task.ID+"/fork-options", nil, &opts); code != 200 || opts.WorktreeOK || opts.WorktreeReason == "" {
		t.Fatalf("options: %d %+v", code, opts)
	}
	for _, tc := range []struct {
		err  error
		code int
		body string
	}{
		{tasks.ErrForkUnsupported, http.StatusConflict, "Claude Code"},
		{tasks.ErrWorktreeOwnerOnly, http.StatusForbidden, "设备主人"},
		{&tasks.GitError{Msg: "git worktree 失败：x"}, http.StatusInternalServerError, "git worktree 失败"},
		{&tasks.ConflictError{Msg: "还有 1 个任务在用这个 worktree，不能删除"}, http.StatusConflict, "还有 1 个任务"},
	} {
		rec := httptest.NewRecorder()
		reply(rec, http.StatusOK, nil, tc.err)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.body) || strings.Contains(rec.Body.String(), "riftd 内部错误") {
			t.Errorf("%v: %d %s", tc.err, rec.Code, rec.Body)
		}
	}
}

func TestSideQuestionEndpoints(t *testing.T) {
	e := setup(t)
	task := e.create(t, "[[slow]]", "s1")
	base := "/v1/tasks/" + task.ID + "/side-questions"
	var q protocol.SideQuestion
	if code := e.do(t, "POST", base, protocol.AskSideQuestionRequest{Question: "在做什么"}, &q); code != 202 || q.Status != protocol.SideQuestionPending {
		t.Fatalf("ask: %d %+v", code, q)
	}
	var got map[string]any
	if code := e.do(t, "POST", base, protocol.AskSideQuestionRequest{Question: "又一个"}, &got); code != 409 {
		t.Fatalf("ask while pending: %d %v", code, got)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var list []protocol.SideQuestion
		if code := e.do(t, "GET", base, nil, &list); code != 200 || len(list) != 1 {
			t.Fatalf("list: %d %+v", code, list)
		}
		if list[0].Status == protocol.SideQuestionAnswered {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never answered: %+v", list)
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, tc := range []struct {
		name, method, path string
		body               any
		want               int
	}{
		{"empty question", "POST", base, protocol.AskSideQuestionRequest{Question: " "}, 400},
		{"bad body", "POST", base, "{", 400},
		{"unknown task ask", "POST", "/v1/tasks/t_nope/side-questions", protocol.AskSideQuestionRequest{Question: "q"}, 404},
		{"unknown task list", "GET", "/v1/tasks/t_nope/side-questions", nil, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := e.do(t, tc.method, tc.path, tc.body, nil); code != tc.want {
				t.Fatalf("status %d, want %d", code, tc.want)
			}
		})
	}
}

func TestRewindEndpoint(t *testing.T) {
	e := setup(t)
	task := e.create(t, "你好", "c1")
	var first int64
	deadline := time.Now().Add(10 * time.Second)
	for first == 0 {
		var evs []protocol.Event
		e.do(t, "GET", "/v1/tasks/"+task.ID+"/events", nil, &evs)
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnDone {
				first = evs[0].Seq
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the first turn never ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
	var opts protocol.RewindOptions
	if code := e.do(t, "GET", fmt.Sprintf("/v1/tasks/%s/rewind-options?at_seq=%d", task.ID, first), nil, &opts); code != 200 || !opts.ConversationOK {
		t.Fatalf("options: %d %+v", code, opts)
	}
	for _, tc := range []struct {
		name, method, path string
		body               any
		code               int
	}{
		{"options without a seq", "GET", "/v1/tasks/" + task.ID + "/rewind-options", nil, 400},
		{"options for something else", "GET", "/v1/tasks/" + task.ID + "/rewind-options?at_seq=999", nil, 400},
		{"options of an unknown task", "GET", "/v1/tasks/t_nope/rewind-options?at_seq=1", nil, 404},
		{"neither kind", "POST", "/v1/tasks/" + task.ID + "/rewind", protocol.RewindRequest{AtSeq: first}, 400},
	} {
		if code := e.do(t, tc.method, tc.path, tc.body, nil); code != tc.code {
			t.Errorf("%s: %d, want %d", tc.name, code, tc.code)
		}
	}
	var got protocol.Task
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/rewind", protocol.RewindRequest{AtSeq: first, Conversation: true}, &got); code != 200 || got.ID != task.ID {
		t.Fatalf("rewind: %d %+v", code, got)
	}
	for _, err := range []error{tasks.ErrRewindUnsupported, tasks.ErrRewindBusy, tasks.ErrRewindBackground} {
		rec := httptest.NewRecorder()
		reply(rec, http.StatusOK, nil, err)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), err.Error()) {
			t.Errorf("%v: %d %s", err, rec.Code, rec.Body)
		}
	}
	rec := httptest.NewRecorder()
	reply(rec, http.StatusOK, nil, &agent.RefusedError{Msg: "Claude Code 不能恢复这些文件"})
	if rec.Code != http.StatusBadGateway {
		t.Errorf("refused: %d", rec.Code)
	}
}
