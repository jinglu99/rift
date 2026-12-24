package integration

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// memoryRun starts tasks whose agent calls one of riftd's tools, and tells what the agent got back.
type memoryRun struct {
	t    *testing.T
	r    *riftd
	proj string
	n    *int
}

func (m memoryRun) call(tool, input string) (answer string, evs []protocol.Event) {
	m.t.Helper()
	*m.n++
	var task protocol.Task
	if code := m.r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: m.proj, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[rift " + tool + " " + input + "]]", ClientMsgID: "mem" + string(rune('a'+*m.n))}, &task); code/100 != 2 {
		m.t.Fatalf("create task = %d", code)
	}
	m.r.wait(task.ID, protocol.TaskIdle)
	evs = m.r.events(task.ID)
	for _, ev := range evs {
		if ev.Type == protocol.EventAssistantText {
			answer = ev.Text
		}
	}
	return answer, evs
}

func newMemoryRun(t *testing.T, r *riftd) memoryRun {
	t.Helper()
	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir = %d", code)
	}
	return memoryRun{t, r, proj, new(int)}
}

var memoryID = regexp.MustCompile(`m_[0-9a-f]{18}`)

func TestMemoryAcrossTasks(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base, serverData, _ := startRelayOnlyServerDir(t)
	r := prepareRiftd(t, b, []string{"--name", "desk"})
	log := &lockedBuffer{}
	r.stderr = log
	r.start()
	login(t, r, base)
	m := newMemoryRun(t, r)

	const body = "body-only-in-memory-db"
	said, evs := m.call("save_memory", `{"scope":"project","title":"发布流程","summary":"先跑 CI","body":"`+body+`"}`)
	id := memoryID.FindString(said)
	if id == "" {
		t.Fatalf("saving: %s", said)
	}
	noted := false
	for _, ev := range evs {
		noted = noted || ev.Type == protocol.EventMemory && ev.Memory != nil && ev.Memory.ID == id && ev.Memory.Title == "发布流程"
		if ev.Type == protocol.EventToolCall && ev.Input["body"] != nil {
			t.Errorf("the call is kept with its text: %+v", ev.Input)
		}
	}
	if !noted {
		t.Error("the conversation does not show what was remembered")
	}
	if said, _ := m.call("search_memory", `{"query":"发布"}`); !strings.Contains(said, id) || strings.Contains(said, body) {
		t.Errorf("a new task searching: %s", said)
	}

	r.kill()
	r.start()
	said, evs = m.call("read_memory", `{"id":"`+id+`"}`)
	if !strings.Contains(said, body) {
		t.Errorf("after a restart: %s", said)
	}
	for _, ev := range evs {
		if ev.Type == protocol.EventToolResult && strings.Contains(ev.Text, body) {
			t.Error("the answer is kept with the memory's text")
		}
	}

	const value = "acme-value-kept-by-rift"
	if code := r.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "ACME_APP_KEY", Value: value}, nil); code != 200 {
		t.Fatalf("add a variable = %d", code)
	}
	if said, _ := m.call("save_memory", `{"scope":"user","title":"凭证","summary":"","body":"用 `+value+`"}`); !strings.Contains(said, "ACME_APP_KEY") || !strings.Contains(said, "没有保存") || strings.Contains(said, value) {
		t.Errorf("remembering a variable's value: %s", said)
	}
	for _, text := range []string{body, value, "发布流程"} {
		if strings.Contains(log.String(), text) {
			t.Errorf("riftd's log holds %q", text)
		}
		if holdsAny(serverData, text) != "" {
			t.Errorf("the server holds %q", text)
		}
	}
}
