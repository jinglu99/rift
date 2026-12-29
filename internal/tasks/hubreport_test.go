package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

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

// An image the task handed over without writing its address in the answer still reaches the boss.
func TestImageShownWithoutAddressIsInTheReport(t *testing.T) {
	h := newHub(t)
	h.begin(t, protocol.PermissionAll, "[[image_result png]]", lineage{parent: h.boss.ID})
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if len(imagesIn(got.Text)) == 0 || !strings.Contains(got.Text, "看完了") {
		t.Fatalf("told %q", got.Text)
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
