package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func TestSearchEndpoint(t *testing.T) {
	e := setup(t)
	task := e.create(t, "修一下登录页", "c1")
	e.wait(t, task.ID, protocol.TaskIdle)
	other := e.create(t, "首页加 banner", "c2")
	e.wait(t, other.ID, protocol.TaskIdle)

	search := func(q string, extra ...string) string {
		return "/v1/tasks/search?q=" + url.QueryEscape(q) + strings.Join(extra, "")
	}
	for _, c := range []struct {
		name, path string
		want       []string
	}{
		{"message", search("登录"), []string{task.ID}},
		{"answer", search("收到：首页"), []string{other.ID}},
		{"both, newest first", search("收到"), []string{other.ID, task.ID}},
		{"this project", search("登录", "&workdir="+url.QueryEscape(e.workdir)), []string{task.ID}},
		{"another project", search("登录", "&workdir=/elsewhere"), nil},
		{"a group of projects", search("登录", "&workdir=/elsewhere&workdir="+url.QueryEscape(e.workdir)), []string{task.ID}},
		{"an empty project is every project", search("登录", "&workdir="), []string{task.ID}},
		{"no match", search("数据库"), nil},
		{"limit", search("收到", "&limit=1"), []string{other.ID}},
	} {
		var hits []protocol.TaskSearchHit
		if code := e.do(t, "GET", c.path, nil, &hits); code != http.StatusOK {
			t.Fatalf("%s: %d", c.name, code)
		}
		var got []string
		for _, h := range hits {
			got = append(got, h.Task.ID)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	var hits []protocol.TaskSearchHit
	e.do(t, "GET", search("登录"), nil, &hits)
	if h := hits[0]; !h.TitleMatch || h.Seq == 0 || h.Snippet != "修一下登录页" || h.Matches != 2 {
		t.Fatalf("hit %+v", h)
	}

	for _, c := range []struct{ name, path, errText string }{
		{"empty", search("   "), "请输入"},
		{"too long", search(strings.Repeat("长", 201)), "太长"},
		{"zero limit", search("x", "&limit=0"), "limit"},
		{"bad limit", search("x", "&limit=abc"), "limit"},
		{"limit too big", search("x", "&limit=101"), "limit"},
		{"too many projects", search("x", strings.Repeat("&workdir=/w", 101)), "项目"},
	} {
		var er protocol.ErrorResponse
		if code := e.do(t, "GET", c.path, nil, &er); code != http.StatusBadRequest || !strings.Contains(er.Error, c.errText) {
			t.Errorf("%s: %d %q", c.name, code, er.Error)
		}
	}
}

// A caller that is not the device owner, here one with no identity at all, finds nothing.
func TestSearchFindsNothingForOthers(t *testing.T) {
	wd, err := workdirs.Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, remote := range []bool{false, true} {
		h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Remote: remote, Workdirs: wd, Tasks: &tasks.Manager{}})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/tasks/search?q=x", nil))
		if remote && rec.Code == http.StatusForbidden {
			continue // remotely a request without an identity is refused before any route
		}
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Fatalf("remote=%v: %d %s", remote, rec.Code, rec.Body)
		}
	}
}
