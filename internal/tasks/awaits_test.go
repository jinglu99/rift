package tasks

import (
	"slices"
	"testing"

	"rift/internal/protocol"
)

func TestWhatWorkIsAbout(t *testing.T) {
	const title = "删掉旧的登录方式"
	for _, c := range []struct {
		thing, title, text string
		want               bool
	}{
		{title, title, "", true},
		{title, "把旧的登录方式删掉", "", true},
		{title, "", "在新分支上删掉旧的登录方式。先备份", true},
		{title, "清理一下", "删掉旧的登录方式\n先备份", true},
		{"发布 0.1.9", "把 0.1.9 发布出去", "", true},
		{"发布 0.1.9 正式版", "0.1.9 正式版发布", "", true},
		// It only comes up on the way.
		{title, "首页换张图", "换图。\n不要动登录，也不要删掉旧的登录方式", false},
		{title, "修登录方式的文案", "", false},
		{title, "", "", false},
		{title, "给旧的登录方式加一行提示", "", false},
		{"首页", "首页换张图", "", false},
	} {
		if got := about(c.thing, protocol.AgentHubRequest{Title: c.title, Text: c.text}); got != c.want {
			t.Errorf("%q for %q %q: %v", c.thing, c.title, c.text, got)
		}
	}
}

func TestMajorThingsOnABoardOfAnotherDevice(t *testing.T) {
	major := func(id, title string) protocol.Todo {
		return protocol.Todo{ID: id, Title: title, Project: "/w/app", Major: "收不回来", AddedBy: &protocol.MessageFrom{}}
	}
	waits, kept, down, later, due, done := major("todo_1", "等着的"), major("todo_2", "写好了要求的"), major("todo_3", "不做的"), major("todo_4", "放下的"), major("todo_5", "到日子的"), major("todo_6", "做完的")
	waits.Wait, kept.Wait, due.Wait = protocol.WaitMajor, protocol.WaitMajor, protocol.WaitRemind
	kept.Ask = &protocol.TodoAsk{Start: &protocol.KeptStart{}}
	down.State = protocol.TodoDropped
	plain := protocol.Todo{ID: "todo_7", Title: "普通的", Text: "重大，因为：没有；等用户批准"}
	asks := protocol.Todo{ID: "todo_8", Title: "在做的", Wait: protocol.WaitAsk, Major: "收不回来"}
	text := "## 等用户\n" + todoText1(waits) + todoText1(kept) + todoText1(due) + todoText1(asks) + "## 接下来\n" + todoText1(plain) +
		"## 暂时不做\n" + todoText1(later) + todoText1(plain) + "## 最近结束的\n" + todoText1(down) + todoText1(done) + "\n" + notOrders
	want := []boardThing{{"todo_1", "等着的", true}, {"todo_2", "写好了要求的", true}, {"todo_5", "到日子的", false}, {"todo_4", "放下的", false}, {"todo_3", "不做的", false}}
	if got := boardThings(text); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}

	// What 0.1.6 answers.
	old := "## 等用户\n- todo_ab12「删掉旧的登录方式」；项目 app；用户加的；等用户批准\n  重大，因为：收不回来\n"
	if got := boardThings(old); !slices.Equal(got, []boardThing{{"todo_ab12", "删掉旧的登录方式", true}}) {
		t.Errorf("%+v", got)
	}
	if got := boardThings("任务板上没有符合的事。"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
