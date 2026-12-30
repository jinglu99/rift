package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/boss"
	"rift/internal/policy"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// Bosses is what this device knows about the categories of the user's business (boss.Store in production).
type Bosses interface {
	List() []protocol.Category
	Get(id string) (protocol.Category, bool)
	// Of is the category a project belongs to; empty when it is in none.
	Of(project string) string
	// AlsoOf are those whose bosses look after it as well.
	AlsoOf(project string) []string
	// Placed is both as the user set them, also for a boss they do without; Place sets them as on another device.
	Placed(project string) (category string, also []string)
	Place(project, category string, also []string) error
	Make(ch protocol.CategoryChange) (protocol.Category, error)
	Update(id string, ch protocol.CategoryChange) (protocol.Category, error)
	Undo(id string) (protocol.Category, error)
	// OfRepo is the category a repository's address belongs to; Sorts is whether any goes by those.
	OfRepo(repo string) string
	Sorts() bool
	// Begin counts one thing a category began by itself on a day, as 2026-12-31; Begun is how many that were.
	Begin(id, day string) error
	Begun(id, day string) int
	// SetBoss has a conversation here be the boss's, and every other hand over to it. HandedOver is whether one
	// is known to have; Lose says that one is no more, with none in its place.
	SetBoss(id, task string) error
	HandedOver(id, task string) bool
	Lose(id, task string) error
	// Stops are what keeps what waits for room from beginning by itself. StopQueue adds one and says whether that is news;
	// SetQueue is the user's own switch, which turned on ends the others as well (decision 0270).
	Stops(id string) []protocol.QueueStop
	StopQueue(id string, stop protocol.QueueStop) (bool, error)
	SetQueue(id string, on bool) error
}

var errNoBosses = &UserError{"这台设备还不支持总管"}

var (
	// bossNever are Claude Code's own tools a boss goes without: it hands work out instead of doing it, and a rule of the
	// user's that lets one through must not change that. Monitor runs commands where the checks made of Bash do not look.
	bossNever = []string{"Write", "Edit", "MultiEdit", "NotebookEdit", "Agent", "Task", "Workflow", "Monitor"}
	// answerNever are those that whoever only answers a question goes without.
	answerNever = append([]string{"Bash", "BashOutput", "KillShell"}, bossNever...)
)

// categoryOf is the category a task belongs to; empty when it is in none.
func (m *Manager) categoryOf(k kin) string {
	if k.bossy() || k.device != "" {
		return k.category
	}
	if m.opt.Bosses == nil {
		return ""
	}
	project := m.projectOf(k.place)
	if k.category != "" && m.looksAfter(k.category, project) {
		return k.category
	}
	return m.categoryOfProject(project)
}

// sees is whether the agent of a task may know of another: what is kept apart must not meet through an agent.
func (m *Manager) sees(viewer, other kin) bool {
	if !other.owner || m.opt.Bosses == nil {
		return other.owner
	}
	mine := m.categoryOf(viewer)
	return mine == m.categoryOf(other) || !other.bossy() && other.device == "" && m.looksAfter(mine, m.projectOf(other.place))
}

// gave is whether the work of o came from task id, or from a boss whose place id has taken.
func (m *Manager) gave(id string, k, o kin) bool {
	if o.parent == id {
		return true
	}
	if !k.bossy() {
		return false
	}
	// There is one boss for all devices, and it may have moved since.
	if p, ok := m.kinship(o.parent); ok && o.parentDevice == "" {
		return p.bossy() && p.category == k.category
	}
	return o.parentRole.Bossy() && m.categoryOf(o) == k.category
}

// inCharge is who hears of work that parent, here, gave: for a boss, whoever is it now, on device when that is another
// one.
func (m *Manager) inCharge(parent string) (device, task string) {
	k, ok := m.kinship(parent)
	switch {
	case ok && k.role == protocol.RoleBossChat && k.archived:
		return m.theBoss(k.category, parent)
	case ok && k.role == protocol.RoleBoss:
		return m.bossNow(k.category, "", parent)
	}
	return "", parent
}

// bossNow is the boss that has taken over from the one of task on device, or that one as far as is known; device is empty
// for this one.
func (m *Manager) bossNow(category, device, task string) (string, string) {
	if m.opt.Bosses == nil || !m.opt.Bosses.HandedOver(category, task) {
		return device, task
	}
	if home, now := m.theBoss(category, ""); now != "" {
		return home, now
	}
	return device, task
}

// theBoss is where the boss of a category is, or none, here, when there is no boss.
func (m *Manager) theBoss(category, none string) (device, task string) {
	if m.opt.Bosses == nil {
		return "", none
	}
	c, ok := m.opt.Bosses.Get(category)
	if !ok || c.BossTaskID == "" {
		return "", none
	}
	if c.HomeDeviceID == m.self() {
		return "", c.BossTaskID
	}
	return c.HomeDeviceID, c.BossTaskID
}

// hears is who is to hear of what became of the work of k.
func (m *Manager) hears(k kin) (device, task string) {
	switch {
	case k.parentDevice == "":
		if _, ok := m.kinship(k.parent); !ok && k.parentRole.Bossy() {
			return m.theBoss(m.categoryOf(k), k.parent)
		}
		return m.inCharge(k.parent)
	case k.parentRole == protocol.RoleBoss:
		return m.bossNow(m.categoryOf(k), k.parentDevice, k.parent)
	}
	return k.parentDevice, k.parent
}

func (m *Manager) bossDir(category string) string {
	return filepath.Join(m.opt.DataDir, "bosses", category)
}

// StartBoss opens the conversation of the category's boss and returns it. With fresh a new one takes over: it hears of
// everything the old one gave away, and goes on in the same ways.
func (m *Manager) StartBoss(ctx context.Context, category string, req protocol.StartBossRequest) (protocol.Task, error) {
	if m.opt.Bosses == nil || m.opt.DataDir == "" {
		return protocol.Task{}, errNoBosses
	}
	m.bossMu.Lock()
	defer m.bossMu.Unlock()
	c, ok := m.opt.Bosses.Get(category)
	if !ok {
		return protocol.Task{}, boss.ErrNotFound
	}
	var old protocol.Task
	err := error(ErrNotFound)
	if c.HomeDeviceID == m.self() {
		old, err = m.Task(ctx, c.BossTaskID)
	} else if c.BossTaskID != "" && !req.Fresh {
		return protocol.Task{}, &UserError{"「" + c.Ways.Name + "」住在「" + m.deviceName(c.HomeDeviceID) + "」，在那里和它说"}
	}
	switch {
	case errors.Is(err, ErrNotFound):
		old = protocol.Task{}
	case err != nil:
		return protocol.Task{}, err
	case !req.Fresh:
		return old, nil
	case old.Status == protocol.TaskRunning || old.Status == protocol.TaskWaiting:
		return protocol.Task{}, &UserError{"「" + c.Ways.Name + "」还在处理事情，先停下它再换"}
	}
	if err := m.outside(category, "", ""); err != nil {
		return protocol.Task{}, err
	}
	providerID, model, effort := old.ProviderID, old.Model, old.Effort
	if req.ProviderID != "" || req.Model != "" || req.Effort != "" {
		providerID, model, effort = strings.TrimSpace(req.ProviderID), strings.TrimSpace(req.Model), req.Effort
	}
	if err := checkEffort(protocol.AgentClaudeCode, effort); err != nil {
		return protocol.Task{}, err
	}
	if err := m.beyondLimit(kin{owner: true, role: protocol.RoleBoss, category: category}, protocol.AgentClaudeCode, providerID); err != nil {
		return protocol.Task{}, &UserError{err.Error() + "，给" + c.Ways.Name + "选一个名单里的模型"}
	}
	if providerID != "" {
		if model == "" {
			return protocol.Task{}, &UserError{"请选择一个供应商的模型"}
		}
		if err := m.providerUsable(ctx, Creator{}, protocol.AgentClaudeCode, providerID, category); err != nil {
			return protocol.Task{}, err
		}
	}
	dir := m.bossDir(category)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return protocol.Task{}, fmt.Errorf("make the boss's folder: %w", err)
	}
	t := &task{pending: map[string]pendingReq{}, t: protocol.Task{
		ID: "t_" + randHex(12), Title: c.Ways.Name, Agent: protocol.AgentClaudeCode, Workdir: dir, PermissionMode: protocol.PermissionAuto,
		Status: protocol.TaskIdle, AgentSessionID: newUUID(), Role: protocol.RoleBoss, CategoryID: category,
		Model: model, ProviderID: providerID, Effort: effort,
	}}
	if t.t, err = m.opt.Store.CreateTask(ctx, t.t); err != nil {
		return protocol.Task{}, err
	}
	m.know(t)
	m.mu.Lock()
	m.tasks[t.t.ID] = t
	m.mu.Unlock()
	if err := m.opt.Bosses.SetBoss(category, t.t.ID); err != nil {
		return protocol.Task{}, err
	}
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	if c.BossTaskID == "" {
		m.newPeers()
	}
	if old.ID != "" {
		if err := m.putAway(ctx, old.ID); err != nil {
			log.Printf("task %s: put away the boss it was: %v", old.ID, err)
		}
	}
	m.rested(snap.ID)
	m.survey()
	return snap, nil
}

// handOver puts away a boss here that another has taken over from, once it is done with what it is at, and passes on
// what it has not been told yet. So it goes with one the user does without.
func (m *Manager) handOver(ctx context.Context, id string) {
	k, ok := m.kinship(id)
	if !ok || !k.bossy() || k.archived || m.opt.Bosses == nil {
		return
	}
	// A talk beside a boss goes with it when the user does without that.
	if k.role == protocol.RoleBoss && !m.opt.Bosses.HandedOver(k.category, id) || k.role == protocol.RoleBossChat && !m.off(k.category) {
		return
	}
	t, err := m.lock(id)
	if err != nil {
		return
	}
	done, err := m.finished(ctx, t)
	t.mu.Unlock()
	if err == nil && done {
		err = m.putAway(ctx, id)
	}
	if err != nil {
		log.Printf("task %s: put away the boss it was: %v", id, err)
	}
}

func (m *Manager) putAway(ctx context.Context, id string) error {
	if err := m.passOnReports(ctx, id); err != nil {
		return err
	}
	if t, err := m.Task(ctx, id); err != nil || t.Archived {
		return err
	}
	_, err := m.SetArchived(ctx, id, true, false)
	return err
}

// passOnReports gives what id has not been told yet to whoever is in charge instead of it.
func (m *Manager) passOnReports(ctx context.Context, id string) error {
	device, task := m.inCharge(id)
	if task == id {
		return nil
	}
	return m.passReports(ctx, id, device, task)
}

// passReports has another conversation told what id has not been told yet, but not what that heard as well.
func (m *Manager) passReports(ctx context.Context, id, device, task string) error {
	all, err := m.opt.Store.Reports(ctx, id)
	if err != nil {
		return err
	}
	var has []int64
	for _, r := range all {
		if device == "" && m.hasReport(ctx, task, r.From) {
			has = append(has, r.Seq)
		}
	}
	if err := m.opt.Store.StandIn(ctx, id, has, m.isTalk(id)); err != nil {
		return err
	}
	if device == "" {
		err = m.opt.Store.MoveReports(ctx, id, task)
		m.rested(task)
		return err
	}
	err = m.opt.Store.MoveReportsAway(ctx, id, device, task)
	m.pumps.Go(func() { m.sendOut(context.Background()) })
	return err
}

// aside leaves one line in the boss's own conversation on what came back to one beside it, and has the boss know of it
// when it is next spoken to.
func (m *Manager) aside(ctx context.Context, chat string, from protocol.MessageFrom) {
	k, ok := m.kinship(chat)
	if !ok || k.role != protocol.RoleBossChat {
		return
	}
	device, id := m.theBoss(k.category, "")
	if id == "" || device != "" || m.hasReport(ctx, id, from) {
		return
	}
	c, err := m.Task(ctx, chat)
	if err != nil {
		return
	}
	t, err := m.lock(id)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	line := fmt.Sprintf("「%s」%s，在单独聊的「%s」里", from.Title, kindWords[from.Kind], c.Title)
	t.heard = append(t.heard, line+"（"+c.ID+"）。用户在那里看结果、作决定，不用你转述")
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: line, From: []protocol.MessageFrom{{TaskID: c.ID, Title: c.Title, Kind: from.Kind}}}); err != nil {
		log.Printf("task %s: note what came back to %s: %v", id, chat, err)
	}
}

// BossesChanged looks at the bosses here again after another device had something new to say of them: one may have
// handed over, or is to work in other ways.
func (m *Manager) BossesChanged(ctx context.Context) {
	if m.opt.Bosses == nil || m.closing.Load() {
		return
	}
	m.replaced(ctx)
	m.keepToLimits(ctx)
	// What waits in line may be allowed now what it was refused before.
	m.lineAgain()
	for _, id := range m.bossesHere() {
		k, _ := m.kinship(id)
		if c, ok := m.opt.Bosses.Get(k.category); ok && c.BossTaskID == id {
			if err := m.newWays(ctx, c); err != nil {
				log.Printf("task %s: go on in other ways: %v", id, err)
			}
		}
	}
}

func (m *Manager) bossesHere() []string {
	m.kinMu.Lock()
	defer m.kinMu.Unlock()
	var out []string
	for id, k := range m.kins {
		if k.bossy() && !k.archived {
			out = append(out, id)
		}
	}
	return out
}

// off is whether the user does without the boss of a category.
func (m *Manager) off(category string) bool {
	if m.opt.Bosses == nil {
		return false
	}
	c, ok := m.opt.Bosses.Get(category)
	return ok && c.Off
}

// leaderless is whether a boss gave k its work and there is none any more: what came of it is for the user to hear.
func (m *Manager) leaderless(k kin) bool {
	if role, given := m.givenBy(k); !given || !role.Bossy() || m.opt.Bosses == nil {
		return false
	}
	if _, boss := m.theBoss(m.categoryOf(k), ""); boss != "" {
		return false
	}
	// The talk beside it that gave the work may go on.
	p, ok := m.kinship(k.parent)
	return k.parentDevice != "" || !ok || p.archived
}

// forTheUser has the user look at what was done for bosses they do without: nobody else would tell them.
func (m *Manager) forTheUser(ctx context.Context) error {
	if m.opt.Bosses == nil || !slices.ContainsFunc(m.opt.Bosses.List(), func(c protocol.Category) bool { return c.Off }) {
		return nil
	}
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	for _, t := range todos {
		if t.State != protocol.TodoDoing || t.Ready != "" || t.Result == "" {
			continue
		}
		category := m.categoryOfProject(t.Project)
		if k, ok := m.kinship(t.TaskID); ok {
			category = m.categoryOf(k)
		}
		if !m.off(category) {
			continue
		}
		now, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error {
			if t.State == protocol.TodoDoing && t.Result != "" && t.Ready == "" {
				t.Ready = lookAndSay
			}
			return nil
		})
		if err != nil {
			return err
		}
		m.boardChanged(now)
	}
	return nil
}

// forgetBosses drops the bosses said to be here whose conversation is no more: one deleted by a riftd that did not note
// it, which the other devices would take for one at work.
func (m *Manager) forgetBosses() {
	if m.opt.Bosses == nil {
		return
	}
	for _, c := range m.opt.Bosses.List() {
		for _, b := range c.Bosses {
			if _, ok := m.kinship(b.TaskID); ok || b.DeviceID != m.self() {
				continue
			}
			if err := m.opt.Bosses.Lose(c.ID, b.TaskID); err != nil {
				log.Printf("task %s: note that the boss is gone: %v", b.TaskID, err)
			}
		}
	}
}

// replaced puts away the bosses here that another device took over from.
func (m *Manager) replaced(ctx context.Context) {
	for _, id := range m.bossesHere() {
		m.handOver(ctx, id)
	}
	// What waits for another device may be for another one now.
	m.sendOut(ctx)
	if m.opt.Bosses != nil {
		m.letDown(ctx)
	}
	if err := m.forTheUser(ctx); err != nil {
		log.Printf("show what bosses that are gone had done: %v", err)
	}
}

// guide is what t's agent is told about its place among the others; empty for most tasks. Caller holds t.mu or owns t.
func (m *Manager) guide(t *task) string {
	if !t.kin.bossy() || m.opt.Bosses == nil {
		return ""
	}
	c, ok := m.opt.Bosses.Get(t.kin.category)
	if !ok {
		return ""
	}
	if t.kin.role == protocol.RoleBossChat {
		return boss.ChatGuide(c, m.projectsKnown(c.ID), m.otherBosses(c.ID)) + m.modelsText(c)
	}
	return boss.Guide(c, m.projectsKnown(c.ID), m.otherBosses(c.ID)) + m.modelsText(c)
}

// modeOf is what t may do without asking. A boss has no mode of its own: its commands go by what the user lets the tasks
// it hands out do, as it could have one of them run the same (decision 0242). Caller holds t.mu.
func (m *Manager) modeOf(t *task) protocol.PermissionMode {
	mode := t.t.PermissionMode
	if t.kin.bossy() {
		mode = protocol.PermissionAsk
		if c, ok := m.bossOf(t.kin); ok {
			mode = c.Ways.WorkerMode
		}
	}
	// Until the user approves the plan nothing is approved on their behalf (decision 0046).
	if t.t.PlanMode {
		mode = protocol.PermissionAsk
	}
	return mode
}

// decideBoss says what a boss may do besides reaching other tasks and running commands: look at the projects it looks
// after, ask the user, remember. Files are for the tasks it hands work to. Caller holds t.mu.
func (m *Manager) decideBoss(t *task, tool string, input map[string]any) (policy.Outcome, string) {
	if p, ok := policy.ToolPath(tool, input); ok && policy.ReadOnly(tool) {
		roots := []string{t.t.Workdir}
		roots = append(roots, m.projectsOf(t.kin.category)...)
		// What the user sent it that is no image reaches it as a path.
		if p == "" || workdirs.Within(p, t.t.Workdir, roots) || m.allowedTaskAttachment(t.t.ID, p, t.t.Workdir) {
			return policy.Allow, ""
		}
		if inByName(p, t.t.Workdir, roots) {
			return policy.Deny, "这是个快捷方式，指向项目外面，看不到：" + p
		}
		if on := m.onAnother(t.kin, p); on != "" {
			return policy.Deny, "这个项目归你管，但在「" + on + "」上，这台设备打不开。要看就派一个任务去看：" + p
		}
		return policy.Deny, "这里不归你管，看不到：" + p
	}
	switch {
	case tool == policy.AskUserQuestion, tool == policy.ExitPlanMode, tool == "WebFetch", tool == "WebSearch", strings.HasPrefix(tool, "mcp__") && !strings.HasPrefix(tool, "mcp__rift__"):
		return policy.Ask, ""
	case tool == policy.SendImage, tool == policy.ViewImage, tool == policy.ListEnv, policy.MemoryTool(tool), tool == "TodoWrite",
		// Only its own commands in the background can be reached with these.
		tool == "BashOutput", tool == "KillShell", tool == "TaskOutput", tool == "TaskStop":
		return policy.Allow, ""
	}
	return policy.Deny, "总管不用这个工具。写代码、改文件和要做很久的事，用 start_task 派给一个任务去做"
}

// inByName is whether p is inside one of roots going by its name alone, wherever links lead.
func inByName(p, base string, roots []string) bool {
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p)
	return slices.ContainsFunc(roots, func(r string) bool {
		return p == r || strings.HasPrefix(p, r+string(filepath.Separator))
	})
}

// loosens is whether ch lets boss t do more than it may now. Caller holds t.mu.
func (m *Manager) loosens(t *task, ch *protocol.WaysChange) bool {
	c, ok := m.opt.Bosses.Get(t.kin.category)
	return ok && ch != nil && boss.Loosens(c, m.cleanWays(*ch))
}

// cleanWays has the project by the path the device knows it by.
func (m *Manager) cleanWays(ch protocol.WaysChange) protocol.WaysChange {
	if ch.AddProject != "" {
		if p, err := m.findProject(ch.AddProject, m.opt.Workdirs.Projects()); err == nil {
			ch.AddProject = p
		}
	}
	return ch
}

// hubWays reads or changes how a boss works; agreed is whether the user said yes to just this change.
func (m *Manager) hubWays(ctx context.Context, from protocol.Task, ch *protocol.WaysChange, agreed bool) (string, error) {
	c, ok := m.opt.Bosses.Get(from.CategoryID)
	if !ok {
		return "", boss.ErrNotFound
	}
	if ch == nil || *ch == (protocol.WaysChange{}) {
		m.askProjects(ctx, c.ID, 0)
		return "你现在的做法：\n" + boss.Describe(c, m.projectsKnown(c.ID)), nil
	}
	clean := m.cleanWays(*ch)
	if clean.Queue != nil {
		h, err := m.SetQueue(ctx, from.CategoryID, *clean.Queue)
		if err != nil {
			return "", err
		}
		if clean.Queue = nil; clean == (protocol.WaysChange{}) {
			if !*ch.Queue {
				return fmt.Sprintf("好，排着的 %d 件先不自动开始，等用户说接着排。", h.Waiting), nil
			}
			return fmt.Sprintf("好，接着自动开始。现在在做 %d / %d，还排着 %d 件。", len(h.Busy), h.Limit, h.Waiting), nil
		}
	}
	far, taken := "", ""
	var at []spot
	if clean.AddProject != "" && !m.isHere(clean.AddProject) {
		var err error
		if at, err = m.takeable(kinOf(from), clean.AddProject); err != nil {
			m.askProjects(ctx, c.ID, 0)
			if at, err = m.takeable(kinOf(from), clean.AddProject); err != nil {
				return "", err
			}
		}
		if !agreed {
			// It was not known of when the user would have been asked.
			return "", &UserError{"「" + clean.AddProject + "」在「" + at[0].name + "」上，刚刚才问到。再调用一次，用户点了确认就归你管"}
		}
		far, clean.AddProject = clean.AddProject, ""
	}
	next, err := c, error(nil)
	if far == "" || clean != (protocol.WaysChange{}) {
		next, err = m.UpdateCategory(ctx, from.CategoryID, protocol.CategoryChange{Ways: &clean})
	}
	var bad *boss.ValidationError
	if errors.As(err, &bad) {
		return "", &UserError{bad.Msg}
	}
	if err != nil {
		return "", err
	}
	if far != "" {
		if taken, err = m.takeFar(ctx, kinOf(from), far, at); err != nil {
			return "", err
		}
	}
	if t, err := m.lock(from.ID); err == nil {
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: next.Ways.Name + "的做法已修改：" + changed(*ch)})
		t.mu.Unlock()
	}
	return taken + "已改好，从现在起这样做：\n" + boss.Describe(next, m.projectsKnown(next.ID)), nil
}

// hubMakeBoss makes a boss the user agreed to, on this device, with the model of the conversation they asked in.
func (m *Manager) hubMakeBoss(ctx context.Context, from protocol.Task, byOthers bool, want *protocol.NewBoss) (string, error) {
	there := m.Categories()
	if want == nil || strings.TrimSpace(want.Name) == "" {
		var b strings.Builder
		b.WriteString("用户现有的总管：\n")
		for _, c := range there {
			state := "在工作"
			if c.Off {
				state = "停用了"
			} else if c.BossTaskID == "" {
				state = "还没开始工作"
			}
			fmt.Fprintf(&b, "- %s：负责%s，%s\n", c.Ways.Name, c.Name, state)
		}
		return b.String(), nil
	}
	if byOthers {
		return "", &UserError{"这一轮不是用户说的话引起的，不能新建总管。觉得需要就向用户提议"}
	}
	name, duty := strings.TrimSpace(want.Name), strings.TrimSpace(want.Duty)
	for _, c := range there {
		if c.Ways.Name == name {
			return "", &UserError{"已经有叫「" + name + "」的总管了，换个名字，或者请用户直接找它"}
		}
	}
	mine, also := []string{}, []string{}
	var shared []string
	for _, p := range want.Projects {
		path, err := m.findProject(p, m.opt.Workdirs.Projects())
		if err != nil {
			return "", &UserError{"这台设备上没有「" + p + "」这个项目。可以先不写项目，建好后再交给它"}
		}
		main := m.categoryOfProject(path)
		if main == "" {
			mine = append(mine, path)
			continue
		}
		// It stays with the one that has it; the new one looks after it as well.
		also = append(also, path)
		if c, ok := m.opt.Bosses.Get(main); ok {
			shared = append(shared, "「"+filepath.Base(path)+"」和"+c.Ways.Name+"一起负责")
		}
	}
	if duty == "" {
		duty = name
	}
	ch := protocol.CategoryChange{Name: &duty, Ways: &protocol.WaysChange{Name: &name}, Projects: &mine, Also: &also}
	if err := m.fits("", ch); err != nil {
		return "", err
	}
	c, err := m.MakeCategory(ch)
	var bad *boss.ValidationError
	if errors.As(err, &bad) {
		return "", &UserError{bad.Msg}
	}
	if err != nil {
		return "", err
	}
	req := protocol.StartBossRequest{}
	if from.Agent == protocol.AgentClaudeCode {
		req.ProviderID, req.Model, req.Effort = from.ProviderID, from.Model, from.Effort
	}
	out := "已建好总管「" + name + "」，负责" + c.Name + "。"
	if len(shared) > 0 {
		out += strings.Join(shared, "，") + "。"
	}
	if _, err := m.StartBoss(ctx, c.ID, req); err != nil {
		return out + "但它还没开始工作：" + err.Error() + "。请用户到“设置 → 总管”里让它开始。", nil
	}
	return out + "它住在这台设备上，已经可以说话了：告诉用户在左边的“总管”里点它，或者新建时选它。头像、做法和管哪些项目在“设置 → 总管”里改。", nil
}

// changed names what a change is about.
func changed(ch protocol.WaysChange) string {
	var out []string
	for _, f := range []struct {
		on   bool
		name string
	}{{ch.Name != nil, "名字"}, {ch.Style != nil, "做事风格"}, {ch.Talk != nil, "说话方式"}, {ch.Batch != nil, "攒批合并"}, {ch.Worker != nil, "默认派给谁"}, {ch.WorkerMode != nil, "派出去的权限"},
		{ch.Hands != nil, "同时做几件"}, {ch.Quiet != nil, "免打扰"}, {ch.AddWish != "", "记下要求「" + ch.AddWish + "」"}, {ch.DropWish != "", "去掉要求「" + ch.DropWish + "」"},
		{ch.AddProject != "", "加入项目 " + filepath.Base(ch.AddProject)}} {
		if f.on {
			out = append(out, f.name)
		}
	}
	return strings.Join(out, "、")
}

// Categories lists the categories; UpdateCategory and UndoCategory change one, which its boss hears of the next time it
// is spoken to.
func (m *Manager) Categories() []protocol.Category {
	if m.opt.Bosses == nil {
		return []protocol.Category{}
	}
	list := m.opt.Bosses.List()
	for i, c := range list {
		list[i] = m.whole(c)
		// The user may have deleted its conversation.
		if _, ok := m.kinship(c.BossTaskID); !ok && c.HomeDeviceID == m.self() {
			list[i].BossTaskID, list[i].HomeDeviceID = "", ""
		}
	}
	return list
}

// knownProjects refuses a change that names a folder which is no project here.
func (m *Manager) knownProjects(ch protocol.CategoryChange) error {
	var all []string
	for _, l := range []*[]string{ch.Projects, ch.Also} {
		if l != nil {
			all = append(all, *l...)
		}
	}
	for _, p := range all {
		if !slices.ContainsFunc(m.opt.Workdirs.Projects(), func(x protocol.Project) bool { return x.Path == p }) {
			return &UserError{"没有这个项目：" + p}
		}
	}
	return nil
}

// MakeCategory adds a category.
func (m *Manager) MakeCategory(ch protocol.CategoryChange) (protocol.Category, error) {
	if m.opt.Bosses == nil {
		return protocol.Category{}, errNoBosses
	}
	if err := m.knownProjects(ch); err != nil {
		return protocol.Category{}, err
	}
	m.FollowProjects()
	c, err := m.opt.Bosses.Make(ch)
	m.FollowProjects()
	return m.whole(c), err
}

func (m *Manager) UpdateCategory(ctx context.Context, id string, ch protocol.CategoryChange) (protocol.Category, error) {
	if m.opt.Bosses == nil {
		return protocol.Category{}, errNoBosses
	}
	m.FollowProjects()
	if now, ok := m.opt.Bosses.Get(id); ok {
		ch.Projects, ch.Also = boss.Rebase(ch.Projects, ch.ProjectsWere, now.Projects), boss.Rebase(ch.Also, ch.AlsoWere, now.Also)
	}
	if err := m.knownProjects(ch); err != nil {
		return protocol.Category{}, err
	}
	if err := m.fits(id, ch); err != nil {
		return protocol.Category{}, err
	}
	if err := m.limitFits(ctx, id, ch); err != nil {
		return protocol.Category{}, err
	}
	if ch.Models != nil {
		l := m.withHosts(ctx, *ch.Models)
		ch.Models = &l
	}
	c, err := m.opt.Bosses.Update(id, ch)
	if err != nil {
		return c, err
	}
	m.FollowProjects()
	if ch.Models != nil || ch.Projects != nil || ch.Also != nil || ch.Ways != nil && ch.Ways.AddProject != "" {
		m.keepToLimits(context.WithoutCancel(ctx))
	}
	if ch.Name != nil || ch.Off != nil || ch.Ways != nil && ch.Ways.Name != nil {
		m.newPeers()
	}
	// There may be more room now, a boss again, or a model that was refused before.
	m.lineAgain()
	return m.whole(c), m.newWays(ctx, c)
}

func (m *Manager) UndoCategory(ctx context.Context, id string) (protocol.Category, error) {
	if m.opt.Bosses == nil {
		return protocol.Category{}, errNoBosses
	}
	m.FollowProjects()
	was, _ := m.opt.Bosses.Get(id)
	c, err := m.opt.Bosses.Undo(id)
	if err != nil {
		return c, err
	}
	if err := m.limitFits(ctx, id, protocol.CategoryChange{Devices: &c.Devices}); err != nil {
		_, back := m.opt.Bosses.Update(id, protocol.CategoryChange{Devices: &was.Devices})
		return c, errors.Join(err, back)
	}
	m.FollowProjects()
	m.keepToLimits(context.WithoutCancel(ctx))
	m.lineAgain()
	return m.whole(c), m.newWays(ctx, c)
}

func (m *Manager) newWays(ctx context.Context, c protocol.Category) error {
	t, err := m.lock(c.BossTaskID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	t.stale = true
	named := t.t.Title == c.Ways.Name
	t.mu.Unlock()
	if named {
		return nil
	}
	_, err = m.SetTitle(ctx, c.BossTaskID, c.Ways.Name)
	return err
}

// waysKey tells one change from another, so that a yes is for just the one the user saw.
func waysKey(ch *protocol.WaysChange) string {
	b, _ := json.Marshal(ch)
	return string(b)
}
