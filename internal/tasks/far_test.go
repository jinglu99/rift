package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/policy"
	"rift/internal/projectmarks"
	"rift/internal/protocol"
)

// lan is the account's devices, each with a boss for work, reaching one another as riftd does.
type lan struct {
	t    *testing.T
	devs map[string]*bossed
	mu   sync.Mutex
	off  map[string]bool
	old  map[string]bool
	// capped are those of 0.1.6, which let nothing from another device do more than auto and do not say so.
	capped map[string]bool
	gone   map[string]bool
	// hub are those among the old that take work all the same.
	hub map[string]bool
	// keeps are those with a Rift that does not say how it stands to memories yet.
	keeps map[string]bool
	// cluttered are those with a Rift that settles by the user's words, but knows nothing of having the board cleared.
	cluttered map[string]bool
	// wordy are those with a Rift that knows of no short answers.
	wordy map[string]bool
	// deaf are those no result gets through to.
	deaf map[string]bool
	// mute are those that are there but answer nothing, and unlisted those that have not heard of the others yet.
	mute, unlisted map[string]bool
	// slow holds up the first result on its way until it is closed; begun is closed once that is so.
	slow, begun chan struct{}
	// lose drops the answers to that many calls that were done.
	lose int
	// miss keeps that many starts from getting there at all.
	miss  int
	calls []string
	// blind are those no image is got from, nil until a test has some; fake stands for any that is.
	blind map[string]bool
	fake  *fakeImage
}

type fakeImage struct {
	name string
	data []byte
}

type peerOf struct {
	l  *lan
	me string
}

func (p peerOf) List() []protocol.Device {
	p.l.mu.Lock()
	defer p.l.mu.Unlock()
	var out []protocol.Device
	if p.l.unlisted[p.me] {
		return out
	}
	for _, n := range []string{"desk", "box", "rack"} {
		if n != p.me && p.l.devs[n] != nil && !p.l.gone[n] {
			var agents []protocol.AgentInfo
			if a, ok := p.l.devs[n].opt.Adapters[0].(tap); ok {
				agents = append(agents, a.Detect(context.Background()))
			}
			version := "0.1.9"
			if p.l.off[n] {
				// As when riftd began since: the server does not know it.
				version = ""
			}
			out = append(out, protocol.Device{Mine: true, Kind: protocol.KindComputer, Online: !p.l.off[n], Info: protocol.Info{DeviceID: "d_" + n, Platform: "linux/amd64", RiftdVersion: version, Name: n, Agents: agents, Hub: !p.l.old[n] || p.l.hub[n], BossAsks: !p.l.old[n], TodoAsks: !p.l.old[n], Cleans: !p.l.old[n], CutNotes: !p.l.old[n], Steers: !p.l.old[n], TellsAskers: !p.l.old[n], TellsProjects: !p.l.old[n], MakesProjects: !p.l.old[n], ModelLimits: !p.l.old[n], Queues: !p.l.old[n], SharesProjects: !p.l.old[n], Settles: !p.l.old[n], ClearsTodos: !p.l.old[n] && !p.l.cluttered[n], SharesMemories: !p.l.old[n] && !p.l.keeps[n], MovesTodos: !p.l.old[n], RefersTodos: !p.l.old[n], HandsTodos: !p.l.old[n], TellsWork: !p.l.old[n], Merges: !p.l.old[n], HearsCleaned: !p.l.old[n], KeepsWorks: !p.l.old[n] && p.l.devs[n].opt.Works != nil}})
		}
	}
	return out
}

func (p peerOf) Unlisted() bool {
	p.l.mu.Lock()
	defer p.l.mu.Unlock()
	return p.l.unlisted[p.me]
}

func (p peerOf) reach(device string, what any) (*Manager, error) {
	p.l.mu.Lock()
	defer p.l.mu.Unlock()
	n := strings.TrimPrefix(device, "d_")
	b, _ := json.Marshal(what)
	p.l.calls = append(p.l.calls, n+" "+string(b))
	if p.l.off[n] || p.l.gone[n] {
		return nil, errors.New("offline")
	}
	if p.l.mute[n] {
		return nil, errors.New("no answer")
	}
	return p.l.devs[n].m, nil
}

func (p peerOf) Call(ctx context.Context, device string, c protocol.HubCall) (ans protocol.HubAnswer, err error) {
	m, err := p.reach(device, c)
	if err != nil {
		return protocol.HubAnswer{}, err
	}
	p.l.mu.Lock()
	asks := c.Check || c.Find != "" || len(c.AtWork) > 0 || c.Request.Action == protocol.HubTodos || c.Handover != nil && c.Handover.Ask != protocol.HandoverMove
	if p.l.miss > 0 && !asks {
		p.l.miss--
		p.l.mu.Unlock()
		return protocol.HubAnswer{}, errors.New("cut off")
	}
	capped, old, wordy := p.l.capped[strings.TrimPrefix(device, "d_")], p.l.old[strings.TrimPrefix(device, "d_")], p.l.wordy[strings.TrimPrefix(device, "d_")]
	p.l.mu.Unlock()
	if old && c.Request.Action == protocol.HubList {
		// What releases up to 0.1.8 make of it.
		c.Place = nil
		defer func() {
			var no *UserError
			if errors.As(err, &no) && strings.Contains(no.Msg, "没有这个项目") {
				err = &UserError{oldNoProject + c.Request.Project + "。现在没有归你管的项目，请用户说明哪些项目归你管"}
			}
		}()
	}
	if old || wordy {
		// Up to 0.1.11 a device answers at length, whatever it is asked.
		c.Request.Brief, c.Request.All, c.Request.Part, c.Request.Page = false, false, "", 0
	}
	if capped && c.Caller.Mode == protocol.PermissionAll {
		c.Caller.Mode = protocol.PermissionAuto
	}
	ans, err = m.HubCall(ctx, "d_"+p.me, c)
	p.l.mu.Lock()
	defer p.l.mu.Unlock()
	if p.l.lose > 0 && !asks {
		p.l.lose--
		return protocol.HubAnswer{}, errors.New("cut off")
	}
	return ans, err
}

func (p peerOf) Report(ctx context.Context, device string, r protocol.HubReport) error {
	m, err := p.reach(device, r)
	if err != nil {
		return err
	}
	p.l.mu.Lock()
	n := strings.TrimPrefix(device, "d_")
	deaf, slow, old := p.l.deaf[n], p.l.slow, p.l.old[n]
	p.l.slow = nil
	p.l.mu.Unlock()
	if old && (r.From.Kind == protocol.MessageCut || r.From.Answer != nil) {
		// What 0.1.6 says to a kind of word it does not know.
		return &UserError{"请求格式不对"}
	}
	if slow != nil {
		close(p.l.begun)
		<-slow
	}
	if deaf {
		return errors.New("no answer")
	}
	return m.TakeReport(ctx, "d_"+p.me, r)
}

func (p peerOf) Image(ctx context.Context, device, task, id string) (string, []byte, error) {
	m, err := p.reach(device, "image "+task+" "+id)
	if err != nil {
		return "", nil, err
	}
	p.l.mu.Lock()
	blind, fake := p.l.blind[strings.TrimPrefix(device, "d_")], p.l.fake
	p.l.mu.Unlock()
	switch {
	case blind:
		return "", nil, errors.New("cut off")
	case fake != nil:
		return fake.name, fake.data, nil
	}
	return m.nearImage(ctx, task, id)
}

func newLan(t *testing.T, names ...string) *lan {
	t.Helper()
	l := &lan{t: t, devs: map[string]*bossed{}, off: map[string]bool{}, old: map[string]bool{}, capped: map[string]bool{}, gone: map[string]bool{}, hub: map[string]bool{}, wordy: map[string]bool{}, deaf: map[string]bool{}, mute: map[string]bool{}, unlisted: map[string]bool{}}
	var err error
	for _, n := range names {
		b := newBossed(t)
		// Nothing may still read what is set below.
		b.m.Close()
		repoWith(t, b.app, "https://code.example.com/team/app.git")
		// What still runs reads what is set here.
		b.m.Close()
		b.opt.SelfDeviceID = func() string { return "d_" + n }
		b.cats.Self = b.opt.SelfDeviceID
		b.opt.DeviceName = func(id string) string { return strings.TrimPrefix(id, "d_") }
		b.opt.Peers = peerOf{l, n}
		if b.opt.Marks, err = projectmarks.Open(filepath.Join(b.opt.DataDir, "project-marks.json")); err != nil {
			t.Fatal(err)
		}
		b.opt.Marks.Self = b.opt.SelfDeviceID
		l.mu.Lock()
		l.devs[n] = b
		l.mu.Unlock()
	}
	// The first last, whose boss most tests talk to: once it hears of a change it begins anew, and looks for its
	// conversation in the home set by then.
	for _, n := range slices.Backward(names) {
		l.restart(n)
	}
	return l
}

func (l *lan) restart(n string) {
	l.t.Helper()
	b := l.devs[n]
	b.m.Close()
	m := b.newManager(l.t)
	l.mu.Lock()
	b.m = m
	l.mu.Unlock()
	// Its agent finds its conversations in the home of its own device.
	l.t.Setenv("HOME", b.opt.DataDir)
	b.send(l.t, b.boss.ID, "你好")
	b.wait(l.t, b.boss.ID, protocol.TaskIdle)
}

func (l *lan) set(what map[string]bool, n string, on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	what[n] = on
}

func (l *lan) limit(devices ...string) {
	l.t.Helper()
	for _, b := range l.devs {
		if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Devices: &devices}); err != nil {
			l.t.Fatal(err)
		}
	}
}

func (l *lan) has(n string, tools ...protocol.DeviceTool) {
	l.devs[n].opt.Tools = func(context.Context) protocol.DeviceTools { return protocol.DeviceTools{Tools: tools} }
	l.restart(n)
}

// children are the tasks on a device that the boss of another gave it.
func (l *lan) children(on, of string) []protocol.Task {
	l.t.Helper()
	all, err := l.devs[on].m.Tasks(context.Background())
	if err != nil {
		l.t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(x protocol.Task) bool {
		return x.ParentTaskID != l.devs[of].boss.ID || on != of && x.ParentDeviceID != "d_"+of
	})
}

func (l *lan) boss(n string, req protocol.AgentHubRequest) (string, error) {
	return l.devs[n].call(l.devs[n].boss.ID, req)
}

func eventuallyTrue(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never: %s", what)
}

// told is what a boss has been told by riftd or by other tasks.
func (l *lan) told(n string) string {
	l.t.Helper()
	evs, err := l.devs[n].opt.Store.Events(context.Background(), l.devs[n].boss.ID, 0, 0)
	if err != nil {
		l.t.Fatal(err)
	}
	var b strings.Builder
	for _, ev := range evs {
		if ev.Type == protocol.EventUserMessage && len(ev.From) > 0 {
			fmt.Fprintf(&b, "%s %s\n%s\n", ev.From[0].DeviceID, ev.From[0].Kind, ev.Text)
		}
	}
	return b.String()
}

var docs = protocol.DeviceTool{Kind: protocol.ToolMCP, Name: "docs", ID: "x_1"}

func TestWorkGoesWhereItCanBeDone(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	start := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "改首页", Project: "app", Title: "首页更清楚"}

	// Here, as long as that works: the others are only asked what waits for the user.
	if out, err := l.boss("desk", start); err != nil || strings.Contains(out, "上，") {
		t.Fatalf("%q %v", out, err)
	}
	if len(l.children("desk", "desk")) != 1 || slices.ContainsFunc(l.calls, func(c string) bool { return !strings.Contains(c, `"action":"todos"`) }) {
		t.Fatalf("it did not stay here; calls %v", l.calls)
	}

	l.has("box", docs)
	needs := start
	needs.Needs = []string{"mcp:docs"}
	out, err := l.boss("desk", needs)
	if err != nil || !strings.Contains(out, "在「box」上") {
		t.Fatalf("%q %v", out, err)
	}
	got := l.children("box", "desk")
	if len(got) != 1 || got[0].ParentRole != protocol.RoleBoss || got[0].Workdir != l.devs["box"].app {
		t.Fatalf("on box: %+v", got)
	}
	// Its result comes back and says from where; the board of box shows it.
	eventuallyTrue(t, "desk hears of it", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
	if said := l.told("desk"); !strings.Contains(said, "在「box」上）这一轮做完了") {
		t.Errorf("told %s", said)
	}
	if list, err := l.devs["box"].m.Todos(context.Background(), "", 5); err != nil || len(list.Todos) != 1 || list.Todos[0].Title != "首页更清楚" || list.Todos[0].AddedBy.DeviceID != "d_desk" {
		t.Errorf("the board of box: %+v %v", list, err)
	}

	// None has it: every device says why.
	needs.Needs = []string{"command:xcodebuild"}
	l.set(l.off, "rack", true)
	_, err = l.boss("desk", needs)
	refused(t, "nobody can", err, "没有设备能做这件事")
	for _, want := range []string{"这台设备：没有 command:xcodebuild", "「box」没有 command:xcodebuild", "「rack」离线"} {
		refused(t, "nobody can", err, want)
	}
}

func TestWorkGoesToWhoeverHasLeastToDo(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	l.has("box", docs)
	l.has("rack", docs)
	b := l.devs["box"]
	b.workdir = b.blog
	b.create(t, protocol.PermissionAuto, "[[slow 20000]]")
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}); err != nil || !strings.Contains(out, "在「rack」上") {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Device: "Box"}); err != nil || !strings.Contains(out, "在「box」上") {
		t.Fatalf("a device by name: %q %v", out, err)
	}
	_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Device: "nas"})
	refused(t, "no such device", err, "没有这台设备")
}

func TestOtherDevicesKeepToTheirRules(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	start := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}
	l.limit("d_desk")
	_, err := l.boss("desk", start)
	refused(t, "a device the work is not for", err, "「box」不能做「小北」的事")
	if len(l.calls) != 0 {
		t.Errorf("it was called all the same: %v", l.calls)
	}

	// Box knows better than what desk says: the rule there keeps desk out.
	ctx := context.Background()
	if _, err := l.devs["box"].m.UpdateCategory(ctx, "work", protocol.CategoryChange{Devices: &[]string{"d_box"}}); err != nil {
		t.Fatal(err)
	}
	said := protocol.HubCaller{TaskID: "t_x", Title: "x", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAll, Role: protocol.RoleBoss, CategoryID: "work"}
	call := protocol.HubCall{ID: "1", Caller: said, Place: &protocol.HubPlace{Repo: "code.example.com/team/app"}, Request: protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x"}}
	_, err = l.devs["box"].m.HubCall(ctx, "d_desk", call)
	refused(t, "a caller its rule keeps out", err, "不能接触「小北」的事")
	call.Caller.CategoryID, call.ID = "work", "3"
	if _, err := l.devs["box"].m.UpdateCategory(ctx, "work", protocol.CategoryChange{Devices: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	if ans, err := l.devs["box"].m.HubCall(ctx, "d_desk", call); err != nil {
		t.Fatal(err)
	} else if x, _ := l.devs["box"].m.Task(ctx, ans.TaskID); x.PermissionMode != protocol.PermissionAuto {
		t.Errorf("another device had it do everything without asking: %s", x.PermissionMode)
	}
	call.Caller.CategoryID = "personal"
	call.ID = "2"
	_, err = l.devs["box"].m.HubCall(ctx, "d_desk", call)
	refused(t, "work called personal", err, "没把它归给同一个总管")
	call.Caller.CategoryID = "c_000000000000"
	_, err = l.devs["box"].m.HubCall(ctx, "d_desk", call)
	refused(t, "a category it has not heard of", err, "还没有核对好")

	// Nor can a personal task there be read from work.
	l.limit()
	b := l.devs["box"]
	private := b.in(t, b.blog, "写博客")
	work := b.in(t, b.app, "改首页")
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: private.ID})
	refused(t, "reading what is personal", err, "没有找到")
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: work.ID}); err != nil || !strings.Contains(out, "改首页") {
		t.Errorf("reading work: %q %v", out, err)
	}
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubList})
	if err != nil || !strings.Contains(out, "# 「box」") || !strings.Contains(out, work.ID) || strings.Contains(out, private.ID) {
		t.Errorf("list: %q %v", out, err)
	}
}

// workerMode sets what the boss's tasks may do as one device knows it.
func (l *lan) workerMode(n string, mode protocol.PermissionMode) {
	l.t.Helper()
	if _, err := l.devs[n].m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &mode}}); err != nil {
		l.t.Fatal(err)
	}
}

func TestWorkElsewhereMayDoWhatTheUserSet(t *testing.T) {
	const all, auto, ask = protocol.PermissionAll, protocol.PermissionAuto, protocol.PermissionAsk
	l := one(t, "desk", "box")
	l.has("box", docs)
	// The boss is woken by each result, and finds its conversation in the home of its own device.
	t.Setenv("HOME", l.devs["desk"].opt.DataDir)
	start := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}
	l.workerMode("desk", all)
	l.agree("desk", "box")
	seen := map[string]bool{}
	for _, c := range []struct{ desk, box, want protocol.PermissionMode }{
		{all, all, all},
		// They have not told each other yet: the stricter counts, whichever it is.
		{all, auto, auto},
		{all, ask, ask},
		{auto, ask, ask},
		{auto, all, auto},
	} {
		l.workerMode("desk", c.desk)
		l.workerMode("box", c.box)
		out, err := l.boss("desk", start)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range l.children("box", "desk") {
			if seen[x.ID] {
				continue
			}
			seen[x.ID] = true
			if x.PermissionMode != c.want {
				t.Errorf("desk says %s, box %s: it got %s", c.desk, c.box, x.PermissionMode)
			}
			l.devs["box"].wait(t, x.ID, protocol.TaskIdle)
		}
		eventuallyTrue(t, "the boss hears of it", func() bool { return strings.Count(l.told("desk"), "d_box done") == len(seen) })
		l.devs["desk"].wait(t, l.devs["desk"].boss.ID, protocol.TaskIdle)
		if told := strings.Contains(out, "比这里设的严"); told != (c.want != c.desk) {
			t.Errorf("desk says %s, box %s: the boss reads %q", c.desk, c.box, out)
		}
	}
	if len(seen) != 5 {
		t.Errorf("%d tasks", len(seen))
	}
}

// The setting goes for work here as before, and work for a device with an older Rift gets there, with no more than auto.
func TestTheSettingHereAndOnAnOlderRift(t *testing.T) {
	l := one(t, "desk", "box")
	l.has("box", docs)
	l.workerMode("desk", protocol.PermissionAll)
	l.agree("desk", "box")
	l.set(l.capped, "box", true)
	start := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app"}
	for on, want := range map[string]protocol.PermissionMode{"desk": protocol.PermissionAll, "box": protocol.PermissionAuto} {
		start.Device = on
		if out, err := l.boss("desk", start); err != nil {
			t.Fatalf("%s: %q %v", on, out, err)
		}
		if got := l.children(on, "desk"); len(got) != 1 || got[0].PermissionMode != want {
			t.Errorf("on %s: %+v", on, got)
		}
	}
}

// A device that has not heard of the boss over there does not take its word for it, whatever its own boss may do.
func TestABossNotHeardOfAllowsNothing(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	l.workerMode("desk", protocol.PermissionAll)
	l.workerMode("box", protocol.PermissionAll)
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}})
	if err != nil || !strings.Contains(out, "比这里设的严") {
		t.Fatalf("%q %v", out, err)
	}
	if got := l.children("box", "desk"); len(got) != 1 || got[0].PermissionMode != protocol.PermissionAuto {
		t.Fatalf("%+v", got)
	}
}

// Only what the boss gives away goes by its setting: what the user allowed one task here is not for another device.
func TestAllowedHereIsNotAllowedThere(t *testing.T) {
	l := one(t, "desk", "box")
	l.has("box", docs)
	l.workerMode("desk", protocol.PermissionAll)
	l.agree("desk", "box")
	d := l.devs["desk"]
	d.workdir = d.app
	own := d.create(t, protocol.PermissionAll, "我自己的事")
	d.wait(t, own.ID, protocol.TaskIdle)
	if out, err := d.call(own.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "帮个忙", Needs: []string{"mcp:docs"}}); err != nil || strings.Contains(out, "比这里设的严") {
		t.Fatalf("%q %v", out, err)
	}
	all, err := l.devs["box"].m.Tasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == own.ID })
	if i < 0 || all[i].PermissionMode != protocol.PermissionAuto {
		t.Fatalf("%d of %+v", i, all)
	}
}

// Whoever calls itself the boss without being it, as far as this device knows, does not get what the user allowed the boss.
func TestOnlyTheBossMayAllowEverything(t *testing.T) {
	l := one(t, "desk", "box")
	l.workerMode("desk", protocol.PermissionAll)
	l.agree("desk", "box")
	box, boss := l.devs["box"].m, l.devs["desk"].boss.ID
	for i, c := range []struct {
		device, task string
		role         protocol.TaskRole
		want         protocol.PermissionMode
	}{
		{"d_desk", boss, protocol.RoleBoss, protocol.PermissionAll},
		{"d_desk", "t_beside", protocol.RoleBossChat, protocol.PermissionAll},
		{"d_desk", "t_x", protocol.RoleBoss, protocol.PermissionAuto},
		{"d_desk", boss, "", protocol.PermissionAuto},
		{"d_rack", boss, protocol.RoleBoss, protocol.PermissionAuto},
		{"d_rack", "t_beside", protocol.RoleBossChat, protocol.PermissionAuto},
	} {
		ans, err := box.HubCall(context.Background(), c.device, protocol.HubCall{ID: fmt.Sprint("c", i),
			Caller:  protocol.HubCaller{TaskID: c.task, Title: "x", Role: c.role, CategoryID: "work", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAll},
			Place:   &protocol.HubPlace{Repo: "code.example.com/team/app"},
			Request: protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x"}})
		if err != nil {
			t.Fatal(err)
		}
		if x, err := box.Task(context.Background(), ans.TaskID); err != nil || x.PermissionMode != c.want {
			t.Errorf("%s of %s as %q: %s %v", c.task, c.device, c.role, x.PermissionMode, err)
		}
	}
}

func TestResultsWaitForTheOtherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	ctx := context.Background()
	l.set(l.deaf, "desk", true)
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	id := l.children("box", "desk")[0].ID
	l.devs["box"].wait(t, id, protocol.TaskIdle)
	time.Sleep(300 * time.Millisecond)
	if said := l.told("desk"); said != "" {
		t.Fatalf("desk was told while it was off: %s", said)
	}
	// Box starts anew before desk is back.
	l.restart("box")
	l.set(l.deaf, "desk", false)
	l.devs["box"].m.Seen(ctx)
	eventuallyTrue(t, "desk hears of it", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
	if out, err := l.devs["box"].opt.Store.Out(ctx, time.Hour); err != nil || len(out) != 0 {
		t.Errorf("still to be sent: %v %v", out, err)
	}
	// The same word twice is told once.
	r := protocol.HubReport{ID: "r_again", ParentTaskID: l.devs["desk"].boss.ID, From: protocol.MessageFrom{TaskID: id, Title: "x", Kind: protocol.MessageDone}, Text: "ONLY-ONCE"}
	for range 2 {
		if err := l.devs["desk"].m.TakeReport(ctx, "d_box", r); err != nil {
			t.Fatal(err)
		}
	}
	eventuallyTrue(t, "desk hears of it", func() bool { return strings.Contains(l.told("desk"), "ONLY-ONCE") })
	time.Sleep(200 * time.Millisecond)
	if n := strings.Count(l.told("desk"), "ONLY-ONCE"); n != 1 {
		t.Errorf("told %d times", n)
	}
	// Whoever is boss now hears of it, not the one that was.
	l.devs["desk"].wait(t, l.devs["desk"].boss.ID, protocol.TaskIdle)
	next, err := l.devs["desk"].m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := l.devs["desk"].call(next.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: "再改改"}); err == nil {
		t.Errorf("a boss that has not begun has no tools: %s", out)
	}
	l.devs["desk"].send(t, next.ID, "你好")
	l.devs["desk"].wait(t, next.ID, protocol.TaskIdle)
	if out, err := l.devs["desk"].call(next.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: "再改改"}); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	l.devs["desk"].boss = next
	eventuallyTrue(t, "the new boss hears of it", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
}

func TestACallCutOffIsNotDoneTwice(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	l.lose = 1
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatalf("%q %v", out, err)
	}
	if n := len(l.children("box", "desk")); n != 1 {
		t.Fatalf("%d tasks", n)
	}
	// Cut off for good, the result finds its way all the same.
	l.lose = 2
	_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "LOST-ANSWER", Project: "app", Needs: []string{"mcp:docs"}})
	refused(t, "no answer", err, "不确定派成了没有")
	eventuallyTrue(t, "desk hears of both", func() bool { return strings.Count(l.told("desk"), "）这一轮做完了") == 2 })
}

// A connection that breaks is given up within a minute, with what was asked over it (decision 0244): the task over there
// must not read the same twice, and the boss must not be told that it can simply write again.
func TestAMessageCutOffArrivesOnce(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[slow 20000]]", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	box, id := l.devs["box"], l.children("box", "desk")[0].ID
	box.waitStreaming(t, id)
	say := func(text string, steer bool, lost int) (string, error) {
		l.mu.Lock()
		l.lose = lost
		l.mu.Unlock()
		return l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text, Steer: steer, Apart: true})
	}
	out, err := say("插一句", true, 1)
	if err != nil {
		t.Fatal(err)
	}
	mentions(t, out, "已经插话")
	if got := box.got(t, id); !slices.Equal(got, []string{"插一句"}) {
		t.Errorf("given %q", got)
	}
	if out, err = say("排一句", false, 1); err != nil {
		t.Fatal(err)
	}
	mentions(t, out, "已经排队")
	waitsAre(t, box.hubEnv, id, "排一句")
	_, err = say("断了", false, 2)
	refused(t, "no answer", err, "不确定送到了没有")
	waitsAre(t, box.hubEnv, id, "排一句", "断了")
	out, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: id})
	if err != nil {
		t.Fatal(err)
	}
	mentions(t, out, "还有 2 条消息排着")
}

func TestWhoIsGivenWorkGivesNoneAway(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	b, d := l.devs["box"], l.devs["desk"]
	// From a boss to a task on another device, and from that to its helper; no further.
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	child := l.children("box", "desk")[0]
	b.wait(t, child.ID, protocol.TaskIdle)
	if _, err := b.call(child.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "帮个忙"}); err != nil {
		t.Errorf("a task of a boss may have helpers: %v", err)
	}
	helper := d.in(t, d.app, "我自己的事")
	if _, err := d.call(helper.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "帮个忙", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	all, _ := b.m.Tasks(context.Background())
	i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == helper.ID })
	b.wait(t, all[i].ID, protocol.TaskIdle)
	if _, err := b.call(all[i].ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "再帮个忙"}); err == nil {
		t.Error("a helper gave work away")
	}
	// It may write back to whoever gave it the work without asking the user.
	x, _ := b.m.get(all[i].ID)
	x.mu.Lock()
	o := b.m.decideHub(x, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: helper.ID, Text: "问一下"})
	stop := b.m.decideHub(x, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: helper.ID})
	x.mu.Unlock()
	if o != policy.Allow || stop != policy.Ask {
		t.Errorf("message %v, stop %v", o, stop)
	}
	if out, err := b.call(all[i].ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: helper.ID, Text: "WHICH-ONE"}); err != nil {
		t.Errorf("%s %v", out, err)
	}
	evs, _ := d.opt.Store.Talk(context.Background(), helper.ID)
	if !slices.ContainsFunc(evs, func(e protocol.Event) bool { return strings.Contains(e.Text, "WHICH-ONE") }) {
		q, _ := d.opt.Store.Queue(context.Background(), helper.ID)
		if !slices.ContainsFunc(q, func(e protocol.QueuedMessage) bool { return strings.Contains(e.Text, "WHICH-ONE") }) {
			t.Error("the message did not arrive")
		}
	}
}

func TestStopAskAndTheBoardReachOtherDevices(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	d, b := l.devs["desk"], l.devs["box"]
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[slow 30000]]", Title: "查清楚", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	child := l.children("box", "desk")[0]
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: child.ID}); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	b.wait(t, child.ID, protocol.TaskInterrupted)
	b.send(t, child.ID, "接着做")
	b.wait(t, child.ID, protocol.TaskIdle)
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubAsk, TaskID: child.ID, Text: "为什么？"}); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "its answer shows here", func() bool {
		evs, _ := d.opt.Store.Events(context.Background(), d.boss.ID, 0, 0)
		return slices.ContainsFunc(evs, func(e protocol.Event) bool { return e.Type == protocol.EventAnswer && e.From[0].DeviceID == "d_box" })
	})
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodos})
	if err != nil || !strings.Contains(out, "查清楚") {
		t.Fatalf("%s %v", out, err)
	}
	list, _ := b.m.Todos(context.Background(), "", 5)
	id := list.Todos[0].ID
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{Ready: ptr("打开首页看看")}}); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	if x, _ := b.opt.Store.Todo(context.Background(), id); x.Ready != "打开首页看看" {
		t.Errorf("%+v", x)
	}
	// Something on the board here that has to be done there is looked after there from then on.
	mine, err := d.m.AddTodo(context.Background(), protocol.TodoChange{Title: ptr("整理说明"), Project: ptr(d.app)})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做这件事", TodoID: mine.ID, Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := d.opt.Store.Todo(context.Background(), mine.ID); err == nil {
		t.Error("it is still on the board here")
	}
	list, _ = b.m.Todos(context.Background(), "", 5)
	if !slices.ContainsFunc(list.Todos, func(x protocol.Todo) bool { return x.Title == "整理说明" }) {
		t.Errorf("it is not on the board there: %+v", list.Todos)
	}
}

func TestADeviceThatLeft(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	// The boss begins anew once there is no other device.
	t.Setenv("HOME", l.devs["desk"].opt.DataDir)
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[slow 30000]]", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	l.set(l.gone, "box", true)
	l.devs["desk"].m.Seen(context.Background())
	eventuallyTrue(t, "desk hears that it is gone", func() bool { return strings.Contains(l.told("desk"), "d_box gone") })
	l.set(l.gone, "box", false)
	l.set(l.old, "box", true)
	_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查", Project: "app", Needs: []string{"mcp:docs"}})
	refused(t, "an older Rift", err, "「box」需要更新 Rift")
}

func TestCopyingIsAlwaysAsked(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs, protocol.DeviceTool{Kind: protocol.ToolSkill, Name: "claude-own"})
	var got []string
	d := l.devs["desk"]
	d.opt.CopyExtension = func(_ context.Context, device, id string) (string, error) {
		got = append(got, device+" "+id)
		return "docs", nil
	}
	l.restart("desk")
	req := protocol.AgentHubRequest{Action: protocol.HubCopy, Extension: "mcp:docs", Device: "desk", Text: "要查文档"}
	x, _ := d.m.get(d.boss.ID)
	x.mu.Lock()
	x.t.PermissionMode = protocol.PermissionAll
	x.mu.Unlock()
	_, err := l.boss("desk", req)
	refused(t, "without a yes", err, "先经用户批准")
	yes := func(r protocol.AgentHubRequest) {
		x.mu.Lock()
		defer x.mu.Unlock()
		l.devs["desk"].m.approveHub(x, "mcp__rift__copy_extension", map[string]any{"extension": r.Extension, "device": r.Device, "text": r.Text})
	}
	yes(req)
	other := req
	other.Device = "box"
	_, err = l.boss("desk", other)
	refused(t, "a yes for another device", err, "先经用户批准")
	if out, err := l.boss("desk", req); err != nil || !strings.Contains(out, "已把 docs 复制到「desk」") || !slices.Equal(got, []string{"d_box x_1"}) {
		t.Fatalf("%s %v %v", out, err, got)
	}
	_, err = l.boss("desk", req)
	refused(t, "one yes used twice", err, "先经用户批准")
	req.Extension = "skill:claude-own"
	yes(req)
	_, err = l.boss("desk", req)
	refused(t, "what is not in the library", err, "只有 Rift 库里的能复制")

	// What is only for work does not go to a device work is not for.
	for _, b := range l.devs {
		if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Extensions: &[]string{"mcp:docs"}, Devices: &[]string{"d_box", "d_desk"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.devs["box"].m.MayCopy(protocol.ExtensionMCP, "docs", "d_rack"); err == nil {
		t.Error("it may go anywhere")
	}
	p := d.in(t, d.blog, "写博客")
	if out, err := d.call(p.ID, protocol.AgentHubRequest{Action: protocol.HubDevices, Query: "docs"}); err != nil || strings.Contains(out, "mcp:docs") {
		t.Errorf("personal sees it: %s %v", out, err)
	}
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubDevices, Query: "docs"}); err != nil || !strings.Contains(out, "- mcp:docs") {
		t.Errorf("work does not: %s %v", out, err)
	}
}

func TestWhatADeviceLacks(t *testing.T) {
	b := newBossed(t)
	b.opt.Tools = func(context.Context) protocol.DeviceTools {
		return protocol.DeviceTools{Tools: []protocol.DeviceTool{{Kind: protocol.ToolMCP, Name: "docs", Off: true}, {Kind: protocol.ToolSkill, Name: "release-check", Agents: []protocol.AgentKind{protocol.AgentAntigravity}},
			{Kind: protocol.ToolOther, Name: "公司内网"}}}
	}
	b.m.Close()
	b.m = b.newManager(t)
	for need, want := range map[string]string{
		"other:公司内网": "", "mcp:docs": "没打开", "skill:release-check": "用不了", "skill:release": "相近的有 skill:release-check", "公司": "相近的有 other:公司内网", "command:docker": "没有 command:docker",
	} {
		if got := b.m.lacks(context.Background(), "work", protocol.AgentClaudeCode, []string{need}); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", need, got, want)
		}
	}
}

// A result that comes up while another is on its way goes right after it, not when the devices next see each other.
func TestResultsDoNotMissTheirTurn(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	slow := make(chan struct{})
	l.slow, l.begun = slow, make(chan struct{})
	start := func() {
		t.Helper()
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
			t.Fatal(err)
		}
	}
	start()
	<-l.begun
	start()
	eventuallyTrue(t, "the second result is there, too", func() bool {
		out, err := l.devs["box"].opt.Store.Out(context.Background(), time.Hour)
		return err == nil && len(out) == 2
	})
	time.Sleep(100 * time.Millisecond)
	close(slow)
	eventuallyTrue(t, "desk hears of both", func() bool { return strings.Count(l.told("desk"), "）这一轮做完了") == 2 })
}
