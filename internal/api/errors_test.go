package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

// A body that cannot be understood is refused before anything changes.
func TestRoutesRefuseBodiesTheyCannotRead(t *testing.T) {
	e := setup(t)
	task := e.create(t, "hi", "c-bad-body")
	task = e.wait(t, task.ID, protocol.TaskIdle)
	for _, c := range []struct{ method, path string }{
		{"POST", "/v1/tasks"},
		{"POST", "/v1/tasks/" + task.ID + "/messages"},
		{"PUT", "/v1/tasks/" + task.ID + "/queue/q_x"},
		{"POST", "/v1/tasks/" + task.ID + "/permissions/r_x"},
		{"POST", "/v1/tasks/" + task.ID + "/plan"},
		{"PUT", "/v1/tasks/" + task.ID + "/permission_mode"},
		{"PUT", "/v1/tasks/" + task.ID + "/title"},
		{"POST", "/v1/tasks/" + task.ID + "/side-questions"},
		{"POST", "/v1/tasks/" + task.ID + "/archive"},
		{"POST", "/v1/tasks/archive"},
		{"POST", "/v1/workdirs"},
		{"DELETE", "/v1/workdirs"},
		{"PUT", "/v1/projects"},
	} {
		var got protocol.ErrorResponse
		if code := e.do(t, c.method, c.path, "{not json", &got); code != http.StatusBadRequest || got.Error != "请求格式不对" {
			t.Errorf("%s %s with a broken body = %d %q", c.method, c.path, code, got.Error)
		}
	}
	var after protocol.Task
	e.do(t, "GET", "/v1/tasks/"+task.ID, nil, &after)
	if after.Title != task.Title || after.Archived || after.LastSeq != task.LastSeq {
		t.Fatalf("the task changed: before %+v after %+v", task, after)
	}

	// The agent's own route checks its body the same way once it has shown a token.
	h, _ := uploadRig(t)
	for _, auth := range []string{"", "Bearer x"} {
		req := asOwner(httptest.NewRequest("POST", "/v1/agent/images", strings.NewReader("{not json")))
		req.Header.Set("Authorization", auth)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		want := http.StatusNotFound
		if auth != "" {
			want = http.StatusBadRequest
		}
		if rec.Code != want {
			t.Errorf("agent images with a broken body, auth %q = %d %s, want %d", auth, rec.Code, rec.Body.String(), want)
		}
	}

	// Older clients archive without sending anything.
	var archived protocol.Task
	if code := e.do(t, "POST", "/v1/tasks/"+task.ID+"/archive", nil, &archived); code != http.StatusOK || !archived.Archived {
		t.Fatalf("archive without a body = %d %+v", code, archived)
	}
}

// What goes wrong inside riftd is logged there; the reply says so without passing the details on.
func TestReplyKeepsInternalDetailsOutOfTheResponse(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"plain error", errors.New("open /Users/me/.rift/riftd.db: too many open files"), "riftd 内部错误"},
		{"several errors joined", errors.Join(errors.New("sql: database is closed"), errors.New("close")), "riftd 内部错误"},
	} {
		rec := httptest.NewRecorder()
		reply(rec, http.StatusOK, nil, tc.err)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), tc.want) || strings.Contains(rec.Body.String(), "/Users/me") {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	// A chat folder that cannot be made is the one failure the owner is told about in full.
	rec := httptest.NewRecorder()
	reply(rec, http.StatusOK, nil, &tasks.ChatFolderError{Err: errors.New("mkdir /Users/me/Rift: read-only file system")})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "没能创建对话文件夹：mkdir") {
		t.Fatalf("chat folder failure: %d %s", rec.Code, rec.Body.String())
	}
}

// streamRig is the local handler over a real task manager whose heartbeat fires quickly.
func streamRig(t *testing.T, heartbeat time.Duration) (http.Handler, *tasks.Manager, string, *store.Store) {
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
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); _ = st.Close() })
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Tasks: m, Workdirs: wd, Heartbeat: heartbeat})
	return h, m, workdir, st
}

// noFlush is a response writer that cannot push events as they happen, as some proxies would be.
type noFlush struct{ http.ResponseWriter }

func TestEventsNeedAWriterThatCanFlush(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Tasks: m})
	rec := httptest.NewRecorder()
	h.ServeHTTP(noFlush{rec}, asOwner(httptest.NewRequest("GET", "/v1/events", nil)))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "不支持事件流") {
		t.Fatalf("events without flushing = %d %s", rec.Code, rec.Body.String())
	}
}

func TestCreateChatReportsAFolderThatCannotBeMade(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// A file where ~/Rift should be makes the chat folder impossible to create.
	if err := os.WriteFile(filepath.Join(home, "Rift"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home,
		ChatRoot: filepath.Join(home, "Rift", "对话")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Tasks: m, Workdirs: wd})
	rec := httptest.NewRecorder()
	body, _ := json.Marshal(protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "c1"})
	h.ServeHTTP(rec, asOwner(httptest.NewRequest("POST", "/v1/tasks", bytes.NewReader(body))))
	var got protocol.ErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusInternalServerError || !strings.HasPrefix(got.Error, "没能创建对话文件夹：") {
		t.Fatalf("create chat = %d %s", rec.Code, rec.Body.String())
	}
	if list, _ := st.Tasks(context.Background()); len(list) != 0 {
		t.Fatalf("a failed chat left a task: %+v", list)
	}
}

// signalWriter is an event-stream client that can be read while the stream is running.
type signalWriter struct {
	mu     sync.Mutex
	body   bytes.Buffer
	pinged chan struct{}
	once   sync.Once
}

func (w *signalWriter) Header() http.Header { return http.Header{} }
func (w *signalWriter) WriteHeader(int)     {}
func (w *signalWriter) Flush()              {}
func (w *signalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.body.Write(p)
	w.mu.Unlock()
	if bytes.Contains(p, []byte(": ping")) {
		w.once.Do(func() { close(w.pinged) })
	}
	return len(p), nil
}
func (w *signalWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.body.String()
}

// breakingWriter fails one write: the failAt-th, or with afterFlush the first one after a flush. A stream that
// carries on past that write is caught because everything after it succeeds again.
type breakingWriter struct {
	signalWriter
	writes, failAt int // failAt is the write that fails; afterFlush fills it in
	afterFlush     bool
}

func (w *breakingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.writes++
	fail := w.failAt == w.writes
	w.mu.Unlock()
	if fail {
		return 0, errors.New("write: broken pipe")
	}
	return w.signalWriter.Write(p)
}

func (w *breakingWriter) Flush() {
	if w.afterFlush {
		w.mu.Lock()
		if w.failAt == 0 {
			w.failAt = w.writes + 1
		}
		w.mu.Unlock()
	}
}

func (w *breakingWriter) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writes
}

func TestEventStreamEndsWithItsConnection(t *testing.T) {
	// With a long heartbeat, what reaches a broken connection next is a new task or a new event.
	const quiet = time.Hour
	for _, tc := range []struct {
		name            string
		failFrom        int // this one write fails
		afterFlush, yet bool
		heartbeat       time.Duration
		live            func(*testing.T, *tasks.Manager, string, protocol.Task)
	}{
		{"the first snapshot cannot be written", 1, false, false, 5 * time.Millisecond, nil},
		{"the first replayed event cannot be written", 2, false, false, 5 * time.Millisecond, nil},
		{"the heartbeat cannot be written", 0, true, false, 5 * time.Millisecond, nil},
		{"a new task cannot be written", 0, true, false, quiet, func(t *testing.T, m *tasks.Manager, workdir string, _ protocol.Task) {
			if _, err := m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
				PermissionMode: protocol.PermissionAuto, Prompt: "another", ClientMsgID: "c2"}); err != nil {
				t.Error(err)
			}
		}},
		{"a new event cannot be written", 0, true, false, quiet, func(t *testing.T, m *tasks.Manager, _ string, task protocol.Task) {
			if _, err := m.Send(context.Background(), task.ID, protocol.SendMessageRequest{Text: "more", ClientMsgID: "m1"}); err != nil {
				t.Error(err)
			}
		}},
		{"the client goes away", 0, false, true, 5 * time.Millisecond, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, m, workdir, _ := streamRig(t, tc.heartbeat)
			task, err := m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
				PermissionMode: protocol.PermissionAuto, Prompt: "hi", ClientMsgID: "c1"})
			if err != nil {
				t.Fatal(err)
			}
			for idle(t, m, task.ID) == protocol.TaskRunning {
				time.Sleep(10 * time.Millisecond)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &breakingWriter{failAt: tc.failFrom, afterFlush: tc.afterFlush, signalWriter: signalWriter{pinged: make(chan struct{})}}
			done := make(chan struct{})
			go func() {
				defer close(done)
				h.ServeHTTP(w, asOwner(httptest.NewRequestWithContext(ctx, "GET", "/v1/events?since="+task.ID+":0", nil)))
			}()
			if tc.yet {
				// The stream works until the client closes it, heartbeats included.
				select {
				case <-w.pinged:
				case <-time.After(5 * time.Second):
					t.Fatalf("no heartbeat arrived:\n%s", w.String())
				}
				cancel()
			}
			if tc.live != nil {
				// Give the handler a moment to finish the replay, then make something happen.
				time.Sleep(100 * time.Millisecond)
				tc.live(t, m, workdir, task)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatalf("the stream is still running after %d writes:\n%s", w.count(), w.String())
			}
			if !tc.yet && strings.Contains(w.String(), "ping") {
				t.Fatalf("a stream that could not be written to kept going:\n%s", w.String())
			}
		})
	}
}

func TestEventStreamReportsABrokenStore(t *testing.T) {
	h, _, _, st := streamRig(t, 5*time.Millisecond)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, asOwner(httptest.NewRequest("GET", "/v1/events", nil)))
	var got protocol.ErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusInternalServerError || got.Error != "riftd 内部错误" {
		t.Fatalf("events with a closed store = %d %s", rec.Code, rec.Body.String())
	}
}

func idle(t *testing.T, m *tasks.Manager, id string) protocol.TaskStatus {
	t.Helper()
	task, err := m.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return task.Status
}
