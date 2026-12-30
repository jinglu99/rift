package integration

import (
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// A conversation goes from one agent's real program to the other's and back, riftd restarting in between, and each knows
// what the other did (decision 0267).
func TestAnotherAgentGoesOn(t *testing.T) {
	b := buildRiftd(t, "")
	if out, err := exec.Command("go", "build", "-o", filepath.Join(b.fakes, "agy"), "rift/test/fake-agents/fakeagy").CombinedOutput(); err != nil {
		t.Fatalf("build fakeagy: %v\n%s", err, out)
	}
	r := prepareRiftd(t, b, nil)
	r.start()
	var info protocol.Info
	r.do("GET", "/v1/info", nil, &info)
	if !info.SwitchesAgent {
		t.Fatal("does not say that agents can be switched")
	}
	for _, a := range info.Agents {
		if a.Card == nil || !a.Card.TakesOver() || a.Card.Company == "" {
			t.Fatalf("%s says %+v of itself", a.Kind, a.Card)
		}
	}
	task := startTask(t, r, protocol.AgentClaudeCode, "第一件")
	r.wait(task.ID, protocol.TaskIdle)
	to := func(kind protocol.AgentKind, model string) protocol.Task {
		t.Helper()
		var got protocol.Task
		if code := r.do("PUT", "/v1/tasks/"+task.ID+"/agent", protocol.SetTaskAgentRequest{Agent: kind, Model: model}, &got); code != http.StatusOK || got.Agent != kind {
			t.Fatalf("switch to %s: %d %+v", kind, code, got)
		}
		return got
	}
	said := func(text string) string {
		t.Helper()
		turns := 0
		for _, ev := range r.events(task.ID) {
			if ev.Type == protocol.EventTurnDone {
				turns++
			}
		}
		r.say(task.ID, text)
		r.answered(task.ID, turns+1)
		r.wait(task.ID, protocol.TaskIdle)
		return lastOf(r.events(task.ID), protocol.EventAssistantText).Text
	}

	to(protocol.AgentAntigravity, "gemini-4-flash")
	if got := said("[[before]]"); !strings.Contains(got, "用户：第一件") || !strings.Contains(got, "Claude Code：") {
		t.Fatalf("told %q", got)
	}
	if got := said("[[model]]"); got != "模型：gemini-4-flash" {
		t.Fatalf("model: %q", got)
	}
	to(protocol.AgentClaudeCode, "")
	r.kill()
	r.start()
	if got := said("[[before]]"); !strings.Contains(got, "你离开这段对话以后") || !strings.Contains(got, "Antigravity：模型：") || !strings.Contains(got, "## 说过的话\n\n用户：[[before]]") {
		t.Fatalf("told %q", got)
	}
	if got := said("[[recall]]"); !strings.Contains(got, "[[before]]") {
		t.Fatalf("not its own conversation: %q", got)
	}
	r.do("GET", "/v1/tasks/"+task.ID, nil, &task)
	if task.Title != "第一件" {
		t.Fatalf("title = %q", task.Title)
	}
	if code := r.do("PUT", "/v1/tasks/"+task.ID+"/agent", protocol.SetTaskAgentRequest{Agent: "nobody"}, nil); code != http.StatusBadRequest {
		t.Fatalf("an agent there is not: %d", code)
	}
}
