package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// bids has the user say text to the boss and waits until it is at rest.
func (h *hubEnv) bids(t *testing.T, text string) {
	t.Helper()
	h.send(t, h.boss.ID, text)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
}

// askedOf is what the latest report of child shows of the user's words, n reports into the conversation of the boss.
func (h *hubEnv) askedOf(t *testing.T, child string, n int) []protocol.AskedWords {
	t.Helper()
	var reports []protocol.Event
	eventuallyTrue(t, "it is reported", func() bool {
		reports = slices.DeleteFunc(h.told(t, h.boss.ID), func(ev protocol.Event) bool { return !slices.Contains(resultsIn(ev.From), child) })
		return len(reports) >= n
	})
	for _, a := range reports[n-1].Asked {
		if a.TaskID == child {
			return a.Words
		}
	}
	return nil
}

func texts(words []protocol.AskedWords) []string {
	out := []string{}
	for _, w := range words {
		out = append(out, w.Text)
	}
	return out
}

func wantWords(t *testing.T, got []protocol.AskedWords, want ...string) {
	t.Helper()
	if !slices.Equal(texts(got), append([]string{}, want...)) {
		t.Fatalf("shows %q, want %q", texts(got), want)
	}
}

func TestAReportShowsWhatTheUserAskedFor(t *testing.T) {
	h := newHub(t)
	h.bids(t, "登录页打开是白的，先查这个")
	child := h.start(t, "查白屏")
	got := h.askedOf(t, child.ID, 1)
	wantWords(t, got, "登录页打开是白的，先查这个")
	msgs := slices.DeleteFunc(find(h.events(t, h.boss.ID), protocol.EventUserMessage), func(ev protocol.Event) bool { return len(ev.From) > 0 })
	if said := msgs[len(msgs)-1]; got[0].Seq != said.Seq || got[0].TS != said.TS || got[0].ChatID != "" {
		t.Errorf("leads to %+v, not to %d", got[0], said.Seq)
	}
}

func TestWhatWasQuotedOrPastedIsNotTheUsersWord(t *testing.T) {
	h := newHub(t)
	h.bids(t, quoting("可以", "首页的图我想压一下"))
	child := h.start(t, "压图")
	wantWords(t, h.askedOf(t, child.ID, 1), "可以")
}

func TestOneMessageLeadsToSeveral(t *testing.T) {
	h := newHub(t)
	h.bids(t, "三件事：白屏、压图、短信")
	a, b := h.start(t, "查白屏"), h.start(t, "压图")
	wantWords(t, h.askedOf(t, a.ID, 1), "三件事：白屏、压图、短信")
	wantWords(t, h.askedOf(t, b.ID, 1), "三件事：白屏、压图、短信")
}

func TestWhatIsSaidIntoTheTurn(t *testing.T) {
	h := newHub(t)
	h.send(t, h.boss.ID, "[[slow 3000]]")
	h.waitStreaming(t, h.boss.ID)
	first := h.start(t, "第一件")
	h.sendMode(t, h.boss.ID, "再看看短信", protocol.SendSteer)
	second := h.start(t, "第二件")
	h.sendMode(t, h.boss.ID, "还有首页", protocol.SendSteer)
	h.sendMode(t, h.boss.ID, "首页的图也压一下", protocol.SendSteer)
	third := h.start(t, "第三件")
	wantWords(t, h.askedOf(t, first.ID, 1), "[[slow 3000]]")
	wantWords(t, h.askedOf(t, second.ID, 1), "再看看短信")
	// Which of the two it was nobody can tell, so both show.
	wantWords(t, h.askedOf(t, third.ID, 1), "还有首页", "首页的图也压一下")
}

func TestWhatTheUserAddsAndAsksForLater(t *testing.T) {
	h := newHub(t)
	h.bids(t, "首页太慢了")
	child := h.start(t, "[[slow 2500]]")
	h.bids(t, "商品页的图也压一下")
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "商品页也要"})
	h.wait(t, child.ID, protocol.TaskIdle)
	eventuallyTrue(t, "all of it is reported", func() bool {
		told := h.told(t, h.boss.ID)
		return len(told) > 0 && slices.Equal(texts(askedFrom(told[0], child.ID)), []string{"首页太慢了", "商品页的图也压一下"})
	})
	eventuallyTrue(t, "it owes nothing more", func() bool {
		owes, err := h.st.Owes(context.Background(), child.ID)
		return err == nil && !owes
	})
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	// Once it was told of, only what is new counts.
	h.bids(t, "按钮再大一点")
	n := len(h.told(t, h.boss.ID))
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "按钮改大"})
	wantWords(t, askedFrom(h.waitTold(t, h.boss.ID, n+1)[n], child.ID), "按钮再大一点")
}

func askedFrom(ev protocol.Event, id string) []protocol.AskedWords {
	for _, a := range ev.Asked {
		if a.TaskID == id {
			return a.Words
		}
	}
	return nil
}

func TestWhatTheBossBeginsByItselfShowsNothing(t *testing.T) {
	h := newHub(t)
	h.bids(t, "查一下白屏")
	child := h.start(t, "查白屏")
	h.askedOf(t, child.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	// The turn was about the report, not about what the user said.
	own := h.start(t, "顺手再看看")
	if got := h.askedOf(t, own.ID, 1); got != nil {
		t.Errorf("shows %q as the user's", texts(got))
	}
	for _, ev := range find(h.events(t, h.boss.ID), protocol.EventAsked) {
		// That nobody asked for it is noted, and no words are (decision 0290).
		if ev.Asked[0].TaskID == own.ID && len(ev.Asked[0].Words) > 0 {
			t.Errorf("noted %+v", ev.Asked)
		}
	}
}

func TestApprovedWorkShowsWhatTheUserAskedFor(t *testing.T) {
	b := newBossed(t)
	b.bids(t, "旧的登录方式不要了")
	x := b.brings(t, "删掉旧的登录方式")
	if err := b.giveOut(x.ID, fullWords); !isUserError(err) {
		t.Fatal(err)
	}
	b.bids(t, "先说说别的")
	b.say(t, b.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "it is being done", func() bool { return len(b.workers(t)) == 1 })
	wantWords(t, b.askedOf(t, b.workers(t)[0].ID, 1), "旧的登录方式不要了")
}

// lastSaid is the last thing the agent of id said, as it was written down.
func (h *hubEnv) lastSaid(t *testing.T, id string) protocol.Event {
	t.Helper()
	all := find(h.events(t, id), protocol.EventAssistantText)
	return all[len(all)-1]
}

func TestAHeadingShowsWhatTheUserAskedFor(t *testing.T) {
	b := newBossed(t)
	b.bids(t, "登录页打开是白的")
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查白屏", Project: "app"})
	child := b.workers(t)[0]
	b.askedOf(t, child.ID, 1)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	named := "\n\n## [修好了](rift-task:" + child.ID + ")\n好了"
	b.bids(t, "怎么样了"+named)
	wantWords(t, askedFrom(b.lastSaid(t, b.boss.ID), child.ID), "登录页打开是白的")
	b.bids(t, "正文里写 rift-task:"+child.ID)
	if got := b.lastSaid(t, b.boss.ID).Asked; got != nil {
		t.Errorf("%+v for what is no heading", got)
	}

	// A conversation beside it tells where that was said.
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, chat.ID, "那件呢"+named)
	b.wait(t, chat.ID, protocol.TaskIdle)
	got := askedFrom(b.lastSaid(t, chat.ID), child.ID)
	wantWords(t, got, "登录页打开是白的")
	if got[0].ChatID != b.boss.ID || got[0].Chat == "" {
		t.Errorf("leads to %+v", got[0])
	}
}

// What the user said in this very turn stands right above.
func TestWhatWasJustSaidIsNotShownAgain(t *testing.T) {
	h := newHub(t)
	id := h.boss.ID
	tk, err := h.m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	h.bids(t, "查一下白屏")
	child := h.start(t, "[[slow 3000]]")
	tk.mu.Lock()
	defer tk.mu.Unlock()
	text := "## [派出去了](rift-task:" + child.ID + ")"
	if got := h.m.askedAbout(context.Background(), tk, text); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	tk.turnFrom = tk.t.LastSeq
	if got := h.m.askedAbout(context.Background(), tk, text); len(got) != 1 {
		t.Errorf("a turn later: %+v", got)
	}
}

func TestWorkOnAnotherDeviceShowsWhatTheUserAskedFor(t *testing.T) {
	l := newLan(t, "desk", "box")
	a := l.devs["desk"]
	t.Setenv("HOME", a.opt.DataDir)
	a.bids(t, "登录页打开是白的")
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查白屏", Project: "app", Device: "box"}); err != nil {
		t.Fatal(err)
	}
	child := l.children("box", "desk")[0]
	wantWords(t, a.askedOf(t, child.ID, 1), "登录页打开是白的")
	for _, ev := range l.devs["box"].events(t, child.ID) {
		if ev.Type == protocol.EventAsked || ev.Asked != nil {
			t.Errorf("the other device has %+v", ev)
		}
	}
}

func TestWordsOf(t *testing.T) {
	long := strings.Repeat("长", askedLen+5)
	pasted := "<pasted_text>\n很长的日志\n</pasted_text>"
	for name, c := range map[string]struct {
		ev   protocol.Event
		want protocol.AskedWords
	}{
		"words":        {protocol.Event{Text: " 可以 "}, protocol.AskedWords{Text: "可以"}},
		"too long":     {protocol.Event{Text: long}, protocol.AskedWords{Text: long[:len("长")*askedLen], Chars: askedLen + 5}},
		"only pasted":  {protocol.Event{Text: pasted}, protocol.AskedWords{Text: "粘贴的文本"}},
		"beside words": {protocol.Event{Text: "看看\n\n" + pasted}, protocol.AskedWords{Text: "看看"}},
		"a picture": {protocol.Event{Attachments: []protocol.AttachmentRef{{Name: "首页.png", Kind: protocol.AttachmentImage}}},
			protocol.AskedWords{Text: "图片：首页.png"}},
	} {
		c.want.Seq, c.want.TS = 3, "ts"
		if got := wordsOf(c.ev, 3, "ts"); got != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A turn that goes on after it was cut off is about the same message, not about the button.
func TestGoingOnIsAboutTheSameWords(t *testing.T) {
	tk := &task{t: protocol.Task{LastSeq: 9}}
	tk.askedAgain(protocol.Event{Seq: 4, TS: "ts", Text: "查白屏"})
	tk.asked(protocol.Event{Text: "继续", Resumed: true}, false)
	wantWords(t, tk.asks, "查白屏")
	if tk.turnFrom != 4 || tk.asks[0].Seq != 4 {
		t.Errorf("%+v", tk.asks)
	}
	tk.askedAgain(protocol.Event{Seq: 5, Text: "有结果了", From: []protocol.MessageFrom{{TaskID: "t_1"}}})
	wantWords(t, tk.asks)
}
