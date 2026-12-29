package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func ids(hits []protocol.TaskSearchHit) []string {
	out := []string{}
	for _, h := range hits {
		out = append(out, h.Task.ID)
	}
	return out
}

func seed(t *testing.T, s *Store, id, title, workdir string, evs ...protocol.Event) {
	t.Helper()
	ctx := context.Background()
	task := newTask(id)
	task.Title, task.Workdir = title, workdir
	if _, err := s.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		ev.TaskID = id
		if _, err := s.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
}

func say(text string) protocol.Event {
	return protocol.Event{Type: protocol.EventAssistantText, Text: text}
}

func user(text string) protocol.Event {
	return protocol.Event{Type: protocol.EventUserMessage, Text: text}
}

func TestSearchTasks(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	seed(t, s, "login", "修复登录", "/a", user("帮我看看 Login 页面"), say("已经实现登录功能，测试通过"))
	seed(t, s, "web", "网站首页", "/b", user("首页加一个 banner"), say("改好了：100% 完成"),
		protocol.Event{Type: protocol.EventToolResult, Text: "secret-output 登录"},
		protocol.Event{Type: protocol.EventAssistantText, Text: "子 agent 说登录", ParentToolUseID: "toolu_1"},
		protocol.Event{Type: protocol.EventTextDelta, Text: "登录"})
	seed(t, s, "other", "别的事", "/a", user("登录页 axb"))
	tree := newTask("tree")
	tree.Title, tree.Workdir, tree.WorktreeOf = "树里的任务", "/trees/x", "/a"
	if _, err := s.CreateTask(ctx, tree); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name, q  string
		workdirs []string
		want     []string
	}{
		{"title", "修复", nil, []string{"login"}},
		{"conversation, newest first", "登录", nil, []string{"other", "login"}},
		{"one project", "登录", []string{"/a"}, []string{"other", "login"}},
		{"other project", "登录", []string{"/b"}, []string{}},
		{"several projects", "登录", []string{"/b", "/a"}, []string{"other", "login"}},
		{"a worktree belongs to its project", "树里", []string{"/a"}, []string{"tree"}},
		{"and is found by its own folder", "树里", []string{"/trees/x"}, []string{"tree"}},
		{"an empty folder is no folder", "树里", []string{""}, []string{"tree"}},
		{"nor does it widen the search", "登录", []string{"", "/b"}, []string{}},
		{"ascii case", "login", nil, []string{"login"}},
		{"three chars use the index", "实现登录", nil, []string{"login"}},
		{"percent is literal", "100%", nil, []string{"web"}},
		{"underscore is literal", "a_b", nil, []string{}},
		{"no match", "数据库", nil, []string{}},
		{"tool output is not searched", "secret-output", nil, []string{}},
		{"sub-agent text is not searched", "子 agent", nil, []string{}},
	} {
		hits, err := s.SearchTasks(ctx, "", c.q, c.workdirs, 50)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := ids(hits); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	hits, _ := s.SearchTasks(ctx, "", "登录", []string{"/a"}, 50)
	h := hits[1]
	if !h.TitleMatch || h.Seq != 2 || h.Matches != 1 || h.Snippet != "已经实现登录功能，测试通过" {
		t.Fatalf("hit %+v", h)
	}
	hits, _ = s.SearchTasks(ctx, "", "修复", nil, 50)
	if h := hits[0]; !h.TitleMatch || h.Seq != 0 || h.Snippet != "" {
		t.Fatalf("title hit %+v", h)
	}
	if hits, _ := s.SearchTasks(ctx, "", "登录", nil, 1); len(hits) != 1 {
		t.Fatalf("limit: %v", ids(hits))
	}
}

func TestSearchSnippetLeavesOutPasteTags(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	seed(t, s, "log", "日志", "/a", user("看下\n\n<pasted_text>\npanic: 空指针\n</pasted_text>"))
	hits, err := s.SearchTasks(ctx, "", "空指针", nil, 10)
	if err != nil || len(hits) != 1 || hits[0].Snippet != "看下 panic: 空指针" {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
}

// The number of a task is for riftd and the agent, not for the user (decision 0239).
func TestSearchSnippetLeavesOutTaskNumbers(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "riftd.db"))
	id := "t_" + strings.Repeat("a1", 12)
	for name, text := range map[string]string{
		"link": "都好了。\n\n## [登录[首页]白屏](rift-task:" + id + ")\n旧缓存清掉了",
		"bare": "都好了。\n\n## 登录[首页]白屏（rift-task:" + id + "）\n旧缓存清掉了",
	} {
		seed(t, s, name, "汇报", "/"+name, user(text))
		hits, err := s.SearchTasks(ctx, "", "旧缓存", []string{"/" + name}, 10)
		if err != nil || len(hits) != 1 || hits[0].Snippet != "都好了。 ## 登录[首页]白屏 旧缓存清掉了" {
			t.Errorf("%s: hits = %+v, %v", name, hits, err)
		}
	}
	// Where the excerpt ends within the link, no half of it is left.
	seed(t, s, "long", "汇报", "/long", user(strings.Repeat("字", 70)+"[登录白屏](rift-task:"+id+")"+strings.Repeat("尾", 20)))
	hits, err := s.SearchTasks(ctx, "", "字字", []string{"/long"}, 10)
	if want := strings.Repeat("字", 70) + "登录白屏" + strings.Repeat("尾", 6) + "…"; err != nil || len(hits) != 1 || hits[0].Snippet != want {
		t.Errorf("hits = %+v, %v, want %q", hits, err, want)
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("前", 50) + "关键词" + strings.Repeat("后", 50)
	for _, c := range []struct{ text, q, want string }{
		{"短句\n换行  空白", "换行", "短句 换行 空白"},
		{long, "关键词", "…" + strings.Repeat("前", 30) + "关键词" + strings.Repeat("后", 47) + "…"},
		{strings.Repeat("字", 100), "没有", strings.Repeat("字", 80) + "…"},
		{"Hello World", "world", "Hello World"},
	} {
		if got := snippet(c.text, c.q); got != c.want {
			t.Errorf("snippet(%q) = %q, want %q", c.q, got, c.want)
		}
	}
}

// A database from before the search index gets its old conversation indexed by the migration.
func TestSearchIndexBackfillsOldEvents(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "riftd.db")
	db, err := OpenSQLite(ctx, path, migrations[:4], "riftd")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO tasks (id, title, agent, workdir, permission_mode, status, agent_session_id, model, created_at, updated_at, last_seq, last_error) VALUES ('x','旧任务','claude-code','/a','ask','idle','s','','t','t',3,'')`); err != nil {
		t.Fatal(err)
	}
	for i, ev := range []protocol.Event{user("很早以前的问题"), say("很早以前的回答"),
		{Type: protocol.EventAssistantText, Text: "很早以前子 agent", ParentToolUseID: "toolu_1"}} {
		ev.TaskID, ev.Seq = "x", int64(i+1)
		data, _ := json.Marshal(ev)
		if _, err := db.ExecContext(ctx, `INSERT INTO events (task_id, seq, data) VALUES (?,?,?)`, "x", ev.Seq, string(data)); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	s := open(t, path)
	hits, err := s.SearchTasks(ctx, "", "很早以前", nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Seq != 1 || hits[0].Matches != 2 {
		t.Fatalf("hits %+v", hits)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM event_text`).Scan(&n); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("indexed %d rows", n)
	}
}

func TestIndexIgnoresLetterCase(t *testing.T) {
	for _, tc := range []struct {
		text, sub string
		want      int
	}{
		{"Hello World", "world", 6}, {"Hello World", "WORLD", 6}, {"你好世界", "世界", 2}, {"Hello", "missing", 0}, {"Hello", "", 0}, {"", "", 0},
	} {
		if got := index([]rune(tc.text), []rune(tc.sub)); got != tc.want {
			t.Errorf("index(%q, %q) = %d, want %d", tc.text, tc.sub, got, tc.want)
		}
	}
}
