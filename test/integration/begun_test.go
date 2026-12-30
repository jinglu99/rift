package integration

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// Conversations nobody has spoken in yet answer after riftd was restarted, whichever agent they are with, and know what
// was said after another restart.
func TestConversationsNobodySpokeInSurviveARestart(t *testing.T) {
	b := buildRiftd(t, "")
	if out, err := exec.Command("go", "build", "-o", filepath.Join(b.fakes, "agy"), "rift/test/fake-agents/fakeagy").CombinedOutput(); err != nil {
		t.Fatalf("build fakeagy: %v\n%s", err, out)
	}
	r := prepareRiftd(t, b, nil)
	r.start()
	dir := r.addProject()
	var boss, chat protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	if code := r.do("POST", "/v1/categories/work/chats", nil, &chat); code/100 != 2 {
		t.Fatalf("start a talk beside it: %d", code)
	}
	r.stop()

	// Nothing makes such a task with Antigravity today but riftd ending right after it stored one.
	const agy = "t_agy"
	st, err := store.Open(context.Background(), filepath.Join(r.home(), ".rift", "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CreateTask(context.Background(), protocol.Task{ID: agy, Title: "t", Agent: protocol.AgentAntigravity, Workdir: dir,
		PermissionMode: protocol.PermissionAll, Status: protocol.TaskIdle, AgentSessionID: "11111111-2222-4333-8444-555555555555"})
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Fatal(err)
	}

	ids := map[string]string{"the boss": boss.ID, "a talk beside it": chat.ID, "Antigravity": agy}
	r.start()
	for _, id := range ids {
		r.say(id, "第一句")
		r.answered(id, 1)
	}
	r.stop()
	r.start()
	for who, id := range ids {
		r.say(id, "[[recall]]")
		if got := lastOf(r.answered(id, 2), protocol.EventAssistantText).Text; got != "上一条：第一句" {
			t.Errorf("%s knows %q", who, got)
		}
	}
}

// A fork, a rewound task and a talk beside a boss whose first turn a restart cut off go on where they were, and know what
// came before.
func TestFirstTurnsOfCopiesSurviveARestart(t *testing.T) {
	r := prepareRiftd(t, buildRiftd(t, ""), nil)
	r.start()
	dir := r.addProject()
	task := func() string {
		var made protocol.Task
		if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: "前情", ClientMsgID: fmt.Sprint(time.Now().UnixNano())}, &made); code/100 != 2 {
			t.Fatalf("create: %d", code)
		}
		r.answered(made.ID, 1)
		return made.ID
	}

	var fork, boss, chat protocol.Task
	src := task()
	if code := r.do("POST", "/v1/tasks/"+src+"/fork", protocol.ForkTaskRequest{AtSeq: lastOf(r.events(src), protocol.EventTurnDone).Seq, ClientMsgID: "f"}, &fork); code/100 != 2 {
		t.Fatalf("fork: %d", code)
	}
	back := task()
	r.say(back, "不要的")
	at := lastOf(r.answered(back, 2), protocol.EventUserMessage).Seq
	if code := r.do("POST", "/v1/tasks/"+back+"/rewind", protocol.RewindRequest{AtSeq: at, Conversation: true}, nil); code != 200 {
		t.Fatalf("rewind: %d", code)
	}
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	r.say(boss.ID, "前情")
	r.answered(boss.ID, 1)
	if code := r.do("POST", "/v1/categories/work/chats", nil, &chat); code/100 != 2 {
		t.Fatalf("start a talk beside it: %d", code)
	}

	written := func() int {
		found, err := filepath.Glob(filepath.Join(r.home(), ".claude", "projects", "*", "*.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}
	ids := map[string]string{"a fork": fork.ID, "a rewound task": back, "a talk beside a boss": chat.ID}
	all := written() + len(ids)
	for _, id := range ids {
		r.say(id, "[[slow 9000]]")
	}
	for deadline := time.Now().Add(15 * time.Second); written() < all; {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d conversations are written down", written(), all)
		}
		time.Sleep(50 * time.Millisecond)
	}
	r.stop()
	r.start()
	for who, id := range ids {
		r.wait(id, protocol.TaskInterrupted)
		n := 0
		for _, ev := range r.events(id) {
			if ev.Type == protocol.EventTurnDone {
				n++
			}
		}
		r.say(id, "接着")
		r.answered(id, n+1)
		r.say(id, "[[history]]")
		if got := lastOf(r.answered(id, n+2), protocol.EventAssistantText).Text; !strings.HasPrefix(got, "历史：前情 | ") {
			t.Errorf("%s knows %q", who, got)
		}
	}
}
