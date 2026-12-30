package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// making is a boss on a device whose user has a home projects can go into.
func making(t *testing.T) *bossed {
	t.Helper()
	return newBossed(t, atHome)
}

func atHome(o *Options) {
	o.Home, o.GroupRoot, o.WorktreeRoot = o.DataDir, filepath.Join(o.DataDir, "Rift", "projects"), filepath.Join(o.DataDir, "Rift", "worktrees")
}

func (b *bossed) home(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(b.opt.Home)
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func newOne(n protocol.NewProject, device ...string) protocol.AgentHubRequest {
	return protocol.AgentHubRequest{Action: protocol.HubMakeProject, NewProject: &n, Device: strings.Join(device, "")}
}

var notes = protocol.NewProject{Name: "读书笔记", Folder: "reading-notes", Note: "记书名和读后感"}

// plans is what riftd would show on the card for req.
func (b *bossed) plans(t *testing.T, id string, req protocol.AgentHubRequest) (protocol.ProjectPlan, error) {
	t.Helper()
	task, err := b.m.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	k, _ := b.m.kinship(id)
	return b.m.planProject(context.Background(), task, k, req)
}

// consents has the user agree to what the card for req shows.
func (b *bossed) consents(t *testing.T, id string, req protocol.AgentHubRequest) protocol.ProjectPlan {
	t.Helper()
	plan, err := b.plans(t, id, req)
	if err != nil {
		t.Fatal(err)
	}
	b.lockTask(t, id, func(x *task) { x.projectOK = map[string]*protocol.ProjectPlan{hubKey(req): &plan} })
	return plan
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s is there: %v", path, err)
	}
}

func (b *bossed) projectNamed(name string) (protocol.Project, bool) {
	list := b.opt.Workdirs.Projects()
	i := slices.IndexFunc(list, func(p protocol.Project) bool { return p.Name == name })
	if i < 0 {
		return protocol.Project{}, false
	}
	return list[i], true
}

func TestTheUserSeesWhereAProjectGoesBeforeItIsMade(t *testing.T) {
	ctx := context.Background()
	b := making(t)
	all := protocol.PermissionAll
	b.set(t, "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all}})
	dir := filepath.Join(b.home(t), "Rift", "projects", "reading-notes")

	b.send(t, b.boss.ID, `[[rift create_project {"name":"读书笔记","folder":"reading-notes"}]]`)
	rid := waitingRequest(t, b.env, b.boss.ID)
	ev := lastRequest(t, b.env, b.boss.ID)
	want := protocol.ProjectPlan{Name: "读书笔记", Path: dir, Place: "~/Rift/projects/reading-notes", Boss: "小北"}
	if ev.NewProject == nil {
		t.Fatalf("no plan on %+v", ev)
	}
	want.Device = ev.NewProject.Device
	if *ev.NewProject != want || ev.Auto || ev.Input["path"] != "新建项目「读书笔记」，放在「"+want.Device+"」的 "+want.Place+"，归小北管" {
		t.Errorf("shown %+v, input %v", *ev.NewProject, ev.Input)
	}
	gone(t, dir)
	// Saying no makes nothing, and a second click is too late.
	if _, err := b.m.Respond(ctx, b.boss.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: "叫 book-notes"}); err != nil {
		t.Fatal(err)
	}
	var late *ResolvedError
	if _, err := b.m.Respond(ctx, b.boss.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); !errors.As(err, &late) {
		t.Errorf("a yes after the no: %v", err)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.lockBoss(t, func(x *task) {
		if len(x.projectOK) != 0 {
			t.Error("the late yes counts")
		}
	})
	gone(t, dir)

	// A yes whose call never comes is not kept for a later turn: here the tool server does not start.
	b.send(t, b.boss.ID, `[[rift create_project {"name":"读书笔记","folder":"reading-notes"}]]`)
	rid = waitingRequest(t, b.env, b.boss.ID)
	if _, err := b.m.Respond(ctx, b.boss.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if _, err := b.call(b.boss.ID, newOne(protocol.NewProject{Name: "读书笔记", Folder: "reading-notes"})); !isUserError(err) {
		t.Errorf("made on an old yes: %v", err)
	}
	gone(t, dir)

	// Nor one whose agent is gone before it could call.
	b.consents(t, b.boss.ID, newOne(notes))
	b.send(t, b.boss.ID, "[[crash]]")
	eventuallyTrue(t, "the agent is gone", func() bool {
		x, err := b.m.Task(ctx, b.boss.ID)
		return err == nil && x.Status != protocol.TaskRunning && x.Status != protocol.TaskIdle
	})
	b.send(t, b.boss.ID, "在吗")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if _, err := b.call(b.boss.ID, newOne(notes)); !isUserError(err) {
		t.Errorf("made on a yes to an agent that is gone: %v", err)
	}
	gone(t, dir)

	// What cannot be made is not asked about.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b.send(t, b.boss.ID, `[[rift create_project {"name":"读书笔记","folder":"reading-notes"}]]`)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if ev := lastRequest(t, b.env, b.boss.ID); !ev.Auto || ev.NewProject != nil {
		t.Errorf("asked all the same: %+v", ev)
	}
}

func TestMakesTheProjectTheUserAgreedTo(t *testing.T) {
	ctx := context.Background()
	b := making(t)
	req := newOne(notes)
	if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "亲手点") {
		t.Fatalf("without a yes: %v", err)
	}
	plan := b.consents(t, b.boss.ID, req)
	// A yes is for what was shown, and an agent cannot say where it was.
	other := newOne(protocol.NewProject{Name: "读书笔记", Folder: "other", Path: plan.Path})
	if _, err := b.call(b.boss.ID, other); !isUserError(err) {
		t.Errorf("another one: %v", err)
	}
	out, err := b.call(b.boss.ID, req)
	if err != nil || !strings.Contains(out, "没有传到 GitHub") {
		t.Fatalf("%q %v", out, err)
	}
	p, ok := b.projectNamed("读书笔记")
	if !ok || p.Path != plan.Path {
		t.Fatalf("projects %+v", b.opt.Workdirs.Projects())
	}
	if got := b.m.categoryOfProject(p.Path); got != "work" {
		t.Errorf("it is under %q", got)
	}
	readme, _ := os.ReadFile(filepath.Join(p.Path, "README.md"))
	log, err := git(ctx, p.Path, nil, "log", "--format=%an %ae %cn %ce %D")
	if string(readme) != "# 读书笔记\n\n记书名和读后感\n" || err != nil || log != "Rift noreply@rift.invalid Rift noreply@rift.invalid HEAD -> main" {
		t.Errorf("%q %q %v", readme, log, err)
	}
	evs, err := b.opt.Store.Events(ctx, b.boss.ID, 0, 0)
	if err != nil || !slices.ContainsFunc(evs, func(e protocol.Event) bool {
		return e.Type == protocol.EventNotice && e.Text == "已新建项目「读书笔记」，归小北管"
	}) {
		t.Errorf("the user is not told: %v", err)
	}
	// Work goes there at once, in a folder of its own.
	if out, err = b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做网页", Title: "网页", Project: "读书笔记", Branch: "rift/page"}); err != nil {
		t.Fatalf("%q %v", out, err)
	}
	// One yes is for one project.
	if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "已经有归你管的项目") {
		t.Errorf("again: %v", err)
	}
}

func TestNobodyElseHasAProjectMade(t *testing.T) {
	b := making(t)
	req := newOne(notes)
	b.lockBoss(t, func(x *task) { x.byOthers = true })
	if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "不是用户说的") {
		t.Errorf("on another's word: %v", err)
	}
	b.lockBoss(t, func(x *task) { x.byOthers = false })
	worker := b.in(t, b.app, "看看")
	if _, err := b.call(worker.ID, req); !errors.Is(err, ErrAgentToken) {
		t.Errorf("an ordinary task: %v", err)
	}
	gone(t, filepath.Join(b.home(t), "Rift", "projects"))
	// A talk beside the boss has the tools of the boss.
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, chat.ID, "建个项目")
	b.wait(t, chat.ID, protocol.TaskIdle)
	b.consents(t, chat.ID, req)
	if _, err := b.call(chat.ID, req); err != nil {
		t.Fatal(err)
	}
	if p, _ := b.projectNamed("读书笔记"); b.m.categoryOfProject(p.Path) != "work" {
		t.Errorf("it is not under the boss: %+v", p)
	}
}

func TestNamesAndPlacesAreHeldToTheRules(t *testing.T) {
	b := making(t)
	home := b.home(t)
	outside := t.TempDir()
	for _, d := range []string{"code", "code/.hidden", "Library/x", "Rift/worktrees", "Rift/chats", "repo/.git"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(home, "away")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "Library"), filepath.Join(home, "code", "lib")); err != nil {
		t.Fatal(err)
	}
	for why, n := range map[string]protocol.NewProject{
		"请写项目的名字":        {Name: " "},
		"名字最长 40":        {Name: strings.Repeat("长", 41)},
		"看不见的字符":         {Name: "读书\u202egnp"},
		"看不见的字符 ":        {Name: "读书\n放在：别处", Folder: "x"},
		"请用 folder":      {Name: "读书笔记"},
		"请用 folder ":     {Name: "x", Folder: "../x"},
		"请用 folder  ":    {Name: "x", Folder: ".ssh"},
		"请用 folder   ":   {Name: "x", Folder: "-rf"},
		"请用 folder    ":  {Name: "x", Folder: "a/b"},
		"请用 folder     ": {Name: "x", Folder: ".."},
		"密码或密钥":          {Name: "x", Note: "password: hunter2hunter2"},
		"系统或隐藏的文件夹":      {Name: "x", Parent: "~/code/.hidden"},
		"系统或隐藏的文件夹 ":     {Name: "x", Parent: "~/Library/x"},
		"系统或隐藏的文件夹  ":    {Name: "x", Parent: "~/code/lib"},
		"系统或隐藏的文件夹   ":   {Name: "library", Parent: "~"},
		"只能建在主目录里面":      {Name: "x", Parent: "/tmp"},
		"只能建在主目录里面 ":     {Name: "x", Parent: "~/away"},
		"只能建在主目录里面  ":    {Name: "x", Parent: "~/code/../.."},
		"Rift 自己的文件夹":    {Name: "x", Parent: "~/Rift/worktrees"},
		"在另一个项目里面":       {Name: "x", Parent: "~/repo"},
		"在另一个项目里面 ":      {Name: "x", Parent: b.app},
		"找不到这个文件夹":       {Name: "x", Parent: "~/nope"},
		"位置要写成":          {Name: "x", Parent: "code"},
		"已经有归你管的项目叫":     {Name: "APP"},
	} {
		if _, err := b.plans(t, b.boss.ID, newOne(n)); !isUserError(err) || !strings.Contains(err.Error(), strings.TrimSpace(why)) {
			t.Errorf("%+v: %v, want %s", n, err, why)
		}
	}
	plan, err := b.plans(t, b.boss.ID, newOne(protocol.NewProject{Name: "tools", Parent: "~/code"}))
	if err != nil || plan.Path != filepath.Join(home, "code", "tools") || plan.Place != "~/code/tools" {
		t.Errorf("%+v %v", plan, err)
	}
}

func TestLeavesWhatIsThereAlone(t *testing.T) {
	b := making(t)
	root := filepath.Join(b.home(t), "Rift", "projects")
	if err := os.MkdirAll(filepath.Join(root, "full"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"full/a", "full/b", "file"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Mkdir(filepath.Join(root, "empty"), 0o755), os.Symlink("/nowhere", filepath.Join(root, "link"))); err != nil {
		t.Fatal(err)
	}
	for name, why := range map[string]string{"full": "里面有 2 个文件或文件夹", "empty": "是空的", "file": "已经有一个文件叫这个名字", "link": "已经有一个文件叫这个名字"} {
		if _, err := b.plans(t, b.boss.ID, newOne(protocol.NewProject{Name: name})); !isUserError(err) || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), "没有动它") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// It came up while the card was there.
	req := newOne(notes)
	plan := b.consents(t, b.boss.ID, req)
	if err := os.Mkdir(plan.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plan.Path, "README.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := b.call(b.boss.ID, req); !isUserError(err) {
		t.Fatalf("made over it: %v", err)
	}
	if ents, _ := os.ReadDir(plan.Path); len(ents) != 1 {
		t.Errorf("it holds %v", ents)
	}
	if got, _ := os.ReadFile(filepath.Join(plan.Path, "README.md")); string(got) != "mine" {
		t.Errorf("README.md says %q", got)
	}
	if _, ok := b.projectNamed("读书笔记"); ok {
		t.Error("it became a project")
	}
}

// Where it goes may not change between the yes and the making, whoever put a link there.
func TestMakesItNowhereElseThanAgreed(t *testing.T) {
	b := making(t)
	home := b.home(t)
	if err := errors.Join(os.Mkdir(filepath.Join(home, "code"), 0o755), os.Mkdir(filepath.Join(home, "other"), 0o755)); err != nil {
		t.Fatal(err)
	}
	req := newOne(protocol.NewProject{Name: "tools", Parent: "~/code"})
	b.consents(t, b.boss.ID, req)
	if err := errors.Join(os.Remove(filepath.Join(home, "code")), os.Symlink(filepath.Join(home, "other"), filepath.Join(home, "code"))); err != nil {
		t.Fatal(err)
	}
	if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "和用户同意的位置不一样") {
		t.Errorf("%v", err)
	}
	gone(t, filepath.Join(home, "other", "tools"))
}

// brokenGit runs do in the new project and fails when it is to commit; else it is the real one.
func brokenGit(t *testing.T, do string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do if [ \"$a\" = commit ]; then %s; echo 'disk is full' >&2; exit 1; fi; done\nexec '%s' \"$@\"\n", do, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestTakesAwayOnlyWhatItBegan(t *testing.T) {
	b := making(t)
	req := newOne(notes)
	plan := b.consents(t, b.boss.ID, req)
	brokenGit(t, ":")
	if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "没有建成") || !strings.Contains(err.Error(), "没有留下东西") {
		t.Errorf("%v", err)
	}
	// The folders above it were not there before either.
	gone(t, filepath.Join(b.home(t), "Rift", "projects"))
	if _, ok := b.projectNamed("读书笔记"); ok {
		t.Error("it is a project")
	}

	b.consents(t, b.boss.ID, req)
	brokenGit(t, "echo mine > theirs.txt")
	if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "留着没动") {
		t.Errorf("%v", err)
	}
	if ents, err := os.ReadDir(plan.Path); err != nil || len(ents) != 1 || ents[0].Name() != "theirs.txt" {
		t.Errorf("left %v %v", ents, err)
	}
}

// Nothing of the user's git gets in the way of the first commit, nor into it.
func TestTheFirstCommitIsNobodys(t *testing.T) {
	b := making(t)
	home := b.home(t)
	hooks := filepath.Join(home, "hooks")
	if err := errors.Join(os.Mkdir(hooks, 0o755), os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0o755),
		os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = 某人\n\temail = someone@example.com\n\tsigningkey = none\n[commit]\n\tgpgsign = true\n[init]\n\tdefaultBranch = trunk\n[core]\n\thooksPath = "+hooks+"\n"), 0o644)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_AUTHOR_EMAIL", "someone@example.com")
	req := newOne(notes)
	plan := b.consents(t, b.boss.ID, req)
	if _, err := b.call(b.boss.ID, req); err != nil {
		t.Fatal(err)
	}
	log, err := git(context.Background(), plan.Path, nil, "log", "--format=%an %ae %ce %D")
	if err != nil || log != "Rift noreply@rift.invalid noreply@rift.invalid HEAD -> main" {
		t.Errorf("%q %v", log, err)
	}
}

func newHomes(t *testing.T, names ...string) *lan {
	t.Helper()
	l := newLan(t, names...)
	for _, n := range names {
		atHome(&l.devs[n].opt)
		l.restart(n)
	}
	return l
}

func TestMakesAProjectOnAnotherDevice(t *testing.T) {
	l := newHomes(t, "desk", "box", "rack")
	desk, box := l.devs["desk"], l.devs["box"]
	req := newOne(notes, "box")
	plan := desk.consents(t, desk.boss.ID, req)
	if plan.Device != "box" || plan.DeviceID != "d_box" || plan.Path != filepath.Join(box.home(t), "Rift", "projects", "reading-notes") || plan.Boss != "小北" {
		t.Fatalf("%+v", plan)
	}
	gone(t, plan.Path)
	// Its answer gets lost: asked again, it does not make another.
	l.mu.Lock()
	l.lose = 1
	l.mu.Unlock()
	out, err := l.boss("desk", req)
	if err != nil || !strings.Contains(out, "在「box」的 ~/Rift/projects/reading-notes") {
		t.Fatalf("%q %v", out, err)
	}
	if p, ok := box.projectNamed("读书笔记"); !ok || box.m.categoryOfProject(p.Path) != "work" {
		t.Fatalf("on box: %+v", box.opt.Workdirs.Projects())
	}
	if _, ok := desk.projectNamed("读书笔记"); ok {
		t.Error("desk has it too")
	}
	// Work finds its way there by the name.
	if out, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做网页", Title: "网页", Project: "读书笔记", Branch: "rift/page"}); err != nil || !strings.Contains(out, "在「box」上") {
		t.Fatalf("%q %v", out, err)
	}
	// Which is why there is to be only one of that name, wherever it is.
	for _, on := range []string{"", "rack"} {
		_, err = desk.plans(t, desk.boss.ID, newOne(protocol.NewProject{Name: "x", Folder: "reading-notes"}, on))
		refused(t, "a second one on "+on, err, "「box」上已经有归你管的项目叫「reading-notes」")
	}
}

func TestADeviceThatCannotMakeAProjectSaysSo(t *testing.T) {
	l := newHomes(t, "desk", "box")
	desk, box := l.devs["desk"], l.devs["box"]
	req := newOne(notes, "box")
	dir := filepath.Join(box.home(t), "Rift", "projects", "reading-notes")

	// It goes off while the card is there: it is not made now, nor when it is back.
	desk.consents(t, desk.boss.ID, req)
	l.set(l.off, "box", true)
	_, err := l.boss("desk", req)
	refused(t, "offline after the yes", err, "现在离线")
	l.set(l.off, "box", false)
	if _, err = l.boss("desk", req); !isUserError(err) {
		t.Errorf("the old yes still counts: %v", err)
	}
	gone(t, dir)

	l.set(l.off, "box", true)
	_, err = desk.plans(t, desk.boss.ID, req)
	refused(t, "offline", err, "也不会等它上线再自动建")
	l.set(l.off, "box", false)

	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	l.mu.Lock()
	l.calls = nil
	l.mu.Unlock()
	_, err = desk.plans(t, desk.boss.ID, req)
	refused(t, "an old Rift", err, "先更新那台设备上的 Rift")
	if len(l.calls) != 0 {
		t.Errorf("an old Rift was asked: %v", l.calls)
	}
	l.set(l.old, "box", false)

	desk.consents(t, desk.boss.ID, req)
	l.limit("d_desk")
	_, err = l.boss("desk", req)
	refused(t, "no longer allowed there", err, "「box」不能做「小北」的事")
	// Box holds to its own rule, whatever desk says.
	said := protocol.HubCaller{TaskID: "t_x", Title: "x", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAll, Role: protocol.RoleBoss, CategoryID: "work"}
	n := notes
	n.Path = dir
	call := protocol.HubCall{ID: "1", Caller: said, Request: newOne(n)}
	_, err = box.m.HubCall(context.Background(), "d_desk", call)
	refused(t, "box does not do that work", err, "只能在 desk 上做")
	l.limit()

	call.ID, call.Caller.Role = "2", ""
	_, err = box.m.HubCall(context.Background(), "d_desk", call)
	refused(t, "an ordinary task", err, "只有总管能新建项目")
	call.ID, call.Caller.Role, n.Path = "3", protocol.RoleBoss, filepath.Join(box.home(t), "elsewhere")
	call.Request = newOne(n)
	_, err = box.m.HubCall(context.Background(), "d_desk", call)
	refused(t, "somewhere else than box would", err, "和用户同意的位置不一样")
	gone(t, dir)

	// What is in the way there is known before the user is asked.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = desk.plans(t, desk.boss.ID, req)
	refused(t, "there already", err, "「box」：已经有这个文件夹了")
}

// slowPeers does not answer before gate is closed.
type slowPeers struct {
	peerOf
	asked, gate chan struct{}
}

func (p slowPeers) Call(ctx context.Context, device string, c protocol.HubCall) (protocol.HubAnswer, error) {
	if c.Check {
		p.asked <- struct{}{}
		<-p.gate
	}
	return p.peerOf.Call(ctx, device, c)
}

// The user stops the boss while riftd still looks: no card comes up afterwards.
func TestNoCardForWhatWasStopped(t *testing.T) {
	l := newHomes(t, "desk", "box")
	desk := l.devs["desk"]
	slow := slowPeers{peerOf{l, "desk"}, make(chan struct{}, 4), make(chan struct{})}
	desk.opt.Peers = slow
	l.restart("desk")
	desk.send(t, desk.boss.ID, `[[rift create_project {"name":"notes","device":"box"}]]`)
	<-slow.asked
	if err := desk.m.Interrupt(context.Background(), desk.boss.ID); err != nil {
		t.Fatal(err)
	}
	desk.wait(t, desk.boss.ID, protocol.TaskInterrupted)
	close(slow.gate)
	desk.send(t, desk.boss.ID, "在吗")
	desk.wait(t, desk.boss.ID, protocol.TaskIdle)
	evs, err := desk.opt.Store.Events(context.Background(), desk.boss.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionRequest && ev.NewProject != nil {
			t.Errorf("a card came up: %+v", ev)
		}
	}
}

// A reason that names a place is for the boss to pass on, not the words of a program that are cut off elsewhere.
func TestWhyThereIsNoCardIsSaidInFull(t *testing.T) {
	l := newHomes(t, "desk", "box")
	desk, box := l.devs["desk"], l.devs["box"]
	for _, b := range []*bossed{desk, box} {
		if err := os.MkdirAll(filepath.Join(b.home(t), "Rift", "projects", "reading-notes"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		input string
		want  []string
	}{
		{`{"name":"读书笔记","folder":"reading-notes"}`, []string{"~/Rift/projects/reading-notes", "没有动它"}},
		{`{"name":"读书笔记","folder":"reading-notes","device":"box"}`, []string{"「box」", "~/Rift/projects/reading-notes", "没有动它"}},
		{`{"name":"APP"}`, []string{"已经有归你管的项目叫「app」了，在 ", "请换个名字"}},
		{`{"name":"notes","parent":"~/nope"}`, []string{"找不到这个文件夹：~/nope"}},
	} {
		desk.send(t, desk.boss.ID, "[[rift create_project "+c.input+"]]")
		desk.wait(t, desk.boss.ID, protocol.TaskIdle)
		evs, err := desk.opt.Store.Events(context.Background(), desk.boss.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		no := find(evs, protocol.EventPermissionResolved)
		if len(no) == 0 {
			t.Fatalf("%s: nothing was turned down", c.input)
		}
		got := no[len(no)-1].Text
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: told %q, want %q", c.input, got, w)
			}
		}
	}
}
