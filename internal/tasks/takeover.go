package tasks

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// Other ways for a thing to go to another device than a boss giving it away (decision 0281): the user begins it there, a
// task there takes it, or a boss there has it wait in line. All of them go the way of decision 0278: the device that keeps
// it notes whom it goes to, that one fetches it, and what became of it is found out from both boards.

// handedFor is how long a device that was handed something may take to fetch it before anybody asks.
const handedFor = time.Minute

// HandTodo hands a thing to another device for the user to begin it there, which is to agree to it. Without a device it
// finds out what became of that.
func (m *Manager) HandTodo(ctx context.Context, id string, req protocol.TodoHand) (protocol.Todo, error) {
	t, err := m.opt.Store.Todo(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNoTodo) && req.DeviceID == "" {
			// It has arrived.
			return protocol.Todo{ID: id, State: protocol.TodoDropped, Column: protocol.ColumnDone}, nil
		}
		return t, err
	}
	if req.DeviceID == "" {
		if t.Moving == nil {
			return m.oneShown(ctx, t, nil)
		}
		if err := m.findMove(ctx, t); err != nil && !errors.Is(err, store.ErrTodoMoved) {
			return protocol.Todo{}, err
		}
		now, err := m.opt.Store.Todo(ctx, id)
		if errors.Is(err, store.ErrNoTodo) {
			t.State, t.Moving, t.Column = protocol.TodoDropped, nil, protocol.ColumnDone
			return t, nil
		}
		return m.oneShown(ctx, now, err)
	}
	if err := m.mayGoTo(t, req.DeviceID); err != nil {
		return protocol.Todo{}, err
	}
	mv := protocol.TodoMove{DeviceID: req.DeviceID, TaskID: "t_" + randHex(12), At: m.now().UTC().Format(time.RFC3339Nano), ByUser: true}
	now, err := m.opt.Store.ChangeTodo(ctx, id, req.Version, func(t *protocol.Todo) error {
		free := *t
		if err := takeable(&free, true); err != nil {
			return err
		}
		mv.Agreed = free.Approved && !t.Approved
		t.Approved, t.Moving = free.Approved, &mv
		if t.State == protocol.TodoLater {
			t.State = protocol.TodoNext
			mv.Later = true
		}
		return nil
	})
	return m.oneShown(ctx, now, err)
}

// mayGoTo says why t cannot go to a device.
func (m *Manager) mayGoTo(t protocol.Todo, device string) error {
	name := "「" + m.deviceName(device) + "」"
	if m.opt.Peers == nil {
		return &UserError{"这台设备没有登录，不能交给别的设备"}
	}
	if m.opt.Peers.Unlisted() {
		return &UserError{"还没连上服务端，找不到" + name + "，稍后再试"}
	}
	peers := m.opt.Peers.List()
	i := slices.IndexFunc(peers, func(d protocol.Device) bool { return d.Info.DeviceID == device })
	if i < 0 {
		return &UserError{name + "已经不在账号里"}
	}
	category := t.CategoryID
	if t.Project != "" && (category == "" || !m.looksAfter(category, t.Project)) {
		category = m.categoryOfProject(t.Project)
	}
	if in := m.devicesOf(category); len(in) > 0 && !slices.Contains(in, device) {
		return &UserError{name + m.notFor(category)}
	}
	switch {
	case !peers[i].Online:
		return &UserError{name + "离线，上线后才能在那里开始"}
	case !peers[i].Info.MovesTodos || !peers[i].Info.HandsTodos:
		return &UserError{name + "上的 Rift 是旧版，接不全这件事，没有交过去。更新那台设备上的 Rift，或者换一台做"}
	}
	return nil
}

// handTo hands what is free to a device that asked for it.
func (m *Manager) handTo(ctx context.Context, me kin, said string, h protocol.TodoHandover) error {
	if !newTaskID.MatchString(h.TaskID) {
		return &UserError{"请求格式不对"}
	}
	t, err := m.visibleTodo(ctx, me, h.TodoID)
	if err != nil {
		return err
	}
	if me.bossy() {
		err = m.mayTakeUp(ctx, t, said)
	} else {
		err = m.stillAtIt(ctx, t)
	}
	if err != nil {
		return err
	}
	now, err := m.opt.Store.ChangeTodo(ctx, h.TodoID, 0, func(t *protocol.Todo) error {
		free := *t
		if err := takeable(&free, false); err != nil {
			return err
		}
		t.Moving = &protocol.TodoMove{DeviceID: me.device, TaskID: h.TaskID, At: m.now().UTC().Format(time.RFC3339Nano)}
		return nil
	})
	if err == nil {
		m.boardChanged(now)
	}
	return todoErr(err)
}

// tellHanded tells the boss what it need no longer see to: the user began it on another device themselves.
func (m *Manager) tellHanded(ctx context.Context, t protocol.Todo, task string) {
	mv := *t.Moving
	if mv.From != "" || task == "" {
		return
	}
	if ask := m.askOf(t); mv.Agreed && ask != nil {
		t.Ask = ask
		m.passOnAnswer(ctx, t, protocol.TodoAnswer{Said: protocol.SaidYes, TaskID: task, DeviceID: mv.DeviceID})
		return
	}
	if t.Queue == nil || t.Queue.Off {
		return
	}
	o, err := m.lock(t.Queue.Start.Caller.TaskID)
	if err != nil {
		return
	}
	defer o.mu.Unlock()
	line := "「" + t.Title + "」已经在「" + m.deviceName(mv.DeviceID) + "」上开始，不再排队"
	o.heard = append(o.heard, line+"（"+task+"）。不要再派")
	if err := m.emit(ctx, o, protocol.Event{Type: protocol.EventNotice, Text: line}); err != nil {
		log.Printf("task %s: note that %s began elsewhere: %v", o.t.ID, t.ID, err)
	}
}

// createMoved is CreateAs for a thing that was handed to this device.
func (m *Manager) createMoved(ctx context.Context, by Creator, req protocol.CreateTaskRequest) (protocol.Task, error) {
	dir := m.projectOf(req.Workdir)
	h := protocol.TodoHandover{Ask: protocol.HandoverGive, TodoID: req.TodoID, TaskID: req.TodoTaskID}
	me := kin{owner: true, category: m.categoryOfProject(dir), device: req.TodoDeviceID}
	var task protocol.Task
	// The page may close; what has begun to come is taken in.
	ctx = context.WithoutCancel(ctx)
	err := m.takeIn(ctx, me, h, func(ctx context.Context) (protocol.Todo, []protocol.TodoTalk, error) {
		t, talk, err := m.fetchThing(ctx, me, h, protocol.HubCaller{TaskID: h.TaskID, Mode: protocol.PermissionAuto})
		t.Project, t.TaskID = dir, h.TaskID
		if t.Begin == nil {
			t.Begin = &protocol.TodoBegin{}
		}
		t.Begin.Request, t.Begin.At = req, m.now().UTC().Format(time.RFC3339Nano)
		return t, talk, err
	}, func(ctx context.Context, _ protocol.Todo) (err error) {
		task, err = m.create(ctx, by, req, lineage{id: h.TaskID})
		return err
	})
	if err == nil && task.ID == "" {
		task, err = m.Task(ctx, h.TaskID)
	}
	if err != nil {
		var no *UserError
		if !errors.As(err, &no) {
			log.Printf("begin %s, which %s keeps: %v", req.TodoID, req.TodoDeviceID, err)
			err = &UserError{"没能开始，还没核对清这件事在哪台设备上。过一会儿看看任务板"}
		}
		return protocol.Task{}, err
	}
	m.sayDone(ctx, me.device, protocol.HubCaller{TaskID: h.TaskID, Mode: protocol.PermissionAuto}, h)
	return task, nil
}

const (
	// againFor is how long after the user began something riftd goes on with it by itself. Later they may have thought better
	// of it.
	againFor = 10 * time.Minute
	// notBegun begins the note on a thing the user began that did not: clients know it by that (shared/board.ts).
	notBegun = "没有开始："
	hadNote  = "\n原来的备注："
)

// withoutWhy is a note without why the thing did not begin.
func withoutWhy(note string) string {
	if !strings.HasPrefix(note, notBegun) {
		return note
	}
	_, old, _ := strings.Cut(note, hadNote)
	return old
}

func whyNotBegun(t *protocol.Todo, why string) {
	old := withoutWhy(t.Note)
	t.Note = notBegun + why + "。要做的话再点一次开始"
	if old != "" {
		t.Note += hadNote + old
	}
}

// cutShort is whether riftd was stopped while it made the task the user began t with, and may go on with that: the agent
// gets its first message only once the task is stored, so nothing of it was done. What it cannot go on with is put back.
// It is called as riftd starts.
func (m *Manager) cutShort(ctx context.Context, t protocol.Todo) (bool, error) {
	b := t.Begin
	if b == nil || t.TaskID != t.Came {
		return false, nil
	}
	if b.Again || m.since(b.At) >= againFor {
		return true, m.giveUp(ctx, t, "这台设备上的 Rift 当时重启了")
	}
	m.moveMu.Lock()
	defer m.moveMu.Unlock()
	// To whoever asks it is just coming in.
	m.arriving[t.ID] = true
	m.again = append(m.again, t.ID)
	return true, nil
}

// giveUp puts back what the user began and riftd cannot begin. Their yes was to that one time.
func (m *Manager) giveUp(ctx context.Context, t protocol.Todo, why string) error {
	now, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(x *protocol.Todo) error {
		b := x.Begin
		if b == nil || x.State != protocol.TodoDoing || x.TaskID != t.TaskID {
			return store.ErrTodoMoved
		}
		if err := putBack(x); err != nil {
			return err
		}
		x.LastTaskID = ""
		if b.Agreed {
			x.Approved = false
		}
		if b.Later {
			x.State = protocol.TodoLater
		}
		whyNotBegun(x, clipped(why, 200))
		return nil
	})
	if errors.Is(err, store.ErrTodoMoved) || errors.Is(err, store.ErrNoTodo) {
		return nil
	}
	if err == nil {
		m.boardChanged(now)
	}
	return err
}

// beginAgain goes on with what the user began here just before riftd was stopped.
func (m *Manager) beginAgain(ctx context.Context) {
	m.moveMu.Lock()
	list := m.again
	m.again = nil
	m.moveMu.Unlock()
	var left []string
	for _, id := range list {
		if ctx.Err() != nil || m.closing.Load() {
			return
		}
		t, settled, err := m.beginOnce(ctx, id)
		if err != nil {
			log.Printf("go on with beginning %s: %v", id, err)
		}
		if !settled {
			left = append(left, id)
			continue
		}
		m.moveMu.Lock()
		delete(m.arriving, id)
		m.moveMu.Unlock()
		if b := t.Begin; b != nil && m.opt.Peers != nil {
			m.sayDone(ctx, b.Request.TodoDeviceID, protocol.HubCaller{TaskID: t.Came, Mode: protocol.PermissionAuto}, protocol.TodoHandover{TodoID: id, TaskID: t.Came})
		}
	}
	m.moveMu.Lock()
	m.again = append(m.again, left...)
	m.moveMu.Unlock()
}

// beginOnce is that for the thing with id, as it was; settled is false while it has to wait.
func (m *Manager) beginOnce(ctx context.Context, id string) (t protocol.Todo, settled bool, err error) {
	t, err = m.opt.Store.Todo(ctx, id)
	if err != nil {
		return t, errors.Is(err, store.ErrNoTodo), err
	}
	b := t.Begin
	if b == nil || t.State != protocol.TodoDoing || t.TaskID != t.Came {
		// The user did something else with it.
		return t, true, nil
	}
	if m.since(b.At) >= againFor {
		return t, true, m.giveUp(ctx, t, "这台设备上的 Rift 当时重启了")
	}
	if m.opt.Peers == nil || m.opt.Peers.Unlisted() || !m.agentThere(b.Request.AgentDeviceID) {
		return t, false, nil
	}
	if t.Major != "" && !t.Approved {
		return t, true, m.giveUp(ctx, t, "它是重大的，要你先同意")
	}
	tried := *b
	tried.Again = true
	if t, err = m.opt.Store.ChangeTodo(ctx, id, t.Version, func(x *protocol.Todo) error { x.Begin = &tried; return nil }); err != nil {
		return t, false, err
	}
	req := b.Request
	// The one of before is taken.
	req.ClientMsgID = "again_" + t.Came
	_, err = m.create(ctx, Creator{}, req, lineage{id: t.Came})
	made, serr := m.made(ctx, t.Came)
	switch {
	case serr != nil:
		return t, true, serr
	case !made && ctx.Err() == nil:
		err = m.giveUp(ctx, t, inWords(err, "没能建好任务"))
	case made:
		m.boardChanged(t)
	}
	return t, true, err
}

// agentThere is whether the device whose agent a task is to use can be reached; empty is this one.
func (m *Manager) agentThere(device string) bool {
	return device == "" || device == m.self() || slices.ContainsFunc(m.opt.Peers.List(), func(d protocol.Device) bool { return d.Online && d.Info.DeviceID == device })
}

// made is whether there is a task with that id, stored: one that failed to begin is known here for a while all the same.
func (m *Manager) made(ctx context.Context, id string) (bool, error) {
	_, err := m.opt.Store.Task(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// sayDone has the device something came from look for itself, so that it does not stand there as on its way for longer
// than it is.
func (m *Manager) sayDone(ctx context.Context, device string, by protocol.HubCaller, h protocol.TodoHandover) {
	h.Ask = protocol.HandoverDone
	m.pumps.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookWait)
		defer cancel()
		if _, err := m.opt.Peers.Call(ctx, device, protocol.HubCall{Caller: by, Handover: &h}); err != nil {
			log.Printf("tell %s that %s arrived: %v", device, h.TodoID, err)
		}
	})
}

// placeFrom is the project of something kept here, as another device can tell it.
func (m *Manager) placeFrom(t protocol.Todo) *protocol.TodoPlace {
	if t.Project == "" {
		return t.Place
	}
	at := m.placeOf(t.Project)
	p := protocol.TodoPlace{Name: nameOf(t.Project), Repo: at.Repo, RepoDir: at.RepoDir, DeviceID: m.self(), Path: t.Project}
	for _, x := range m.opt.Workdirs.Projects() {
		if x.Path == t.Project {
			p.Name, p.Group = x.Name, x.Group
		}
	}
	return &p
}

// takeThing gets something free from device d on the board here, as put says.
func (m *Manager) takeThing(ctx context.Context, from protocol.Task, me kin, d protocol.Device, id string, put func(t *protocol.Todo)) error {
	by := m.callerOf(from, me, m.categoryOf(me), "")
	at := me
	at.device = d.Info.DeviceID
	h := protocol.TodoHandover{Ask: protocol.HandoverTake, TodoID: id, TaskID: "t_" + randHex(12)}
	ctx = context.WithoutCancel(ctx)
	err := m.takeIn(ctx, at, h, func(ctx context.Context) (protocol.Todo, []protocol.TodoTalk, error) {
		t, talk, err := m.fetchThing(ctx, at, h, by)
		put(&t)
		return t, talk, err
	}, nil)
	var no *UserError
	if err != nil && !errors.As(err, &no) {
		log.Printf("take %s from %s: %v", id, d.Info.DeviceID, err)
		return &UserError{"没能从「" + d.Info.Name + "」拿到这件事，稍后再试"}
	}
	if err == nil {
		m.sayDone(ctx, d.Info.DeviceID, by, h)
	}
	return err
}

// lookAt is where a thing is that is not here, and what project it is for.
func (m *Manager) lookAt(ctx context.Context, from protocol.Task, me kin, d protocol.Device, id string) (*protocol.TodoPlace, error) {
	cctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	ans, err := m.opt.Peers.Call(cctx, d.Info.DeviceID, protocol.HubCall{Caller: m.callerOf(from, me, m.categoryOf(me), ""),
		Handover: &protocol.TodoHandover{Ask: protocol.HandoverLook, TodoID: id}})
	if err != nil {
		return nil, m.unreached(d, err)
	}
	if ans.Handover == nil || ans.Handover.Todo == nil {
		return nil, &UserError{"没能从「" + d.Info.Name + "」核对这件事"}
	}
	return ans.Handover.Todo.Place, nil
}

// takeFrom has the task from do something another device keeps, for a project that is here as well.
func (m *Manager) takeFrom(ctx context.Context, from protocol.Task, me kin, id string) error {
	d, _, err := m.far(ctx, from, me, id)
	if err != nil {
		return err
	}
	if !d.Info.HandsTodos {
		return &UserError{"这件事在「" + d.Info.Name + "」的任务板上，那里的 Rift 是旧版，拿不过来。由那台设备上的任务做，或者请用户更新"}
	}
	place, err := m.lookAt(ctx, from, me, d, id)
	if err != nil {
		return err
	}
	dir := ""
	if place != nil {
		at, _ := hubPlace(*place)
		if dir, err = m.placeHere(me, at); err != nil {
			return &UserError{"这件事在「" + d.Info.Name + "」上，它的项目「" + place.Name + "」不在这台设备上，要由那台做"}
		}
	}
	return m.takeThing(ctx, from, me, d, id, func(t *protocol.Todo) { t.Project, t.TaskID, t.Kept = dir, from.ID, false })
}

// bringHome puts something another device keeps on the board of the boss, free as it was. dir is its project here, if any.
func (m *Manager) bringHome(ctx context.Context, from protocol.Task, me kin, d protocol.Device, id string) (dir string, err error) {
	place, err := m.lookAt(ctx, from, me, d, id)
	if err != nil {
		return "", err
	}
	if place != nil {
		if at, only := hubPlace(*place); only == "" || only == m.self() {
			dir, _ = m.placeHere(me, at)
		}
	}
	err = m.takeThing(ctx, from, me, d, id, func(t *protocol.Todo) {
		if t.State, t.Project = protocol.TodoNext, dir; dir == "" {
			// Whose it is was told from the project where it was.
			t.Place, t.CategoryID = place, m.categoryOf(me)
		}
	})
	return dir, err
}
