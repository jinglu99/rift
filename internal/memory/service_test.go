package memory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"rift/internal/protocol"
)

const (
	projA = "repo:example.com/a/a#"
	projB = "repo:example.com/b/b#"
)

type caller struct {
	t       *testing.T
	s       *Service
	project string
}

func newService(t *testing.T) *Service {
	t.Helper()
	st, _ := openStore(t)
	return &Service{Store: st, Self: func() string { return "d_a" }, Known: func() (map[string]string, error) { return knownValues, nil }}
}

func (c caller) try(req protocol.AgentMemoryRequest) (string, *protocol.MemoryNote, error) {
	return c.s.Agent(context.Background(), Reach{Project: c.project}, req, Writer{TaskID: "t_1", TaskTitle: "修登录"})
}

func (c caller) do(req protocol.AgentMemoryRequest) (string, *protocol.MemoryNote) {
	c.t.Helper()
	text, note, err := c.try(req)
	if err != nil {
		c.t.Fatalf("%s: %v", req.Action, err)
	}
	return text, note
}

func (c caller) save(scope, title, body string) *protocol.MemoryNote {
	c.t.Helper()
	_, note := c.do(protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: scope, Title: title, Summary: title + "的摘要", Body: body})
	return note
}

func (c caller) refused(req protocol.AgentMemoryRequest, status int, says string) {
	c.t.Helper()
	text, note, err := c.try(req)
	var e *Error
	if !errors.As(err, &e) || e.Status != status || !strings.Contains(e.Msg, says) || note != nil || text != "" {
		c.t.Errorf("%+v: got %q, %+v, %v; want %d saying %q", req, text, note, err, status, says)
	}
}

var versionIn = regexp.MustCompile(`版本：(\S+)`)

func versionOf(t *testing.T, text string) string {
	t.Helper()
	m := versionIn.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no version in %q", text)
	}
	return m[1]
}

func TestAgentSavesReadsAndChanges(t *testing.T) {
	a := caller{t, newService(t), projA}
	note := a.save(protocol.MemoryScopeProject, "部署\n方式", "用 make land")
	if note.Title != "部署 方式" || note.Change != protocol.MemoryCreated || note.Scope != projA {
		t.Fatalf("note %+v", note)
	}
	text, none := a.do(protocol.AgentMemoryRequest{Action: protocol.MemoryRead, ID: note.ID})
	if none != nil || !strings.Contains(text, "用 make land") || !strings.Contains(text, "部署 方式") {
		t.Fatalf("read %q, %+v", text, none)
	}
	v := versionOf(t, text)

	change := protocol.AgentMemoryRequest{Action: protocol.MemorySave, ID: note.ID, Version: v, Title: "部署方式", Body: "用 make ship"}
	if _, n := a.do(change); n.Change != protocol.MemoryUpdated {
		t.Errorf("note %+v", n)
	}
	// The same version again: someone changed it since.
	a.refused(change, http.StatusConflict, "已经改过")
	if _, _, err := a.try(change); !strings.Contains(err.Error(), "用 make ship") {
		t.Errorf("the refusal does not show the text there is now: %v", err)
	}
	change.Version = ""
	a.refused(change, http.StatusConflict, "version")

	m, _ := a.s.Store.Get(context.Background(), note.ID)
	if m.Body != "用 make ship" || m.TaskID != "t_1" || m.TaskTitle != "修登录" || m.By != "d_a" || m.N != 2 || m.UpdatedAt == "" {
		t.Errorf("stored %+v", m)
	}
	if _, n := a.do(protocol.AgentMemoryRequest{Action: protocol.MemoryDelete, ID: note.ID}); n.Change != protocol.MemoryDeleted || n.Title != "部署方式" {
		t.Errorf("note %+v", n)
	}
	for _, act := range []protocol.MemoryAction{protocol.MemoryRead, protocol.MemoryDelete, protocol.MemorySave} {
		a.refused(protocol.AgentMemoryRequest{Action: act, ID: note.ID, Version: v, Title: "x"}, http.StatusNotFound, "没有这条记忆")
	}
	if m, _ := a.s.Store.Get(context.Background(), note.ID); !m.Deleted || m.Title+m.Summary+m.Body != "" {
		t.Errorf("the marker still has text: %+v", m)
	}
}

func TestProjectsDoNotSeeEachOther(t *testing.T) {
	s := newService(t)
	a, b, chat := caller{t, s, projA}, caller{t, s, projB}, caller{t, s, ""}
	secret := a.save(protocol.MemoryScopeProject, "甲的事", "只有甲项目")
	pref := b.save(protocol.MemoryScopeUser, "喜欢简短", "先说结论")
	for _, c := range []caller{b, chat} {
		for _, act := range []protocol.MemoryAction{protocol.MemoryRead, protocol.MemoryDelete, protocol.MemorySave} {
			c.refused(protocol.AgentMemoryRequest{Action: act, ID: secret.ID, Version: "1.d_a", Title: "x"}, http.StatusNotFound, "没有这条记忆")
		}
		for _, q := range []string{"", "甲"} {
			if text, _ := c.do(protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: q}); strings.Contains(text, "甲") && !strings.Contains(text, "没有找到") {
				t.Errorf("search %q from %q found another project's: %s", q, c.project, text)
			}
		}
	}
	for _, c := range []caller{a, b, chat} {
		if text, _ := c.do(protocol.AgentMemoryRequest{Action: protocol.MemoryRead, ID: pref.ID}); !strings.Contains(text, "先说结论") {
			t.Errorf("%q cannot read what the user prefers: %s", c.project, text)
		}
	}
	chat.refused(protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: protocol.MemoryScopeProject, Title: "x"}, http.StatusBadRequest, "对话")
	a.refused(protocol.AgentMemoryRequest{Action: protocol.MemorySave, Title: "x"}, http.StatusBadRequest, "scope")
	a.refused(protocol.AgentMemoryRequest{Action: "drop"}, http.StatusBadRequest, "")
}

// What another project remembers, what was deleted and what only other devices have look the same from here, and none is
// said to be gone.
func TestWhatIsNotHereIsNotSaidToBeDeleted(t *testing.T) {
	s := newService(t)
	a, b := caller{t, s, projA}, caller{t, s, projB}
	secret, gone := a.save(protocol.MemoryScopeProject, "甲的事", "只有甲项目"), b.save(protocol.MemoryScopeProject, "旧事", "x")
	b.do(protocol.AgentMemoryRequest{Action: protocol.MemoryDelete, ID: gone.ID})
	var said []string
	for _, id := range []string{secret.ID, gone.ID, "m_elsewhere"} {
		_, _, err := b.try(protocol.AgentMemoryRequest{Action: protocol.MemoryRead, ID: id})
		if err == nil {
			t.Fatalf("%s was read", id)
		}
		said = append(said, err.Error())
	}
	if said[0] != said[1] || said[1] != said[2] {
		t.Errorf("they can be told apart: %q", said)
	}
	found, _ := b.do(protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: "哪都没有"})
	for _, text := range []string{said[0], found} {
		if !strings.Contains(text, "这台设备上没有") || !strings.Contains(text, "别的设备") {
			t.Errorf("it does not say that it looked only here: %q", text)
		}
	}
}

func TestSecretsAreRefused(t *testing.T) {
	a := caller{t, newService(t), projA}
	for _, req := range []protocol.AgentMemoryRequest{
		{Title: "x", Body: "填 blue-horse-battery"},
		{Title: "x", Summary: "password = " + "Tr0ub4dor-and-3"},
		{Title: "密码：" + "Qw3rty-2026"},
	} {
		req.Action, req.Scope = protocol.MemorySave, protocol.MemoryScopeProject
		a.refused(req, http.StatusUnprocessableEntity, "没有保存")
	}
	if all, _ := a.s.Store.List(context.Background(), projA, false); len(all) != 0 {
		t.Errorf("stored %+v", all)
	}
	a.s.Known = func() (map[string]string, error) { return nil, errors.New("damaged") }
	if _, _, err := a.try(protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: protocol.MemoryScopeProject, Title: "普通"}); err == nil {
		t.Error("saved without being able to compare with the variables")
	}
}

func TestSearch(t *testing.T) {
	a := caller{t, newService(t), projA}
	a.save(protocol.MemoryScopeProject, "发布流程", "推到 dev 后跑 CI")
	a.save(protocol.MemoryScopeProject, "CI 说明", "macOS 任务最慢")
	a.save(protocol.MemoryScopeUser, "语言", "回复用中文")
	text, _ := a.do(protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: " ci  DEV "})
	if !strings.Contains(text, "发布流程") || strings.Contains(text, "CI 说明") {
		t.Errorf("both words must match, in any case: %s", text)
	}
	text, _ = a.do(protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: "ci"})
	if i, j := strings.Index(text, "CI 说明"), strings.Index(text, "发布流程"); i < 0 || j < i {
		t.Errorf("a match in the title comes first: %s", text)
	}
	for i := range 30 {
		a.save(protocol.MemoryScopeProject, fmt.Sprintf("批量%d", i), "同一件事")
	}
	text, _ = a.do(protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: "批量"})
	if n := strings.Count(text, "\n- "); n != 20 || !strings.Contains(text, "还有 10 条") {
		t.Errorf("%d results: %s", n, text)
	}
}

func TestAScopeFillsUp(t *testing.T) {
	a := caller{t, newService(t), projA}
	var last *protocol.MemoryNote
	for i := range maxPerDevice {
		last = a.save(protocol.MemoryScopeProject, fmt.Sprint(i), "")
	}
	full := protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: protocol.MemoryScopeProject, Title: "再来一条"}
	a.refused(full, http.StatusConflict, "1000")
	a.save(protocol.MemoryScopeUser, "别的范围不受影响", "")
	a.do(protocol.AgentMemoryRequest{Action: protocol.MemoryDelete, ID: last.ID})
	a.do(full)
}

func TestLoggedOutDevicesDoNotCountAsOne(t *testing.T) {
	x, y := newService(t), newService(t)
	x.Self, y.Self = func() string { return "" }, func() string { return "" }
	nx, ny := caller{t, x, projA}.save("user", "a", ""), caller{t, y, projA}.save("user", "b", "")
	mx, _ := x.Store.Get(context.Background(), nx.ID)
	my, _ := y.Store.Get(context.Background(), ny.ID)
	if mx.By == "" || mx.By == my.By {
		t.Errorf("written by %q and %q", mx.By, my.By)
	}
}

func TestScopes(t *testing.T) {
	if RepoScope("example.com/a/a", "") == RepoScope("example.com/a/a", "sub") || !Shareable(RepoScope("example.com/a/a", "")) {
		t.Error("a subdirectory is a project of its own")
	}
	if Shareable(FolderScope("/x")) || !Shareable(UserScope) {
		t.Error("only a plain folder stays on its device")
	}
}
