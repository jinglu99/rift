package tasks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/store"
)

func zzPut(t *testing.T, b *bossed, st *store.Store, x protocol.Task) {
	x.Workdir, x.Agent, x.PermissionMode = b.app, protocol.AgentClaudeCode, protocol.PermissionAuto
	x.ParentTaskID, x.CategoryID, x.Branch = b.boss.ID, "", "feat/some-branch-name"
	if _, err := st.CreateTask(context.Background(), x); err != nil {
		t.Fatal(err)
	}
}

const zzSay = "把首页和任务列表的顺序对齐了，电脑和手机各看过一遍，颜色、间距和设计稿一样，流程测试推上去跑过，完整检查全过，等合并的任务来取，分支和提交号写在结论里"

func zzReport() string {
	b, err := os.ReadFile("testdata/zzreport.md")
	if err != nil {
		panic(err)
	}
	// As long as they are when a task tells of several things: what was done and how, three times over.
	text := string(b)
	_, more, _ := strings.Cut(text, "## 做了什么\n")
	more, _, _ = strings.Cut(more, "## 每种情况")
	return strings.Replace(text, "## 每种情况", "## 手机那边\n"+more+"## 网页那边\n"+more+"## 每种情况", 1)
}

// zzFill: old tasks, tasks at work, the board, as a boss of a few weeks has them.
func zzFill(t *testing.T, b *bossed, st *store.Store, of string, old, todos int) string {
	ctx := context.Background()
	add := func(id, title string, s protocol.TaskStatus) {
		zzPut(t, b, st, protocol.Task{ID: id, Title: title, Status: s})
		if _, err := st.SetCard(ctx, id, protocol.TaskCard{Did: []string{zzSay, zzSay, zzSay, zzSay}, Doing: zzSay, Next: zzSay}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range old {
		s := protocol.TaskIdle
		if i%12 == 5 {
			s = protocol.TaskInterrupted
		}
		add(fmt.Sprintf("t_%s%021d", of, i), fmt.Sprintf("首页和任务列表的顺序在两端一致，第 %d 件", i), s)
	}
	thing := func(i int, state protocol.TodoState, x protocol.Todo) {
		x.ID, x.State, x.Project = fmt.Sprintf("todo_%s%015x", of, i), state, b.app
		x.Title, x.Text, x.Why = fmt.Sprintf("首页和任务列表的顺序在两端一致，第 %d 件", i), strings.Repeat(zzSay+"。", 2), zzSay
		x.AddedBy = &protocol.MessageFrom{TaskID: b.boss.ID}
		if _, err := st.AddTodo(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	for i := range todos {
		switch {
		case i < 2:
			thing(i, protocol.TodoNext, protocol.Todo{Major: zzSay})
		case i < 4:
			id := fmt.Sprintf("t_%sready%015d", of, i)
			add(id, "能看了的", protocol.TaskIdle)
			thing(i, protocol.TodoDoing, protocol.Todo{TaskID: id, Ready: zzSay, Result: zzSay + zzSay})
		case i < 7:
			id := fmt.Sprintf("t_%sdone%015d", of, i)
			add(id, "没检查的", protocol.TaskIdle)
			thing(i, protocol.TodoDoing, protocol.Todo{TaskID: id, Rested: true, Result: zzSay + zzSay + zzSay})
		case i < 12:
			thing(i, protocol.TodoNext, protocol.Todo{Note: zzSay})
		case i < 22:
			thing(i, protocol.TodoLater, protocol.Todo{Note: zzSay})
		default:
			thing(i, protocol.TodoDone, protocol.Todo{Result: zzSay + zzSay, Note: zzSay})
		}
	}
	return fmt.Sprintf("t_%s%021d", of, old-1)
}

func TestZZMeasure(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	last := map[string]string{}
	for n, c := range map[string][2]int{"desk": {30, 34}, "box": {28, 26}, "rack": {10, 12}} {
		b := l.devs[n]
		b.m.Close()
		last[n] = zzFill(t, b, b.opt.Store, n[:1], c[0], c[1])
	}
	for _, n := range []string{"rack", "box", "desk"} {
		l.restart(n)
	}
	b := l.devs["desk"]
	size := func(what, text string) {
		t.Logf("SIZE %s: %d 字，%d 字节", what, utf8.RuneCountInString(text), len(text))
	}
	size("list_tasks", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubList}))
	size("list_tasks query", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubList, Query: "首页"}))
	size("list_todos", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubTodos}))
	size("list_todos query", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubTodos, Query: "第 8 件"}))
	report := zzReport()
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Project: "app", Text: report})
	got := b.waitTold(t, b.boss.ID, 1)[0]
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	said := find(b.events(t, b.boss.ID), protocol.EventAssistantText)
	size("report as written", report)
	size("result given to the agent", said[len(said)-1].Text)
	size("read_task", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: got.From[0].TaskID}))
	t.Logf("THE RESULT\n%s", said[len(said)-1].Text)
	t.Logf("THE LIST\n%s", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubList}))
	t.Logf("THE BOARD\n%.6000s", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubTodos}))
	docs, _ := filepath.Glob("../../docs/decisions/02*.md")
	_ = docs
}
