package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/policy"
	"rift/internal/protocol"
	"rift/internal/store"
	reg "rift/internal/works"
)

// working is a boss with two repositories, app and api, and two plain folders, photos and design.
type working struct {
	*bossed
	api, photos, design string
}

func worksFile(o Options) string { return filepath.Join(o.DataDir, "works.json") }

func openWorks(t *testing.T, o *Options) {
	t.Helper()
	o.Works = reg.Open(worksFile(*o))
}

func newWorking(t *testing.T, hands int, change ...func(*Options)) *working {
	t.Helper()
	b := newLine(t, hands, append([]func(*Options){func(o *Options) {
		o.WorktreeRoot = filepath.Join(o.DataDir, "Rift", "worktrees")
		openWorks(t, o)
		o.WakeGrace = 300 * time.Millisecond
	}}, change...)...)
	w := &working{bossed: b}
	gitRepo(t, b.app)
	projects := []string{b.app}
	for name, to := range map[string]*string{"api": &w.api, "photos": &w.photos, "design": &w.design} {
		dir := filepath.Join(filepath.Dir(b.workdir), name)
		if name == "api" {
			gitRepo(t, dir)
		} else {
			mkdir(t, dir)
			writeFile(t, filepath.Join(dir, "one.txt"), name+"\n")
		}
		if _, err := b.wd.Add(dir); err != nil {
			t.Fatal(err)
		}
		pr, _ := b.wd.ProjectFor(dir)
		*to = pr.Path
		projects = append(projects, pr.Path)
	}
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Projects: &projects}); err != nil {
		t.Fatal(err)
	}
	return w
}

// again is riftd starting anew.
func (w *working) again(t *testing.T) {
	t.Helper()
	w.againWith(t, func() {})
}

// againWith does something while riftd is away.
func (w *working) againWith(t *testing.T, do func()) {
	t.Helper()
	w.m.Close()
	do()
	openWorks(t, &w.opt)
	w.m = w.newManager(t)
	// Only with its agent there has it any tools.
	w.send(t, w.boss.ID, "你好")
	eventuallyTrue(t, "the boss is there", func() bool {
		x := w.task(t, w.boss.ID)
		return x.Status == protocol.TaskIdle && x.CutOff == nil
	})
}

func putIn(how protocol.WorkHow, projects ...string) []protocol.WorkAskPlace {
	var out []protocol.WorkAskPlace
	for _, p := range projects {
		out = append(out, protocol.WorkAskPlace{Project: p, How: how})
	}
	return out
}

func (w *working) tryMake(title string, places ...protocol.WorkAskPlace) (string, error) {
	return w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMakeWork, Work: &protocol.WorkAsk{Title: title, Goal: "会员页能买一年", Places: places}})
}

func (w *working) make(t *testing.T, title string, places ...protocol.WorkAskPlace) protocol.Work {
	t.Helper()
	out, err := w.tryMake(title, places...)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range w.works(t) {
		if strings.Contains(out, x.ID) {
			return x
		}
	}
	t.Fatalf("no such work: %s", out)
	return protocol.Work{}
}

func (w *working) works(t *testing.T) []protocol.Work {
	t.Helper()
	list, err := w.m.Works(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	return list.Works
}

func (w *working) work(t *testing.T, id string) protocol.Work {
	t.Helper()
	x, err := w.m.Work(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// into has the boss give work away in a work and returns the task.
func (w *working) into(t *testing.T, work, change, title, text string, more ...func(*protocol.AgentHubRequest)) protocol.Task {
	t.Helper()
	req := protocol.AgentHubRequest{Action: protocol.HubStartInWork, Title: title, Text: text, Work: &protocol.WorkAsk{ID: work, Change: change}}
	for _, f := range more {
		f(&req)
	}
	said := w.must(t, w.boss.ID, req)
	got := handed.FindStringSubmatch(said)
	if got == nil {
		t.Fatalf("not begun: %s", said)
	}
	x, err := w.m.Task(context.Background(), got[1])
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func (w *working) task(t *testing.T, id string) protocol.Task {
	t.Helper()
	x, err := w.m.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func (w *working) waits(t *testing.T, id, for_ string) {
	t.Helper()
	eventuallyTrue(t, id+" waits for "+for_, func() bool {
		x := w.task(t, id)
		return x.WaitsFor != nil && x.WaitsFor.TaskID == for_ && x.Status != protocol.TaskRunning
	})
}

func (w *working) runs(t *testing.T, id string) {
	t.Helper()
	eventuallyTrue(t, id+" begins", func() bool { return w.task(t, id).Status == protocol.TaskRunning })
}

func (w *working) halt(t *testing.T, id string) {
	t.Helper()
	w.waitStreaming(t, id)
	if err := w.m.Interrupt(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, id+" stops", func() bool { return !active(&task{t: w.task(t, id)}) })
}

// stopAsking is halt for one that waits for the user.
func (w *working) stopAsking(t *testing.T, id string) {
	t.Helper()
	if err := w.m.Interrupt(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, id+" stops", func() bool { return !active(&task{t: w.task(t, id)}) })
}

func (w *working) firstWords(t *testing.T, id string) string {
	t.Helper()
	for _, ev := range w.events(t, id) {
		if ev.Type == protocol.EventUserMessage {
			return ev.Text
		}
	}
	return ""
}

// tree is every file below dir with what it holds and when it was written.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		out[p] = readFile(t, p) + fi.ModTime().String()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func commitIn(t *testing.T, dir, name string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, name), name+"\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", name)
}

func TestAWorkIsMade(t *testing.T) {
	w := newWorking(t, 4)
	x := w.make(t, "yearly 会员能买年付", append(putIn(protocol.WorkCopy, "app", "api"), append(putIn(protocol.WorkLook, "design"), putIn(protocol.WorkDirect, "photos")...)...)...)
	if x.Title != "yearly 会员能买年付" || x.CategoryID != "work" || x.Record.Goal != "会员页能买一年" || len(x.Places) != 4 || x.Stand.Column != protocol.WorkEmpty || len(x.Record.Order) != 2 {
		t.Fatalf("%+v", x)
	}
	if !strings.HasPrefix(filepath.Base(x.Root), "yearly-") {
		t.Errorf("its folder is %s", x.Root)
	}
	for _, p := range x.Places {
		fi, err := os.Lstat(p.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if p.How != protocol.WorkCopy {
			if to, err := os.Readlink(p.Dir); err != nil || to != p.Project {
				t.Errorf("%s leads to %s: %v", p.Dir, to, err)
			}
			continue
		}
		if !fi.IsDir() || gitIn(t, p.Dir, "branch", "--show-current") != p.Branch || !strings.HasPrefix(p.Branch, "work/") || readFile(t, filepath.Join(p.Dir, "kept.txt")) != "原样\n" {
			t.Errorf("%+v", p)
		}
	}
	talk := w.task(t, x.Talk.TaskID)
	if talk.ID == w.boss.ID || talk.Role != protocol.RoleBossChat || talk.Title != x.Title || talk.Work == nil || !talk.Work.Talk || talk.Work.ID != x.ID {
		t.Errorf("its conversation is %+v %+v", talk, talk.Work)
	}
	for _, id := range []string{w.boss.ID, talk.ID} {
		if evs := find(w.events(t, id), protocol.EventWork); len(evs) != 1 || evs[0].Work == nil || evs[0].Work.ID != x.ID || evs[0].Work.Did != protocol.WorkMade || evs[0].Work.TalkID != talk.ID {
			t.Errorf("%s says %+v", id, evs)
		}
	}
	// What was made is still there, and the same, when riftd is.
	w.again(t)
	if y := w.work(t, x.ID); y.Root != x.Root || len(y.Places) != 4 || y.Version != x.Version {
		t.Errorf("after a start: %+v", y)
	}
}

func TestOnlyTheUsersWordMakesAWork(t *testing.T) {
	w := newWorking(t, 4)
	w.lockBoss(t, func(x *task) { x.byOthers = true })
	if out, err := w.tryMake("会员", putIn(protocol.WorkCopy, "app")...); !isUserError(err) || !strings.Contains(err.Error(), "不是用户说的话引起的") {
		t.Fatalf("%q %v", out, err)
	}
	if len(w.works(t)) != 0 || !missing(filepath.Join(w.opt.WorktreeRoot, worksDir)) {
		t.Error("it was made all the same")
	}
	// Nor does a task that is no boss.
	w.lockBoss(t, func(x *task) { x.byOthers = false })
	child := w.in(t, w.app, "看看")
	if _, err := w.call(child.ID, protocol.AgentHubRequest{Action: protocol.HubMakeWork, Work: &protocol.WorkAsk{Title: "x", Places: putIn(protocol.WorkCopy, "app")}}); err == nil {
		t.Error("a task made a work")
	}
}

func TestAWorkIsMadeWholeOrNotAtAll(t *testing.T) {
	w := newWorking(t, 4)
	// A branch called work leaves no room for one called work/1234, which shows only once it is made.
	gitIn(t, w.api, "branch", "work")
	before := len(mustTasks(t, w.m))
	for what, places := range map[string][]protocol.WorkAskPlace{
		"the second cannot be made":   append(putIn(protocol.WorkLook, "design"), putIn(protocol.WorkCopy, "app", "api")...),
		"a repository changed right":  append(putIn(protocol.WorkCopy, "app"), putIn(protocol.WorkDirect, "api")...),
		"a folder that cannot branch": append(putIn(protocol.WorkCopy, "app"), putIn(protocol.WorkCopy, "photos")...),
		"the same twice":              putIn(protocol.WorkCopy, "app", "app"),
		"no such project":             putIn(protocol.WorkCopy, "app", "nowhere"),
		"no way to put it in":         append(putIn(protocol.WorkCopy, "app"), protocol.WorkAskPlace{Project: "design", How: "move"}),
		"of another boss":             append(putIn(protocol.WorkCopy, "app"), putIn(protocol.WorkLook, "blog")...),
	} {
		if out, err := w.tryMake("会员", places...); err == nil {
			t.Errorf("%s: %s", what, out)
		}
	}
	if got := w.works(t); len(got) != 0 {
		t.Errorf("left: %+v", got)
	}
	if left, _ := os.ReadDir(filepath.Join(w.opt.WorktreeRoot, worksDir)); len(left) != 0 {
		t.Errorf("folders are left: %v", left)
	}
	if got := gitIn(t, w.app, "branch", "--list", "work/*") + gitIn(t, w.app, "worktree", "list", "--porcelain"); strings.Contains(got, "work/") {
		t.Errorf("git has it still: %s", got)
	}
	if now := len(mustTasks(t, w.m)); now != before {
		t.Errorf("%d tasks, before %d", now, before)
	}
}

// What another work has, or left behind, is not used again.
func TestAWorkIsNotNamedAsAnotherWas(t *testing.T) {
	w := newWorking(t, 8)
	p := workPlan{title: "yearly", places: []placePlan{{dir: w.app, how: protocol.WorkCopy}, {dir: w.design, how: protocol.WorkLook}}}
	mkdir(t, filepath.Join(w.m.worktreeRoot(), worksDir, "yearly-aaaa"))
	gitIn(t, w.app, "branch", "work/bbbb")
	tags := []string{"aaaa", "bbbb", "cccc", "dddd"}
	draw := func() string {
		tag := tags[0]
		tags = tags[1:]
		return tag
	}
	if got := w.m.freeTag(context.Background(), p, draw); got != "cccc" {
		t.Errorf("it is %s", got)
	}
}

func TestTheUserIsToldFirstWhenThereIsLittleSpace(t *testing.T) {
	left := uint64(3 << 30)
	w := newWorking(t, 4, func(o *Options) { o.FreeSpace = func(string) (uint64, error) { return left, nil } })
	writeFile(t, filepath.Join(w.app, "big.bin"), strings.Repeat("x", 3<<20))
	out, err := w.tryMake("会员", putIn(protocol.WorkCopy, "app")...)
	if !isUserError(err) || !strings.Contains(err.Error(), "只剩 3") || !strings.Contains(err.Error(), "大概要 3") || !strings.Contains(err.Error(), "anyway") || len(w.works(t)) != 0 {
		t.Fatalf("%q %v", out, err)
	}
	// What is only looked at takes none.
	w.make(t, "看看", putIn(protocol.WorkLook, "design")...)
	if _, err := w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMakeWork, Work: &protocol.WorkAsk{Title: "会员", Anyway: true, Places: putIn(protocol.WorkCopy, "app")}}); err != nil {
		t.Error(err)
	}
	left = lowSpace
	w.make(t, "够用", putIn(protocol.WorkCopy, "app")...)
}

func mustTasks(t *testing.T, m *Manager) []protocol.Task {
	t.Helper()
	all, err := m.Tasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestOneAtATimeChangesAPlace(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员能买年付", putIn(protocol.WorkCopy, "app", "api")...)
	one := w.into(t, x.ID, "app", "加上年付", goesOn)
	two := w.into(t, x.ID, "app", "账单页", goesOn+" 账单")
	other := w.into(t, x.ID, "api", "下单", goesOn)
	w.runs(t, one.ID)
	w.runs(t, other.ID)
	w.waits(t, two.ID, one.ID)
	// Each works in the one folder of its project, and is the boss's as any other.
	if one.Workdir != x.Places[0].Dir || two.Workdir != one.Workdir || one.WorktreeOf != w.app || one.Branch != x.Places[0].Branch || one.ParentTaskID != x.Talk.TaskID {
		t.Errorf("%+v", one)
	}
	if got := w.task(t, one.ID); got.Holds == nil || got.Holds.Waiting != 1 || got.Holds.Halfway || got.Holds.Place != "app" || got.Work == nil || got.Work.ID != x.ID || !slices.Equal(got.Work.Names, []string{"app"}) {
		t.Errorf("%+v %+v", got.Holds, got.Work)
	}
	v := w.work(t, x.ID)
	if v.Stand.Column != protocol.WorkNow || v.Stand.Doing != 2 || v.Stand.Waiting != 1 || v.Places[0].TaskID != one.ID {
		t.Errorf("%+v %+v", v.Stand, v.Places[0])
	}
	todo := w.at(t, v.Tasks[1].TodoID)
	if todo.Shows != protocol.ColumnNext || todo.WaitsFor == nil || todo.WaitsFor.TaskID != one.ID || todo.Work == nil || todo.Work.ID != x.ID || todo.Wait != "" {
		t.Errorf("%+v", todo)
	}
	still(t, "both change it", func() bool { return w.task(t, two.ID).Status == protocol.TaskIdle })
	w.halt(t, one.ID)
	w.runs(t, two.ID)
	if got := w.task(t, two.ID); got.WaitsFor != nil || got.Holds == nil {
		t.Errorf("%+v", got)
	}
	if said := w.firstWords(t, two.ID); !strings.Contains(said, "账单") || !strings.Contains(said, "会员能买年付") || !strings.Contains(said, "会员页能买一年") {
		t.Errorf("it was told %q", said)
	}
	if got := w.task(t, other.ID); got.Status != protocol.TaskRunning {
		t.Error("the one in the other project stopped")
	}
}

// What the user, another task or "go on" wants of a task at rest waits as well, and nothing of it is an error.
func TestWhateverBeginsWaitsForThePlace(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员能买年付", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	two := w.into(t, x.ID, "app", "二", goesOn)
	w.runs(t, two.ID)

	msgN++
	got, err := w.m.Send(ctx, one.ID, protocol.SendMessageRequest{Text: "顺便改标题", ClientMsgID: fmt.Sprint("m", msgN)})
	if err != nil || got.Queued == nil {
		t.Fatalf("%+v %v", got, err)
	}
	w.waits(t, one.ID, two.ID)
	if evs := find(w.events(t, one.ID), protocol.EventQueue); len(evs) == 0 || evs[len(evs)-1].QueuePaused {
		t.Errorf("the queue is held: %+v", evs)
	}
	if out := w.must(t, w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: one.ID, Text: "还有颜色"}); !strings.Contains(out, "已经排队") || !strings.Contains(out, "app") {
		t.Errorf("the boss is told %q", out)
	}
	// Forked off in the same folder, it is none of the work's, and waits all the same.
	evs := w.events(t, one.ID)
	done := find(evs, protocol.EventTurnDone)
	fork, err := w.m.Fork(ctx, Creator{}, one.ID, protocol.ForkTaskRequest{AtSeq: done[0].Seq, ClientMsgID: "fork1"})
	if err != nil {
		t.Fatal(err)
	}
	w.send(t, fork.ID, "从这里另试")
	w.waits(t, fork.ID, two.ID)
	if got := w.task(t, fork.ID); got.Work != nil {
		t.Errorf("a fork counts as the work's: %+v", got.Work)
	}
	// Files are put back without a turn.
	first := find(evs, protocol.EventUserMessage)[0]
	var conflict *ConflictError
	if _, err := w.m.Rewind(ctx, Creator{}, one.ID, protocol.RewindRequest{AtSeq: first.Seq, Code: true}); !errors.As(err, &conflict) || !strings.Contains(err.Error(), "现在不能恢复文件") {
		t.Errorf("put back: %v", err)
	}
	for _, ev := range slices.Concat(w.events(t, one.ID), w.events(t, fork.ID)) {
		if ev.Type == protocol.EventError || ev.Status == protocol.TaskError {
			t.Errorf("an error: %+v", ev)
		}
	}
	still(t, "one began", func() bool {
		return w.task(t, one.ID).Status == protocol.TaskIdle && w.task(t, fork.ID).Status == protocol.TaskIdle
	})
	w.halt(t, two.ID)
	// In the order they came, one after the other.
	eventuallyTrue(t, "both had their turn", func() bool {
		return len(find(w.events(t, one.ID), protocol.EventUserMessage)) == 3 && strings.Contains(fmt.Sprint(w.events(t, fork.ID)), "从这里另试")
	})
	eventuallyTrue(t, "nobody waits", func() bool { return len(w.opt.Works.Waiting()) == 0 })
}

func TestWhatStoppedHalfwayKeepsThePlaceUntilTheUserLetsOthers(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员能买年付", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", goesOn)
	w.waitStreaming(t, one.ID)
	two := w.into(t, x.ID, "app", "二", goesOn)
	w.waits(t, two.ID, one.ID)

	w.again(t)
	cut := w.task(t, one.ID)
	if cut.CutOff == nil || cut.Holds == nil || !cut.Holds.Halfway {
		t.Fatalf("%+v %+v", cut.CutOff, cut.Holds)
	}
	w.waits(t, two.ID, one.ID)
	if got := w.task(t, two.ID); !got.WaitsFor.Halfway {
		t.Errorf("%+v", got.WaitsFor)
	}
	still(t, "the other began although the first is halfway", func() bool { return w.task(t, two.ID).Status == protocol.TaskIdle })

	if _, err := w.m.LetOthers(ctx, one.ID); err != nil {
		t.Fatal(err)
	}
	w.runs(t, two.ID)
	// Going on with the first is refused in words, and begins nothing by itself later.
	got, err := w.m.Continue(ctx, one.ID, cut.CutOff.ID)
	if err != nil || got.CutOff == nil || !strings.Contains(got.CutOff.Failed, "现在不能继续：「二」正在改 app") {
		t.Errorf("%+v %v", got.CutOff, err)
	}
	// It is still so after another start, though the second is the one that is halfway then.
	w.again(t)
	if a, b := w.task(t, one.ID), w.task(t, two.ID); a.Holds != nil || b.Holds == nil || !b.Holds.Halfway {
		t.Errorf("%+v %+v", a.Holds, b.Holds)
	}
	if _, err := w.m.LetOthers(ctx, two.ID); err != nil {
		t.Fatal(err)
	}
	now := w.task(t, one.ID)
	if _, err := w.m.Continue(ctx, one.ID, now.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	w.runs(t, one.ID)
	if w.opt.Works.IsLetGo(one.ID) {
		t.Error("others may still go before it although it is at it again")
	}
}

func TestLettingOthersGoStopsWhoWaitsForTheUser(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员能买年付", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", "[[bash touch a]]")
	w.wait(t, one.ID, protocol.TaskWaiting)
	two := w.into(t, x.ID, "app", "二", goesOn)
	w.waits(t, two.ID, one.ID)
	req := find(w.events(t, one.ID), protocol.EventPermissionRequest)[0]
	if _, err := w.m.LetOthers(ctx, one.ID); err != nil {
		t.Fatal(err)
	}
	w.runs(t, two.ID)
	if _, err := w.m.Respond(ctx, one.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err == nil {
		t.Error("what was asked before can still be allowed")
	}
	still(t, "the first goes on", func() bool { return !active(&task{t: w.task(t, one.ID)}) })
}

// A command in the background may still write there.
func TestWhatRunsBehindKeepsThePlace(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员能买年付", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", "[[longtask bash 60000 bg]]")
	eventuallyTrue(t, "it left something running", func() bool {
		y := w.task(t, one.ID)
		return y.Status == protocol.TaskIdle && y.BackgroundRunning > 0
	})
	two := w.into(t, x.ID, "app", "二", goesOn)
	w.waits(t, two.ID, one.ID)
	still(t, "the second began", func() bool { return w.task(t, two.ID).Status == protocol.TaskIdle })
	if _, err := w.m.LetOthers(context.Background(), one.ID); err != nil {
		t.Fatal(err)
	}
	w.runs(t, two.ID)
	w.lockTask(t, one.ID, func(x *task) {
		if x.sess != nil || x.backgroundRunning() {
			t.Error("its process is still there")
		}
	})
}

// What ends in the background wakes its agent, which says nothing before its model has answered: nobody else begins there
// in between.
func TestAnAgentWokenByWhatItLeftGoesOnFirst(t *testing.T) {
	w := newWorking(t, 8, func(o *Options) { o.WakeGrace = 2 * time.Second })
	x := w.make(t, "会员能买年付", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", "[[longtask bash 60000 bg]]")
	eventuallyTrue(t, "it left something running", func() bool {
		y := w.task(t, one.ID)
		return y.Status == protocol.TaskIdle && y.BackgroundRunning > 0
	})
	two := w.into(t, x.ID, "app", "二", "好")
	w.waits(t, two.ID, one.ID)
	tell := func(evs ...protocol.Event) {
		w.lockTask(t, one.ID, func(x *task) {
			for _, ev := range evs {
				if err := w.m.handle(context.Background(), x, x.sess, ev); err != nil {
					t.Error(err)
				}
			}
		})
	}
	id := ""
	w.lockTask(t, one.ID, func(x *task) {
		for k, s := range x.steps {
			if s.background {
				id = k
			}
		}
	})
	tell(protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: id, StepStatus: protocol.StepCompleted})
	still(t, "the second began before the first was heard", func() bool { return w.firstWords(t, two.ID) == "" })
	tell(protocol.Event{Type: protocol.EventAssistantText, Text: "跑完了"})
	w.runs(t, one.ID)
	tell(protocol.Event{Type: protocol.EventTurnDone, AgentMsgID: "m_1"})
	eventuallyTrue(t, "then the second", func() bool { return w.firstWords(t, two.ID) != "" })
}

// Claude Code can set itself a time to go on at, of which riftd sees nothing before it does.
func TestAnAgentThatGoesOnByItselfIsStopped(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员能买年付", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	two := w.into(t, x.ID, "app", "二", goesOn)
	w.runs(t, two.ID)
	w.lockTask(t, one.ID, func(x *task) {
		if spec := w.m.specOf(x, true); !slices.Contains(spec.DisallowedTools, "ScheduleWakeup") || !slices.Contains(spec.DisallowedTools, "CronCreate") {
			t.Errorf("it may set itself a time: %v", spec.DisallowedTools)
		}
		if err := w.m.handle(context.Background(), x, x.sess, protocol.Event{Type: protocol.EventAssistantText, Text: "到点了，接着做"}); err != nil {
			t.Error(err)
		}
		if active(x) || x.sess != nil {
			t.Error("it goes on next to the other")
		}
	})
	evs := w.events(t, one.ID)
	if last := evs[len(evs)-1]; last.Type != protocol.EventNotice || !strings.Contains(last.Text, "先停下了") || strings.Contains(fmt.Sprint(evs), "到点了") {
		t.Errorf("%+v", last)
	}
	// Elsewhere nothing of this holds.
	free := w.in(t, w.api, "好")
	w.lockTask(t, free.ID, func(x *task) {
		if spec := w.m.specOf(x, true); len(spec.DisallowedTools) != 0 {
			t.Errorf("%v", spec.DisallowedTools)
		}
	})
}

// It goes by the folder itself: two works, and a task that has to do with neither, get to the same one by different ways.
func TestAPlaceIsTakenByWhereItIs(t *testing.T) {
	w := newWorking(t, 8)
	link := filepath.Join(filepath.Dir(w.photos), "album")
	if err := os.Symlink(w.photos, link); err != nil {
		t.Fatal(err)
	}
	before := w.in(t, w.photos, "好")
	a := w.make(t, "整理照片", putIn(protocol.WorkDirect, "photos")...)
	b := w.make(t, "照片改名", putIn(protocol.WorkDirect, "photos")...)
	one := w.into(t, a.ID, "photos", "一", goesOn)
	w.runs(t, one.ID)
	if one.Workdir != w.photos || one.WorktreeOf != "" {
		t.Errorf("%+v", one)
	}
	two := w.into(t, b.ID, "photos", "二", goesOn)
	w.waits(t, two.ID, one.ID)
	w.send(t, before.ID, "再看看")
	w.waits(t, before.ID, one.ID)
	msgN++
	late, err := w.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: w.photos, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, Prompt: "新开一个", ClientMsgID: fmt.Sprint("c", msgN)})
	if err != nil {
		t.Fatal(err)
	}
	w.waits(t, late.ID, one.ID)
	// One that only looks waits for nobody, and can write nothing there.
	eye := w.into(t, a.ID, "", "看一眼", "好")
	w.wait(t, eye.ID, protocol.TaskIdle)
	w.lockTask(t, eye.ID, func(x *task) {
		if got, why := w.m.decide(x, "Write", map[string]any{"file_path": filepath.Join(link, "new.txt")}); got != policy.Deny || !strings.Contains(why, "photos") {
			t.Errorf("%s %q", got, why)
		}
	})
	w.halt(t, one.ID)
	w.runs(t, two.ID)
	w.halt(t, two.ID)
	eventuallyTrue(t, "all had their turn", func() bool { return len(w.opt.Works.Waiting()) == 0 && w.task(t, late.ID).Status == protocol.TaskIdle })
	// Someone at work there as a work is made keeps it.
	msgN++
	busy, err := w.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: w.design, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, Prompt: goesOn, ClientMsgID: fmt.Sprint("c", msgN)})
	if err != nil {
		t.Fatal(err)
	}
	c := w.make(t, "设计稿", putIn(protocol.WorkDirect, "design")...)
	three := w.into(t, c.ID, "design", "三", "好")
	w.waits(t, three.ID, busy.ID)
}

func TestATaskOfAWorkChangesOnlyItsPlace(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员", append(putIn(protocol.WorkCopy, "app", "api"), putIn(protocol.WorkLook, "design")...)...)
	one := w.into(t, x.ID, "app", "一", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	app, api, design := x.Places[0].Dir, x.Places[1].Dir, x.Places[2].Dir
	w.lockTask(t, one.ID, func(y *task) {
		for _, c := range []struct {
			tool, path string
			want       policy.Outcome
		}{
			{"Write", filepath.Join(app, "a.txt"), policy.Allow}, {"Write", filepath.Join(api, "a.txt"), policy.Deny}, {"Edit", filepath.Join(design, "one.txt"), policy.Deny},
			{"Edit", filepath.Join(w.design, "one.txt"), policy.Deny}, {"Write", "../api/a.txt", policy.Deny}, {"Write", filepath.Join(app, "..", "design", "b.txt"), policy.Deny},
			{"Read", filepath.Join(api, "kept.txt"), policy.Allow}, {"Read", filepath.Join(design, "one.txt"), policy.Allow},
		} {
			if got, why := w.m.decide(y, c.tool, map[string]any{"file_path": c.path}); got != c.want {
				t.Errorf("%s %s: %s %s, want %s", c.tool, c.path, got, why, c.want)
			}
		}
		y.t.PermissionMode = protocol.PermissionAll
		if got, _ := w.m.decide(y, "Write", map[string]any{"file_path": filepath.Join(design, "b.txt")}); got != policy.Deny {
			t.Error("full access writes where it is only to look")
		}
		y.t.PermissionMode = protocol.PermissionAuto
	})
	for what, req := range map[string]protocol.WorkAsk{"only looked at": {ID: x.ID, Change: "design"}, "not in it": {ID: x.ID, Change: "photos"}, "no such work": {ID: "w_0123456789ab", Change: "app"}} {
		if out, err := w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStartInWork, Text: "改", Work: &req}); !isUserError(err) {
			t.Errorf("%s: %q %v", what, out, err)
		}
	}
}

func TestAWorkIsTriedOnceAsAWhole(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app", "api")...)
	one := w.into(t, x.ID, "app", "网页", "好")
	two := w.into(t, x.ID, "api", "接口", goesOn)
	eventuallyTrue(t, "the first is through", func() bool {
		v := w.work(t, x.ID)
		return v.Stand.Done == 1 && v.Stand.Doing == 1
	})
	v := w.work(t, x.ID)
	first, second := v.Tasks[0].TodoID, v.Tasks[1].TodoID
	ready := func(id string) (string, error) {
		return w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{Ready: ptr("打开会员页"), Result: ptr("能买一年")}})
	}
	if out, err := ready(first); !isUserError(err) || !strings.Contains(err.Error(), "接口") {
		t.Fatalf("%q %v", out, err)
	}
	// It changed no code, which alone would be shown to the user at once.
	if got := w.at(t, first); got.Ready != "" || got.Column == protocol.ColumnYou {
		t.Errorf("%+v", got)
	}
	if got := w.m.nextTurn(ctx, one.ID); got != protocol.NextBoss {
		t.Errorf("it is up to %q", got)
	}
	if _, err := w.m.EndWork(ctx, x.ID, v.Version); err == nil {
		t.Error("it is over although something is being done")
	}
	w.halt(t, two.ID)
	if out, err := ready(first); err == nil {
		t.Errorf("ready although the other stopped halfway: %s", out)
	}
	w.send(t, two.ID, "好")
	eventuallyTrue(t, "all are through", func() bool { return w.work(t, x.ID).Stand.Column == protocol.WorkChecking })
	if _, err := ready(first); err != nil {
		t.Fatal(err)
	}
	if got := w.work(t, x.ID).Stand; got.Column != protocol.WorkYou || got.Wait != protocol.WaitTest || got.Ready != "打开会员页" || !slices.Equal(got.TodoIDs, []string{first}) {
		t.Errorf("%+v", got)
	}
	// One click is for all of it, also from a client that knows of no works.
	if _, err := w.m.ChangeTodo(ctx, first, protocol.TodoChange{State: ptr(protocol.TodoDone)}); err != nil {
		t.Fatal(err)
	}
	if got := w.at(t, second); got.State != protocol.TodoDone {
		t.Errorf("the other is %s", got.State)
	}
	if got := w.work(t, x.ID); got.EndedAt == "" || got.Stand.Column != protocol.WorkEnded {
		t.Errorf("%+v", got)
	}
}

func TestEndingAWorkGoesOnAfterAStop(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app", "api")...)
	w.into(t, x.ID, "app", "网页", "好")
	w.into(t, x.ID, "api", "接口", "好")
	eventuallyTrue(t, "both are through", func() bool { return w.work(t, x.ID).Stand.Column == protocol.WorkChecking })
	// As riftd leaves it that wrote down what the user said and got no further.
	if _, err := w.opt.Works.Change(x.ID, 0, func(y *reg.Work) (bool, error) {
		y.Ending, y.EndedAt = true, time.Now().UTC().Format(stampForm)
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
	w.again(t)
	eventuallyTrue(t, "it is over", func() bool { return w.work(t, x.ID).Stand.Column == protocol.WorkEnded })
	for _, y := range w.work(t, x.ID).Tasks {
		if got := w.at(t, y.TodoID); got.State != protocol.TodoDone {
			t.Errorf("%+v", got)
		}
	}
}

func TestArchivingLosesNothing(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员", append(putIn(protocol.WorkCopy, "app", "api"), append(putIn(protocol.WorkLook, "design"), putIn(protocol.WorkDirect, "photos")...)...)...)
	design, photos := tree(t, w.design), tree(t, w.photos)
	one := w.into(t, x.ID, "app", "网页", "好")
	two := w.into(t, x.ID, "api", "接口", goesOn)
	w.wait(t, one.ID, protocol.TaskIdle)
	app, api := x.Places[0].Dir, x.Places[1].Dir
	// app is merged, api has something nobody has merged or even committed.
	commitIn(t, app, "yearly.txt")
	gitIn(t, w.app, "merge", "-q", "--ff-only", x.Places[0].Branch)
	commitIn(t, api, "order.txt")
	writeFile(t, filepath.Join(api, "draft.txt"), "draft\n")

	ask := func(confirm bool) (protocol.ArchiveWorkResponse, error) {
		return w.m.ArchiveWork(ctx, x.ID, protocol.ArchiveWorkRequest{Version: w.work(t, x.ID).Version, Confirm: confirm})
	}
	if got, err := ask(false); err != nil || !strings.Contains(got.Busy, "接口") || len(got.Fates) != 0 {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := ask(true); err == nil {
		t.Error("archived while one is at it")
	}
	w.halt(t, two.ID)

	// None of the other ways to clean up touches its folders.
	if _, err := w.m.ArchiveWithWorktree(ctx, one.ID); err == nil || !strings.Contains(err.Error(), "工作") {
		t.Errorf("archived with its folder: %v", err)
	}
	if st, err := w.m.WorktreeStatus(ctx, one.ID); err != nil || !strings.Contains(st.Blocker, "工作") {
		t.Errorf("%+v %v", st, err)
	}
	if got := w.m.cleanOne(ctx, "work", one.ID, protocol.CleanedByUser, true, func(judged, protocol.Category) string { return "" }); missing(app) {
		t.Fatalf("cleaned: %+v", got)
	}
	gone, err := w.m.Delete(ctx, one.ID, DeleteOptions{Worktree: true})
	if err != nil || missing(app) || gone.Worktree == nil || gone.Worktree.State != protocol.FolderKept {
		t.Fatalf("%+v %v", gone.Worktree, err)
	}

	got, err := ask(false)
	if err != nil || got.Busy != "" || len(got.Fates) != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	kinds := map[string]protocol.WorkFate{}
	for _, f := range got.Fates {
		kinds[f.Name] = f
	}
	if kinds["app"].Kind != protocol.WorkFateGoes || kinds["api"].Kind != protocol.WorkFateStays || kinds["api"].Dir != api || !strings.Contains(kinds["api"].Why, "draft.txt") ||
		!slices.Equal(kinds["api"].TaskIDs, []string{two.ID}) || kinds["design"].Kind != protocol.WorkFateLink || kinds["photos"].Kind != protocol.WorkFateLink {
		t.Errorf("%+v", kinds)
	}
	if missing(app) {
		t.Fatal("only asking deleted it")
	}
	if _, err := w.m.ArchiveWork(ctx, x.ID, protocol.ArchiveWorkRequest{Version: 1 << 30, Confirm: true}); err == nil {
		t.Error("archived as it was not looked at")
	}
	got, err = ask(true)
	if err != nil || got.Work.ArchivedAt == "" || len(got.Work.Left) != 1 || got.Work.Left[0].Name != "api" {
		t.Fatalf("%+v %v", got.Work, err)
	}
	if !missing(app) || readFile(t, filepath.Join(api, "draft.txt")) != "draft\n" || readFile(t, filepath.Join(api, "order.txt")) != "order.txt\n" {
		t.Error("the wrong folder went")
	}
	if hasLocalBranch(ctx, w.app, x.Places[0].Branch) || !hasLocalBranch(ctx, w.api, x.Places[1].Branch) {
		t.Error("the wrong branch went")
	}
	for _, p := range x.Places[2:] {
		if _, err := os.Lstat(p.Dir); err == nil {
			t.Errorf("the link %s is still there", p.Dir)
		}
	}
	if !same(design, tree(t, w.design)) || !same(photos, tree(t, w.photos)) {
		t.Error("what a link led to changed")
	}
	for _, id := range []string{x.Talk.TaskID, two.ID} {
		if y := w.task(t, id); !y.Archived || y.Work == nil || y.Work.ID != x.ID {
			t.Errorf("%s is archived: %v, of a work: %+v", y.Title, y.Archived, y.Work)
		}
	}
}

// What is over and all merged goes by itself, and only then.
func TestAWorkThatIsOverIsArchived(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "网页", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	commitIn(t, x.Places[0].Dir, "yearly.txt")
	eventuallyTrue(t, "it is through", func() bool { return w.work(t, x.ID).Stand.Column == protocol.WorkChecking })
	if _, err := w.m.EndWork(ctx, x.ID, w.work(t, x.ID).Version); err != nil {
		t.Fatal(err)
	}
	later := func() time.Time { return time.Now().Add(2 * cleanSettle) }
	w.m.archiveEnded(ctx)
	if w.work(t, x.ID).ArchivedAt != "" {
		t.Fatal("it went at once")
	}
	w.setNow(later)
	w.m.archiveEnded(ctx)
	if w.work(t, x.ID).ArchivedAt != "" || missing(x.Places[0].Dir) {
		t.Fatal("it went although it is not merged")
	}
	gitIn(t, w.app, "merge", "-q", "--ff-only", x.Places[0].Branch)
	w.m.archiveEnded(ctx)
	if got := w.work(t, x.ID); got.ArchivedAt == "" || !missing(x.Places[0].Dir) {
		t.Errorf("%+v", got)
	}
}

// An older Rift, which knows of no works, deletes a folder in which nothing is left to lose.
func TestAPlaceThatIsGoneIsMadeAgain(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app", "api")...)
	for i, name := range []string{"app", "api"} {
		one := w.into(t, x.ID, name, name, "好")
		w.wait(t, one.ID, protocol.TaskIdle)
		commitIn(t, x.Places[i].Dir, "yearly.txt")
		w.send(t, one.ID, "好")
		w.wait(t, one.ID, protocol.TaskIdle)
	}
	eventuallyTrue(t, "what is in them is known", func() bool {
		y, _ := w.opt.Works.Get(x.ID)
		return y.Places[0].Clean && y.Places[1].Clean && y.Places[0].Tip != y.Places[0].Start && y.Places[1].Tip != y.Places[1].Start
	})
	writeFile(t, filepath.Join(x.Places[1].Dir, "draft.txt"), "draft\n")
	w.m.lookedAfter(context.Background(), w.work(t, x.ID).Tasks[1].TaskID)
	for i, project := range []string{w.app, w.api} {
		gitIn(t, project, "worktree", "remove", "--force", x.Places[i].Dir)
	}
	v := w.work(t, x.ID)
	if v.Places[0].State != protocol.WorkPlaceGone || v.Places[0].Why != "" || v.Places[1].State != protocol.WorkPlaceGone || !strings.Contains(v.Places[1].Why, "没提交") {
		t.Errorf("%+v", v.Places)
	}
	one := w.into(t, x.ID, "app", "再来", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	if readFile(t, filepath.Join(x.Places[0].Dir, "yearly.txt")) != "yearly.txt\n" {
		t.Error("it is not as it was")
	}
	if out, err := w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStartInWork, Text: "改", Work: &protocol.WorkAsk{ID: x.ID, Change: "api"}}); !isUserError(err) || !strings.Contains(err.Error(), "没提交") {
		t.Errorf("%q %v", out, err)
	}
}

// When there is no room, what is for a work waits in line like anything else, and a Rift from before cannot begin it.
func TestWhatIsForAWorkWaitsForRoom(t *testing.T) {
	w := newWorking(t, 1)
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app", "api")...)
	one := w.into(t, x.ID, "app", "网页", goesOn)
	out := w.must(t, w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStartInWork, Title: "接口", Text: goesOn, Work: &protocol.WorkAsk{ID: x.ID, Change: "api"}})
	got := queued.FindStringSubmatch(out)
	if got == nil {
		t.Fatal(out)
	}
	todo := w.at(t, got[1])
	if todo.Work == nil || todo.Work.ID != x.ID || !slices.Equal(todo.Work.Changes, []string{"p2"}) || todo.Project != "" || todo.CategoryID != "work" {
		t.Errorf("%+v", todo.Work)
	}
	v := w.work(t, x.ID)
	if len(v.Tasks) != 2 || v.Tasks[1].TaskID != "" || v.Tasks[1].TodoID != todo.ID || v.Stand.Waiting != 1 {
		t.Errorf("%+v %+v", v.Tasks, v.Stand)
	}
	// That one reads a start it knows, in a project it knows, on a device there is none of.
	b, _ := json.Marshal(todo.Queue.Start.Request)
	var old struct {
		Device, Project, Branch string
	}
	if err := json.Unmarshal(b, &old); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.m.deviceCalled(old.Device); err == nil || old.Device == "" {
		t.Errorf("a device is called %q", old.Device)
	}
	// Having read and written it, that one has lost what it does not know; what is left is enough.
	if _, err := w.st.ChangeTodo(context.Background(), todo.ID, 0, func(t *protocol.Todo) error {
		q := *t.Queue
		q.Start.Request.Work = nil
		t.Queue = &q
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w.halt(t, one.ID)
	eventuallyTrue(t, "the other begins", func() bool { return w.work(t, x.ID).Tasks[1].TaskID != "" })
	two := w.task(t, w.work(t, x.ID).Tasks[1].TaskID)
	if two.Workdir != x.Places[1].Dir || two.Work == nil || two.Work.ID != x.ID {
		t.Errorf("%+v", two)
	}
	// Nor is it to be given away as ordinary work.
	later := w.must(t, w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStartInWork, Title: "邮件", Text: "好", Work: &protocol.WorkAsk{ID: x.ID, Change: "api"}})
	if got = queued.FindStringSubmatch(later); got == nil {
		t.Fatal(later)
	}
	if out, err := w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "好", Project: "api", TodoID: got[1]}); !isUserError(err) || !strings.Contains(err.Error(), "start_in_work") {
		t.Errorf("%q %v", out, err)
	}
}

// The folder may become free after a task found it taken and before anyone knows of that task: who is called then are those
// known.
func TestOneThatIsJustBeingMadeIsNotForgotten(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app")...)
	p := x.Places[0]
	dir := realOrClean(p.Dir)
	two := protocol.Task{ID: "t_" + randHex(12), Title: "二", Agent: protocol.AgentClaudeCode, AgentSessionID: newUUID(), PermissionMode: protocol.PermissionAuto,
		Workdir: p.Dir, WorktreeOf: p.Project, Branch: p.Branch, WorktreeBase: p.Base}
	if _, err := w.opt.Works.Change(x.ID, 0, func(y *reg.Work) (bool, error) {
		y.Tasks = append(y.Tasks, protocol.WorkTask{TaskID: two.ID, Changes: []string{"p1"}})
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
	// Held by nobody riftd knows, and nobody was there before: whoever lets go of a folder calls once more a little later.
	if w.opt.Works.Take("t_other", dir, false) != nil || w.opt.Works.Take(two.ID, dir, false) == nil {
		t.Fatal("it does not wait")
	}
	w.opt.Works.Release("t_other")
	w.m.takeTurns()
	made := &task{t: two, pending: map[string]pendingReq{}}
	w.m.know(made)
	if _, err := w.m.createWaiting(ctx, made, "第二件", nil, nil, func(err error) (protocol.Task, error) { return protocol.Task{}, err }); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "it begins", func() bool { return strings.Contains(w.firstWords(t, two.ID), "第二件") })
}

// Should one be missed all the same, it is found; what stands still for a reason is left alone.
func TestWhoWasNotCalledIsFound(t *testing.T) {
	w := newWorking(t, 8, func(o *Options) { o.LineEvery = 50 * time.Millisecond })
	ctx := context.Background()
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app", "api")...)
	ids := map[string]string{}
	for what, in := range map[string]string{"missed": "app", "paused": "api", "stopped": "api", "often": "api"} {
		y := w.into(t, x.ID, in, what, "好")
		eventuallyTrue(t, what+" had its turn", func() bool { return w.firstWords(t, y.ID) != "" && w.task(t, y.ID).Status == protocol.TaskIdle })
		ids[what] = y.ID
	}
	ids["of no work"] = w.in(t, w.design, "好").ID
	for what, id := range ids {
		var from []protocol.MessageFrom
		if what == "often" {
			from = []protocol.MessageFrom{{TaskID: w.boss.ID, Kind: protocol.MessageNote}}
		}
		w.lockTask(t, id, func(y *task) {
			y.paused = what == "paused"
			if what == "often" {
				y.wakes = maxWakes
			}
			if what == "stopped" {
				if err := w.m.setStop(ctx, y, &store.Stop{}); err != nil {
					t.Error(err)
				}
			}
			if _, err := w.st.EnqueueFrom(ctx, id, "q_"+randHex(8), "漏掉的", from); err != nil {
				t.Error(err)
			}
		})
	}
	told := func(id string) bool { return strings.Contains(fmt.Sprint(w.events(t, id)), "漏掉的") }
	eventuallyTrue(t, "the one that was missed goes on", func() bool { return told(ids["missed"]) })
	still(t, "one went on that was held", func() bool {
		for what, id := range ids {
			if what != "missed" && told(id) {
				t.Log(what)
				return false
			}
		}
		return true
	})
}

func TestStoppingOrDroppingWhatWaitsForAPlace(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", goesOn)
	w.runs(t, one.ID)
	two, three, four := w.into(t, x.ID, "app", "二", "好"), w.into(t, x.ID, "app", "三", "好"), w.into(t, x.ID, "app", "四", "好")
	if err := w.m.Interrupt(ctx, two.ID); err != nil {
		t.Fatal(err)
	}
	for _, y := range w.work(t, x.ID).Tasks {
		if y.TaskID == three.ID {
			if _, err := w.m.ChangeTodo(ctx, y.TodoID, protocol.TodoChange{State: ptr(protocol.TodoDropped)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := w.m.SetArchived(ctx, four.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if got := w.opt.Works.Waiting(); len(got) != 0 {
		t.Errorf("still waiting: %v", got)
	}
	w.halt(t, one.ID)
	still(t, "one began all the same", func() bool {
		return w.firstWords(t, two.ID)+w.firstWords(t, three.ID)+w.firstWords(t, four.ID) == ""
	})
	if err := w.m.ResumeQueue(ctx, two.ID); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "the user had it go on", func() bool { return w.firstWords(t, two.ID) != "" })
}

func TestTheInitScriptRunsOncePerCopy(t *testing.T) {
	w := newWorking(t, 8)
	if _, err := w.m.UpdateProject(context.Background(), protocol.UpdateProjectRequest{Path: w.app, InitScript: "echo x >> set-up.txt"}); err != nil {
		t.Fatal(err)
	}
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", goesOn)
	two := w.into(t, x.ID, "app", "二", "好")
	eye := w.into(t, x.ID, "", "看", "好")
	w.waitStreaming(t, one.ID)
	w.wait(t, eye.ID, protocol.TaskIdle)
	w.halt(t, one.ID)
	eventuallyTrue(t, "the second had its turn", func() bool { return w.firstWords(t, two.ID) != "" && w.task(t, two.ID).Status == protocol.TaskIdle })
	if got := readFile(t, filepath.Join(x.Places[0].Dir, "set-up.txt")); got != "x\n" {
		t.Errorf("it ran %q", got)
	}
}

func TestWorksThatCannotBeReadLeaveEverythingAlone(t *testing.T) {
	for name, text := range map[string]string{"broken": `{"format": 1, "works": [{`, "newer": `{"format": 99, "works": [], "what": "only that one knows"}`} {
		t.Run(name, func(t *testing.T) {
			w := newWorking(t, 8)
			x := w.make(t, "会员", putIn(protocol.WorkCopy, "app")...)
			one := w.into(t, x.ID, "app", "一", "好")
			w.wait(t, one.ID, protocol.TaskIdle)
			path := worksFile(w.opt)
			w.againWith(t, func() { writeFile(t, path, text) })
			list, err := w.m.Works(context.Background(), true)
			if err != nil || list.Broken == "" || len(list.Works) != 0 {
				t.Fatalf("%+v %v", list, err)
			}
			if out, err := w.tryMake("另一个", putIn(protocol.WorkCopy, "api")...); !isUserError(err) {
				t.Errorf("%q %v", out, err)
			}
			if _, err := w.m.ArchiveWithWorktree(context.Background(), one.ID); err == nil || missing(x.Places[0].Dir) {
				t.Error("its folder went")
			}
			kept := readFile(t, path)
			if name == "broken" {
				all, _ := filepath.Glob(path + ".broken-*")
				if len(all) != 1 {
					t.Fatalf("%v", all)
				}
				kept = readFile(t, all[0])
			}
			if kept != text {
				t.Errorf("it was written over: %s", kept)
			}
			// What has nothing to do with works goes on.
			w.in(t, w.api, "好")
		})
	}
}

func TestTheRecordIsToldToTasks(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app", "api")...)
	w.lockBoss(t, func(y *task) {
		y.asks = []protocol.AskedWords{{Seq: 41, TS: "2027-01-01T00:00:00Z", Text: "一次付清就行，不要分期"}}
	})
	change := func(a protocol.WorkAsk) (string, error) {
		a.ID = x.ID
		return w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubChangeWork, Work: &a})
	}
	if _, err := change(protocol.WorkAsk{Decided: []string{"一次付清"}, Order: []string{"api", "app"}, Title: "会员能买年付"}); err != nil {
		t.Fatal(err)
	}
	got := w.work(t, x.ID)
	if len(got.Record.Decided) != 1 || got.Record.Decided[0].Said != "一次付清就行，不要分期" || got.Record.Decided[0].Seq != 41 || got.Record.Decided[0].TaskID != w.boss.ID ||
		!slices.Equal(got.Record.Order, []string{"p2", "p1"}) || got.Title != "会员能买年付" || w.task(t, x.Talk.TaskID).Title != "会员能买年付" {
		t.Errorf("%+v", got)
	}
	if _, err := w.m.ChangeWork(context.Background(), x.ID, protocol.ChangeWorkRequest{Version: x.Version, Title: ptr("旧")}); err == nil {
		t.Error("changed as it was not looked at")
	}
	one := w.into(t, x.ID, "app", "一", "好")
	if said := w.firstWords(t, one.ID); !strings.Contains(said, "一次付清") || !strings.Contains(said, "api → app") {
		t.Errorf("%q", said)
	}
	w.lockBoss(t, func(y *task) { y.byOthers = true })
	if out, err := change(protocol.WorkAsk{Decided: []string{"打五折"}}); !isUserError(err) {
		t.Errorf("another task's word counts as the user's: %q %v", out, err)
	}
	if out := w.must(t, w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: x.ID}); !strings.Contains(out, "一次付清") || !strings.Contains(out, one.ID) {
		t.Errorf("%s", out)
	}
	if out := w.must(t, w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList}); !strings.Contains(out, x.ID) {
		t.Errorf("%s", out)
	}
}

// Whoever calls begins has to have taken the folder before: a new way to begin that forgets it would let two change the
// same one.
func TestWhereverATurnBeginsThePlaceIsTakenFirst(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	set, seen := token.NewFileSet(), 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			var taken, begun token.Pos
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "m" {
					return true
				}
				switch sel.Sel.Name {
				case "occupy":
					if taken == 0 {
						taken = call.Pos()
					}
				case "begins":
					begun = call.Pos()
				}
				return true
			})
			if begun == 0 {
				continue
			}
			seen++
			if taken == 0 || taken > begun {
				t.Errorf("%s begins a turn without having taken its folder", fn.Name.Name)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d functions begin turns, want hand and goesOn: look whether the new one takes the folder first", seen)
	}
}

// What is given away after the user said that it is right is not over because of that, on the board or not.
func TestWhatComesAfterTheEndCounts(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "网页", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	eventuallyTrue(t, "it is through", func() bool { return w.work(t, x.ID).Stand.Column == protocol.WorkChecking })
	if _, err := w.m.EndWork(ctx, x.ID, w.work(t, x.ID).Version); err != nil {
		t.Fatal(err)
	}
	stand := func() protocol.WorkStand { return w.work(t, x.ID).Stand }
	if got := stand(); got.Column != protocol.WorkEnded {
		t.Fatalf("%+v", got)
	}
	off := func(r *protocol.AgentHubRequest) { r.OffBoard = true }
	merge := w.into(t, x.ID, "app", "合并", goesOn, off)
	check := w.into(t, x.ID, "app", "检查", "[[bash make check]]", off)
	w.runs(t, merge.ID)
	w.waits(t, check.ID, merge.ID)
	if got := stand(); got.Column != protocol.WorkNow || got.Doing != 1 || got.Waiting != 1 {
		t.Errorf("while it is merged: %+v", got)
	}
	w.halt(t, merge.ID)
	w.wait(t, check.ID, protocol.TaskWaiting)
	if got := stand(); got.Column != protocol.WorkYou || got.Wait != protocol.WaitAsk || !slices.Equal(got.TaskIDs, []string{merge.ID, check.ID}) {
		t.Errorf("one stopped, one asks: %+v", got)
	}
	w.setNow(func() time.Time { return time.Now().Add(2 * cleanSettle) })
	w.m.archiveEnded(ctx)
	if w.work(t, x.ID).ArchivedAt != "" {
		t.Error("archived although it is not over")
	}
	// Neither is on the board, where the user could drop it: they put it in the archive.
	w.stopAsking(t, check.ID)
	for _, id := range []string{merge.ID, check.ID} {
		if _, err := w.m.SetArchived(ctx, id, true, false); err != nil {
			t.Fatal(err)
		}
	}
	if got := stand(); got.Column != protocol.WorkEnded {
		t.Errorf("the user is through with both: %+v", got)
	}
}

func TestWhereATaskOffTheBoardStands(t *testing.T) {
	b, err := os.ReadFile("../../shared/examples/works/columns.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Task   protocol.Task
		Column protocol.TodoColumn
		Wait   protocol.TodoWait
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got, wait := columnOf(c.Task); got != c.Column || wait != c.Wait {
			t.Errorf("%s: %s %s, want %s %s", c.Name, got, wait, c.Column, c.Wait)
		}
	}
	if len(cases) < 9 {
		t.Errorf("only %d examples were read", len(cases))
	}
}

// riftd begins whatever is the matter with the file, and says what the user can do.
func TestWorksThatCannotEvenBeOpened(t *testing.T) {
	w := newWorking(t, 8)
	x := w.make(t, "会员", putIn(protocol.WorkCopy, "app")...)
	one := w.into(t, x.ID, "app", "一", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	path := worksFile(w.opt)
	// A folder in its place fails to be read for root as well.
	w.againWith(t, func() {
		if err := os.Rename(path, path+".mine"); err != nil {
			t.Fatal(err)
		}
		mkdir(t, filepath.Join(path, "in"))
	})
	list, err := w.m.Works(context.Background(), true)
	if err != nil || !strings.Contains(list.Broken, "重启 Rift") || len(list.Works) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := w.m.ArchiveWithWorktree(context.Background(), one.ID); err == nil || missing(x.Places[0].Dir) {
		t.Error("its folder went")
	}
	w.againWith(t, func() {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".mine", path); err != nil {
			t.Fatal(err)
		}
	})
	if got := w.works(t); len(got) != 1 || got[0].ID != x.ID {
		t.Errorf("put back as it says: %+v", got)
	}
}
