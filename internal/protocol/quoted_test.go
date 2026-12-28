package protocol

import (
	"slices"
	"strings"
	"testing"
)

const quotedOne = `<quoted_message by="小北" at="2026-12-28T14:20+08:00" chat="会员 &quot;收费&quot;" note="资料" seq="12" task="t_other" images="a_1">
两种都给

默认按年
</quoted_message>`

func TestQuotes(t *testing.T) {
	msg := "可以\n\n" + quotedOne + "\n\n<quoted_message by=\"用户\" note=\"资料\">\n我说过的\n</quoted_message>\n\n<pasted_text>\n日志\n</pasted_text>"
	text, pastes := SplitMessage(msg)
	if text != "可以" || !slices.Equal(pastes, []string{"日志"}) {
		t.Fatalf("split %q %q", text, pastes)
	}
	got := Quotes(msg)
	want := []Quote{{By: "小北", At: "2026-12-28T14:20+08:00", Chat: `会员 "收费"`, Text: "两种都给\n\n默认按年"}, {By: "用户", Text: "我说过的"}}
	if !slices.Equal(got, want) {
		t.Fatalf("quotes %+v, want %+v", got, want)
	}
	for _, m := range []string{"没有引用", quotedOne + "\n\n然后", "x\n\n<quoted_message by=\"a\">\nb\n</quoted_message_2>", "x\n\n<pasted_text by=\"a\">\nb\n</pasted_text>"} {
		if text, _ := SplitMessage(m); text != m || Quotes(m) != nil {
			t.Errorf("%q was read as a quote", m)
		}
	}
}

// The agent gets whose words they are and all of them, but not where else in Rift they stand.
func TestQuotesForAgent(t *testing.T) {
	got := QuotesForAgent("可以\n\n" + quotedOne)
	for _, no := range []string{"t_other", "seq=", "images="} {
		if strings.Contains(got, no) {
			t.Errorf("the agent sees %s in %s", no, got)
		}
	}
	for _, yes := range []string{"可以\n\n<quoted_message", `by="小北"`, "2026-12-28", "两种都给\n\n默认按年"} {
		if !strings.Contains(got, yes) {
			t.Errorf("the agent misses %s in %s", yes, got)
		}
	}
	if plain := `用 task="t_1" 试试`; QuotesForAgent(plain) != plain {
		t.Error("a message without quotes was changed")
	}
}
