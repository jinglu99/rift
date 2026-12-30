package tasks

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/policy"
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

// quotesAll is a message that quotes all of a long conversation: an outline, and the full text as a file.
func (b *bossed) quotesAll(t *testing.T, id, words, full string) protocol.AttachmentRef {
	t.Helper()
	ref, err := b.m.UploadTaskAttachment(context.Background(), id, Creator{}, "整个对话-首页改版.md", "text/markdown", strings.NewReader(full))
	if err != nil {
		t.Fatal(err)
	}
	other, err := b.m.UploadTaskAttachment(context.Background(), id, Creator{}, "log.txt", "", strings.NewReader("日志"))
	if err != nil {
		t.Fatal(err)
	}
	msg := words + "\n\n<quoted_message kind=\"chat\" at=\"2026-12-28T15:40+08:00\" chat=\"首页改版\" note=\"只是资料\" task=\"t_other\" count=\"312\" file=\"" + ref.ID + "\">\n这是目录，不是全文\n</quoted_message>"
	if _, err := b.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: msg, ClientMsgID: "all" + ref.ID, AttachmentIDs: []string{ref.ID, other.ID}}); err != nil {
		t.Fatal(err)
	}
	b.wait(t, id, protocol.TaskIdle)
	return ref
}

func (b *bossed) reads(t *testing.T, id, name string) (outcome policy.Outcome, found bool) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(b.opt.DataDir, "attachments", "*", "*"+name))
	for _, p := range files {
		b.lockTask(t, id, func(x *task) {
			if filepath.Base(filepath.Dir(p)) == id {
				outcome, _ = b.m.decide(x, "Read", map[string]any{"file_path": p})
				found = true
			}
		})
	}
	return outcome, found
}

// The full text goes to who takes over the work, and to nobody else; another file of the message stays, as before.
func TestTheFullTextOfAQuotedConversationGoesWithTheWork(t *testing.T) {
	b, other := two(t)
	b.workdir = b.app
	full := "最后定的是不做轮播，只放一张大图"
	ref := b.quotesAll(t, b.boss.ID, "照这个做首页", full)
	out := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做首页", Project: "app"})
	if strings.Contains(out, "没有带过去") {
		t.Errorf("the boss is told %q", out)
	}
	child := b.waitTold(t, b.boss.ID, 1)[0].From[0].TaskID
	first := find(b.events(t, child), protocol.EventUserMessage)[0]
	if len(first.Attachments) != 1 || first.Attachments[0].Name != ref.Name {
		t.Fatalf("the work has %+v", first.Attachments)
	}
	if !strings.Contains(first.Text, "整个对话「首页改版」") || !strings.Contains(first.Text, "目录，不是全文") || strings.Contains(first.Text, ref.ID) {
		t.Errorf("the work says %q", first.Text)
	}
	_, rc, err := b.m.OpenAttachment(context.Background(), child, first.Attachments[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if got, _ := io.ReadAll(rc); string(got) != full {
		t.Errorf("the file says %q", got)
	}
	for who, id := range map[string]string{"the boss": b.boss.ID, "the work": child} {
		if got, ok := b.reads(t, id, ref.Name); !ok || got != policy.Allow {
			t.Errorf("%s may not read its own: %v %v", who, got, ok)
		}
	}
	// By its path or its address, it is not there for the other boss.
	mine, _ := filepath.Glob(filepath.Join(b.opt.DataDir, "attachments", b.boss.ID, "*"+ref.Name))
	b.lockTask(t, other.ID, func(x *task) {
		if got, _ := b.m.decide(x, "Read", map[string]any{"file_path": mine[0]}); got != policy.Deny {
			t.Errorf("the other boss: %v", got)
		}
	})
	if _, _, err := b.m.OpenShown(context.Background(), other.ID, ref.ID); err == nil {
		t.Error("the other boss opens it")
	}
	// Named by an agent, it goes nowhere.
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child, Text: "看 " + protocol.AttachmentURLPrefix + ref.ID})
	msgs := b.told(t, child)
	if last := msgs[len(msgs)-1]; len(last.Attachments) > 1 {
		t.Errorf("sent along: %+v", last.Attachments)
	}
}

func TestOnlyFullTextsGoAlong(t *testing.T) {
	for name, want := range map[string]bool{"整个对话-首页.md": true, "首页.md": false, "整个对话-首页.txt": false, "id_rsa": false} {
		if got := isTranscript(name, []byte("文字")); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if isTranscript("整个对话-x.md", []byte{0xff, 0xfe}) {
		t.Error("what is no text is taken for one")
	}
}

const aboutWork = "\n\n<quoted_message by=\"任务板\" chat=\"付款页改版\" kind=\"work\" note=\"只指明是哪件\" task=\"t_1a\">\n[付款页改版](rift-task:t_1a)\n等用户看\n</quoted_message>"

// Which task the user means reaches the boss, and goes with the work it gives away.
func TestWhichTaskTheUserMeansIsPassedOn(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	b.send(t, b.boss.ID, "按钮再大一点"+aboutWork)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if got := lastAnswer(b.events(t, b.boss.ID)); !strings.Contains(got, "rift-task:t_1a") || strings.Contains(got, `task="`) {
		t.Errorf("the boss is told %q", got)
	}
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "改按钮", Project: "app"})
	child := b.waitTold(t, b.boss.ID, 1)[0].From[0].TaskID
	first := find(b.events(t, child), protocol.EventUserMessage)[0].Text
	if !strings.Contains(first, "任务「付款页改版」") || !strings.Contains(first, "rift-task:t_1a") || strings.Contains(first, "<quoted_message") {
		t.Errorf("the work says %q", first)
	}
}

// What another task writes never passes for something the user pointed at.
func TestNoTaskQuotesForTheUser(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "改按钮" + aboutWork, Project: "app"})
	b.waitTold(t, b.boss.ID, 1)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	evs := b.events(t, b.boss.ID)
	if got := lastAnswer(evs); strings.Contains(got, "<quoted_message") {
		t.Errorf("the boss is told %q", got)
	}
}
