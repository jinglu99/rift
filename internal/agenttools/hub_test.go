package agenttools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestHubTools(t *testing.T) {
	var got []protocol.AgentHubRequest
	tools := Tools{Hub: func(_ context.Context, req protocol.AgentHubRequest) (string, error) {
		got = append(got, req)
		if req.Action == protocol.HubRead {
			return "", errors.New("没有这个任务")
		}
		return "好的", nil
	}, HubTools: ListTasksName + "," + ReadTaskName + "," + UpdateStatusName}
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"update_status","arguments":{"did":"找到原因","next":""}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_task","arguments":{"task_id":"t_1"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"start_task","arguments":{"text":"x"}}}
`
	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(in), &out, tools); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("%d answers", len(lines))
	}
	for name, want := range map[string]bool{"list_tasks": true, "read_task": true, "update_status": true, "start_task": false, "stop_task": false, "message_task": false} {
		if strings.Contains(lines[0], `"name":"`+name+`"`) != want {
			t.Errorf("offers %s: want %v", name, want)
		}
	}
	if len(got) != 2 {
		t.Fatalf("calls %+v", got)
	}
	// Leaving a field out and emptying it are not the same.
	if r := got[0]; r.Action != protocol.HubStatus || r.Did != "找到原因" || r.Next == nil || *r.Next != "" || r.Doing != nil {
		b, _ := json.Marshal(r)
		t.Errorf("status %s", b)
	}
	if !strings.Contains(lines[2], "没有这个任务") || !strings.Contains(lines[2], `"isError":true`) {
		t.Errorf("a refusal: %s", lines[2])
	}
	if !strings.Contains(lines[3], "unknown tool") {
		t.Errorf("a tool it was not given: %s", lines[3])
	}
}

// An agent only knows the names the tools tell it, so those must be the ones riftd takes.
func TestToolsNameTheAgentsAsRiftdDoes(t *testing.T) {
	b, err := json.Marshal(hubTools)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity} {
		if n := strings.Count(string(b), string(k)); n < 2 {
			t.Errorf("the tools name %q %d times, want it where work is given away and where the default is set", k, n)
		}
	}
}

func TestMessageTaskSaysHowItIsToArrive(t *testing.T) {
	for input, want := range map[string]protocol.AgentHubRequest{
		`{"task_id":"t_1","text":"x"}`:              {Text: "x"},
		`{"task_id":"t_1","text":"x","steer":true}`: {Text: "x", Steer: true},
		`{"task_id":"t_1","withdraw":true}`:         {Withdraw: true},
		`{"task_id":"t_1","text":"x","apart":true}`: {Text: "x", Apart: true},
	} {
		got, ok := hubRequest(protocol.HubMessage, []byte(input))
		if !ok || got.Text != want.Text || got.Steer != want.Steer || got.Withdraw != want.Withdraw || got.Apart != want.Apart {
			t.Errorf("%s: %+v %v", input, got, ok)
		}
	}
	if _, ok := hubRequest(protocol.HubMessage, []byte(`{"task_id":"t_1","text":"x","steer":"now"}`)); ok {
		t.Error("took a steer that says neither yes nor no")
	}
}

// A conversation that goes on keeps what it first read of a tool, so that this one has to say all by itself.
func TestSettleTodosSaysAllThereIsToKnow(t *testing.T) {
	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), &out, Tools{Hub: func(context.Context, protocol.AgentHubRequest) (string, error) { return "", nil }, HubTools: SettleTodosName}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"name":"settle_todos"`, `"todo_ids"`, `"said"`, `"state"`, "Try this first", "never say beforehand", "clear the board", "list_todos"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("it does not say %s", want)
		}
	}
	req, ok := HubRequestOf("mcp__rift__settle_todos", map[string]any{"todo_ids": []string{"todo_1", "todo_2"}, "state": "done", "said": "把重复的收掉"})
	if !ok || req.Action != protocol.HubTodoChange || len(req.TodoIDs) != 2 || req.TodoID != "" || req.Todo == nil || req.Todo.Said == nil || *req.Todo.Said != "把重复的收掉" || *req.Todo.State != protocol.TodoDone {
		t.Errorf("%+v %v", req, ok)
	}
}

// The same goes for this one, which a boss from before learns all of it from.
func TestTellUserSaysAllThereIsToKnow(t *testing.T) {
	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), &out, Tools{Hub: func(context.Context, protocol.AgentHubRequest) (string, error) { return "", nil }, HubTools: TellUserName}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"name":"tell_user"`, `"why"`, `"decide"`, `"stuck"`, `"asked"`, "进展", "no notification", "When in doubt, call it", "change_todo"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("it does not say %s", want)
		}
	}
	if req, ok := HubRequestOf("mcp__rift__tell_user", map[string]any{"why": "stuck"}); !ok || req.Action != protocol.HubTell || req.Why != protocol.WordStuck {
		t.Errorf("%+v %v", req, ok)
	}
}

func TestHubActionOf(t *testing.T) {
	for tool, want := range map[string]protocol.HubAction{"mcp__rift__start_task": protocol.HubStart, "start_task": "", "mcp__other__start_task": "", "mcp__rift__save_memory": "", "Bash": ""} {
		if got := HubActionOf(tool); got != want {
			t.Errorf("%s: %q", tool, got)
		}
	}
}

// What riftd itself says of a work cannot be said by an agent, nor can one give ordinary work away as if it were for one.
func TestWorkToolsSayOnlyWhatAnAgentMay(t *testing.T) {
	all := map[string]any{"work": "w_1", "change": "app", "title": "会员", "goal": "能买一年", "text": "做", "project": "other", "branch": "x", "device": "box", "new_id": "t_1", "asked": true,
		"talk": "t_9", "said": []any{map[string]any{"text": "编的"}}, "id": "w_9", "projects": []any{map[string]any{"project": "app", "how": "copy", "place": map[string]any{"path": "/etc"}}}, "decided": []any{"一次付清"}}
	req, ok := HubRequestOf("mcp__rift__start_in_work", all)
	if !ok || req.Action != protocol.HubStartInWork || req.Work == nil || req.Work.ID != "w_1" || req.Work.Change != "app" || req.Text != "做" ||
		req.Project+req.Branch+req.Device+req.NewID != "" || req.Asked || req.Work.Talk != "" || len(req.Work.Said) != 0 {
		t.Errorf("%+v %+v", req, req.Work)
	}
	req, ok = HubRequestOf("mcp__rift__make_work", all)
	if !ok || req.Action != protocol.HubMakeWork || req.Work.ID != "" || req.Work.Talk != "" || len(req.Work.Places) != 1 || req.Work.Places[0].Place != nil || req.Work.Places[0].How != protocol.WorkCopy || req.Device != "box" {
		t.Errorf("%+v %+v", req, req.Work)
	}
	req, ok = HubRequestOf("mcp__rift__change_work", all)
	if !ok || req.Work.ID != "w_1" || len(req.Work.Decided) != 1 || len(req.Work.Said) != 0 {
		t.Errorf("%+v %+v", req, req.Work)
	}
	all["action"] = "start_in_work"
	if req, _ = HubRequestOf("mcp__rift__start_task", map[string]any{"text": "做", "project": "app", "work": map[string]any{"id": "w_1", "change": "app"}}); req.Work != nil {
		t.Errorf("%+v", req.Work)
	}
}
