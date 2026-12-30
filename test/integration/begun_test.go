package integration

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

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
