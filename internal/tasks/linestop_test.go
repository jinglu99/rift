package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestAnAccountWithNothingLeft(t *testing.T) {
	now := time.Date(2026, 12, 30, 9, 30, 0, 0, time.UTC)
	const cc, agy = protocol.AgentClaudeCode, protocol.AgentAntigravity
	for _, c := range []struct {
		kind          protocol.AgentKind
		text          string
		agent         protocol.AgentKind
		until, resets string
	}{
		{cc, "You've hit your limit · resets 3pm (Asia/Shanghai)", cc, "2026-12-31T07:00:00Z", "3pm (Asia/Shanghai)"},
		{cc, "You’ve hit your usage limit · resets 6:30pm (Asia/Shanghai)", cc, "2026-12-30T10:30:00Z", "6:30pm (Asia/Shanghai)"},
		{cc, "You've hit your weekly limit · resets Jan 3, 9am (UTC)", cc, "", "Jan 3, 9am (UTC)"},
		{cc, "You've hit your org's monthly spend limit", cc, "", ""},
		{cc, "You've reached your Fable limit for this week", cc, "", ""},
		{cc, "Your org is out of usage · contact your admin", cc, "", ""},
		{cc, "You're out of extra usage · resets 12am (UTC)", cc, "2026-12-31T00:00:00Z", "12am (UTC)"},
		{cc, "Claude AI usage limit reached|1798656000", cc, "2026-12-30T18:40:00Z", ""},
		{"", "You've hit your limit", cc, "", ""},
		{agy, "You've reached your quota limit. Resets 4h12m.", agy, "", "4h12m"},
		{agy, "⚠ You have exhausted your quota on this model.", agy, "", ""},
		{agy, "Your organization's prepaid balance is insufficient. Contact your administrator to add funds.", agy, "", ""},
		{"", "You've reached your quota limit.", agy, "", ""},
		{"", "Your AI credits balance is too low to continue.", agy, "", ""},
		// Too many at once passes by itself, and what a provider says is not known.
		{cc, "API Error: 429 rate_limit_error: too many requests", "", "", ""},
		{cc, "Claude Code 意外退出（退出码 3）", "", "", ""},
		{agy, "You've hit your limit", "", "", ""},
		{"none", "You've hit your limit", "", "", ""},
		{cc, "写一段说明：usage 有 limit", "", "", ""},
	} {
		s, ok := spent(c.kind, c.text, now)
		if ok != (c.agent != "") || s.Agent != c.agent || s.Until != c.until || s.Resets != c.resets {
			t.Errorf("%s %q: %v %+v", c.kind, c.text, ok, s)
		}
	}
}

func TestTheLineStandsStillWithNothingLeft(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	b.give(t, "会员年付", "[[broken You've hit your limit · resets 3pm (Asia/Shanghai)]]")
	last := b.give(t, "换短信服务商", goesOn)
	b.stop(t, "首页加速")
	x := b.begins(t, "会员年付")
	b.wait(t, x.ID, protocol.TaskError)
	eventuallyTrue(t, "it says why it stands still", func() bool { return b.noticed(t, "Claude 的额度用完了") == 1 })
	h := b.atHand(t)
	if len(h.Stops) != 1 || h.Stops[0].Why != protocol.StopSpent || h.Stops[0].Agent != protocol.AgentClaudeCode || h.Stops[0].Resets != "3pm (Asia/Shanghai)" || h.Waiting != 1 {
		t.Fatalf("%+v", h)
	}
	still(t, "the next one was spoiled too", func() bool { return b.at(t, last).TaskID == "" })
	// What is given away now waits as well, and says what for.
	said := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "写客服页", Title: "客服入口", Project: "app"})
	mentions(t, said, "已排队：", "额度用完了")
	// That is still so once riftd is back, until the user says otherwise.
	b.again(t)
	still(t, "it went on by itself after a restart", func() bool { return b.at(t, last).TaskID == "" })
	h, err := b.m.SetQueue(context.Background(), "work", true)
	if err != nil || len(h.Stops) != 0 {
		t.Fatalf("%+v %v", h, err)
	}
	b.begins(t, "换短信服务商")
}

func TestTheLineStandsStillWhenAllBreaksDown(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	b.give(t, "会员年付", "[[broken 连不上]]")
	b.give(t, "客服入口", "[[broken 连不上]]")
	last := b.give(t, "换短信服务商", goesOn)
	b.stop(t, "首页加速")
	eventuallyTrue(t, "it says why it stands still", func() bool { return b.noticed(t, "连着 2 件一开始就出错") == 1 })
	h := b.atHand(t)
	if len(h.Stops) != 1 || h.Stops[0].Why != protocol.StopFailing || len(h.Stops[0].Tasks) != 2 || h.Stops[0].Tasks[0].Title != "会员年付" {
		t.Fatalf("%+v", h)
	}
	still(t, "a third began", func() bool { return b.at(t, last).TaskID == "" })
}

// One that breaks down between others that do not says nothing of the next.
func TestOneFailureIsNoReasonToStop(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	for _, x := range [][2]string{{"甲甲甲", "[[broken 连不上]]"}, {"乙乙乙", "写首页"}, {"丙丙丙", "[[broken 连不上]]"}, {"丁丁丁", goesOn}} {
		b.give(t, x[0], x[1])
	}
	b.stop(t, "首页加速")
	b.begins(t, "丁丁丁")
	if h := b.atHand(t); len(h.Stops) != 0 {
		t.Errorf("%+v", h.Stops)
	}
}

// The user's switch, in the settings or in a word to the boss.
func TestTheUserStopsTheLine(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	id := b.give(t, "会员年付", goesOn)
	said := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &protocol.WaysChange{Queue: ptr(false)}})
	mentions(t, said, "先不自动开始")
	if h := b.atHand(t); len(h.Stops) != 1 || h.Stops[0].Why != protocol.StopUser {
		t.Fatalf("%+v", h)
	}
	b.stop(t, "首页加速")
	still(t, "it began though the user stopped the line", func() bool { return b.at(t, id).TaskID == "" })
	// What the user begins themselves is no matter of the line.
	if _, err := b.m.StartTodo(context.Background(), id, 0); err != nil {
		t.Fatal(err)
	}
	b.waitStreaming(t, b.worker(t, "会员年付").ID)
	next := b.give(t, "换短信服务商", goesOn)
	b.stop(t, "会员年付")
	still(t, "it began though the user stopped the line", func() bool { return b.at(t, next).TaskID == "" })
	if _, err := b.m.SetQueue(context.Background(), "work", true); err != nil {
		t.Fatal(err)
	}
	b.begins(t, "换短信服务商")
	if _, err := b.m.SetQueue(context.Background(), "nope", true); err == nil {
		t.Error("the line of no boss")
	}
}

// What only looks like it is on the board of a client that knows of no line.
func TestAnOlderClientSeesWhatWaits(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	id := b.give(t, "会员年付", goesOn)
	x := b.at(t, id)
	if x.Text != inLineNote || x.Column != protocol.ColumnNext || x.Shows != protocol.ColumnNext {
		t.Fatalf("%+v", x)
	}
	// Such a client sends back what it shows.
	b.say(t, x, protocol.TodoChange{Title: ptr("会员可以买年付"), Text: &x.Text})
	kept, err := b.opt.Store.Todo(context.Background(), id)
	if err != nil || kept.Text != "" || kept.Title != "会员可以买年付" || !lined(kept) {
		t.Errorf("%+v %v", kept, err)
	}
	said := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodos})
	for _, want := range []string{"同时在做 1 / 1 件，排队 1 件", "在排队，有空位自动开始"} {
		if !strings.Contains(said, want) {
			t.Errorf("the boss does not see %q: %s", want, said)
		}
	}
}

// A client tells the user by the boss's own task: at once, or once its quiet hours are over.
func TestTheUserIsToldThatTheLineStopped(t *testing.T) {
	for _, c := range []struct {
		name, clock string
		now         bool
	}{{"by day", "12:00", true}, {"by night", "23:00", false}} {
		t.Run(c.name, func(t *testing.T) {
			b := newLine(t, 1, func(o *Options) { o.LineEvery = 30 * time.Millisecond })
			quiet := "22:00-09:00"
			if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Quiet: &quiet}}); err != nil {
				t.Fatal(err)
			}
			at := func(clock string) func() time.Time {
				now, err := time.ParseInLocation("2006-01-02 15:04", time.Now().Format(time.DateOnly)+" "+clock, time.Local)
				if err != nil {
					t.Fatal(err)
				}
				return func() time.Time { return now }
			}
			b.setNow(at(c.clock))
			ch, stop := b.m.Subscribe(4096)
			defer stop()
			told := func() (n int) {
				for {
					select {
					case x := <-ch:
						if x.Task == nil || x.Task.LineStop == nil {
							continue
						}
						if s := x.Task.LineStop; x.Task.ID != b.boss.ID || s.Why != protocol.StopSpent || s.At == "" {
							t.Errorf("%s: %+v", x.Task.ID, s)
						}
						n++
					default:
						return n
					}
				}
			}
			b.give(t, "首页加速", goesOn)
			b.give(t, "会员年付", "[[broken You've hit your limit]]")
			b.give(t, "换短信服务商", goesOn)
			b.stop(t, "首页加速")
			eventuallyTrue(t, "it stands still", func() bool { return b.noticed(t, "Claude 的额度用完了") == 1 })
			if c.now {
				eventuallyTrue(t, "clients hear of it", func() bool { return told() > 0 })
			} else {
				still(t, "the user was disturbed", func() bool { return told() == 0 })
				b.setNow(at("09:00"))
				eventuallyTrue(t, "clients hear of it in the morning", func() bool { return told() > 0 })
			}
			all, err := b.m.Tasks(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range all {
				if (x.LineStop != nil) != (x.ID == b.boss.ID) {
					t.Errorf("%s says %+v", x.Title, x.LineStop)
				}
			}
			// The user's own switch is no news to them.
			if _, err := b.m.SetQueue(context.Background(), "work", false); err != nil {
				t.Fatal(err)
			}
			if _, err := b.m.SetQueue(context.Background(), "work", true); err != nil {
				t.Fatal(err)
			}
			if x, _ := b.m.Task(context.Background(), b.boss.ID); b.m.lineStop(x) != nil {
				t.Error("it still stands still")
			}
			if _, err := b.m.SetQueue(context.Background(), "work", false); err != nil {
				t.Fatal(err)
			}
			if x, _ := b.m.Task(context.Background(), b.boss.ID); b.m.lineStop(x) != nil {
				t.Error("the user is told what they did themselves")
			}
		})
	}
}
