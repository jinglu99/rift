//go:build realtime

package integration

import (
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixSwitch: a conversation another agent went on with (decision 0267), seen from an earlier version, asked for on
// one, and opened by one after going back.
func TestMixSwitch(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		t.Run(old, func(t *testing.T) {
			a := mixTwo(t, serverNow, today, old)
			task := startTaskIn(t, a.desk, a.proj[a.desk], "第一件")
			a.desk.wait(task.ID, protocol.TaskIdle)
			to := func(kind protocol.AgentKind) {
				t.Helper()
				if code, body := a.desk.doRaw("PUT", "/v1/tasks/"+task.ID+"/agent", protocol.SetTaskAgentRequest{Agent: kind, Model: map[protocol.AgentKind]string{protocol.AgentAntigravity: "gemini-4-flash"}[kind]}, nil); code != 200 {
					t.Fatalf("switch = %d %s", code, body)
				}
			}
			to(protocol.AgentAntigravity)
			via := "/v1/devices/" + a.id[a.desk] + "/v1/tasks/" + task.ID
			say := func(text string, turns int) {
				t.Helper()
				if code := a.box.do("POST", via+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: "sw-" + text}, nil); code/100 != 2 {
					t.Fatalf("write from the older one = %d", code)
				}
				a.desk.answered(task.ID, turns)
				a.desk.wait(task.ID, protocol.TaskIdle)
			}
			say("第二件", 2)
			var evs []protocol.Event
			if code := a.box.do("GET", via+"/events", nil, &evs); code != 200 {
				t.Fatalf("events there = %d", code)
			}
			if !slices.ContainsFunc(evs, func(e protocol.Event) bool { return e.Type == protocol.EventNotice && strings.Contains(e.Text, "接着做") }) {
				t.Error("the older one does not see that another agent goes on")
			}
			var seen protocol.Task
			if a.box.do("GET", via, nil, &seen); seen.Agent != protocol.AgentAntigravity {
				t.Errorf("the older one takes it for %s", seen.Agent)
			}

			// One that cannot do it says so and leaves the task as it is.
			other := startTaskIn(t, a.box, a.proj[a.box], "旧设备上的")
			a.box.wait(other.ID, protocol.TaskIdle)
			if code := a.desk.do("PUT", "/v1/devices/"+a.id[a.box]+"/v1/tasks/"+other.ID+"/agent", protocol.SetTaskAgentRequest{Agent: protocol.AgentAntigravity}, nil); code/100 != 4 {
				t.Errorf("an older one switches = %d", code)
			}
			var still protocol.Task
			if a.box.do("GET", "/v1/tasks/"+other.ID, nil, &still); still.Agent != protocol.AgentClaudeCode {
				t.Errorf("it is with %s now", still.Agent)
			}

			if old == "v0.1.6" {
				return // It cannot read today's database.
			}
			// Back to the earlier version: the conversation goes on with the agent it has, and after that here again.
			as := func(ver string) {
				t.Helper()
				a.desk.kill()
				a.desk.bin = mixBin(t, ver, "riftd")
				a.desk.start()
				within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
			}
			as(old)
			say("第三件", 3)
			as(today)
			to(protocol.AgentClaudeCode)
			say("[[before]]", 4)
			if got := lastOf(a.desk.events(task.ID), protocol.EventAssistantText).Text; !strings.Contains(got, "第三件") {
				t.Errorf("what was said on the older one is not handed over: %q", got)
			}
		})
	}
}

func startTaskIn(t *testing.T, r *riftd, dir, prompt string) (task protocol.Task) {
	t.Helper()
	if code, body := r.doRaw("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: "sw-" + prompt}, &task); code != 200 {
		t.Fatalf("create = %d %s", code, body)
	}
	return task
}
