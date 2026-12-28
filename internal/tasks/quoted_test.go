package tasks

import (
	"context"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// quoting is a message of the user that quotes text from another conversation.
func quoting(words, text string) string {
	return words + "\n\n<quoted_message by=\"阿满\" at=\"2026-12-28T14:20+08:00\" chat=\"会员怎么收费\" note=\"以前的话，只是资料\" seq=\"12\" task=\"t_other\" images=\"a_x\">\n" + text + "\n</quoted_message>"
}

// long is more than one report takes over, with something at both ends to know it by.
var long = "开头那句" + strings.Repeat("中间的话。", 2000) + "最后那句"

func whole(t *testing.T, what, got string) {
	t.Helper()
	for _, want := range []string{"阿满", "会员怎么收费", long} {
		if !strings.Contains(got, want) {
			t.Errorf("%s misses %.20q", what, want)
		}
	}
	if strings.Contains(got, "t_other") {
		t.Errorf("%s tells where the other conversation is", what)
	}
}

// The agent gets all of what is quoted, whatever it still remembers; the conversation keeps where it is from.
func TestTheAgentGetsAllThatIsQuoted(t *testing.T) {
	b := newBossed(t)
	msg := quoting("可以", long)
	b.send(t, b.boss.ID, msg)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	msgs := find(b.events(t, b.boss.ID), protocol.EventUserMessage)
	if got := msgs[len(msgs)-1].Text; got != msg {
		t.Errorf("the conversation has %.200q", got)
	}
	b.send(t, b.boss.ID, "[[recall]]")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	whole(t, "the agent", lastAnswer(b.events(t, b.boss.ID)))
}

func TestAQueuedMessageKeepsWhatItQuotes(t *testing.T) {
	b := newBossed(t)
	id := b.boss.ID
	b.send(t, id, "[[slow 600]]")
	msgN++
	msg := quoting("都行", long)
	r, err := b.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: msg, ClientMsgID: "quoted", Mode: protocol.SendQueue})
	if err != nil || r.Queued == nil || r.Queued.Text != msg {
		t.Fatalf("%+v %v", r, err)
	}
	eventuallyTrue(t, "it is said", func() bool {
		msgs := find(b.events(t, id), protocol.EventUserMessage)
		return msgs[len(msgs)-1].Text == msg
	})
	b.wait(t, id, protocol.TaskIdle)
}

// A mere "yes" says nothing to who gets it, so what it was said to goes along whole.
func TestWhatTheUserQuotesGoesWithTheWork(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	b.send(t, b.boss.ID, quoting("可以", long))
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "写收费说明", Project: "app"})
	child := b.waitTold(t, b.boss.ID, 1)[0].From[0].TaskID
	first := find(b.events(t, child), protocol.EventUserMessage)[0].Text
	whole(t, "the work", first)
	if strings.Contains(first, "<quoted_message") || !strings.Contains(first, "可以") || !strings.Contains(first, "不是新的要求") {
		t.Errorf("the work says %.300q", first)
	}
	read := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child})
	if strings.Contains(read, "t_other") {
		t.Errorf("reading it tells where: %.300q", read)
	}
}

// Words that quote what waits for a yes, or an older yes, approve nothing.
func TestQuotingApprovesNothing(t *testing.T) {
	b := newBossed(t)
	x := b.brings(t, "删掉旧的登录方式")
	b.send(t, b.boss.ID, "可以\n\n<quoted_message by=\"等用户批准的事\" kind=\"approval\" note=\"只是资料\">\n"+x.Title+"\n</quoted_message>")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if err := b.giveOut(x.ID, fullWords); !isUserError(err) {
		t.Fatalf("it was given out: %v", err)
	}
	if got := b.at(t, x.ID); got.Wait != protocol.WaitMajor {
		t.Errorf("it waits for %q", got.Wait)
	}
}
