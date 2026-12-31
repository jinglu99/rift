package mobilenode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// Change is a task that waits for the user or came to an end, in words for a notification: no more than its title and
// how it is, since the lock screen shows them.
type Change struct {
	Device, Task, Title, Body string
	// About is AboutLine when it is not how the task itself is: then it does not take the place of what was told of that.
	About string
}

// AboutLine is that what waits for the boss Task no longer begins by itself.
const AboutLine = "line"

// WatchSettings are what the user chose on the phone, as shared/notify.ts has them on the desktop.
type WatchSettings struct {
	Enabled bool `json:"enabled"`
	// Muted are projects by the keys of placeKey in shared/sameproject.ts.
	Muted []string `json:"muted"`
	// Projects says, by the same keys, what each goes by on all devices (markKeys in shared/projectmarks.ts): what the
	// user said of it on any of them counts for more than Muted.
	Projects map[string]string `json:"projects,omitempty"`
	// Viewing is the device/task on screen now, which needs no telling.
	Viewing string `json:"viewing"`
}

const (
	// Three heartbeats without a word: the phone slept, or the way to the device is gone.
	quiet = 45 * time.Second
	// How often the device list is looked at for devices that came online.
	lookEvery = 5 * time.Second
)

// Watcher tells of changes to tasks on every online device, on its own connections: the screens' ones end when the app
// is put away.
type Watcher struct {
	devices func() []protocol.Device
	open    func(ctx context.Context, device string) (io.ReadCloser, error)
	notify  func(Change)
	// muted is what the user said of a project on any device; hear has a device asked for what was said there. Either may
	// be nil.
	muted func(project string) (muted, said bool)
	hear  func(ctx context.Context, device string)
	file  string

	mu       sync.Mutex
	settings WatchSettings
	known    map[string]known
	// told are the sleeps, restarts and stopped lines the user has been told of.
	told      []string
	since     time.Time
	following map[string]bool
}

type known struct {
	Status protocol.TaskStatus `json:"status"`
	Seq    int64               `json:"seq"`
	Unread int                 `json:"unread,omitempty"`
}

// watched is what outlives the process, so that a service the system ends and starts again knows what is news.
type watched struct {
	At    time.Time        `json:"at"`
	Known map[string]known `json:"known"`
	Told  []string         `json:"told,omitempty"`
}

// Watch follows tasks until ctx ends. file keeps what is known of them.
func (n *Node) Watch(ctx context.Context, file string, s WatchSettings, notify func(Change)) *Watcher {
	client := &http.Client{Transport: &http.Transport{}}
	w := &Watcher{
		muted: n.marks.Store.Muted, hear: n.hearMarks,
		devices: func() []protocol.Device {
			if o := n.get(); o != nil {
				return o.dir.List()
			}
			return nil
		},
		open: func(ctx context.Context, device string) (io.ReadCloser, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.url+"/v1/devices/"+device+"/v1/events?only=tasks", nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("Authorization", "Local "+n.secret)
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				return nil, errors.New(resp.Status)
			}
			return resp.Body, nil
		},
		notify: notify, file: file, settings: s,
	}
	w.load()
	go w.run(ctx)
	return w
}

// Set changes what is told from now on.
func (w *Watcher) Set(s WatchSettings) {
	w.mu.Lock()
	w.settings = s
	w.mu.Unlock()
}

func (w *Watcher) load() {
	// Go's monotonic clock stands still while the phone sleeps, so only the wall clock is kept.
	w.known, w.following, w.since = map[string]known{}, map[string]bool{}, time.Now().Round(0)
	raw, err := os.ReadFile(w.file)
	var s watched
	if err == nil && json.Unmarshal(raw, &s) == nil && s.Known != nil {
		w.known, w.since, w.told = s.Known, s.At, s.Told
	}
}

// save is called with mu held. When it fails, a restart takes the tasks for not seen before, which tells of nothing.
func (w *Watcher) save() {
	raw, err := json.Marshal(watched{At: time.Now().Round(0), Known: w.known, Told: w.told})
	if err != nil {
		return
	}
	next := w.file + ".new"
	if os.WriteFile(next, raw, 0o600) == nil {
		_ = os.Rename(next, w.file)
	}
}

func (w *Watcher) run(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		for _, d := range w.devices() {
			id := d.Info.DeviceID
			w.mu.Lock()
			start := d.Online && !d.Local && !w.following[id]
			if start {
				w.following[id] = true
			}
			w.mu.Unlock()
			if start {
				go w.follow(ctx, id)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// follow reads a device's tasks until its connection ends; run starts it again while the device is online.
func (w *Watcher) follow(ctx context.Context, device string) {
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		w.mu.Lock()
		delete(w.following, device)
		w.mu.Unlock()
	}()
	idle := time.AfterFunc(quiet, cancel)
	defer idle.Stop()
	body, err := w.open(ctx, device)
	if err != nil {
		return
	}
	defer body.Close()
	if w.hear != nil {
		w.hear(ctx, device)
	}
	lines := bufio.NewScanner(body)
	lines.Buffer(nil, 8<<20)
	event := ""
	for lines.Scan() {
		idle.Reset(quiet)
		line := lines.Text()
		if name, ok := strings.CutPrefix(line, "event: "); ok {
			event = name
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		switch event {
		case "task":
			var t protocol.Task
			if json.Unmarshal([]byte(data), &t) == nil {
				w.see(ctx, device, t)
			}
		case "projects":
			if w.hear != nil {
				w.hear(ctx, device)
				idle.Reset(quiet)
			}
		case "removed":
			var t protocol.TaskRemoved
			if json.Unmarshal([]byte(data), &t) == nil {
				w.mu.Lock()
				if delete(w.known, device+"/"+t.ID); ctx.Err() == nil {
					w.save()
				}
				w.mu.Unlock()
			}
		}
	}
}

var changeBodies = map[protocol.TaskStatus]string{
	protocol.TaskWaiting: "等你处理",
	protocol.TaskIdle:    "这一轮做完了",
	protocol.TaskError:   "出错了",
}

// see takes in how a task is now, and tells of it when that is news.
func (w *Watcher) see(ctx context.Context, device string, t protocol.Task) {
	w.mu.Lock()
	c, news := w.change(ctx, device, t)
	w.mu.Unlock()
	if news {
		w.notify(c)
	}
}

// change is called with mu held. It follows the rules of StatusWatcher and noteFor in shared/notify.ts.
func (w *Watcher) change(ctx context.Context, device string, t protocol.Task) (Change, bool) {
	key := device + "/" + t.ID
	old, seen := w.known[key]
	if ctx.Err() != nil || (seen && old.Seq > t.LastSeq) {
		return Change{}, false
	}
	next := known{Status: t.Status, Seq: t.LastSeq, Unread: t.Unread}
	if seen && t.Status == protocol.TaskRunning {
		// While it goes on nobody is told of what it said before.
		next.Unread = min(old.Unread, t.Unread)
	}
	w.known[key] = next
	if c, ok := w.stopped(device, t); ok {
		return c, w.settings.Viewing != key
	}
	if t.CutOff != nil && t.Status == protocol.TaskInterrupted {
		return w.cut(device, t)
	}
	if old.Status == t.Status {
		return Change{}, false
	}
	w.save()
	if !seen {
		// One made since is known from its start; the others were like this before anybody watched.
		made, err := time.Parse(time.RFC3339, t.CreatedAt)
		if err != nil || made.Before(w.since) {
			return Change{}, false
		}
		// A fork, a boss and a talk with one start out idle without having done anything.
		if (t.ForkedFromTaskID != "" || t.Role != "") && t.Status == protocol.TaskIdle {
			return Change{}, false
		}
	}
	body := changeBodies[t.Status]
	// A boss said something for the user while nobody listened, before a turn that had nothing for them.
	missed := t.Passing && seen && t.Unread > old.Unread
	if body == "" || t.Hushed && !missed || w.off(device, t) || w.settings.Viewing == key {
		return Change{}, false
	}
	return Change{Device: device, Task: t.ID, Title: t.Title, Body: body}, true
}

// stopped tells once of each time what waits for a boss stopped by itself; it follows StopNews in shared/line.ts, and
// riftd leaves it out while the user is not to be disturbed. Called with mu held.
func (w *Watcher) stopped(device string, t protocol.Task) (Change, bool) {
	s := t.LineStop
	if s == nil || w.off(device, t) {
		return Change{}, false
	}
	id := device + " " + t.ID + " " + s.At
	if slices.Contains(w.told, id) {
		return Change{}, false
	}
	w.tell(id)
	w.save()
	body := fmt.Sprintf("连着 %d 件一开始就出错。打开 Rift 看看原因", len(s.Tasks))
	if s.Why == protocol.StopSpent {
		name := map[protocol.AgentKind]string{protocol.AgentClaudeCode: "Claude", protocol.AgentAntigravity: "Antigravity"}[s.Agent]
		body = name + " 的额度用完。打开 Rift 可以接着开始"
	}
	return Change{Device: device, Task: t.ID, Title: "排队先停下了", Body: body, About: AboutLine}, true
}

// tell keeps that the user was told of id. Called with mu held.
func (w *Watcher) tell(id string) {
	w.told = append(w.told, id)
	w.told = w.told[max(0, len(w.told)-toldKept):]
}

// off is whether the user wants to hear nothing of t. Called with mu held.
func (w *Watcher) off(device string, t protocol.Task) bool {
	project := t.WorktreeOf
	if project == "" {
		project = t.Workdir
	}
	key := "dir:" + device + ":" + project
	if !w.settings.Enabled {
		return true
	}
	if w.muted != nil {
		if muted, said := w.muted(orKey(w.settings.Projects[key], key)); said {
			return muted
		}
	}
	return slices.Contains(w.settings.Muted, key)
}

func orKey(known, key string) string {
	if known != "" {
		return known
	}
	return key
}

// toldKept is how many of those are remembered as told of.
const toldKept = 50

var cutBodies = map[protocol.CutCause]string{protocol.CutSleep: "电脑睡眠时断开", protocol.CutRestart: "重启时断开"}

// cut tells of a sleep or restart once, whatever it cut off and whenever that is first seen; it follows CutNews in
// shared/cutoff.ts. Called with mu held.
func (w *Watcher) cut(device string, t protocol.Task) (Change, bool) {
	id := device + " " + t.CutOff.Break
	if t.CutOff.Later || t.Archived || slices.Contains(w.told, id) || w.off(device, t) {
		w.save()
		return Change{}, false
	}
	w.tell(id)
	w.save()
	if w.settings.Viewing == device+"/"+t.ID {
		return Change{}, false
	}
	why := cutBodies[t.CutOff.Cause]
	if why == "" {
		why = "没做完就断开了"
	}
	return Change{Device: device, Task: t.ID, Title: "有任务上次没做完", Body: why + "：" + t.Title}, true
}
