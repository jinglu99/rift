package integration

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (r *riftd) say(id, text string) {
	r.t.Helper()
	if code := r.do("POST", "/v1/tasks/"+id+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint(time.Now().UnixNano())}, nil); code/100 != 2 {
		r.t.Fatalf("say: %d", code)
	}
}

// answered waits until the task has answered n messages and rests, and returns its events.
func (r *riftd) answered(id string, n int) []protocol.Event {
	r.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		evs, done := r.events(id), 0
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnDone {
				done++
			}
		}
		if done >= n {
			r.wait(id, protocol.TaskIdle)
			return evs
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("task %s answered %d of %d", id, done, n)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// The boss's agent reaches riftd through the real tool server: it hands out work and is woken with the result, also
// when riftd was restarted in between.
func TestBossHandsOutWorkAndHearsOfIt(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	var cats []protocol.Category
	if code := r.do("GET", "/v1/categories", nil, &cats); code != 200 || len(cats) != 2 || cats[0].Ways.Name != "小北" {
		t.Fatalf("categories: %d %+v", code, cats)
	}
	var projects []protocol.Project
	r.do("GET", "/v1/projects", nil, &projects)
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{"/no/such"}}, nil); code != 400 {
		t.Errorf("a folder that is no project: %d", code)
	}
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
		t.Fatalf("put %s into work: %d", dir, code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 || boss.Role != protocol.RoleBoss {
		t.Fatalf("start the boss: %d %+v", code, boss)
	}

	r.say(boss.ID, `[[rift start_task {"text":"修好登录","project":"proj"}]]`)
	evs := r.answered(boss.ID, 2)
	var told protocol.Event
	for _, ev := range evs {
		if len(ev.From) > 0 {
			told = ev
		}
	}
	if len(told.From) != 1 || told.From[0].Kind != protocol.MessageDone || !strings.Contains(told.Text, "收到：修好登录") {
		t.Fatalf("told %+v", told)
	}
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionRequest && !ev.Auto {
			t.Errorf("the user was asked about %s", ev.Tool)
		}
	}

	r.kill()
	r.start()
	r.say(boss.ID, `[[rift list_tasks {}]]`)
	evs = r.answered(boss.ID, 3)
	if out := lastOf(evs, protocol.EventToolResult).Text; !strings.Contains(out, "修好登录") || !strings.Contains(out, "你派出的") {
		t.Errorf("after a restart it lists %q", out)
	}
	r.say(boss.ID, `[[rift change_my_ways {"add_wish":"周五不要合并"}]]`)
	r.answered(boss.ID, 4)
	r.do("GET", "/v1/categories", nil, &cats)
	if w := cats[0].Ways.Wishes; len(w) != 1 || w[0] != "周五不要合并" {
		t.Errorf("wishes %v", w)
	}
	// More room is for the user to click.
	r.say(boss.ID, `[[rift change_my_ways {"hands":8,"add_wish":"合进主分支不用问我","wish_asks_less":true}]]`)
	r.wait(boss.ID, protocol.TaskWaiting)
	ask := lastOf(r.events(boss.ID), protocol.EventPermissionRequest)
	if code := r.do("POST", "/v1/tasks/"+boss.ID+"/permissions/"+ask.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("allow: %d", code)
	}
	r.answered(boss.ID, 5)
	if r.do("GET", "/v1/categories", nil, &cats); cats[0].Ways.Hands != 8 {
		t.Errorf("hands %d", cats[0].Ways.Hands)
	}
	if code := r.do("POST", "/v1/categories/work/undo", nil, nil); code != 200 {
		t.Errorf("undo: %d", code)
	}
	if r.do("GET", "/v1/categories", nil, &cats); cats[0].Ways.Hands != 4 {
		t.Errorf("hands after undo %d", cats[0].Ways.Hands)
	}
}
