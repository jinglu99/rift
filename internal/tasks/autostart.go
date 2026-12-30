package tasks

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	// autoEvery is how often this device looks whether it has nothing to do, and autoIdle how long that has to be so.
	autoEvery = 20 * time.Second
	autoIdle  = 2 * time.Minute
	// maxGen is how many times in a row work done by itself may lead to more of it before the user is asked.
	maxGen = 2
)

const outOfHand = "已经连续自动做了几轮，再往下做先问你一次"

// autoLoop begins what is next on the board while this device has nothing else to do, for the categories that are to.
func (m *Manager) autoLoop(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-m.cloneCtx.Done():
			return
		case <-tick.C:
			if err := m.autoNext(m.cloneCtx); err != nil && m.cloneCtx.Err() == nil {
				log.Printf("begin what is next: %v", err)
			}
		}
	}
}

// autoNext begins one thing if it is time to.
func (m *Manager) autoNext(ctx context.Context) error {
	if m.opt.Bosses == nil || m.closing.Load() {
		return nil
	}
	open, today := map[string]protocol.Category{}, ""
	for _, c := range m.opt.Bosses.List() {
		if !c.Auto.On {
			continue
		}
		if today = m.now().Format(time.DateOnly); m.opt.Bosses.Begun(c.ID, today) < c.Auto.PerDay && m.outside(c.ID, "", "") == nil {
			open[c.ID] = c
		}
	}
	if len(open) == 0 {
		return nil
	}
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	at, err := m.doers(ctx)
	if err != nil {
		return err
	}
	if !m.idle(todos, at.tasks) {
		return nil
	}
	for _, t := range todos {
		main := m.categoryOfProject(t.Project)
		c, ok := open[main]
		// What another boss put there is for that one to give away.
		if ok && t.CategoryID != "" && t.CategoryID != main && m.looksAfter(t.CategoryID, t.Project) {
			continue
		}
		if !ok || t.State != protocol.TodoNext || t.Project == "" || waitsForYes(t) || t.Auto || t.Moving != nil {
			continue
		}
		// It begins, or failed to, in the words of the boss that brought it up.
		if t.Ask != nil && t.Ask.Start != nil || t.Queue != nil {
			continue
		}
		// What was given away goes first.
		if len(inLineFor(todos, c.ID)) > 0 {
			continue
		}
		// It counts even if it cannot be begun: whatever is wrong must not use up the day in the end.
		if err := m.opt.Bosses.Begin(c.ID, today); err != nil {
			return err
		}
		return m.autoStart(ctx, t, c)
	}
	return nil
}

// idle is whether nothing goes on here and has not for a while, and nothing that was begun this way still waits for a
// yes of the user. What the user's own tasks wait for does not count: that may take days.
func (m *Manager) idle(todos []protocol.Todo, tasks map[string]protocol.Task) bool {
	for _, t := range tasks {
		if t.Status == protocol.TaskRunning || t.BackgroundRunning > 0 || t.CutOff != nil && t.CutOff.Going {
			return false
		}
		if at, err := time.Parse(time.RFC3339Nano, t.ActiveAt); err == nil && m.now().Sub(at) < m.opt.AutoIdle {
			return false
		}
	}
	for _, t := range todos {
		if t.Auto && t.State == protocol.TodoDoing && tasks[t.TaskID].Status == protocol.TaskWaiting {
			return false
		}
	}
	return true
}

func (m *Manager) autoStart(ctx context.Context, t protocol.Todo, c protocol.Category) error {
	held, placed, err := m.holdTodo(ctx, t.ID, false)
	if err != nil {
		return err
	}
	if _, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error { t.Auto = true; return nil }); err != nil {
		placed("")
		return err
	}
	if c.Ways.WorkerMode == protocol.PermissionAll {
		c.Ways.WorkerMode = protocol.PermissionAuto
	}
	task, err := m.begin(ctx, held, c, "auto_",
		"动手前先看一遍：其实是重大的（发版、部署、推主分支、删数据、改方向、碰安全和凭证），或者说得不够清楚，就不要做，写清要用户决定什么，然后停下。")
	placed(task.ID)
	if err != nil {
		why := "没能自动开始：" + clipped(inWords(err, "没能建好任务"), 200)
		now, cerr := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error { t.Note = why; return nil })
		if cerr == nil {
			m.boardChanged(now)
		}
		return fmt.Errorf("%s: %w", t.ID, err)
	}
	return nil
}

// StartTodo has a new task do something at once, in the way of the boss that looks after it: the user said so. version,
// unless 0, is what they looked at.
func (m *Manager) StartTodo(ctx context.Context, id string, version int64) (protocol.Todo, error) {
	t, err := m.opt.Store.Todo(ctx, id)
	if err != nil {
		return protocol.Todo{}, err
	}
	if version != 0 && version != t.Version {
		return protocol.Todo{}, todoErr(store.ErrTodoMoved)
	}
	if err := m.stillAtIt(ctx, t); err != nil {
		return protocol.Todo{}, err
	}
	if t.Queue != nil && m.opt.Bosses != nil && (t.State == protocol.TodoNext || t.State == protocol.TodoLater) {
		return m.startLined(ctx, t)
	}
	if t.Ask != nil && t.Ask.Start != nil && (t.State == protocol.TodoNext || t.State == protocol.TodoLater) {
		return m.startAsAsked(ctx, t)
	}
	if t.Project == "" && t.Place != nil && m.opt.Bosses != nil && m.opt.Peers != nil {
		return m.startElsewhere(ctx, t)
	}
	if t.Project == "" {
		return protocol.Todo{}, &UserError{"这件事还没有选项目，先选一个再开始"}
	}
	var c protocol.Category
	if m.opt.Bosses != nil {
		in := m.categoryOfProject(t.Project)
		// Another boss that looks after the project as well put it there: that one hears of it.
		if t.CategoryID != "" && m.looksAfter(t.CategoryID, t.Project) {
			in = t.CategoryID
		}
		c, _ = m.opt.Bosses.Get(in)
	}
	if c.ID == "" {
		like, err := m.lastLike(ctx, t.Project, "")
		if err != nil {
			return protocol.Todo{}, err
		}
		c.Ways.Worker, c.Ways.WorkerMode = cmp.Or(like.Agent, protocol.AgentClaudeCode), protocol.PermissionAuto
	}
	held, placed, err := m.holdTodo(ctx, id, true)
	if err != nil {
		return protocol.Todo{}, err
	}
	if version != 0 && held.Version != version+1 {
		placed("")
		return protocol.Todo{}, todoErr(store.ErrTodoMoved)
	}
	task, err := m.begin(ctx, held, c, "start_", "动手前先看一遍：说得不够清楚，就先问用户，不要猜。")
	placed(task.ID)
	if err != nil {
		return protocol.Todo{}, err
	}
	now, err := m.opt.Store.Todo(ctx, id)
	return m.oneShown(ctx, now, err)
}

// begin makes the task that does t, which is held for it, as c has its work done.
func (m *Manager) begin(ctx context.Context, t protocol.Todo, c protocol.Category, kind, first string) (protocol.Task, error) {
	req := protocol.CreateTaskRequest{Workdir: t.Project, Agent: c.Ways.Worker, PermissionMode: c.Ways.WorkerMode, ClientMsgID: kind + randHex(12),
		Prompt: "做任务板上的这件事：\n" + todoText1(t) + m.settledTalk(ctx, t.ID) + "\n" + first +
			"做完只跑和改动相关的测试，不合并、不推送；最后写出结论：用户能感觉到什么变化，怎么试。" +
			"\n\n（这件事由 Rift 里的任务「任务板」派给你。用 update_status 说明进展。）"}
	pick := m.boardModel(ctx, c, t.Project)
	req.Agent, req.Model, req.ProviderID, req.Effort = pick.Agent, pick.Model, pick.ProviderID, pick.Effort
	// In a folder of its own it gets in nobody's way.
	if o, err := m.WorktreeOptions(ctx, Creator{}, t.Project); err == nil && o.OK {
		req.Worktree = &protocol.NewWorktree{Branch: o.DefaultBranch}
	}
	born := lineage{category: c.ID, giver: protocol.GivenByBoard, title: t.Title, from: []protocol.MessageFrom{{Title: "任务板", Kind: protocol.MessageNote}}}
	// Where there is a boss, it is its work: it hears what came of it, and sees to the rest.
	if c.BossTaskID != "" && c.HomeDeviceID != m.self() {
		born.parent, born.device, born.giver = c.BossTaskID, c.HomeDeviceID, protocol.RoleBoss
	} else if b, err := m.Task(ctx, c.BossTaskID); err == nil && !b.Archived {
		born.parent = b.ID
	}
	return m.create(ctx, Creator{}, req, born)
}

// lastLike is the latest task of the owner in a project with a kind of agent, or with any, for what the user chose there.
func (m *Manager) lastLike(ctx context.Context, project string, kind protocol.AgentKind) (protocol.Task, error) {
	like := protocol.Task{Agent: kind}
	all, err := m.opt.Store.Tasks(ctx)
	for _, x := range all {
		if k := kinOf(x); k.owner && (kind == "" || x.Agent == kind) && x.AgentDeviceID == "" && !k.bossy() && m.projectOf(k.place) == project && x.CreatedAt > like.CreatedAt {
			like = x
		}
	}
	return like, err
}

// genOf is how many times in a row work done by itself has led to what the agent of a task adds now.
func (m *Manager) genOf(ctx context.Context, from protocol.Task, me kin, byOthers bool) (int, error) {
	id, k := from.ID, me
	for range maxDepth {
		if todo := m.doingTodo(id); todo != "" {
			t, err := m.opt.Store.Todo(ctx, todo)
			if err != nil {
				return 0, err
			}
			if t.Auto {
				return t.Gen + 1, nil
			}
			return t.Gen, nil
		}
		if k.parent == "" || k.parentDevice != "" {
			break
		}
		id = k.parent
		k, _ = m.kinship(id)
	}
	if !me.bossy() || !byOthers {
		return 0, nil
	}
	// A boss at it because of what others told it: that may be such work.
	open, err := m.opt.Store.OpenTodos(ctx)
	gen := 0
	for _, t := range open {
		if o, ok := m.kinship(t.TaskID); ok && t.Auto && m.gave(from.ID, me, o) {
			gen = max(gen, t.Gen+1)
		}
	}
	return gen, err
}
