package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// Every round the task took since it was given work reaches the boss, even when more came in while it was at work.
func TestReportKeepsEveryRoundWhenMoreIsQueued(t *testing.T) {
	h := newHub(t)
	child := h.start(t, "[[slow 300]]")
	h.send(t, child.ID, "第二轮")
	deadline := time.Now().Add(10 * time.Second)
	var all string
	for time.Now().Before(deadline) {
		for _, ev := range h.told(t, h.boss.ID) {
			all += ev.Text
		}
		if strings.Contains(all, "完成") && strings.Contains(all, "收到：第二轮") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the boss was told %q, missing an earlier round", all)
}

// Work still running in the background reports as not done yet, and the task goes on to report again.
func TestReportWhileBackgroundStillRuns(t *testing.T) {
	h := newHub(t)
	child := h.start(t, "[[longtask bash 60000 bg]]")
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if got.From[0].Kind != protocol.MessageDone || !got.From[0].Waits || !got.From[0].More {
		t.Fatalf("from %+v", got.From[0])
	}
	if !strings.Contains(got.Text, "后台还在跑") {
		t.Fatalf("told %q", got.Text)
	}
	if _, err := h.m.Delete(context.Background(), child.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
}

// What the agent only looked at itself it has shown to nobody, so it does not go along (decision 0225).
func TestImagesOnlyLookedAtStayOutOfTheReport(t *testing.T) {
	h := newHub(t)
	h.begin(t, protocol.PermissionAll, "[[image_result png]]", lineage{parent: h.boss.ID})
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if len(imagesIn(got.Text)) != 0 || !strings.Contains(got.Text, "看完了") {
		t.Fatalf("told %q", got.Text)
	}
}

// As long as nothing new was said, looking again tells the boss nothing.
func TestWaitingForTheBackgroundIsToldOnce(t *testing.T) {
	h := newHub(t)
	child := h.begin(t, protocol.PermissionAll, "[[longtask bash 60000 bg]]", lineage{parent: h.boss.ID})
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	for range 3 {
		h.m.rested(child.ID)
		time.Sleep(60 * time.Millisecond)
	}
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	if n := len(h.told(t, h.boss.ID)); n != 1 {
		t.Fatalf("told %d times", n)
	}
	if owes, err := h.st.Owes(context.Background(), child.ID); err != nil || !owes {
		t.Fatalf("owes %v %v: what comes of it in the end would get lost", owes, err)
	}
}

func TestReportText(t *testing.T) {
	const early, since, late = "2026-12-29T01:00:00Z", "2026-12-29T02:00:00Z", "2026-12-29T03:00:00Z"
	say := func(ts, text string) protocol.Event {
		return protocol.Event{Type: protocol.EventAssistantText, TS: ts, Text: text}
	}
	const image = "![设计稿](rift-attachment://a_1)"
	call := protocol.Event{Type: protocol.EventToolCall, TS: late, Tool: policy.SendImage, ToolUseID: "u1"}
	sent := protocol.Event{Type: protocol.EventToolResult, TS: late, ToolUseID: "u1", Text: "Image ready: rift-attachment://a_1\nInclude it:\n" + image}
	other := sent
	other.ToolUseID = "u2"
	failed := sent
	failed.IsError = true
	for name, c := range map[string]struct {
		talk  []protocol.Event
		since string
		want  string
	}{
		"every round since":              {[]protocol.Event{say(early, "旧"), say(late, "一"), say(late, "二")}, since, "一\n\n二"},
		"owed from before the record":    {[]protocol.Event{say(early, "旧"), say(late, "一"), say(late, "二")}, "", "二"},
		"nothing new":                    {[]protocol.Event{say(early, "旧")}, since, ""},
		"an image left out of the words": {[]protocol.Event{call, sent, say(late, "画好了")}, since, "画好了\n\n" + image},
		"an image in the words":          {[]protocol.Event{call, sent, say(late, "看 "+image)}, since, "看 " + image},
		"an address another tool showed": {[]protocol.Event{call, other, say(late, "好")}, since, "好"},
		"an image that was not sent":     {[]protocol.Event{call, failed, say(late, "好")}, since, "好"},
	} {
		if got := reportText(c.talk, c.since); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A long answer is not cut off at 4000 characters, in the report or in read_task.
func TestLongAnswerReachesTheBossWhole(t *testing.T) {
	h := newHub(t)
	long := strings.Repeat("长", 6000) + "结尾标记"
	child := h.start(t, long)
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if !strings.Contains(got.Text, "结尾标记") {
		t.Fatalf("the report cut the answer: %d characters", len([]rune(got.Text)))
	}
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	out := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child.ID})
	if !strings.Contains(out, "结尾标记") {
		t.Fatalf("read_task cut the answer: %d characters", len([]rune(out)))
	}
}

// Several reports of one task in one message count as one task, with what it came to last.
func TestSeveralReportsOfOneTaskAreOneInFrom(t *testing.T) {
	h := newHub(t)
	h.send(t, h.boss.ID, "[[slow 1500]]")
	child := h.start(t, "[[longtask bash 60000 bg]]")
	deadline := time.Now().Add(10 * time.Second)
	for {
		reports, err := h.st.Reports(context.Background(), h.boss.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(reports) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no report was stored")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := h.m.Delete(context.Background(), child.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if len(got.From) != 1 || got.From[0].TaskID != child.ID || got.From[0].Kind != protocol.MessageGone {
		t.Fatalf("from %+v", got.From)
	}
	if !strings.Contains(got.Text, "后台还在跑") || !strings.Contains(got.Text, "被删除了") {
		t.Fatalf("told %q", got.Text)
	}
}

// What is told of work goes by the name the user reads on the board, not the one the conversation gave itself (decision
// 0239).
func TestReportsGoByTheNameOnTheBoard(t *testing.T) {
	h := newHub(t)
	out := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "排查 login SSR 白屏", Project: h.workdir, Title: "登录页白屏"})
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if got.From[0].Title != "登录页白屏" || !strings.Contains(got.Text, "## 「登录页白屏」（"+got.From[0].TaskID+"）") {
		t.Fatalf("started %q, from %+v, told %q", out, got.From[0], got.Text)
	}
}
