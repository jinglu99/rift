package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/policy"
	"rift/internal/protocol"
)

const (
	fakeKey  = "sk-fake-0123456789"
	fakeVar  = "acme-value-42"
	keyName  = "供应商「智谱」的密钥"
	varName  = "环境变量「ACME」的值"
	keyFile  = "provider-secrets.json"
	starText = "***"
)

// keysEnv has a file with a key in riftd's data directory, and knows that key and a variable.
func keysEnv(t *testing.T) *env {
	t.Helper()
	e := setup(t)
	if err := os.WriteFile(filepath.Join(e.opt.DataDir, keyFile), []byte(fakeKey), 0o600); err != nil {
		t.Fatal(err)
	}
	e.opt.Guard = policy.NewGuard(e.opt.DataDir, e.opt.DataDir)
	e.opt.Keys = func() (map[string]string, error) { return map[string]string{fakeKey: keyName, fakeVar: varName}, nil }
	e.opt.Shared = func(uid string) ([]string, bool) { return []string{e.workdir}, uid == "u_alice" }
	e.m.Close()
	e.m = e.newManager(t)
	return e
}

func (e *env) notices(t *testing.T, id string) []string {
	t.Helper()
	var out []string
	for _, ev := range find(e.events(t, id), protocol.EventNotice) {
		out = append(out, ev.Text)
	}
	return out
}

func TestFilesWithKeysStayShutInEveryMode(t *testing.T) {
	e := keysEnv(t)
	key := filepath.Join(e.opt.DataDir, keyFile)
	soft := filepath.Join(e.workdir, "notes.txt")
	if err := os.Symlink(key, soft); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []protocol.PermissionMode{protocol.PermissionAsk, protocol.PermissionAuto, protocol.PermissionAll} {
		for _, prompt := range []string{"[[read " + key + "]]", "[[read " + soft + "]]", "[[write " + key + "]]", "[[run cat " + key + "]]"} {
			task := e.create(t, mode, prompt)
			e.wait(t, task.ID, protocol.TaskIdle)
			req, done := find(e.events(t, task.ID), protocol.EventPermissionRequest), find(e.events(t, task.ID), protocol.EventPermissionResolved)
			if len(req) != 1 || !req[0].Auto || len(done) != 1 || done[0].Decision != protocol.DecisionDeny || !strings.Contains(done[0].Text, "rift-env") {
				t.Errorf("%s %s: asked %+v, settled %+v", mode, prompt, req, done)
			}
		}
	}
	// What lies beside it goes by the mode as before.
	task := e.create(t, protocol.PermissionAll, "[[read "+filepath.Join(e.opt.DataDir, "riftd.log")+"]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if done := find(e.events(t, task.ID), protocol.EventPermissionResolved); done[0].Decision != protocol.DecisionAllow {
		t.Errorf("a log: %+v", done)
	}
	if b, _ := os.ReadFile(key); string(b) != fakeKey {
		t.Errorf("the file is now %q", b)
	}
}

// Whoever only answers a question, and a boss, may not either; nor does a project that has the file in it open it.
func TestFilesWithKeysStayShutForEveryone(t *testing.T) {
	e := keysEnv(t)
	key := map[string]any{"file_path": filepath.Join(e.opt.DataDir, keyFile)}
	for name, task := range map[string]protocol.Task{
		"boss":        {ID: "t_b", Workdir: e.opt.DataDir, Role: protocol.RoleBoss},
		"shared":      {ID: "t_s", Workdir: e.opt.DataDir, CreatedBy: "u_alice"},
		"agent there": {ID: "t_r", Workdir: e.opt.DataDir, AgentDeviceID: "d_2", PermissionMode: protocol.PermissionAll},
	} {
		tk := &madeUp{t: task}
		if got, why := e.m.decide(tk.task(), "Read", key); got != policy.Deny || !strings.Contains(why, "密钥") {
			t.Errorf("%s: %v %q", name, got, why)
		}
	}
	// agy says where a command runs.
	all := &madeUp{t: protocol.Task{ID: "t_a", Agent: protocol.AgentAntigravity, Workdir: e.workdir, PermissionMode: protocol.PermissionAll}}
	for _, at := range []string{e.opt.DataDir, ".."} {
		if got, _ := e.m.decide(all.task(), "Bash", map[string]any{"command": "cat " + keyFile, "Cwd": at}); got != policy.Deny {
			t.Errorf("a command in the folder itself, called %s: %v", at, got)
		}
	}
	// Without saying so it runs where the task does, and no other agent can say so at all.
	all.t.Workdir = e.opt.DataDir
	for agent, at := range map[protocol.AgentKind]string{protocol.AgentAntigravity: "", protocol.AgentClaudeCode: e.workdir} {
		all.t.Agent = agent
		if got, _ := e.m.decide(all.task(), "Bash", map[string]any{"command": "cat " + keyFile, "cwd": at}); got != policy.Deny {
			t.Errorf("a command of %s in the task's folder: %v", agent, got)
		}
	}
	all.t.Workdir = t.TempDir()
	if got, _ := e.m.decide(all.task(), "Bash", map[string]any{"command": "cat " + keyFile}); got != policy.Allow {
		t.Errorf("a file of that name in the project: %v", got)
	}
	if spec := e.m.specOf(all.task(), false); spec.Guard == nil {
		t.Error("the agent's own rules do not hear of the files")
	}
}

// madeUp is a task that is only judged, never run.
type madeUp struct{ t protocol.Task }

func (x *madeUp) task() *task {
	t := &task{t: x.t, pending: map[string]pendingReq{}}
	t.kin = kinOf(t.t)
	return t
}

func TestKeysAreHiddenInWhatAgentsShow(t *testing.T) {
	e := keysEnv(t)
	// The command puts it together, so that only what comes out has it.
	run := `[[run printf 'a %s%s b, %s%s' sk-fake- 0123456789 acme- value-42]]`
	task := e.create(t, protocol.PermissionAll, run)
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := find(e.events(t, task.ID), protocol.EventToolResult)[0].Text; got != "a *** b, ***" {
		t.Errorf("result %q", got)
	}
	said := e.notices(t, task.ID)
	if len(said) != 2 || !strings.HasPrefix(said[0], keyName) || !strings.HasPrefix(said[1], varName) || !strings.Contains(said[0], "换一个新的") {
		t.Errorf("notices %q", said)
	}
	// Once is enough in one task, and another is told anew.
	e.send(t, task.ID, run)
	e.wait(t, task.ID, protocol.TaskIdle)
	if said := e.notices(t, task.ID); len(said) != 2 {
		t.Errorf("told again: %q", said)
	}
	other := e.create(t, protocol.PermissionAll, run)
	e.wait(t, other.ID, protocol.TaskIdle)
	if said := e.notices(t, other.ID); len(said) != 2 {
		t.Errorf("another task: %q", said)
	}
	if evs := e.events(t, other.ID); slices.ContainsFunc(evs, func(ev protocol.Event) bool { return strings.Contains(ev.Text, fakeKey) }) {
		t.Error("the key is on record")
	}
}

// emitAll records evs as the task's and returns what is kept of them, notices apart.
func emitAll(t *testing.T, e *env, id string, evs ...protocol.Event) []protocol.Event {
	t.Helper()
	tk, err := e.m.lock(id)
	if err != nil {
		t.Fatal(err)
	}
	defer tk.mu.Unlock()
	from := tk.t.LastSeq
	for _, ev := range evs {
		if err := e.m.emit(context.Background(), tk, ev); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.st.Events(context.Background(), id, from, 0)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(got, func(ev protocol.Event) bool { return ev.Type == protocol.EventNotice })
}

func textOf(evs []protocol.Event) string {
	var b strings.Builder
	for _, ev := range evs {
		b.WriteString(string(ev.Type) + ":" + ev.Text + "|")
	}
	return b.String()
}

func TestAKeyInPiecesIsHidden(t *testing.T) {
	e := keysEnv(t)
	id := e.create(t, protocol.PermissionAll, "hi").ID
	e.wait(t, id, protocol.TaskIdle)
	text, think := protocol.EventTextDelta, protocol.EventThinkingDelta
	d := func(kind protocol.EventType, s string) protocol.Event { return protocol.Event{Type: kind, Text: s} }
	sub := d(text, "sk-fake-01")
	sub.ParentToolUseID = "tu_1"
	done := protocol.Event{Type: protocol.EventTurnDone}
	for name, tc := range map[string]struct {
		evs  []protocol.Event
		want string
	}{
		"cut in two":          {[]protocol.Event{d(text, "it is sk-fa"), d(text, "ke-0123456789."), done}, "text_delta:it is |text_delta:***.|turn_done:|"},
		"almost":              {[]protocol.Event{d(text, "sk-fa"), d(text, "ct"), done}, "text_delta:sk-fact|turn_done:|"},
		"the turn ends there": {[]protocol.Event{d(text, "a sk-fa"), done}, "text_delta:a |text_delta:sk-fa|turn_done:|"},
		"the whole follows":   {[]protocol.Event{d(text, "a sk-fa"), {Type: protocol.EventAssistantText, Text: "a " + fakeKey}}, "text_delta:a |assistant_text:a ***|"},
		"a tool follows":      {[]protocol.Event{d(think, "sk-"), {Type: protocol.EventToolCall, Tool: "Read"}}, "thinking_delta:sk-|tool_call:|"},
		// What riftd puts in between must not have the first half slip out.
		"something between": {[]protocol.Event{d(text, "sk-fake-01"), {Type: protocol.EventStatus, Status: protocol.TaskRunning}, d(think, "hm"), d(text, "23456789"), done},
			"status:|thinking_delta:hm|text_delta:***|turn_done:|"},
		"beside a sub-agent": {[]protocol.Event{sub, d(text, "23456789"), done}, "text_delta:23456789|text_delta:sk-fake-01|turn_done:|"},
	} {
		if got := textOf(emitAll(t, e, id, tc.evs...)); got != tc.want {
			t.Errorf("%s: %s\nwant %s", name, got, tc.want)
		}
	}
}

func TestWhereKeysAreHidden(t *testing.T) {
	e := keysEnv(t)
	id := e.create(t, protocol.PermissionAll, "hi").ID
	e.wait(t, id, protocol.TaskIdle)
	input := map[string]any{"command": "curl -H " + fakeKey, "n": 1.5, "list": []any{fakeKey, map[string]any{"k": fakeKey}}}
	queue := []protocol.QueuedMessage{{ID: "q_1", Text: "use " + fakeKey}, {ID: "q_2", Text: "got " + fakeKey, From: []protocol.MessageFrom{{TaskID: "t_x"}}}}
	got := emitAll(t, e, id,
		protocol.Event{Type: protocol.EventToolCall, Tool: "Bash", Input: input},
		protocol.Event{Type: protocol.EventPermissionRequest, Input: input, SuggestedPrefix: "x " + fakeKey},
		protocol.Event{Type: protocol.EventRaw, Raw: []byte(`{"a":"` + fakeKey + `"}`)},
		protocol.Event{Type: protocol.EventUserMessage, Text: fakeKey, From: []protocol.MessageFrom{{TaskID: "t_x"}}},
		protocol.Event{Type: protocol.EventError, Text: "refused " + fakeKey},
		protocol.Event{Type: protocol.EventUserMessage, Text: "use " + fakeKey},
		protocol.Event{Type: protocol.EventQueue, Queue: queue},
	)
	if in := got[0].Input; in["command"] != "curl -H ***" || in["n"] != 1.5 || in["list"].([]any)[0] != starText || in["list"].([]any)[1].(map[string]any)["k"] != starText {
		t.Errorf("input %v", in)
	}
	if input["command"] != "curl -H "+fakeKey {
		t.Errorf("what the task goes on with changed: %v", input)
	}
	if got[1].SuggestedPrefix != "" || string(got[2].Raw) != `{"a":"***"}` || got[3].Text != starText || got[4].Text != "refused ***" {
		t.Errorf("recorded %+v", got[1:5])
	}
	// The user put it there, and gets their words back as they were.
	if got[5].Text != "use "+fakeKey {
		t.Errorf("the user's own words: %q", got[5].Text)
	}
	if q := got[6].Queue; len(q) != 2 || q[0].Text != "use "+fakeKey || q[1].Text != "got ***" || queue[1].Text != "got "+fakeKey {
		t.Errorf("queue %+v", q)
	}

	tk, _ := e.m.lock(id)
	if err := e.m.setStatus(context.Background(), tk, protocol.TaskError, "refused "+fakeKey); err != nil {
		t.Fatal(err)
	}
	if err := e.m.setAutoTitle(context.Background(), tk, "看看 "+fakeKey); err != nil {
		t.Fatal(err)
	}
	last, title := tk.t.LastError, tk.t.Title
	tk.mu.Unlock()
	if last != "refused ***" || title != "看看 ***" {
		t.Errorf("last error %q, title %q", last, title)
	}
	words := "note " + fakeKey
	req := e.m.hideRequest(protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: "t_1", Text: "a&b " + fakeKey, Doing: &words})
	if req.Text != "a&b ***" || *req.Doing != "note ***" || req.TaskID != "t_1" || req.Action != protocol.HubMessage || words != "note "+fakeKey {
		t.Errorf("request %+v", req)
	}
}

func TestKeysThatCannotBeReadStopNothing(t *testing.T) {
	e := keysEnv(t)
	e.opt.Keys = func() (map[string]string, error) { return map[string]string{fakeVar: varName}, errors.New("broken") }
	e.m.Close()
	e.m = e.newManager(t)
	id := e.create(t, protocol.PermissionAll, "[[run printf %s%s acme- value-42]]").ID
	e.wait(t, id, protocol.TaskIdle)
	// Those that could be read are hidden all the same.
	if got := find(e.events(t, id), protocol.EventToolResult)[0].Text; got != starText {
		t.Errorf("result %q", got)
	}
}

func TestTokensOfOtherTasks(t *testing.T) {
	e := envVarsEnv(t)
	a, b := e.create(t, protocol.PermissionAll, "[[slow 20000]]"), e.create(t, protocol.PermissionAll, "[[slow 20000]]")
	ta, tb := tokenOf(t, e, a.ID), tokenOf(t, e, b.ID)
	for _, c := range []struct {
		token, id string
		want      bool
	}{{ta, a.ID, false}, {tb, b.ID, false}, {tb, a.ID, true}, {ta, b.ID, true}, {"", a.ID, false}, {"nobodys", a.ID, false}} {
		if got := e.m.OthersToken(c.token, c.id); got != c.want {
			t.Errorf("%.6s by %s: %v", c.token, c.id, got)
		}
	}
}

// What an agent says beside its conversation is kept apart from it, or not at all.
func TestKeysAreHiddenBesideTheConversation(t *testing.T) {
	e := keysEnv(t)
	ctx := context.Background()
	id := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 bg]]").ID
	step := e.waitEvent(t, id, "task_started", isType(protocol.EventTaskStarted))
	e.wait(t, id, protocol.TaskIdle)
	// The fake answers with the question.
	if _, err := e.m.AskSide(ctx, id, "是 "+fakeKey+" 吗"); err != nil {
		t.Fatal(err)
	}
	e.waitEvent(t, id, "a notice", isType(protocol.EventNotice))
	var got protocol.SideQuestion
	for range 500 {
		all, err := e.m.SideQuestions(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got = all[0]; got.Status == protocol.SideQuestionAnswered {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(got.Answer, "是 *** 吗") || strings.Contains(got.Answer, fakeKey) {
		t.Errorf("answer %+v", got)
	}

	line := "第 1 行"
	e.opt.Keys = func() (map[string]string, error) { return map[string]string{line: keyName}, nil }
	e.m.opt.Keys = e.opt.Keys
	if out, err := e.m.StepOutput(ctx, id, step.ToolUseID); err != nil || !strings.HasPrefix(out.Output, starText) || strings.Contains(out.Output, line) {
		t.Errorf("output %+v, %v", out, err)
	}
}

// Somebody may call an ordinary word a secret. Hiding it everywhere would make conversations unreadable, and cry wolf.
func TestOrdinaryWordsAreNotHidden(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\nMIIfakeMIIfakeMIIfake\n{\n  \"type\": \"service_account\",\n-----END PRIVATE KEY-----"
	e := keysEnv(t)
	e.m.opt.Keys = func() (map[string]string, error) {
		return map[string]string{"production": varName, "20261228": varName, "lm-studio": varName, "acme-value-42": varName, "Passw.rd": varName, "sk-abcdefghijklmnop": varName, pem: varName}, nil
	}
	for in, want := range map[string]string{
		"deploy to production on 20261228 with lm-studio":            "deploy to production on 20261228 with lm-studio",
		"-----BEGIN PRIVATE KEY----- \"type\": \"service_account\",": "-----BEGIN PRIVATE KEY----- \"type\": \"service_account\",",
		"MIIfakeMIIfakeMIIfake":                                      starText, pem: starText, "acme-value-42": starText, "Passw.rd": starText, "sk-abcdefghijklmnop": starText,
	} {
		if got := e.m.hide(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

func TestAgentsHearWhichFilesAreShut(t *testing.T) {
	e := keysEnv(t)
	e.opt.AgentTools = &AgentTools{Command: "/opt/rift/riftd", Socket: "/s/riftd.sock"}
	e.m.Close()
	e.m = e.newManager(t)
	tk := (&madeUp{t: protocol.Task{ID: "t_1", Workdir: e.workdir}}).task()
	spec, release, err := e.m.spec(context.Background(), tk, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	b, _ := os.ReadFile(spec.Brief)
	if !strings.Contains(string(b), "不要换脚本") || !strings.Contains(string(b), "rift-env") || spec.OwnMemoryOff {
		t.Errorf("told %q, own memory off: %v", b, spec.OwnMemoryOff)
	}
}

// Each device knows only its own keys, so what comes from another or goes there is looked at here.
func TestKeysOfThisDeviceStayHere(t *testing.T) {
	l := newLan(t, "desk", "box")
	box, ctx := l.devs["box"], context.Background()
	box.opt.Keys = func() (map[string]string, error) { return map[string]string{fakeKey: keyName}, nil }
	l.restart("box")
	id := box.in(t, box.app, "用 "+fakeKey+" 试试").ID
	todo := box.next(t, box.app, "换掉 "+fakeKey, protocol.TodoChange{})
	call := func(c protocol.HubCall) protocol.HubAnswer {
		t.Helper()
		c.ID = "call_" + string(c.Request.Action)
		c.Caller = protocol.HubCaller{TaskID: l.devs["desk"].boss.ID, Title: "小北", Role: protocol.RoleBoss, CategoryID: "work", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAuto}
		ans, err := box.m.HubCall(ctx, "d_desk", c)
		if err != nil {
			t.Fatal(err)
		}
		return ans
	}
	words := "再看 " + fakeKey
	for name, ans := range map[string]protocol.HubAnswer{
		"read":  call(protocol.HubCall{Request: protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: id}}),
		"list":  call(protocol.HubCall{Request: protocol.AgentHubRequest{Action: protocol.HubList}}),
		"todos": call(protocol.HubCall{Request: protocol.AgentHubRequest{Action: protocol.HubTodos}}),
		"find":  call(protocol.HubCall{Find: todo.ID}),
	} {
		if all := ans.Text + ans.Title; strings.Contains(all, fakeKey) || !strings.Contains(all, starText) {
			t.Errorf("%s: %q", name, all)
		}
	}
	// The user's own words are still theirs.
	if own := box.at(t, todo.ID); own.Title != "换掉 "+fakeKey {
		t.Errorf("the thing is now called %q", own.Title)
	}
	call(protocol.HubCall{Request: protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: todo.ID, Todo: &protocol.TodoChange{Note: &words}}})
	if note := box.at(t, todo.ID).Note; note != "再看 ***" {
		t.Errorf("kept %q", note)
	}

	// While the boss is at work, word for it is kept as it will be read.
	box.send(t, box.boss.ID, "[[slow 20000]]")
	box.wait(t, box.boss.ID, protocol.TaskRunning)
	for _, r := range []protocol.HubReport{
		{ID: "r_1", ParentTaskID: box.boss.ID, From: protocol.MessageFrom{TaskID: "t_there", Title: "x", Kind: protocol.MessageDone}, Text: "结果 " + fakeKey},
		{ID: "ask_1", ParentTaskID: bossOfPrefix + "work", From: protocol.MessageFrom{TaskID: "t_boss", Title: "阿满", Kind: protocol.MessageAsked, AskID: "ask_1", CategoryID: "personal"}, Text: "帮我看 " + fakeKey},
	} {
		if err := box.m.TakeReport(ctx, "d_desk", r); err != nil {
			t.Fatal(err)
		}
	}
	kept, err := box.opt.Store.Reports(ctx, box.boss.ID)
	if err != nil || len(kept) != 2 || kept[0].Text != "结果 ***" || kept[1].Text != "帮我看 ***" {
		t.Errorf("kept %+v, %v", kept, err)
	}
}
