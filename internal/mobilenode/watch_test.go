package mobilenode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

const (
	before = "2020-01-01T00:00:00Z"
	later  = "2999-01-01T00:00:00Z"
)

// station is one device whose event stream the test writes.
type station struct {
	w     *Watcher
	out   chan *io.PipeWriter
	told  chan string
	file  string
	stop  context.CancelFunc
	lines *io.PipeWriter
}

func watch(t *testing.T, file string, s WatchSettings, edit ...func(*Watcher)) *station {
	t.Helper()
	st := &station{out: make(chan *io.PipeWriter, 8), told: make(chan string, 16), file: file}
	st.w = &Watcher{
		devices: func() []protocol.Device {
			return []protocol.Device{
				{Online: true, Info: protocol.Info{DeviceID: "d1"}},
				{Online: false, Info: protocol.Info{DeviceID: "away"}},
				{Online: true, Local: true, Info: protocol.Info{DeviceID: "phone"}},
			}
		},
		open: func(_ context.Context, device string) (io.ReadCloser, error) {
			if device != "d1" {
				t.Errorf("follows %s", device)
			}
			r, w := io.Pipe()
			st.out <- w
			return r, nil
		},
		notify: func(c Change) { st.told <- fmt.Sprintf("%s/%s %s：%s", c.Device, c.Task, c.Title, c.Body) },
		file:   file, settings: s,
	}
	for _, f := range edit {
		f(st.w)
	}
	st.w.load()
	ctx, cancel := context.WithCancel(context.Background())
	st.stop = cancel
	t.Cleanup(cancel)
	go st.w.run(ctx)
	st.connected(t)
	return st
}

func (s *station) connected(t *testing.T) {
	t.Helper()
	select {
	case s.lines = <-s.out:
	case <-time.After(10 * time.Second):
		t.Fatal("not connected")
	}
}

func (s *station) task(id string, status protocol.TaskStatus, seq int64, created string, edit ...func(*protocol.Task)) {
	task := protocol.Task{ID: id, Title: "任务 " + id, Status: status, LastSeq: seq, CreatedAt: created, Workdir: "/w"}
	for _, f := range edit {
		f(&task)
	}
	b, _ := json.Marshal(task)
	fmt.Fprintf(s.lines, "event: task\ndata: %s\n\n", b)
}

// markers only grows, as a task's events do.
var markers int64

// heard is everything told once a marker task has come through.
func (s *station) heard(t *testing.T) []string {
	t.Helper()
	markers += 2
	s.task("end", protocol.TaskRunning, markers, before)
	s.task("end", protocol.TaskIdle, markers+1, before)
	var out []string
	for {
		select {
		case m := <-s.told:
			if strings.HasPrefix(m, "d1/end ") {
				return out
			}
			out = append(out, m)
		case <-time.After(5 * time.Second):
			t.Fatalf("no marker after %v", out)
		}
	}
}

func TestWatchTellsOfChangesOnly(t *testing.T) {
	s := watch(t, filepath.Join(t.TempDir(), "w.json"), WatchSettings{Enabled: true})
	// As they are when the phone starts to look: no news.
	s.task("a", protocol.TaskIdle, 5, before)
	s.task("b", protocol.TaskRunning, 5, before)
	if got := s.heard(t); len(got) != 0 {
		t.Fatalf("told of the state at the start: %v", got)
	}
	s.task("b", protocol.TaskWaiting, 6, before)
	s.task("b", protocol.TaskWaiting, 7, before)
	s.task("b", protocol.TaskRunning, 8, before)
	// One that arrives late.
	s.task("b", protocol.TaskWaiting, 7, before)
	s.task("b", protocol.TaskError, 9, before, func(x *protocol.Task) { x.LastError = "密钥 sk-1 无效" })
	s.task("c", protocol.TaskIdle, 3, later)
	// A fork starts out idle, with nothing done.
	fork := func(x *protocol.Task) { x.ForkedFromTaskID = "c" }
	s.task("f", protocol.TaskIdle, 3, later, fork)
	s.task("b", protocol.TaskRunning, 10, before)
	s.task("b", protocol.TaskInterrupted, 11, before)
	s.task("f", protocol.TaskRunning, 4, later, fork)
	s.task("f", protocol.TaskIdle, 5, later, fork)
	want := []string{"d1/b 任务 b：等你处理", "d1/b 任务 b：出错了", "d1/c 任务 c：这一轮做完了", "d1/f 任务 f：这一轮做完了"}
	if got := s.heard(t); !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
	fmt.Fprint(s.lines, "event: removed\ndata: {\"id\":\"b\"}\n\n")
	s.heard(t)
	if raw, _ := os.ReadFile(s.file); strings.Contains(string(raw), "d1/b") || !strings.Contains(string(raw), "d1/c") {
		t.Fatalf("a deleted task is kept: %s", raw)
	}
}

// The same as for the desktop, in notify.test.ts.
func TestWatchTellsOfWhatWasMissedBeforeWhatPasses(t *testing.T) {
	s := watch(t, filepath.Join(t.TempDir(), "w.json"), WatchSettings{Enabled: true})
	boss := func(unread int, passing, hushed bool) func(*protocol.Task) {
		return func(x *protocol.Task) {
			x.Role, x.Unread, x.Passing, x.Hushed = protocol.RoleBoss, unread, passing, hushed
		}
	}
	s.task("b", protocol.TaskRunning, 1, before, boss(0, false, false))
	s.task("b", protocol.TaskIdle, 2, before, boss(0, true, true))
	if got := s.heard(t); len(got) != 0 {
		t.Fatalf("told of what passes: %v", got)
	}
	s.task("b", protocol.TaskRunning, 9, before, boss(1, false, false))
	s.task("b", protocol.TaskIdle, 10, before, boss(1, true, true))
	if got := s.heard(t); len(got) != 1 {
		t.Fatalf("what was missed: told %v", got)
	}
	s.task("b", protocol.TaskRunning, 11, before, boss(1, false, false))
	s.task("b", protocol.TaskIdle, 12, before, boss(1, true, true))
	s.task("b", protocol.TaskRunning, 13, before, boss(1, false, false))
	s.task("b", protocol.TaskIdle, 14, before, boss(2, false, true))
	if got := s.heard(t); len(got) != 0 {
		t.Fatalf("told again, or at night: %v", got)
	}
}

func TestWatchKeepsQuiet(t *testing.T) {
	s := watch(t, filepath.Join(t.TempDir(), "w.json"), WatchSettings{Enabled: true, Muted: []string{"dir:d1:/muted"}, Viewing: "d1/seen"})
	muted := func(x *protocol.Task) { x.Workdir = "/muted" }
	tree := func(x *protocol.Task) { x.Workdir, x.WorktreeOf = "/trees/1", "/muted" }
	for _, id := range []string{"m", "t", "seen", "hushed"} {
		s.task(id, protocol.TaskRunning, 1, before)
	}
	s.task("hushed", protocol.TaskIdle, 2, before, func(x *protocol.Task) { x.Hushed = true })
	s.task("boss", protocol.TaskIdle, 1, time.Now().Add(time.Hour).Format(time.RFC3339), func(x *protocol.Task) { x.Role = protocol.RoleBoss })
	s.task("m", protocol.TaskIdle, 2, before, muted)
	s.task("t", protocol.TaskIdle, 2, before, tree)
	s.task("seen", protocol.TaskIdle, 2, before)
	if got := s.heard(t); len(got) != 0 {
		t.Fatalf("told %v", got)
	}
	s.w.Set(WatchSettings{})
	s.task("m", protocol.TaskWaiting, 3, before)
	s.w.mu.Lock()
	for s.w.known["d1/m"].Status != protocol.TaskWaiting {
		s.w.mu.Unlock()
		time.Sleep(time.Millisecond)
		s.w.mu.Lock()
	}
	s.w.mu.Unlock()
	// What happened while it was off is not told once it is on again.
	s.w.Set(WatchSettings{Enabled: true})
	s.task("m", protocol.TaskWaiting, 4, before)
	if got := s.heard(t); len(got) != 0 {
		t.Fatalf("told %v", got)
	}
}

func TestWatchKnowsWhatHappenedWhileItWasEnded(t *testing.T) {
	file := filepath.Join(t.TempDir(), "w.json")
	s := watch(t, file, WatchSettings{Enabled: true})
	s.task("a", protocol.TaskRunning, 5, before)
	s.task("b", protocol.TaskIdle, 5, before)
	s.heard(t)
	s.stop()
	s.lines.Close()
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state file %v %v", info, err)
	}
	if raw, _ := os.ReadFile(file); strings.Contains(string(raw), "任务") {
		t.Fatalf("titles are kept: %s", raw)
	}
	s = watch(t, file, WatchSettings{Enabled: true})
	s.task("a", protocol.TaskIdle, 9, before)
	s.task("b", protocol.TaskIdle, 5, before)
	s.task("old", protocol.TaskIdle, 5, before)
	want := []string{"d1/a 任务 a：这一轮做完了"}
	if got := s.heard(t); !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
}

func TestWatchConnectsAgain(t *testing.T) {
	s := watch(t, filepath.Join(t.TempDir(), "w.json"), WatchSettings{Enabled: true})
	s.task("a", protocol.TaskRunning, 1, before)
	s.heard(t)
	s.lines.Close()
	s.connected(t)
	s.task("a", protocol.TaskIdle, 2, before)
	want := []string{"d1/a 任务 a：这一轮做完了"}
	if got := s.heard(t); !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
}

func TestOneSleepIsToldOfOnce(t *testing.T) {
	cut := func(brk string, edit ...func(*protocol.CutOff)) func(*protocol.Task) {
		return func(t *protocol.Task) {
			t.CutOff = &protocol.CutOff{ID: "c", Cause: protocol.CutSleep, Break: brk}
			for _, f := range edit {
				f(t.CutOff)
			}
		}
	}
	file := filepath.Join(t.TempDir(), "watched.json")
	s := watch(t, file, WatchSettings{Enabled: true, Viewing: "d1/looked", Muted: []string{"dir:d1:/muted"}})
	// Also when it is first seen like this: it may have happened while nobody watched.
	s.task("a", protocol.TaskInterrupted, 1, before, cut("night"))
	s.task("b", protocol.TaskInterrupted, 1, before, cut("night"))
	s.task("stopped", protocol.TaskInterrupted, 1, before)
	s.task("off", protocol.TaskInterrupted, 1, before, cut("two", func(c *protocol.CutOff) { c.Later = true }))
	s.task("quiet", protocol.TaskInterrupted, 1, before, cut("three"), func(t *protocol.Task) { t.Workdir = "/muted" })
	s.task("looked", protocol.TaskInterrupted, 1, before, cut("four"))
	s.task("c", protocol.TaskInterrupted, 1, before, cut("four"))
	s.task("d", protocol.TaskInterrupted, 1, before, cut("five", func(c *protocol.CutOff) { c.Cause = protocol.CutRestart }))
	want := []string{"d1/a 有任务上次没做完：电脑睡眠时断开：任务 a", "d1/d 有任务上次没做完：重启时断开：任务 d"}
	if got := s.heard(t); !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
	s.stop()
	s = watch(t, file, WatchSettings{Enabled: true})
	s.task("e", protocol.TaskInterrupted, 1, before, cut("night"))
	if got := s.heard(t); len(got) != 0 {
		t.Fatalf("told again after a restart: %q", got)
	}
}

func TestWatchGoesByWhatWasSaidOnAnyDevice(t *testing.T) {
	const web, open = "repo:github.com/me/web#", "repo:github.com/me/open#"
	said := map[string]bool{}
	asked := 0
	s := watch(t, filepath.Join(t.TempDir(), "w.json"), WatchSettings{Enabled: true, Muted: []string{"dir:d1:/open", "dir:d1:/own"},
		Projects: map[string]string{"dir:d1:/web": web, "dir:d1:/open": open, "dir:d1:/own": "repo:github.com/me/own#"}}, func(w *Watcher) {
		w.muted = func(p string) (bool, bool) { on, ok := said[p]; return on, ok }
		w.hear = func(_ context.Context, device string) {
			// With the connection there is nothing yet; then it is that one is muted and the other no longer.
			if asked++; asked > 1 {
				said[web], said[open] = true, false
			}
		}
	})
	in := func(dir string) func(*protocol.Task) { return func(x *protocol.Task) { x.Workdir = dir } }
	for _, id := range []string{"web", "open", "own"} {
		s.task(id, protocol.TaskRunning, 1, before, in("/"+id))
	}
	s.task("web", protocol.TaskIdle, 2, before, in("/web"))
	want := []string{"d1/web 任务 web：这一轮做完了"}
	if got := s.heard(t); !slices.Equal(got, want) {
		t.Fatalf("before the user said anything: told %q, want %q", got, want)
	}
	fmt.Fprint(s.lines, "event: projects\ndata: {}\n\n")
	// Right after it: what the user said counts already.
	s.task("web", protocol.TaskWaiting, 3, before, in("/web"))
	s.task("open", protocol.TaskIdle, 2, before, in("/open"))
	s.task("own", protocol.TaskIdle, 2, before, in("/own"))
	want = []string{"d1/open 任务 open：这一轮做完了"}
	if got := s.heard(t); !slices.Equal(got, want) || asked != 2 {
		t.Fatalf("told %q, want %q; asked %d times", got, want, asked)
	}
}

func TestAStoppedLineIsToldOfOnce(t *testing.T) {
	stop := func(at string, why protocol.QueueStopWhy) func(*protocol.Task) {
		return func(t *protocol.Task) {
			t.Role = protocol.RoleBoss
			t.LineStop = &protocol.QueueStop{Why: why, At: at, Agent: protocol.AgentClaudeCode, Tasks: make([]protocol.HandTask, 2)}
		}
	}
	const spent, failing = protocol.StopSpent, protocol.StopFailing
	file := filepath.Join(t.TempDir(), "watched.json")
	s := watch(t, file, WatchSettings{Enabled: true, Viewing: "d1/looked", Muted: []string{"dir:d1:/muted"}})
	// Also when it is first seen like this: it may have happened while nobody watched.
	s.task("a", protocol.TaskIdle, 1, before, stop("one", spent))
	s.task("a", protocol.TaskIdle, 2, before, stop("one", spent))
	s.task("looked", protocol.TaskIdle, 1, before, stop("one", spent))
	s.task("quiet", protocol.TaskIdle, 1, before, stop("one", spent), func(t *protocol.Task) { t.Workdir = "/muted" })
	s.task("a", protocol.TaskIdle, 3, before)
	s.task("a", protocol.TaskIdle, 4, before, stop("two", failing))
	want := []string{"d1/a 排队先停下了：Claude 的额度用完。打开 Rift 可以接着开始", "d1/a 排队先停下了：连着 2 件一开始就出错。打开 Rift 看看原因"}
	if got := s.heard(t); !slices.Equal(got, want) {
		t.Fatalf("told %q, want %q", got, want)
	}
	s.stop()
	s = watch(t, file, WatchSettings{Enabled: true})
	s.task("a", protocol.TaskIdle, 5, before, stop("two", failing))
	s.task("looked", protocol.TaskIdle, 2, before, stop("one", spent))
	if got := s.heard(t); len(got) != 0 {
		t.Fatalf("told again after a restart: %q", got)
	}
}
