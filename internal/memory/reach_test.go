package memory

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"rift/internal/protocol"
)

var (
	work  = CategoryScope("work")
	home  = CategoryScope("personal")
	boss  = Reach{Category: work, Others: []Named{{Name: "app", Scope: projA}, {Name: "api", Scope: "repo:example.com/api#"}}}
	other = Reach{Category: home, Others: []Named{{Name: "blog", Scope: projB}}}
	inApp = Reach{Project: projA, Category: work}
)

func as(s *Service, r Reach, req protocol.AgentMemoryRequest) (string, *protocol.MemoryNote, error) {
	return s.Agent(context.Background(), r, req, Writer{TaskID: "t_1"})
}

func keep(t *testing.T, s *Service, r Reach, scope, project, title string) *protocol.MemoryNote {
	t.Helper()
	_, note, err := as(s, r, protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: scope, Project: project, Title: title, Summary: title + "的摘要", Body: title + "的正文"})
	if err != nil {
		t.Fatalf("save %s: %v", title, err)
	}
	return note
}

func TestCategoriesKeepTheirMemoriesApart(t *testing.T) {
	s := newService(t)
	shared := keep(t, s, boss, "category", "", "周五不合并")
	ofApp := keep(t, s, boss, "project", "APP", "登录在 auth 里")
	if shared.Scope != work || ofApp.Scope != projA {
		t.Fatalf("kept in %q and %q", shared.Scope, ofApp.Scope)
	}
	finds := func(r Reach, title string) bool {
		t.Helper()
		text, _, err := as(s, r, protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: title})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(text, "] "+title)
	}
	for _, title := range []string{"周五不合并", "登录在 auth 里"} {
		if !finds(boss, title) || !finds(inApp, title) {
			t.Errorf("%s: the boss finds it %v, a task of the project %v", title, finds(boss, title), finds(inApp, title))
		}
		if finds(other, title) || finds(Reach{Project: projB, Category: home}, title) || finds(Reach{}, title) {
			t.Errorf("%s is found outside its category", title)
		}
	}
	// Knowing the number is no way in.
	for _, req := range []protocol.AgentMemoryRequest{
		{Action: protocol.MemoryRead, ID: shared.ID},
		{Action: protocol.MemoryRead, ID: ofApp.ID},
		{Action: protocol.MemoryDelete, ID: shared.ID},
		{Action: protocol.MemorySave, ID: shared.ID, Version: shared.Version, Title: "周五可以合并", Summary: "x", Body: "x"},
	} {
		var e *Error
		if _, _, err := as(s, other, req); !errors.As(err, &e) || e.Status != http.StatusNotFound {
			t.Errorf("%s of another category: %v", req.Action, err)
		}
	}
	// A task of the same category, in another project, gets the category's but not that project's.
	inAPI := Reach{Project: "repo:example.com/api#", Category: work}
	if !finds(inAPI, "周五不合并") || finds(inAPI, "登录在 auth 里") {
		t.Error("a project's memory went to another project")
	}
}

func TestWhereAMemoryMayGo(t *testing.T) {
	s := newService(t)
	for _, c := range []struct {
		name  string
		r     Reach
		scope string
		proj  string
		says  string
	}{
		{"a category without one", Reach{Project: projA}, "category", "", "没有总管"},
		{"a boss without the project's name", boss, "project", "", "app、api"},
		{"a boss for a project not its own", boss, "project", "blog", "app、api"},
		{"no such scope", inApp, "team", "", "category"},
		{"a chat", Reach{}, "project", "", "对话"},
	} {
		var e *Error
		_, _, err := as(s, c.r, protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: c.scope, Project: c.proj, Title: "x", Summary: "x", Body: "x"})
		if !errors.As(err, &e) || e.Status != http.StatusBadRequest || !strings.Contains(e.Msg, c.says) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if Shareable(FolderScope("/x")) {
		t.Error("what is known of a folder only this device has may leave it")
	}
}

func TestBriefOfABoss(t *testing.T) {
	s := newService(t)
	keep(t, s, boss, "category", "", "周五不合并")
	keep(t, s, boss, "project", "api", "接口文档在哪")
	keep(t, s, other, "category", "", "博客每月一篇")
	keep(t, s, boss, "user", "", "喜欢简短")
	text, err := s.Brief(context.Background(), boss, "小北")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"周五不合并", "接口文档在哪", "喜欢简短", "项目 api 的记忆", "「小北」的记忆", "你是总管"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q", want)
		}
	}
	if strings.Contains(text, "博客") {
		t.Error("tells of another category")
	}
	plain, err := s.Brief(context.Background(), Reach{Project: projA}, "")
	if err != nil || strings.Contains(plain, "category") {
		t.Errorf("a task in no category hears of categories: %v", err)
	}
}

func TestIndexSharesTheRoom(t *testing.T) {
	long := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "\n" + strings.Repeat("字", 99)
		}
		return out
	}
	text := index("说明", []section{{"甲", long(500)}, {"乙", long(500)}, {"丙", long(500)}})
	if n := len([]rune(text)); n > maxIndex {
		t.Errorf("%d characters", n)
	}
	parts := strings.Split(text, "\n### ")[1:]
	for _, p := range parts {
		if n := strings.Count(p, "\n"+strings.Repeat("字", 99)); n < 30 {
			t.Errorf("%s got %d entries", p[:3], n)
		}
	}
	// What one does not need goes to the others.
	text = index("说明", []section{{"甲", long(100)}, {"乙", long(2)}})
	if n := strings.Count(text, strings.Repeat("字", 99)); n < 100 {
		t.Errorf("only %d of 102 entries fit", n)
	}
}
