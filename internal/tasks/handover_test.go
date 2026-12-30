package tasks

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"rift/internal/protocol"
)

func said(seq int64, user bool, text string) protocol.Event {
	typ := protocol.EventAssistantText
	if user {
		typ = protocol.EventUserMessage
	}
	return protocol.Event{Seq: seq, TS: "2026-12-30T04:05:06Z", Type: typ, Text: text}
}

func longTalk(n int) []protocol.Event {
	var evs []protocol.Event
	for i := range n {
		evs = append(evs, said(int64(2*i+1), true, fmt.Sprintf("ask-%d %s", i, strings.Repeat("字", 200))), said(int64(2*i+2), false, fmt.Sprintf("answer-%d", i)))
	}
	return evs
}

func givenOver(card protocol.AgentCard, evs []protocol.Event) *handover {
	card.Name = "乙"
	h := &handover{task: protocol.Task{Agent: protocol.AgentClaudeCode, Workdir: "/w"}, card: card, paths: map[string]string{}}
	h.read(evs)
	return h
}

func TestALongConversationGoesAlongAsAnOutlineWithTheWholeOfItAtHand(t *testing.T) {
	h := givenOver(protocol.AgentCard{OpensFiles: true}, longTalk(100))
	text := h.brief("/data/h_1-完整原文.md")
	has(t, "the handover", text, "/data/h_1-完整原文.md", "只是目录", "- ask-0 ", "- ask-99 ", "没有列出", "## 最后的回答（Claude Code）\n\nanswer-99")
	if n := utf8.RuneCountInString(text); n > protocol.DefaultHandoverChars+1000 {
		t.Fatalf("%d characters", n)
	}
	whole := h.whole()
	for i := range 100 {
		has(t, "the handover", whole, fmt.Sprintf("ask-%d %s", i, strings.Repeat("字", 200)), fmt.Sprintf("answer-%d", i))
	}
}

func TestAnAgentThatOpensNoFilesGetsWhatFits(t *testing.T) {
	h := givenOver(protocol.AgentCard{HandoverChars: 3000}, longTalk(100))
	text := h.brief("")
	has(t, "the handover", text, "更早的原文没有带来", "## 最近的原文", "用户：ask-99 "+strings.Repeat("字", 200))
	lacks(t, text, "完整原文在", "用户：ask-3 ")
	if n := utf8.RuneCountInString(text); n > 3000+1000 {
		t.Fatalf("%d characters", n)
	}
}

func TestOneVeryLongMessageStillFits(t *testing.T) {
	evs := []protocol.Event{said(1, true, strings.Repeat("长", 50000)), said(2, false, strings.Repeat("答", 50000))}
	for _, card := range []protocol.AgentCard{{OpensFiles: true}, {}} {
		whole := ""
		if card.OpensFiles {
			whole = "/x"
		}
		if n := utf8.RuneCountInString(givenOver(card, evs).brief(whole)); n > protocol.DefaultHandoverChars+1000 {
			t.Fatalf("%+v: %d characters", card, n)
		}
	}
}

func TestTheHandoverTellsWhatWasDoneAndWhatWasNot(t *testing.T) {
	tool := func(seq int64, id, name string, in map[string]any) protocol.Event {
		return protocol.Event{Seq: seq, Type: protocol.EventToolCall, ToolUseID: id, Tool: name, Input: in}
	}
	came := func(seq int64, id, out string, bad bool) protocol.Event {
		return protocol.Event{Seq: seq, Type: protocol.EventToolResult, ToolUseID: id, Text: out, IsError: bad}
	}
	evs := []protocol.Event{
		{Seq: 1, Type: protocol.EventUserMessage, Text: "改一下", Attachments: []protocol.AttachmentRef{{ID: "a_1", Name: "图.png", Kind: protocol.AttachmentImage}, {ID: "a_2", Name: "表.csv"}}},
		tool(2, "t1", "Edit", map[string]any{"file_path": "/w/src/a.go"}), came(3, "t1", "ok", false),
		tool(4, "t2", "Write", map[string]any{"file_path": "/w/b.go"}), came(5, "t2", "不行", true),
		tool(6, "t3", "Bash", map[string]any{"command": "go test ./..."}), came(7, "t3", "FAIL x", true),
		tool(8, "t4", "TodoWrite", map[string]any{"todos": []any{map[string]any{"content": "做过的", "status": "completed"}, map[string]any{"content": "还没做的", "status": "pending"}}}),
		{Seq: 9, Type: protocol.EventToolCall, ToolUseID: "s1", ParentToolUseID: "t9", Tool: "Write", Input: map[string]any{"file_path": "/w/sub.go"}},
		said(10, false, "改了一半"),
		{Seq: 11, Type: protocol.EventStatus, Status: protocol.TaskInterrupted, Text: "Rift 重启了"},
		{Seq: 12, Type: protocol.EventUserMessage, Text: "说一下进展", From: []protocol.MessageFrom{{Title: "总管的事"}}},
		said(13, true, "收回的话"),
		{Seq: 14, Type: protocol.EventRewound, Rewind: &protocol.RewindInfo{ToSeq: 13, Conversation: true}},
	}
	h := givenOver(protocol.AgentCard{OpensFiles: true}, evs)
	h.paths["a_1"] = "/data/a_1-图.png"
	h.rules = []string{"RULES.md"}
	text := h.brief("/x")
	has(t, "the handover", text, "RULES.md 里，你不会自动读到", "[图片 图.png：/data/a_1-图.png]", "[文件 表.csv]", "## 改过的文件\n\n- src/a.go", "- go test ./... → 失败：FAIL x",
		"## 列过、还没做完的\n\n- 还没做的", "另一个任务「总管的事」：说一下进展", "Claude Code：改了一半", "最后一轮还没有回答")
	lacks(t, text, "b.go", "sub.go", "做过的", "收回的话")
	has(t, "the handover", h.whole(), "Claude Code 的步骤 Bash：go test ./...", "> 失败：FAIL x", "b.go")
	h.card.OpensFiles = false
	lacks(t, h.brief(""), "/data/")
}

func TestTheWholeTextStaysAFileThatOpens(t *testing.T) {
	var evs []protocol.Event
	for i := range 40 {
		evs = append(evs, said(int64(i+1), i%2 == 0, fmt.Sprintf("part-%d-", i)+strings.Repeat("字", 100000)))
	}
	whole := givenOver(protocol.AgentCard{}, evs).whole()
	if len(whole) > maxHandBytes+4096 || !utf8.ValidString(whole) {
		t.Fatalf("%d bytes, valid %v", len(whole), utf8.ValidString(whole))
	}
	has(t, "the handover", whole, "没有写进来", "part-39-")
	lacks(t, whole, "part-0-")
	one := givenOver(protocol.AgentCard{}, []protocol.Event{said(1, true, strings.Repeat("字", maxHandBytes))}).whole()
	if len(one) > maxHandBytes+4096 || !utf8.ValidString(one) {
		t.Fatalf("%d bytes", len(one))
	}
}
