package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/terminal"
	"rift/internal/workdirs"
)

// sharedRig serves the tailnet handler; the X-Test-As header picks the principal auth.Remote would have set.
type sharedRig struct {
	srv            *httptest.Server
	workdir, share string
}

func newSharedRig(t *testing.T) *sharedRig {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	r := &sharedRig{workdir: filepath.Join(home, "proj"), share: filepath.Join(home, "Rift", "amy")}
	for _, d := range []string{r.workdir, r.share} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(r.workdir); err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}},
		InterruptGrace: 300 * time.Millisecond, ChatRoot: filepath.Join(home, "Rift", "对话"),
		Shared: func(uid string) ([]string, bool) {
			if uid == "u_amy" {
				return []string{r.share}, true
			}
			return nil, false
		}})
	if err != nil {
		t.Fatal(err)
	}
	principals := map[string]auth.Principal{
		"owner": {UserID: "u_me", Name: "我", Owner: true, Device: "nA"},
		"amy":   {UserID: "u_amy", Name: "Amy", Device: "nAmy", Workdirs: []string{r.share}},
		"blank": {Device: "nX"},
	}
	terms := terminal.New(terminal.Options{Shell: "/bin/sh"})
	t.Cleanup(terms.Close)
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{Workdirs: wd.All()} },
		Services{Tasks: m, Workdirs: wd, Terminals: terms, Remote: true, Heartbeat: 50 * time.Millisecond})
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if p, ok := principals[req.Header.Get("X-Test-As")]; ok {
			req = req.WithContext(auth.WithPrincipal(req.Context(), p))
		}
		h.ServeHTTP(w, req)
	}))
	t.Cleanup(func() { r.srv.CloseClientConnections(); r.srv.Close(); m.Close(); st.Close() })
	return r
}

func (r *sharedRig) do(t *testing.T, as, method, path string, body, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, r.srv.URL+path, rd)
	req.Header.Set("X-Test-As", as)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func (r *sharedRig) create(t *testing.T, as, dir, prompt, cid string) (protocol.Task, int) {
	t.Helper()
	var task protocol.Task
	code := r.do(t, as, "POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: cid}, &task)
	return task, code
}

// stream reads the event stream as `as` for a short while and returns what arrived.
// stream asks for every task's history, so whatever it leaves out is what as may not read.
func (r *sharedRig) stream(t *testing.T, as string, tasks ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	var since []string
	for _, id := range tasks {
		since = append(since, id+":0")
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", r.srv.URL+"/v1/events?since="+strings.Join(since, ","), nil)
	req.Header.Set("X-Test-As", as)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func ids(list []protocol.Task) []string {
	var out []string
	for _, t := range list {
		out = append(out, t.ID)
	}
	slices.Sort(out)
	return out
}

func TestSharedUserAccess(t *testing.T) {
	r := newSharedRig(t)
	for _, as := range []string{"", "blank"} {
		if code := r.do(t, as, "GET", "/v1/info", nil, nil); code != http.StatusForbidden {
			t.Fatalf("%q info = %d, want 403", as, code)
		}
	}

	var info protocol.Info
	if r.do(t, "amy", "GET", "/v1/info", nil, &info); !slices.Equal(info.Workdirs, []string{r.share}) {
		t.Fatalf("amy's info workdirs = %v", info.Workdirs)
	}
	var dirs []string
	if r.do(t, "amy", "GET", "/v1/workdirs", nil, &dirs); !slices.Equal(dirs, []string{r.share}) {
		t.Fatalf("amy's workdirs = %v", dirs)
	}
	if r.do(t, "owner", "GET", "/v1/workdirs", nil, &dirs); !slices.Equal(dirs, []string{r.workdir}) {
		t.Fatalf("owner's workdirs = %v", dirs)
	}

	mine, code := r.create(t, "owner", r.workdir, "hi", "c1")
	if code != 200 || mine.CreatedBy != "" {
		t.Fatalf("owner create = %d %+v", code, mine)
	}
	if _, code := r.create(t, "amy", r.workdir, "hi", "c2"); code != http.StatusBadRequest {
		t.Fatalf("amy create in the owner's directory = %d", code)
	}
	amys, code := r.create(t, "amy", r.share, "[[slow]]", "c3")
	if code != 200 || amys.CreatedBy != "u_amy" || amys.CreatedByName != "Amy" {
		t.Fatalf("amy create = %d %+v", code, amys)
	}

	var list []protocol.Task
	if r.do(t, "amy", "GET", "/v1/tasks", nil, &list); !slices.Equal(ids(list), []string{amys.ID}) {
		t.Fatalf("amy's task list = %v", ids(list))
	}
	if r.do(t, "owner", "GET", "/v1/tasks", nil, &list); !slices.Equal(ids(list), ids([]protocol.Task{mine, amys})) {
		t.Fatalf("owner's task list = %v", ids(list))
	}

	for _, c := range []struct {
		name, as, method, path string
		body                   any
		want                   int
	}{
		{"amy reads the owner's task", "amy", "GET", "/v1/tasks/" + mine.ID, nil, 404},
		{"amy reads the owner's events", "amy", "GET", "/v1/tasks/" + mine.ID + "/events", nil, 404},
		{"amy writes to the owner's task", "amy", "POST", "/v1/tasks/" + mine.ID + "/messages", protocol.SendMessageRequest{Text: "x", ClientMsgID: "m1"}, 404},
		{"amy interrupts the owner's task", "amy", "POST", "/v1/tasks/" + mine.ID + "/interrupt", nil, 404},
		{"amy renames the owner's task", "amy", "PUT", "/v1/tasks/" + mine.ID + "/title", protocol.SetTitleRequest{Title: "x"}, 404},
		{"amy reads her own events", "amy", "GET", "/v1/tasks/" + amys.ID + "/events", nil, 200},
		{"owner sees amy's task", "owner", "GET", "/v1/tasks/" + amys.ID, nil, 200},
		{"owner reads amy's events", "owner", "GET", "/v1/tasks/" + amys.ID + "/events", nil, 403},
		{"owner reads amy's events before", "owner", "GET", "/v1/tasks/" + amys.ID + "/events?before=0&limit=2", nil, 403},
		{"owner writes to amy's task", "owner", "POST", "/v1/tasks/" + amys.ID + "/messages", protocol.SendMessageRequest{Text: "x", ClientMsgID: "m2"}, 403},
		{"owner answers amy's permission", "owner", "POST", "/v1/tasks/" + amys.ID + "/permissions/r1", protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, 403},
		{"owner changes amy's mode", "owner", "PUT", "/v1/tasks/" + amys.ID + "/permission_mode", protocol.SetPermissionModeRequest{PermissionMode: protocol.PermissionAll}, 403},
		{"owner renames amy's task", "owner", "PUT", "/v1/tasks/" + amys.ID + "/title", protocol.SetTitleRequest{Title: "x"}, 403},
		{"amy lists commands in the owner's directory", "amy", "GET", "/v1/commands?" + url.Values{"agent": {"claude-code"}, "workdir": {r.workdir}}.Encode(), nil, 400},
		{"amy lists commands in her directory", "amy", "GET", "/v1/commands?" + url.Values{"agent": {"claude-code"}, "workdir": {r.share}}.Encode(), nil, 200},
		// Routes added after sharing follow the same rules.
		{"amy edits the owner's queue", "amy", "PUT", "/v1/tasks/" + mine.ID + "/queue/q1", protocol.EditQueuedRequest{Text: "x"}, 404},
		{"owner edits amy's queue", "owner", "PUT", "/v1/tasks/" + amys.ID + "/queue/q1", protocol.EditQueuedRequest{Text: "x"}, 403},
		{"owner withdraws amy's queued message", "owner", "DELETE", "/v1/tasks/" + amys.ID + "/queue/q1", nil, 403},
		{"owner steers amy's queued message", "owner", "POST", "/v1/tasks/" + amys.ID + "/queue/q1/steer", nil, 403},
		{"owner resumes amy's queue", "owner", "POST", "/v1/tasks/" + amys.ID + "/queue/resume", nil, 403},
		{"owner has amy's task go on", "owner", "POST", "/v1/tasks/" + amys.ID + "/continue", protocol.ContinueTaskRequest{CutOffID: "x"}, 403},
		{"owner puts off amy's task", "owner", "POST", "/v1/tasks/" + amys.ID + "/continue/later", protocol.ContinueTaskRequest{CutOffID: "x"}, 403},
		{"amy has the owner's task go on", "amy", "POST", "/v1/tasks/" + mine.ID + "/continue", protocol.ContinueTaskRequest{CutOffID: "x"}, 404},
		{"owner reads amy's step output", "owner", "GET", "/v1/tasks/" + amys.ID + "/steps/toolu_1/output", nil, 403},
		{"owner backgrounds amy's step", "owner", "POST", "/v1/tasks/" + amys.ID + "/steps/toolu_1/background", nil, 403},
		{"amy stops the owner's step", "amy", "POST", "/v1/tasks/" + mine.ID + "/steps/toolu_1/stop", nil, 404},
		{"owner reads amy's side questions", "owner", "GET", "/v1/tasks/" + amys.ID + "/side-questions", nil, 403},
		{"owner reads amy's context usage", "owner", "GET", "/v1/tasks/" + amys.ID + "/context", nil, 403},
		{"amy reads the owner's context usage", "amy", "GET", "/v1/tasks/" + mine.ID + "/context", nil, 404},
		{"owner forks amy's task", "owner", "POST", "/v1/tasks/" + amys.ID + "/fork", protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "fk1"}, 403},
		{"amy forks the owner's task", "amy", "POST", "/v1/tasks/" + mine.ID + "/fork", protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "fk2"}, 404},
		{"owner reads amy's fork options", "owner", "GET", "/v1/tasks/" + amys.ID + "/fork-options", nil, 403},
		{"amy reads the owner's fork options", "amy", "GET", "/v1/tasks/" + mine.ID + "/fork-options", nil, 404},
		{"amy forks her task into a worktree", "amy", "POST", "/v1/tasks/" + amys.ID + "/fork",
			protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "fk3", Worktree: &protocol.ForkWorktree{Branch: "rift/x"}}, 403},
		{"owner reads amy's rewind options", "owner", "GET", "/v1/tasks/" + amys.ID + "/rewind-options?at_seq=1", nil, 403},
		{"amy reads the owner's rewind options", "amy", "GET", "/v1/tasks/" + mine.ID + "/rewind-options?at_seq=1", nil, 404},
		{"owner rewinds amy's task", "owner", "POST", "/v1/tasks/" + amys.ID + "/rewind", protocol.RewindRequest{AtSeq: 1, Conversation: true}, 403},
		{"amy rewinds the owner's task", "amy", "POST", "/v1/tasks/" + mine.ID + "/rewind", protocol.RewindRequest{AtSeq: 1, Conversation: true}, 404},
		{"owner asks aside in amy's task", "owner", "POST", "/v1/tasks/" + amys.ID + "/side-questions", protocol.AskSideQuestionRequest{Question: "x"}, 403},
		{"owner switches amy's plan mode", "owner", "POST", "/v1/tasks/" + amys.ID + "/plan", protocol.SetPlanModeRequest{Plan: true}, 403},
		{"amy browses files", "amy", "GET", "/v1/tasks/" + amys.ID + "/files", nil, 403},
		{"amy reads a file", "amy", "GET", "/v1/tasks/" + amys.ID + "/files/content?path=x", nil, 403},
		{"amy reads her task's branch", "amy", "GET", "/v1/tasks/" + amys.ID + "/git", nil, 403},
		{"amy changes her task's provider", "amy", "PUT", "/v1/tasks/" + amys.ID + "/provider", protocol.SetTaskProviderRequest{ProviderID: "p_1", Model: "m"}, 403},
		{"owner reads a task's branch", "owner", "GET", "/v1/tasks/" + mine.ID + "/git", nil, 200},
		{"amy archives the owner's task", "amy", "POST", "/v1/tasks/" + mine.ID + "/archive", nil, 404},
		{"amy reads her task's worktree status", "amy", "GET", "/v1/tasks/" + amys.ID + "/worktree-status", nil, 403},
		{"amy archives her task deleting a worktree", "amy", "POST", "/v1/tasks/" + amys.ID + "/archive", protocol.ArchiveTaskRequest{DeleteWorktree: true}, 403},
		{"amy reads the owner's worktree status", "amy", "GET", "/v1/tasks/" + mine.ID + "/worktree-status", nil, 404},
		{"owner reads the status of a task outside worktrees", "owner", "GET", "/v1/tasks/" + mine.ID + "/worktree-status", nil, 400},
		{"amy reads worktree options", "amy", "GET", "/v1/worktree-options?workdir=" + url.QueryEscape(r.share), nil, 403},
		{"amy searches branches", "amy", "GET", "/v1/worktree-branches?workdir=" + url.QueryEscape(r.share), nil, 403},
		{"amy makes a project group", "amy", "POST", "/v1/project-repos", protocol.AddReposRequest{Name: "g", URLs: []string{"https://git.example.com/a/b"}}, 403},
		{"amy drops a repository", "amy", "DELETE", "/v1/project-repos", protocol.RemoveRepoRequest{Path: r.share, Name: "b"}, 403},
		{"amy reads a project group's rules", "amy", "GET", "/v1/project-rules?path=" + url.QueryEscape(r.share), nil, 403},
		{"amy writes a project group's rules", "amy", "PUT", "/v1/project-rules", protocol.SaveRulesRequest{Path: r.share, File: protocol.RulesAgents, Text: "x"}, 403},
		{"amy archives a whole project", "amy", "POST", "/v1/tasks/archive", protocol.ArchiveTasksRequest{Workdir: r.share}, 403},
		{"amy reads projects", "amy", "GET", "/v1/projects", nil, 403},
		{"amy retries an init script", "amy", "POST", "/v1/tasks/" + amys.ID + "/init-script/retry", nil, 403},
		{"amy opens a terminal in her task", "amy", "GET", "/v1/tasks/" + amys.ID + "/terminal", nil, 403},
		{"amy closes the terminal of her task", "amy", "POST", "/v1/tasks/" + amys.ID + "/terminal/close", nil, 403},
	} {
		if got := r.do(t, c.as, c.method, c.path, c.body, nil); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}

	// Search results show conversation text, so everyone finds only their own tasks.
	for _, c := range []struct {
		as, q string
		want  []string
	}{
		{"amy", "slow", []string{amys.ID}},
		{"amy", "hi", nil},
		{"owner", "hi", []string{mine.ID}},
		{"owner", "slow", nil},
	} {
		var hits []protocol.TaskSearchHit
		if code := r.do(t, c.as, "GET", "/v1/tasks/search?q="+c.q, nil, &hits); code != 200 {
			t.Fatalf("%s searches %q = %d", c.as, c.q, code)
		}
		var got []string
		for _, h := range hits {
			got = append(got, h.Task.ID)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s searches %q = %v, want %v", c.as, c.q, got, c.want)
		}
	}

	ownerView, amyView := r.stream(t, "owner", amys.ID, mine.ID), r.stream(t, "amy", amys.ID, mine.ID)
	if !strings.Contains(ownerView, `"id":"`+amys.ID+`"`) || strings.Contains(ownerView, `"task_id":"`+amys.ID+`"`) ||
		!strings.Contains(ownerView, `"task_id":"`+mine.ID+`"`) {
		t.Fatalf("owner's stream should list amy's task without its events:\n%s", ownerView)
	}
	if strings.Contains(amyView, mine.ID) || !strings.Contains(amyView, `"task_id":"`+amys.ID+`"`) {
		t.Fatalf("amy's stream should carry only her own task:\n%s", amyView)
	}

	if code := r.do(t, "owner", "POST", "/v1/tasks/"+amys.ID+"/interrupt", nil, nil); code != http.StatusAccepted {
		t.Fatalf("owner interrupts amy's task = %d", code)
	}
}

func TestChatOwnerOnly(t *testing.T) {
	r := newSharedRig(t)
	req := func(cid string) protocol.CreateTaskRequest {
		return protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: cid}
	}
	var task protocol.Task
	if code := r.do(t, "owner", "POST", "/v1/tasks", req("c1"), &task); code != http.StatusOK || !task.Chat {
		t.Fatalf("owner chat: %d %+v", code, task)
	}
	var e protocol.ErrorResponse
	if code := r.do(t, "amy", "POST", "/v1/tasks", req("c2"), &e); code != http.StatusForbidden || e.Error != "对话只有设备主人能开" {
		t.Fatalf("shared user chat: %d %+v", code, e)
	}
	if code := r.do(t, "blank", "POST", "/v1/tasks", req("c3"), nil); code != http.StatusForbidden {
		t.Fatalf("no identity: %d", code)
	}
}

// What other people's tasks do while a shared user is watching never reaches that user; their own tasks do.
func TestSharedStreamIgnoresLiveActivityOfOthers(t *testing.T) {
	r := newSharedRig(t)
	mine, code := r.create(t, "owner", r.workdir, "hi", "live-1")
	if code != 200 {
		t.Fatalf("owner create = %d", code)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", r.srv.URL+"/v1/events", nil)
	req.Header.Set("X-Test-As", "amy")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	view := &signalWriter{pinged: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(view, resp.Body)
	}()
	// The first heartbeat means everything stored so far has already been sent.
	select {
	case <-view.pinged:
	case <-time.After(5 * time.Second):
		t.Fatalf("amy's stream sent nothing:\n%s", view.String())
	}

	r.do(t, "owner", "POST", "/v1/tasks/"+mine.ID+"/messages", protocol.SendMessageRequest{Text: "再来一句", ClientMsgID: "m-live"}, nil)
	newer, code := r.create(t, "owner", r.workdir, "新的", "live-2")
	if code != 200 {
		t.Fatalf("owner create = %d", code)
	}
	amys, code := r.create(t, "amy", r.share, "我自己的", "live-3")
	if code != 200 {
		t.Fatalf("amy create = %d", code)
	}
	for _, id := range []string{mine.ID, newer.ID, amys.ID} {
		deadline := time.Now().Add(10 * time.Second)
		for {
			var task protocol.Task
			r.do(t, "owner", "GET", "/v1/tasks/"+id, nil, &task)
			if task.Status == protocol.TaskIdle || time.Now().After(deadline) {
				if task.Status != protocol.TaskIdle {
					t.Fatalf("task %s is %s: %s", id, task.Status, task.LastError)
				}
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	cancel()
	<-done

	got := view.String()
	for _, id := range []string{mine.ID, newer.ID} {
		if strings.Contains(got, id) {
			t.Fatalf("amy's stream mentions the owner's task %s:\n%s", id, got)
		}
	}
	if !strings.Contains(got, `"id":"`+amys.ID+`"`) || !strings.Contains(got, `"task_id":"`+amys.ID+`"`) {
		t.Fatalf("amy's own task did not arrive live:\n%s", got)
	}
}
