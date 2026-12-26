package integration

import (
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// TestWorkIsDoneOnItsDevicesOnly: a rule set on one device holds on all of them, the one it keeps out is the one to
// refuse, and neither rift-server nor a log ever hears of the repositories.
func TestWorkIsDoneOnItsDevicesOnly(t *testing.T) {
	a := newEnvAccount(t)
	desk, box := a.project(a.desk), a.project(a.box)
	category := func(r *riftd) protocol.Category {
		var cs []protocol.Category
		if code := r.do("GET", "/v1/categories", nil, &cs); code != 200 {
			t.Fatalf("categories = %d", code)
		}
		return cs[slices.IndexFunc(cs, func(c protocol.Category) bool { return c.ID == "work" })]
	}
	start := func(m memoryRun, id string) (int, string) {
		var no protocol.ErrorResponse
		code := m.r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: m.proj, Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: id}, &no)
		return code, no.Error
	}
	if code, body := start(box, "before"); code/100 != 2 {
		t.Fatalf("with no rule: %d %s", code, body)
	}
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	id := a.id[a.desk]
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}, Devices: &[]string{id}}, nil); code != 200 {
		t.Fatalf("set the rule = %d", code)
	}
	eventually(t, "box knows the rule", func() bool { return slices.Equal(category(a.box).Devices, []string{id}) })
	if c := category(a.box); len(c.Matched) != 1 || len(c.Projects) != 0 {
		t.Errorf("box sorts its project as %+v", c)
	}
	if code, body := start(box, "after"); code/100 == 2 || !strings.Contains(body, "「工作」的事只能在") {
		t.Errorf("box took work: %d %s", code, body)
	}
	if code, body := start(desk, "here"); code/100 != 2 {
		t.Errorf("desk refused: %d %s", code, body)
	}

	// A device that was off hears of it when it is back.
	a.rack.kill()
	if code := a.box.do("PUT", "/v1/categories/work", protocol.CategoryChange{Devices: &[]string{}}, nil); code != 200 {
		t.Fatalf("lift the rule = %d", code)
	}
	a.rack.start()
	for _, r := range []*riftd{a.desk, a.rack} {
		eventually(t, "the rule is gone everywhere", func() bool { c := category(r); return len(c.Devices) == 0 && len(c.Repos) == 1 })
	}
	if code, body := start(box, "again"); code/100 != 2 {
		t.Errorf("box still refuses: %d %s", code, body)
	}
	if where := holdsAny(a.serverData, repo); where != "" {
		t.Errorf("rift-server's files hold a repository's address: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if strings.Contains(l.String(), repo) {
			t.Errorf("a log holds a repository's address:\n%s", l.String())
		}
	}
	// Only the account's computers may ask, and never by the local socket, which is the user's.
	if code := a.desk.do("POST", "/v1/category-sync", protocol.CategorySync{}, nil); code != 404 && code != 405 {
		t.Errorf("the local socket serves the sync: %d", code)
	}
}
