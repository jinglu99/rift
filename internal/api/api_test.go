package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/serverclient"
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
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(auth.Local("me", Handler(func(*http.Request) protocol.Info { return protocol.Info{} },
		Services{Tasks: m, Workdirs: wd, Heartbeat: 50 * time.Millisecond})))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close(); m.Close(); st.Close() })
	return &env{srv: srv, workdir: workdir}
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
	if err := json.Unmarshal([]byte(body), &list); code != 200 || err != nil || len(list) != 1 || !list[0].Local || !list[0].Online || list[0].Info.Name != "mac" {
		t.Fatalf("not joined = %d %s", code, body)
	}
	if code, _ := call(h, "POST", "/v1/devices/join-command"); code != 409 {
		t.Fatalf("join-command before joining = %d", code)
	}

	dir := devices.NewDirectory(nil)
	dir.Offline(protocol.Info{DeviceID: "nB", Name: "box"}, "")
	var gotKind []string
	h = Handler(self, Services{Joined: fixed(Joined{Devices: dir, JoinCommand: func(_ context.Context, kind string) (protocol.JoinCommandResponse, error) {
		gotKind = append(gotKind, kind)
		if kind == protocol.JoinKindClient {
			return protocol.JoinCommandResponse{Link: "rift://join?code=y"}, nil
		}
		return protocol.JoinCommandResponse{Command: "curl -fsSL https://dl/install.sh | sh -s -- --join 'x#y'"}, nil
	}})})
	_, body = call(h, "GET", "/v1/devices")
	list = nil
	_ = json.Unmarshal([]byte(body), &list)
	if len(list) != 2 || list[1].Info.DeviceID != "nB" || list[1].Local {
		t.Fatalf("joined = %s", body)
	}
	if code, body := call(h, "POST", "/v1/devices/join-command"); code != 200 || !strings.Contains(body, "--join 'x#y'") {
		t.Fatalf("join-command = %d %s", code, body)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/devices/join-command", strings.NewReader(`{"kind":"client"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"link":"rift://join?code=y"`) {
		t.Fatalf("phone join-command = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/devices/join-command", strings.NewReader(`{"kind":`)))
	if rec.Code != 400 {
		t.Fatalf("join-command with bad body = %d", rec.Code)
	}
	if !slices.Equal(gotKind, []string{"", "client"}) {
		t.Fatalf("kinds passed on = %q", gotKind)
	}
	h = Handler(self, Services{Joined: fixed(Joined{JoinCommand: func(context.Context, string) (protocol.JoinCommandResponse, error) {
		return protocol.JoinCommandResponse{}, errors.New("server down")
	}})})
	if code, _ := call(h, "POST", "/v1/devices/join-command"); code != 502 {
		t.Fatalf("join-command with server down = %d", code)
	}
}

func TestRemoteHandlerHasNoOwnerRoutes(t *testing.T) {
	proxied := false
	wd, err := workdirs.Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{
		Remote: true, Workdirs: wd, Tasks: &tasks.Manager{},
		Joined: fixed(Joined{
			Devices: devices.NewDirectory(nil),
			Proxy:   http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxied = true }),
			JoinCommand: func(context.Context, string) (protocol.JoinCommandResponse, error) {
				return protocol.JoinCommandResponse{}, nil
			},
		}),
		Join: func(context.Context, string) error { proxied = true; return nil },
	})
	for _, c := range []struct{ method, path string }{
		{"GET", "/v1/devices"},
		{"POST", "/v1/devices/join-command"},
		{"GET", "/v1/devices/nB/v1/info"},
		{"POST", "/v1/workdirs"},
		{"DELETE", "/v1/workdirs"},
		{"POST", "/v1/join"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader(`{"path":"/tmp"}`)))
		if rec.Code/100 == 2 || proxied {
			t.Fatalf("remote %s %s = %d proxied=%v", c.method, c.path, rec.Code, proxied)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/workdirs", nil))
	if rec.Code != 200 {
		t.Fatalf("remote GET workdirs = %d", rec.Code)
	}
}

func fixed(j Joined) func() Joined { return func() Joined { return j } }

func TestJoinEndpoint(t *testing.T) {
	const link = "http://srv:8080#secret-code"
	cases := []struct {
		name     string
		body     string
		err      error
		status   int
		contains string
	}{
		{"joins", `{"link":"` + link + `"}`, nil, 200, `"server_url":"http://srv:8080"`},
		{"bad body", `{"link":`, nil, 400, "请求格式不对"},
		{"no code", `{"link":"http://srv:8080"}`, nil, 400, "格式不对"},
		{"not a url", `{"link":"srv#code"}`, nil, 400, "格式不对"},
		{"already joined", `{"link":"` + link + `"}`, fmt.Errorf("wrapped: %w", &AlreadyJoinedError{ServerURL: "http://old"}), 409, "这台设备已经加入过 http://old"},
		{"code rejected", `{"link":"` + link + `"}`, fmt.Errorf("加入失败：%w", &serverclient.StatusError{Status: 401, Message: "加入码或设备凭证无效"}), 422, "加入码无效或已过期，请重新生成"},
		{"server refuses", `{"link":"` + link + `"}`, &serverclient.StatusError{Status: 409, Message: "这台设备已经属于别的用户或别的凭证"}, 502, "服务端拒绝了加入：这台设备已经属于别的用户"},
		{"server down", `{"link":"` + link + `"}`, fmt.Errorf("加入失败：%w：%w", serverclient.ErrUnreachable, errors.New("dial tcp: refused")), 502, "连不上服务端 http://srv:8080"},
		{"tailnet fails", `{"link":"` + link + `"}`, errors.New("接入 tailnet 失败：boom"), 500, "加入失败：接入 tailnet 失败：boom"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotLink string
			joined := false
			h := Handler(func(*http.Request) protocol.Info {
				if joined {
					return protocol.Info{ServerURL: "http://srv:8080"}
				}
				return protocol.Info{}
			}, Services{Join: func(_ context.Context, l string) error {
				gotLink = l
				joined = c.err == nil
				return c.err
			}})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/join", strings.NewReader(c.body)))
			body := rec.Body.String()
			if rec.Code != c.status || !strings.Contains(body, c.contains) {
				t.Fatalf("= %d %s, want %d containing %q", rec.Code, body, c.status, c.contains)
			}
			if strings.Contains(body, "secret-code") {
				t.Fatalf("reply leaks the join code: %s", body)
			}
			if c.status != 400 && gotLink != link {
				t.Fatalf("join called with %q", gotLink)
			}
			if c.status == 400 && gotLink != "" {
				t.Fatalf("bad link reached join: %q", gotLink)
			}
		})
	}
}

func TestJoinEndpointNeedsJoinFunc(t *testing.T) {
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/join", strings.NewReader(`{"link":"http://a#b"}`)))
	if rec.Code != 404 {
		t.Fatalf("= %d, want 404", rec.Code)
	}
}

func TestJoinedIsReadPerRequest(t *testing.T) {
	var cur Joined
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Joined: func() Joined { return cur }})
	call := func(method, path string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec.Code
	}
	if c1, c2 := call("POST", "/v1/devices/join-command"), call("GET", "/v1/devices/nB/v1/info"); c1 != 409 || c2 != 404 {
		t.Fatalf("before joining: join-command %d, proxy %d", c1, c2)
	}
	proxied := false
	cur = Joined{
		Devices: devices.NewDirectory(nil),
		Proxy:   http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { proxied = true; w.WriteHeader(204) }),
		JoinCommand: func(context.Context, string) (protocol.JoinCommandResponse, error) {
			return protocol.JoinCommandResponse{Command: "x"}, nil
		},
	}
	if c1, c2 := call("POST", "/v1/devices/join-command"), call("GET", "/v1/devices/nB/v1/info"); c1 != 200 || c2 != 204 || !proxied {
		t.Fatalf("after joining: join-command %d, proxy %d proxied=%v", c1, c2, proxied)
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
	deadline := time.Now().Add(10 * time.Second)
	for {
		var got map[string]any
		if code := e.do(t, "PUT", base+"/queue/"+a, protocol.EditQueuedRequest{Text: "too late"}, &got); code == 409 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("queued message never sent")
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	e.do(t, "GET", base+"/events", nil, &evs)
	var sent []string
	for _, ev := range evs {
		if ev.Type == protocol.EventUserMessage {
			sent = append(sent, ev.Text)
		}
	}
	if !slices.Equal(sent, []string{"[[bash ls]]", "a2"}) {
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
	real, _ := filepath.EvalSymlinks(e.workdir)
	var list []protocol.Project
	if code := e.do(t, "GET", "/v1/projects", nil, &list); code != 200 || len(list) != 1 || list[0].Name != "proj" || !list[0].DefaultName {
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
	} {
		var er protocol.ErrorResponse
		if code := e.do(t, "PUT", "/v1/projects", c.req, &er); code != c.want || er.Error == "" {
			t.Errorf("%s: %d %+v", c.name, code, er)
		}
	}
	if code := e.do(t, "PUT", "/v1/projects", "{", nil); code != 400 {
		t.Fatalf("bad body %d", code)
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
	if list[0].LastUsedAt == "" {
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
