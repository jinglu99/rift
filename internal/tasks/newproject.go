package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"rift/internal/agent"
	"rift/internal/memory"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// A boss makes a new project when the user asks for one: an empty repository on one of their devices, which it looks
// after from then on. The user agrees to a plan riftd made, with where it goes, and that is what is made (decision 0261).

// maxNote bounds, in characters, the line that says what a new project is.
const maxNote = 200

var newFolder = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)

// byRift is who the first commit is from: not the user, whose name and address stay out of it, and it works where git
// knows neither.
var byRift = []string{"GIT_AUTHOR_NAME=Rift", "GIT_AUTHOR_EMAIL=noreply@rift.invalid", "GIT_COMMITTER_NAME=Rift", "GIT_COMMITTER_EMAIL=noreply@rift.invalid"}

// cleanNewProject is what is asked for as it would be made.
func cleanNewProject(want *protocol.NewProject) (protocol.NewProject, error) {
	bad := func(why string) (protocol.NewProject, error) { return protocol.NewProject{}, &UserError{why} }
	if want == nil || strings.TrimSpace(want.Name) == "" {
		return bad("请写项目的名字；用户没说就先问用户")
	}
	n := *want
	n.Name, n.Folder, n.Parent = strings.TrimSpace(n.Name), strings.TrimSpace(n.Folder), strings.TrimSpace(n.Parent)
	n.Note = strings.Join(strings.Fields(n.Note), " ")
	hidden := func(s string) bool {
		return !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsGraphic(r) })
	}
	switch {
	case utf8.RuneCountInString(n.Name) > workdirs.MaxNameLen:
		return bad(fmt.Sprintf("名字最长 %d 个字", workdirs.MaxNameLen))
	case hidden(n.Name) || hidden(n.Note) || hidden(n.Parent):
		return bad("名字、说明和位置里不能有看不见的字符")
	case utf8.RuneCountInString(n.Note) > maxNote:
		return bad(fmt.Sprintf("说明最长 %d 个字", maxNote))
	case memory.Secret(n.Name+"\n"+n.Note, nil) != "":
		return bad("名字或说明里像是有密码或密钥，没有新建。请去掉再写")
	}
	if n.Folder == "" {
		n.Folder = n.Name
	}
	if !newFolder.MatchString(n.Folder) {
		return bad("请用 folder 起一个文件夹名：只用英文字母、数字和 . _ -，以字母或数字开头，最长 64 个字符")
	}
	return n, nil
}

// planProject says where the project a boss asks for would be made, on whichever device that is; the error is why it
// cannot be. Nothing is changed.
func (m *Manager) planProject(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (protocol.ProjectPlan, error) {
	var none protocol.ProjectPlan
	want, err := cleanNewProject(req.NewProject)
	if err != nil {
		return none, err
	}
	category, to, here := m.categoryOf(me), "", true
	if req.Device != "" {
		if to, here, err = m.deviceCalled(req.Device); err != nil {
			return none, err
		}
	}
	var plan protocol.ProjectPlan
	if here {
		if plan, err = m.planHere(category, want); err != nil {
			return none, err
		}
	} else if err := m.canMakeOn(category, to); err != nil {
		return none, err
	}
	open, _ := m.reachable(category)
	open = slices.DeleteFunc(open, func(d protocol.Device) bool { return !d.Info.MakesProjects })
	req.NewProject, req.Device = &want, ""
	for _, r := range m.askAll(ctx, open, protocol.HubCall{Caller: m.callerOf(from, me, category, ""), Check: true, Request: req}) {
		target := !here && r.from.Info.DeviceID == to
		switch {
		case r.err != nil && target:
			return none, m.unreached(r.from, r.err)
		case r.Taken != "":
			// Without an address, devices tell projects by their names alone.
			return none, &UserError{"「" + r.from.Info.Name + "」上" + r.Taken}
		case target && r.Why != "":
			return none, &UserError{"「" + r.from.Info.Name + "」：" + r.Why}
		case target && r.Project == nil:
			return none, &UserError{"「" + r.from.Info.Name + "」没有说能不能新建，稍后再试"}
		case target:
			plan = *r.Project
			// What the user calls it is for this device to say.
			plan.DeviceID, plan.Device = to, r.from.Info.Name
		}
	}
	if !here {
		if taken := m.nameTaken(category, want); taken != "" {
			return none, &UserError{"「" + m.deviceName(m.self()) + "」上" + taken}
		}
	}
	c, _ := m.opt.Bosses.Get(category)
	plan.Boss = c.Ways.Name
	return plan, nil
}

// canMakeOn says why another device cannot make a project now.
func (m *Manager) canMakeOn(category, id string) error {
	name := m.deviceName(id)
	if in := m.devicesOf(category); len(in) > 0 && !slices.Contains(in, id) {
		c, _ := m.opt.Bosses.Get(category)
		return &UserError{"「" + name + "」不能做「" + c.Ways.Name + "」的事，没有新建"}
	}
	if m.opt.Peers != nil {
		for _, d := range m.opt.Peers.List() {
			switch {
			case d.Info.DeviceID != id:
			case !d.Online:
				return &UserError{"「" + d.Info.Name + "」现在离线，没有新建，也不会等它上线再自动建。问用户是等它上线，还是建在别的设备上"}
			case !d.Info.Hub || !d.Info.MakesProjects:
				return &UserError{"「" + d.Info.Name + "」上的 Rift 是旧版，还不能新建项目。请用户先更新那台设备上的 Rift，或者建在别的设备上"}
			default:
				return nil
			}
		}
	}
	return &UserError{"现在连不上「" + name + "」，没有新建"}
}

// nameTaken says which project of a category here already goes by a name of want; empty when none does.
func (m *Manager) nameTaken(category string, want protocol.NewProject) string {
	for _, p := range m.opt.Workdirs.Projects() {
		if !m.looksAfter(category, p.Path) {
			continue
		}
		for _, name := range []string{p.Name, filepath.Base(p.Path)} {
			if strings.EqualFold(name, want.Name) || strings.EqualFold(name, want.Folder) {
				return "已经有归你管的项目叫「" + name + "」了，在 " + m.tilde(p.Path) + "。没有新建，请换个名字"
			}
		}
	}
	return ""
}

// tilde is a path as the user reads it.
func (m *Manager) tilde(p string) string {
	if home, err := filepath.EvalSymlinks(m.opt.Home); err == nil {
		if rel, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
			return "~/" + rel
		}
	}
	return p
}

// asFarAsReal follows the links of p as far as it is there.
func asFarAsReal(p string) (string, error) {
	real, err := filepath.EvalSymlinks(p)
	if !errors.Is(err, fs.ErrNotExist) {
		return real, err
	}
	// A link that leads nowhere is there itself: what it would lead to is not for a folder of the same name to decide.
	if _, lerr := os.Lstat(p); lerr == nil || filepath.Dir(p) == p {
		return "", err
	}
	up, err := asFarAsReal(filepath.Dir(p))
	return filepath.Join(up, filepath.Base(p)), err
}

// planHere says where on this device a project of a category would be made.
func (m *Manager) planHere(category string, want protocol.NewProject) (protocol.ProjectPlan, error) {
	no := func(why string) (protocol.ProjectPlan, error) { return protocol.ProjectPlan{}, &UserError{why} }
	if err := m.outside(category, "", ""); err != nil {
		return protocol.ProjectPlan{}, err
	}
	c, ok := m.opt.Bosses.Get(category)
	if !ok || m.opt.Home == "" || m.opt.GroupRoot == "" {
		return no("这台设备不能新建项目")
	}
	if _, err := exec.LookPath("git"); err != nil {
		return no("这台设备没有安装 git，没有新建")
	}
	if taken := m.nameTaken(category, want); taken != "" {
		return no(taken)
	}
	home, err := filepath.EvalSymlinks(m.opt.Home)
	if err != nil {
		return no("找不到主目录，没有新建")
	}
	parent := m.opt.GroupRoot
	if want.Parent != "" {
		parent = want.Parent
		if rest, ok := strings.CutPrefix(parent, "~"); ok && (rest == "" || rest[0] == '/') {
			parent = home + rest
		}
		if !filepath.IsAbs(parent) {
			return no("位置要写成 ~/ 开头或完整的路径：" + want.Parent)
		}
		if st, err := os.Stat(parent); err != nil || !st.IsDir() {
			return no("找不到这个文件夹：" + want.Parent + "。没有新建")
		}
	}
	real, err := asFarAsReal(parent)
	if err != nil {
		return no("打不开这个位置：" + parent + "。没有新建")
	}
	dir := filepath.Join(real, want.Folder)
	if why := m.unfit(home, real, dir); why != "" {
		return no(why)
	}
	if why := m.occupied(dir); why != "" {
		return no(why)
	}
	if o := m.opt.Bosses.Of(dir); o != "" && o != category {
		other, _ := m.opt.Bosses.Get(o)
		return no("这个位置以前的项目归「" + other.Ways.Name + "」管，没有新建。请换个文件夹名")
	}
	return protocol.ProjectPlan{Name: want.Name, Path: dir, Place: m.tilde(dir), DeviceID: m.self(), Device: m.deviceName(m.self()), Boss: c.Ways.Name}, nil
}

// unfit says why no project may be made at dir, in parent; both have no links left in them.
func (m *Manager) unfit(home, parent, dir string) string {
	const other = "。请换一个位置；一定要放那里，请用户自己建好文件夹，再到“设置 → 项目”里添加"
	rel, err := filepath.Rel(home, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "只能建在主目录里面" + other
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if strings.EqualFold(parts[0], "Library") || slices.ContainsFunc(parts, func(p string) bool { return strings.HasPrefix(p, ".") }) {
		return "不能建在系统或隐藏的文件夹里" + other
	}
	in := func(root string) bool { return root != "" && workdirs.Within(parent, "", []string{root}) }
	switch {
	case in(m.opt.DataDir) && !workdirs.Within(home, "", []string{m.opt.DataDir}), m.inPrivateFolders(parent, ""):
		return "不能建在 Rift 自己的文件夹里" + other
	case inRepo(parent), workdirs.Within(parent, "", m.opt.Workdirs.All()):
		return "这个位置在另一个项目里面，没有新建。请换一个位置"
	}
	return ""
}

// occupied says what is at dir already; empty when nothing is.
func (m *Manager) occupied(dir string) string {
	st, err := os.Lstat(dir)
	place := m.tilde(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ""
	case err != nil:
		return "打不开这个位置：" + place + "。没有新建"
	case !st.IsDir():
		return "已经有一个文件叫这个名字：" + place + "。没有动它，也没有新建"
	}
	what := "里面的东西看不到"
	if ents, err := os.ReadDir(dir); err == nil {
		what = "是空的"
		if len(ents) > 0 {
			what = fmt.Sprintf("里面有 %d 个文件或文件夹", len(ents))
		}
	}
	return "已经有这个文件夹了：" + place + "，" + what + "。没有动它，也没有新建。问用户是换个文件夹名、用已有的这个（请用户到“设置 → 项目”里添加它，再告诉你归你管），还是先不建"
}

// lookFirst finds out whether what ev asks for can be made before the user is asked, without keeping the task waiting
// for a disk or another device. Caller holds t.mu.
func (m *Manager) lookFirst(t *task, sess agent.Session, ev protocol.Event, req protocol.AgentHubRequest) {
	if t.looking == nil {
		t.looking = map[string]bool{}
	}
	t.looking[ev.RequestID] = true
	from, me := t.t, t.kin
	m.pumps.Go(func() {
		ctx := context.Background()
		plan, err := m.planProject(ctx, from, me, req)
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.sess != sess || !t.looking[ev.RequestID] {
			// The turn is over, or the agent took it back.
			return
		}
		delete(t.looking, ev.RequestID)
		if err != nil {
			err = m.settleRequest(ctx, t, sess, ev, false, inWords(err, "没能查清能不能新建，稍后再试"))
		} else {
			ev.NewProject = &plan
			t.pending[ev.RequestID] = pendingReq{tool: ev.Tool, input: ev.Input, plan: &plan}
			// A client from before knows nothing of the plan; of what the tool is given it shows path alone.
			ev.Input = maps.Clone(ev.Input)
			ev.Input["path"] = "新建项目「" + plan.Name + "」，放在「" + plan.Device + "」的 " + plan.Place + "，归" + plan.Boss + "管"
			if err = m.emit(ctx, t, ev); err == nil {
				err = m.setStatus(ctx, t, protocol.TaskWaiting, "")
			}
		}
		if err != nil {
			log.Printf("ask about a new project of task %s: %v", t.t.ID, err)
		}
	})
}

// hubMakeProject makes the project the user agreed to with plan, there and in no other way.
func (m *Manager) hubMakeProject(ctx context.Context, from protocol.Task, me kin, byOthers bool, plan *protocol.ProjectPlan, req protocol.AgentHubRequest) (string, error) {
	if plan == nil {
		if byOthers {
			return "", &UserError{"这一轮不是用户说的话引起的，不能新建项目。觉得需要就向用户提议"}
		}
		if _, err := m.planProject(ctx, from, me, req); err != nil {
			return "", err
		}
		return "", &UserError{"新建项目要用户在卡片上亲手点同意，在对话里说可以不算"}
	}
	want, err := cleanNewProject(req.NewProject)
	if err != nil {
		return "", err
	}
	want.Path = plan.Path
	category, where := m.categoryOf(me), ""
	if plan.DeviceID == m.self() {
		_, err = m.makeHere(ctx, category, want)
	} else {
		where = "，在「" + plan.Device + "」上"
		if err = m.makeThere(ctx, from, me, category, plan, want); err == nil {
			// The next message is for one that knows of it.
			m.askProjects(ctx, category, 0)
		}
	}
	if err != nil {
		return "", err
	}
	if t, err := m.lock(from.ID); err == nil {
		if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: "已新建项目「" + plan.Name + "」，归" + plan.Boss + "管" + where}); err != nil {
			log.Printf("tell of the new project of task %s: %v", from.ID, err)
		}
		t.mu.Unlock()
	}
	return "已新建项目「" + plan.Name + "」，在「" + plan.Device + "」的 " + plan.Place + "，归你管，现在就能用 start_task 往里派活（project 写「" + plan.Name + "」）。" +
		"只在这一台设备上，没有传到 GitHub。用户已经说了要在里面做什么就接着派，没说就问想先做什么。", nil
}

// makeThere has another device make it. It is asked now or not at all: nothing is kept for a device to do later.
func (m *Manager) makeThere(ctx context.Context, from protocol.Task, me kin, category string, plan *protocol.ProjectPlan, want protocol.NewProject) error {
	if err := m.canMakeOn(category, plan.DeviceID); err != nil {
		return err
	}
	c := protocol.HubCall{ID: "call_" + randHex(12), Caller: m.callerOf(from, me, category, ""), Request: protocol.AgentHubRequest{Action: protocol.HubMakeProject, NewProject: &want}}
	call := func() error {
		ctx, cancel := context.WithTimeout(ctx, startWait)
		defer cancel()
		_, err := m.opt.Peers.Call(ctx, plan.DeviceID, c)
		return err
	}
	err := call()
	var no *UserError
	if err != nil && !errors.As(err, &no) {
		// It may have been made all the same; the same call again does not make two.
		err = call()
	}
	if err == nil {
		return nil
	}
	if errors.As(err, &no) {
		return &UserError{"「" + plan.Device + "」：" + no.Msg}
	}
	log.Printf("make a project on %s: %v", plan.DeviceID, err)
	return &UserError{"「" + plan.Device + "」没有回应，不确定建好了没有。先不要再建；等它连上后用 list_devices 看有没有「" + plan.Name + "」，没有再请用户同意一次"}
}

// makeHere makes the project at want.Path, if that is still where it would go. What it began and could not finish it
// takes away again, but nothing else.
func (m *Manager) makeHere(ctx context.Context, category string, want protocol.NewProject) (plan protocol.ProjectPlan, err error) {
	// Whoever asked may hang up: it is made to the end all the same.
	ctx = context.WithoutCancel(ctx)
	m.makeMu.Lock()
	defer m.makeMu.Unlock()
	if plan, err = m.planHere(category, want); err != nil {
		return plan, err
	}
	dir := plan.Path
	if dir != want.Path {
		return plan, &UserError{"现在会建在 " + plan.Place + "，和用户同意的位置不一样，没有新建。请再请用户看一遍"}
	}
	made, err := makeFolders(filepath.Dir(dir))
	readme := "# " + want.Name + "\n"
	if want.Note != "" {
		readme += "\n" + want.Note + "\n"
	}
	ours, added := false, false
	defer func() {
		if err == nil {
			return
		}
		log.Printf("make the project %s: %v", dir, err)
		why := inWords(err, "没有写进磁盘")
		if added {
			if _, rerr := m.opt.Workdirs.Remove(dir); rerr != nil {
				why += "。它还留在项目列表里，请用户到“设置 → 项目”里移除"
			}
		}
		left := ""
		if ours && !clearNew(dir, readme) {
			left = "，但 " + plan.Place + " 里有没能清掉或不是 Rift 放的东西，留着没动"
		}
		for _, p := range slices.Backward(made) {
			_ = os.Remove(p)
		}
		if left == "" {
			left = "，没有留下东西"
		}
		err = &UserError{"没有建成：" + why + left}
	}()
	if err != nil {
		return plan, &UserError{"建不了文件夹 " + m.tilde(filepath.Dir(dir))}
	}
	// What was made just now may not be where it was planned, if a link came up in its place.
	if real, rerr := filepath.EvalSymlinks(filepath.Dir(dir)); rerr != nil || real != filepath.Dir(dir) {
		return plan, &UserError{"这个位置刚刚变了"}
	}
	// This never takes over what is there, unlike looking first and then making it.
	if merr := os.Mkdir(dir, 0o755); errors.Is(merr, fs.ErrExist) {
		return plan, &UserError{plan.Place + " 刚刚被别的程序建出来了，没有动它"}
	} else if merr != nil {
		return plan, &UserError{"没有权限或磁盘满了，建不了文件夹 " + plan.Place}
	}
	ours = true
	if err := firstCommit(ctx, dir, readme); err != nil {
		return plan, err
	}
	if _, err := m.opt.Workdirs.Add(dir); err != nil {
		return plan, fmt.Errorf("add the project: %w", err)
	}
	added = true
	if want.Name != want.Folder {
		if _, err := m.opt.Workdirs.UpdateProject(dir, want.Name, ""); err != nil {
			return plan, fmt.Errorf("name the project: %w", err)
		}
	}
	m.forgetRepo(dir)
	_, uerr := m.UpdateCategory(ctx, category, protocol.CategoryChange{Ways: &protocol.WaysChange{AddProject: dir}})
	if !slices.Contains(m.projectsOf(category), dir) {
		return plan, errors.Join(errors.New("the boss does not look after it"), uerr)
	}
	if uerr != nil {
		log.Printf("tell the boss of %s: %v", dir, uerr)
	}
	return plan, nil
}

// makeFolders makes dir with what is missing above it, and returns those it made, the outermost first.
func makeFolders(dir string) (made []string, err error) {
	var missing []string
	for p := dir; ; p = filepath.Dir(p) {
		if _, err := os.Lstat(p); err == nil || filepath.Dir(p) == p {
			break
		}
		missing = append(missing, p)
	}
	for _, p := range slices.Backward(missing) {
		if err := os.Mkdir(p, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return made, err
		} else if err == nil {
			made = append(made, p)
		}
	}
	return made, nil
}

// firstCommit makes dir a repository with a page that says what it is. Without a commit no task could get a worktree.
func firstCommit(ctx context.Context, dir, readme string) error {
	if _, err := git(ctx, dir, nil, "init", "--quiet"); err != nil {
		return err
	}
	// Older gits cannot be told the branch when they begin.
	if _, err := git(ctx, dir, nil, "symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "README.md"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("make README.md: %w", err)
	}
	_, err = f.WriteString(readme)
	if err := errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("write README.md: %w", err)
	}
	if _, err := git(ctx, dir, nil, "add", "--", "README.md"); err != nil {
		return err
	}
	// Nobody is there to unlock a signing key or to answer a hook of the user's.
	_, err = git(ctx, dir, byRift, "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "新建项目")
	return err
}

// clearNew takes away what makeHere put into dir, and dir itself if nothing else is in it.
func clearNew(dir, readme string) bool {
	page := filepath.Join(dir, "README.md")
	if b, err := os.ReadFile(page); err == nil && strings.HasPrefix(readme, string(b)) {
		_ = os.Remove(page)
	}
	_ = os.RemoveAll(filepath.Join(dir, ".git"))
	return os.Remove(dir) == nil
}
