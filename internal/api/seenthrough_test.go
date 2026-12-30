package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/boss"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

// hangsUp is the context of a request whose client is gone once somebody has looked after times whether it still is
// there: the page was reloaded or closed, or the network went away, at that very point.
type hangsUp struct {
	context.Context
	mu    sync.Mutex
	after int
	over  bool
	gone  chan struct{}
}

func hangingUp(after int) *hangsUp {
	return &hangsUp{Context: context.Background(), after: after, gone: make(chan struct{})}
}

func (c *hangsUp) Done() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.after--; c.after < 0 && !c.over {
		c.over = true
		close(c.gone)
	}
	return c.gone
}

func (c *hangsUp) Err() error {
	select {
	case <-c.Done():
		return context.Canceled
	default:
		return nil
	}
}

func (c *hangsUp) hungUp() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.over
}

type leaver struct {
	*env
	h    http.Handler
	m    *tasks.Manager
	boss string
	n    int
}

func newLeaver(t *testing.T) *leaver {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	workdir := filepath.Join(home, "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(workdir); err != nil {
		t.Fatal(err)
	}
	cats, err := boss.Open(filepath.Join(home, "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Bosses: cats, DataDir: home, ReportDelay: 20 * time.Millisecond,
		InterruptGrace: 300 * time.Millisecond, AgentTools: &tasks.AgentTools{Command: "/bin/true", Socket: "/nowhere"}, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}})
	if err != nil {
		t.Fatal(err)
	}
	h := auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Tasks: m, Workdirs: wd}))
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close(); m.Close(); st.Close() })
	l := &leaver{env: &env{srv: srv, workdir: wd.All()[0], st: st}, h: h, m: m}
	if code := l.do(t, "PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{l.workdir}}, nil); code != http.StatusOK {
		t.Fatalf("give the boss its project: %d", code)
	}
	var b protocol.Task
	if code := l.do(t, "POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &b); code != http.StatusOK {
		t.Fatalf("start the boss: %d", code)
	}
	l.boss = b.ID
	return l
}

func (l *leaver) id() string {
	l.n++
	return fmt.Sprint("m", l.n)
}

// leaving makes a request whose client is gone after so many looks; false means it stayed to the end.
func (l *leaver) leaving(after int, method, path string, body any) (code int, left bool) {
	j, _ := json.Marshal(body)
	ctx := hangingUp(after)
	rec := httptest.NewRecorder()
	l.h.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(j)).WithContext(ctx))
	return rec.Code, ctx.hungUp()
}

func (l *leaver) events(t *testing.T, id string) []protocol.Event {
	t.Helper()
	var evs []protocol.Event
	l.do(t, "GET", "/v1/tasks/"+id+"/events", nil, &evs)
	return evs
}

func (l *leaver) count(t *testing.T, id string, typ protocol.EventType, text string) int {
	t.Helper()
	n := 0
	for _, ev := range l.events(t, id) {
		if ev.Type == typ && ev.Text == text {
			n++
		}
	}
	return n
}

func soon(is func() bool) bool {
	for range 300 {
		if is() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (l *leaver) status(t *testing.T, id string) protocol.TaskStatus {
	t.Helper()
	for _, x := range l.all(t) {
		if x.ID == id {
			return x.Status
		}
	}
	return ""
}

func (l *leaver) all(t *testing.T) []protocol.Task {
	t.Helper()
	var all []protocol.Task
	l.do(t, "GET", "/v1/tasks", nil, &all)
	return all
}

// goesOn says what keeps id from taking and answering what the user says next.
func (l *leaver) goesOn(t *testing.T, id string) string {
	t.Helper()
	text := "还在吗 " + l.id()
	if code := l.do(t, "POST", "/v1/tasks/"+id+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: text, Mode: protocol.SendQueue}, nil); code != http.StatusAccepted {
		return fmt.Sprintf("the next message is refused: %d", code)
	}
	if !soon(func() bool { return l.count(t, id, protocol.EventAssistantText, "收到："+text) == 1 }) {
		var q []protocol.QueuedMessage
		for _, ev := range l.events(t, id) {
			if ev.Type == protocol.EventQueue {
				q = ev.Queue
			}
		}
		return fmt.Sprintf("it is %s for good with %d waiting", l.status(t, id), len(q))
	}
	return ""
}

func (l *leaver) request(t *testing.T, id string) string {
	t.Helper()
	l.wait(t, id, protocol.TaskWaiting)
	rid := ""
	for _, ev := range l.events(t, id) {
		if ev.Type == protocol.EventPermissionRequest {
			rid = ev.RequestID
		}
	}
	return rid
}

// asks puts something major on the board, with the work the boss wrote down for it.
func (l *leaver) asks(t *testing.T) protocol.Todo {
	t.Helper()
	title := "删掉旧的登录方式 " + l.id()
	var x protocol.Todo
	if code := l.do(t, "POST", "/v1/todos", protocol.TodoChange{Title: &title, Major: new("删掉的收不回来"), Project: &l.workdir}, &x); code != http.StatusCreated {
		t.Fatalf("add %s: %d", title, code)
	}
	x, err := l.st.ChangeTodo(context.Background(), x.ID, 0, func(x *protocol.Todo) error {
		x.Ask = &protocol.TodoAsk{TaskID: l.boss, Start: &protocol.KeptStart{
			Caller:  protocol.HubCaller{TaskID: l.boss, Role: protocol.RoleBoss, CategoryID: "work", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAuto},
			Request: protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "先备份再删"}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func (l *leaver) todo(t *testing.T, id string) protocol.Todo {
	t.Helper()
	x, err := l.st.Todo(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func (l *leaver) workers(t *testing.T, title string) int {
	t.Helper()
	n := 0
	for _, x := range l.all(t) {
		if x.ParentTaskID == l.boss && strings.Contains(x.Title, title) {
			n++
		}
	}
	return n
}

// begunOnce says what is wrong after the user agreed to x, whose client left; it asks again where nothing was done.
func (l *leaver) begunOnce(t *testing.T, x protocol.Todo) string {
	t.Helper()
	if now := l.todo(t, x.ID); now.State == protocol.TodoNext && !now.Approved {
		if n := l.workers(t, x.Title); n != 0 {
			return fmt.Sprintf("%d at work without a yes", n)
		}
		l.do(t, "PATCH", "/v1/todos/"+x.ID, protocol.TodoChange{Version: now.Version, Approved: new(true)}, nil)
	}
	settled := soon(func() bool {
		now := l.todo(t, x.ID)
		return l.workers(t, x.Title) > 0 && now.TaskID != "" && (now.Ask == nil || !now.Ask.Answered)
	})
	time.Sleep(30 * time.Millisecond)
	now := l.todo(t, x.ID)
	if n := l.workers(t, x.Title); n != 1 || !settled {
		return fmt.Sprintf("agreed to, and %d at work on it: %s, note %q, %+v", n, now.State, now.Note, now.Ask)
	}
	told := 0
	for _, ev := range l.events(t, l.boss) {
		if ev.Type == protocol.EventNotice && strings.Contains(ev.Text, x.Title) {
			told++
		}
	}
	if told != 1 {
		return fmt.Sprintf("the conversation says %d times what came of it", told)
	}
	return ""
}

// What the user does is done to the end or not at all, at whatever point their page or phone goes away: half of it had
// left a boss at work for good with nobody told what to do, and all that came after waiting in line.
func TestWhatTheUserDoesIsSeenThrough(t *testing.T) {
	var l *leaver
	// do does it once with a client that leaves after so many looks, and says what is wrong afterwards.
	for name, do := range map[string]func(t *testing.T, after int) (left bool, wrong string){
		"says something": func(t *testing.T, after int) (bool, string) {
			text := "先说说别的 " + l.id()
			msg := protocol.SendMessageRequest{Text: text, ClientMsgID: text}
			_, left := l.leaving(after, "POST", "/v1/tasks/"+l.boss+"/messages", msg)
			if l.count(t, l.boss, protocol.EventUserMessage, text) == 0 {
				// Their client says it did not go out, and they send it again.
				if code := l.do(t, "POST", "/v1/tasks/"+l.boss+"/messages", msg, nil); code != http.StatusAccepted {
					return left, fmt.Sprintf("sent again: %d", code)
				}
			}
			if !soon(func() bool { return l.count(t, l.boss, protocol.EventAssistantText, "收到："+text) == 1 }) {
				return left, "the agent never heard it; " + l.goesOn(t, l.boss)
			}
			return left, l.goesOn(t, l.boss)
		},
		"says something while it is busy": func(t *testing.T, after int) (bool, string) {
			l.do(t, "POST", "/v1/tasks/"+l.boss+"/messages", protocol.SendMessageRequest{Text: "[[slow 150]]", ClientMsgID: l.id()}, nil)
			text := "排着的 " + l.id()
			msg := protocol.SendMessageRequest{Text: text, ClientMsgID: text, Mode: protocol.SendQueue}
			_, left := l.leaving(after, "POST", "/v1/tasks/"+l.boss+"/messages", msg)
			// Sent once more with the same id, it is taken once.
			if code := l.do(t, "POST", "/v1/tasks/"+l.boss+"/messages", msg, nil); code != http.StatusAccepted {
				return left, fmt.Sprintf("sent again: %d", code)
			}
			if wrong := l.goesOn(t, l.boss); wrong != "" {
				return left, wrong
			}
			if n := l.count(t, l.boss, protocol.EventAssistantText, "收到："+text); n != 1 {
				return left, fmt.Sprintf("the agent heard it %d times", n)
			}
			return left, ""
		},
		"allows": func(t *testing.T, after int) (bool, string) {
			return l.decides(t, after, "[[bash ls]]", protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow})
		},
		"refuses": func(t *testing.T, after int) (bool, string) {
			return l.decides(t, after, "[[bash ls]]", protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: "先别"})
		},
		"answers a question": func(t *testing.T, after int) (bool, string) {
			return l.decides(t, after, "[[ask]]", protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow,
				Answers: map[string]any{"用哪种数据库？": "SQLite", "要哪些功能？": []any{"登录"}}})
		},
		"stops it": func(t *testing.T, after int) (bool, string) {
			task := l.create(t, "[[slow 20000]]", l.id())
			_, left := l.leaving(after, "POST", "/v1/tasks/"+task.ID+"/interrupt", nil)
			time.Sleep(50 * time.Millisecond)
			if l.status(t, task.ID) == protocol.TaskRunning {
				l.do(t, "POST", "/v1/tasks/"+task.ID+"/interrupt", nil, nil)
			}
			if !soon(func() bool { return l.status(t, task.ID) == protocol.TaskInterrupted }) {
				return left, "it cannot be stopped any more: " + string(l.status(t, task.ID))
			}
			return left, l.goesOn(t, task.ID)
		},
		"approves something major": func(t *testing.T, after int) (bool, string) {
			x := l.asks(t)
			_, left := l.leaving(after, "PATCH", "/v1/todos/"+x.ID, protocol.TodoChange{Version: x.Version, Approved: new(true)})
			if wrong := l.begunOnce(t, x); wrong != "" {
				return left, wrong
			}
			return left, l.goesOn(t, l.boss)
		},
		"begins something major": func(t *testing.T, after int) (bool, string) {
			x := l.asks(t)
			_, left := l.leaving(after, "POST", "/v1/todos/"+x.ID+"/start", protocol.TodoStart{Version: x.Version})
			if wrong := l.begunOnce(t, x); wrong != "" {
				return left, wrong
			}
			return left, l.goesOn(t, l.boss)
		},
	} {
		t.Run(name, func(t *testing.T) {
			l = newLeaver(t)
			wrongs := 0
			for after := range 300 {
				left, wrong := do(t, after)
				if wrong != "" {
					t.Errorf("gone after %d looks: %s", after, wrong)
					// Whatever is stuck is so for good: what comes next needs another one.
					l = newLeaver(t)
					if wrongs++; wrongs == 5 {
						t.Fatal("and so on")
					}
				}
				if !left {
					return
				}
			}
		})
	}
}

// decides answers what a task asks for.
func (l *leaver) decides(t *testing.T, after int, prompt string, d protocol.PermissionDecisionRequest) (left bool, wrong string) {
	t.Helper()
	task := l.create(t, prompt, l.id())
	path := "/v1/tasks/" + task.ID + "/permissions/" + l.request(t, task.ID)
	_, left = l.leaving(after, "POST", path, d)
	time.Sleep(20 * time.Millisecond)
	// Where nothing came of it the card is still there to click.
	if l.status(t, task.ID) == protocol.TaskWaiting {
		if code := l.do(t, "POST", path, d, nil); code != http.StatusOK {
			return left, fmt.Sprintf("the card is still there and does nothing: %d", code)
		}
	}
	n := 0
	soon(func() bool { return l.status(t, task.ID) == protocol.TaskIdle })
	for _, ev := range l.events(t, task.ID) {
		if ev.Type == protocol.EventPermissionResolved {
			n++
		}
	}
	if n != 1 {
		return left, fmt.Sprintf("the conversation says %d times that it was decided", n)
	}
	return left, l.goesOn(t, task.ID)
}

// A yes that comes while the boss is at something, with words of the user waiting behind it and the work done at once:
// each is said once, the user's in their order.
func TestAYesWhileTheBossIsBusyLosesNothing(t *testing.T) {
	l := newLeaver(t)
	say := func(text string) {
		t.Helper()
		if code := l.do(t, "POST", "/v1/tasks/"+l.boss+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: text, Mode: protocol.SendQueue}, nil); code != http.StatusAccepted {
			t.Fatalf("%s: %d", text, code)
		}
	}
	x := l.asks(t)
	say("[[slow 400]]")
	say("排队一")
	say("排队二")
	if _, left := l.leaving(0, "PATCH", "/v1/todos/"+x.ID, protocol.TodoChange{Version: x.Version, Approved: new(true)}); left {
		t.Error("the yes was given up with its client")
	}
	if wrong := l.begunOnce(t, x); wrong != "" {
		t.Fatal(wrong)
	}
	say("排队三")
	reports := func() int {
		n := 0
		for _, ev := range l.events(t, l.boss) {
			for _, from := range ev.From {
				if ev.Type == protocol.EventUserMessage && from.Kind == protocol.MessageDone {
					n++
				}
			}
		}
		return n
	}
	if !soon(func() bool { return reports() == 1 && l.status(t, l.boss) == protocol.TaskIdle }) {
		t.Fatalf("%s, told %d times what came of the work", l.status(t, l.boss), reports())
	}
	var said []string
	yes := 0
	for _, ev := range l.events(t, l.boss) {
		switch {
		case ev.Type == protocol.EventAssistantText && strings.HasPrefix(ev.Text, "收到：排队"):
			said = append(said, strings.TrimPrefix(ev.Text, "收到："))
		case ev.Type == protocol.EventUserMessage && len(ev.From) > 0 && ev.From[0].Answer != nil:
			yes++
		}
	}
	if got := strings.Join(said, " "); got != "排队一 排队二 排队三" || yes != 1 {
		t.Errorf("heard %q, and of the yes %d times", got, yes)
	}
}
