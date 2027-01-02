package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// A thing on the board that another device is to do goes there as it is (decision 0278). It stays here, and nobody touches
// it, until that device is known to have it, or known not to: which of the two is always found out from what both have
// stored, so that it does not matter where either was stopped or cut off.

const (
	leftFile = "todos-left.json"
	// maxLeft is of how many moves is known that what they brought here is gone again.
	maxLeft = 2000
)

var todoID = regexp.MustCompile(`^todo_[0-9a-f]{16}$`)

// movingError says that nobody knows yet whether another device has what was given to it. Rift finds out by itself.
type movingError struct{ *UserError }

func (e *movingError) Unwrap() error { return e.UserError }

// goesWhole is whether t may only go where all that is known of it is kept: whose it is, and what the user agreed to.
func goesWhole(t protocol.Todo) bool { return t.AddedBy == nil || t.Major != "" }

// takers are those of devs that keep all of it, and what to say of the others.
func takers(devs []protocol.Device) (can []protocol.Device, old []string) {
	for _, d := range devs {
		if d.Info.MovesTodos {
			can = append(can, d)
		} else {
			old = append(old, "「"+d.Info.Name+"」上的 Rift 是旧版，接不全这件事，没有交过去。更新那台设备上的 Rift，或者换一台做")
		}
	}
	return can, old
}

// moveAway has device d fetch the thing with id and do it. c is what it is to do, without the thing.
func (m *Manager) moveAway(ctx context.Context, from protocol.Task, d protocol.Device, c protocol.HubCall, id string) (string, error) {
	mv := protocol.TodoMove{DeviceID: d.Info.DeviceID, TaskID: orElse(c.Request.NewID, "t_"+randHex(12)), From: from.ID, At: m.now().UTC().Format(time.RFC3339Nano)}
	t, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
		free := *t
		if err := takeable(&free, false); err != nil {
			return err
		}
		if t.Ask != nil && t.Ask.Answered {
			// Whoever asked hears of it with what comes of this.
			ask := *t.Ask
			ask.Answered = false
			t.Ask = &ask
		}
		t.Moving = &mv
		return nil
	})
	if err != nil {
		return "", todoErr(err)
	}
	m.boardChanged(t)
	c.ID, c.Check = "call_"+randHex(12), false
	c.Request.TodoID, c.Request.NewID, c.Request.Title = id, mv.TaskID, t.Title
	c.Handover = &protocol.TodoHandover{Ask: protocol.HandoverMove, TodoID: id, TaskID: mv.TaskID}
	start := func() (protocol.HubAnswer, error) {
		ctx, cancel := context.WithTimeout(ctx, startWait)
		defer cancel()
		return m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
	}
	ans, err := start()
	var no *UserError
	if err != nil && !errors.As(err, &no) {
		// It may have been done all the same; the same call again is not done twice.
		ans, err = start()
	}
	// Whoever asked for this may be gone.
	ctx = context.WithoutCancel(ctx)
	switch {
	case err == nil:
		m.hasMoved(ctx, t, ans.TaskID, ans.Title)
		m.waitsAway(d.Info.DeviceID, -1, []string{ans.TaskID}, ans.AtWait)
		return ans.Text + leftBehind(d, len(c.Request.Images), ans.Images), nil
	case errors.As(err, &no):
		if _, err := m.moveBack(ctx, id, 0); err != nil {
			log.Printf("take back %s: %v", id, err)
		}
		return "", m.unreached(d, err)
	}
	log.Printf("move %s to %s: %v", id, d.Info.DeviceID, err)
	if err := m.moveLost(ctx, id); err != nil {
		log.Printf("note that nobody knows where %s is: %v", id, err)
	}
	return "", &movingError{&UserError{"「" + d.Info.Name + "」没有回应，还不知道它接到这件事没有。Rift 连上它以后会自己核对，再告诉你结果。在那之前不要再派，也不要换个说法另派"}}
}

// moveLost notes that nobody heard what became of what was on its way.
func (m *Manager) moveLost(ctx context.Context, id string) error {
	now, err := m.opt.Store.ChangeMoving(ctx, id, 0, func(t *protocol.Todo) error {
		mv := *t.Moving
		mv.Unsure = true
		t.Moving = &mv
		return nil
	})
	if errors.Is(err, store.ErrNoTodo) {
		return nil
	}
	if err == nil {
		m.boardChanged(now)
	}
	return err
}

// moveBack has a thing that did not arrive be on the board here as before. version, unless 0, is what it has to be at: once
// it was fetched after somebody looked, it may be there after all.
func (m *Manager) moveBack(ctx context.Context, id string, version int64) (protocol.Todo, error) {
	now, err := m.opt.Store.ChangeMoving(ctx, id, version, func(t *protocol.Todo) error {
		if t.Moving.Agreed {
			t.Approved = false
		}
		if t.Moving.Later {
			t.State = protocol.TodoLater
		}
		if t.Moving = nil; t.Queue != nil {
			q := *t.Queue
			q.TaskID, q.DeviceID, q.AskedAt = "", "", ""
			t.Queue = &q
		}
		return nil
	})
	if err == nil {
		m.boardChanged(now)
	}
	return now, err
}

// hasMoved forgets t here, which another device has now: with task, unless nobody does it there.
func (m *Manager) hasMoved(ctx context.Context, t protocol.Todo, task, title string) {
	if _, ok := m.kinship(t.Moving.From); ok && task != "" {
		if err := m.opt.Store.PutAway(ctx, store.Away{TaskID: task, ParentID: t.Moving.From, DeviceID: t.Moving.DeviceID, Title: orElse(title, t.Title)}); err != nil {
			// Its first result says as much. Here it must not stay: it is in both places.
			log.Print(err)
		}
	}
	m.noteLeft(t)
	if err := m.opt.Store.DropMoving(ctx, t.ID); err != nil {
		// settleMoves tries again.
		log.Printf("drop %s, which is on another device now: %v", t.ID, err)
		return
	}
	m.tellHanded(ctx, t, task)
	t.State, t.Moving, t.Queue = protocol.TodoDropped, nil, nil
	m.boardChanged(t)
}

// settleMoves finds out what became of the things nobody has heard of since they were given to another device.
func (m *Manager) settleMoves(ctx context.Context) {
	if m.opt.Peers == nil || m.opt.Peers.Unlisted() || m.closing.Load() {
		return
	}
	list, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("look for what is on its way: %v", err)
		}
		return
	}
	for _, t := range list {
		if t.Moving == nil || !t.Moving.Unsure && t.Moving.From != "" && m.since(t.Moving.At) < callsKept {
			continue
		}
		if err := m.settleMove(ctx, t); err != nil && ctx.Err() == nil && !errors.Is(err, store.ErrTodoMoved) {
			log.Printf("find out where %s is: %v", t.ID, err)
		}
	}
}

func (m *Manager) settleMove(ctx context.Context, t protocol.Todo) error {
	mv := *t.Moving
	if mv.From == "" && !mv.Unsure && m.since(mv.At) < handedFor {
		return nil
	}
	if err := m.findMove(ctx, t); err != nil || !mv.ByUser {
		return err
	}
	// The user was not told that nothing came of it: the client they began it with would have asked itself.
	back, err := m.opt.Store.Todo(ctx, t.ID)
	if err != nil || back.Moving != nil {
		return nil
	}
	why := "「" + m.deviceName(mv.DeviceID) + "」没有接到"
	if !slices.ContainsFunc(m.opt.Peers.List(), func(d protocol.Device) bool { return d.Info.DeviceID == mv.DeviceID }) {
		why = "「" + m.deviceName(mv.DeviceID) + "」已经不在账号里"
	}
	now, err := m.opt.Store.ChangeTodo(ctx, t.ID, back.Version, func(t *protocol.Todo) error {
		whyNotBegun(t, why)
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

// findMove is that without waiting for whoever may be about to fetch it.
func (m *Manager) findMove(ctx context.Context, t protocol.Todo) error {
	mv := *t.Moving
	name, self := "「"+m.deviceName(mv.DeviceID)+"」", m.self()
	peers := m.opt.Peers.List()
	i := slices.IndexFunc(peers, func(d protocol.Device) bool { return d.Info.DeviceID == mv.DeviceID })
	// Before it knows which device this is, riftd sees no others: that says nothing of who has left the account.
	if i >= 0 && !peers[i].Online || i < 0 && (self == "" || self != m.self() || m.opt.Peers.Unlisted()) {
		return nil
	}
	// Word from the task that does it says as much, even once that device has cleaned it up.
	_, told, err := m.opt.Store.AwayTask(ctx, mv.TaskID)
	if err != nil {
		return err
	}
	came := protocol.TodoHanded{Came: protocol.CameHere, TaskID: mv.TaskID}
	title := t.Title
	if !told && i >= 0 {
		k, _ := m.kinship(mv.From)
		cctx, cancel := context.WithTimeout(ctx, lookWait)
		defer cancel()
		from := protocol.Task{ID: orElse(mv.From, mv.TaskID), PermissionMode: protocol.PermissionAuto}
		ans, err := m.opt.Peers.Call(cctx, mv.DeviceID, protocol.HubCall{Caller: m.callerOf(from, k, m.categoryOf(k), ""), Find: t.ID,
			Handover: &protocol.TodoHandover{Ask: protocol.HandoverCame, TodoID: t.ID, TaskID: mv.TaskID}})
		switch {
		case err != nil:
			// It is asked again.
			return fmt.Errorf("ask %s: %w", mv.DeviceID, err)
		case ans.Handover != nil:
			came, title = *ans.Handover, orElse(ans.Title, title)
		case !ans.Found:
			// An older Rift was put there since, which only knows what is on its board.
			came = protocol.TodoHanded{Came: protocol.CameNot}
		default:
			came.TaskID = ""
		}
	}
	lineless := t.Queue == nil
	switch {
	case !told && i < 0 || came.Came == protocol.CameNot:
		// Fetched since it was looked for, it is at another version.
		if _, err := m.moveBack(ctx, t.ID, t.Version); err != nil {
			return err
		}
		if !lineless {
			m.lineAgain()
			return nil
		}
		why := name + "没有接到「" + t.Title + "」"
		if i < 0 {
			why = name + "已经不在账号里，查不到它接到「" + t.Title + "」没有"
		}
		m.tellMove(ctx, t, why+"。这件事已经放回这台设备的“接下来”，还没有人做。要做就用 start_task 带上 todo_id 再派。")
	case came.Came == protocol.CameSoon:
	case came.Came == protocol.CameLeft:
		m.hasMoved(ctx, t, "", "")
		m.tellMove(ctx, t, name+"接到过「"+t.Title+"」，现在它已经不在那台的任务板上：被删掉了，或者又交给了别的设备。先用 list_todos 看看，不要直接再派。")
	case came.TaskID == "":
		m.hasMoved(ctx, t, "", "")
		m.tellMove(ctx, t, "「"+t.Title+"」已经在"+name+"的任务板上了，但那里还没有人做。要做就用 start_task 带上 todo_id 再派，会在那台设备上开始。")
	case !lineless:
		m.hasMoved(ctx, t, came.TaskID, title)
		m.didBegin(ctx, t, mv.From, came.TaskID)
	default:
		m.hasMoved(ctx, t, came.TaskID, title)
		m.noteMoved(ctx, t, came.TaskID, title)
	}
	return nil
}

// tellMove tells whoever gave t away what became of it, and wakes them.
func (m *Manager) tellMove(ctx context.Context, t protocol.Todo, text string) {
	home, id := m.inCharge(t.Moving.From)
	from := protocol.MessageFrom{TaskID: t.ID, Title: t.Title, Kind: protocol.MessageStopped}
	if home != "" {
		if err := m.opt.Store.PassOn(ctx, "moved_"+t.ID+"_"+t.Moving.TaskID, home, id, from, text); err != nil {
			log.Printf("tell the boss on %s of %s: %v", home, t.ID, err)
		}
		m.pumps.Go(func() { m.sendOut(context.Background()) })
		return
	}
	if _, ok := m.kinship(id); !ok {
		return
	}
	if err := m.opt.Store.Tell(ctx, id, from, text); err != nil {
		log.Printf("task %s: tell it what became of %s: %v", id, t.ID, err)
		return
	}
	m.rested(id)
}

// noteMoved says in the conversation that gave t away that it is being done after all. Its agent is not woken for that.
func (m *Manager) noteMoved(ctx context.Context, t protocol.Todo, task, title string) {
	o, err := m.lock(t.Moving.From)
	if err != nil {
		return
	}
	defer o.mu.Unlock()
	line := "「" + m.deviceName(t.Moving.DeviceID) + "」接到了「" + t.Title + "」，已经在做"
	o.heard = append(o.heard, line+"（"+task+"）。做完 Rift 会叫你，不要再派")
	if err := m.emit(ctx, o, protocol.Event{Type: protocol.EventNotice, Text: line, From: []protocol.MessageFrom{{TaskID: task, DeviceID: t.Moving.DeviceID, Title: orElse(title, t.Title), Kind: protocol.MessageNote}}}); err != nil {
		log.Printf("task %s: note that %s arrived: %v", t.Moving.From, t.ID, err)
	}
}

// handover answers another device about a thing that goes from here to there, or came from there.
func (m *Manager) handover(ctx context.Context, me kin, said string, h protocol.TodoHandover) (protocol.HubAnswer, error) {
	none := protocol.HubAnswer{}
	switch h.Ask {
	case protocol.HandoverGive, protocol.HandoverTake:
		notYours := &UserError{"这件事不是交给这台设备的"}
		if h.Ask == protocol.HandoverTake {
			if err := m.handTo(ctx, me, said, h); err != nil {
				return none, err
			}
		} else if _, err := m.visibleTodo(ctx, me, h.TodoID); err != nil {
			// What the user handed over is known by the id of the move alone.
			if t, terr := m.opt.Store.Todo(ctx, h.TodoID); terr != nil || t.Moving == nil || t.Moving.From != "" {
				return none, notYours
			}
		}
		// That it was fetched is noted, so that nobody who looked before takes it back.
		t, err := m.opt.Store.ChangeMoving(ctx, h.TodoID, 0, func(t *protocol.Todo) error {
			if t.Moving.DeviceID != me.device || t.Moving.TaskID != h.TaskID {
				return notYours
			}
			mv := *t.Moving
			mv.Given = true
			t.Moving = &mv
			return nil
		})
		if errors.Is(err, store.ErrNoTodo) {
			return none, notYours
		}
		if err != nil {
			return none, err
		}
		talk, err := m.opt.Store.TodoTalks(ctx, t.ID)
		if err != nil {
			return none, err
		}
		// What a boss wrote for the time it begins goes with the start itself.
		t.Queue, t.Ask, t.Begin = nil, nil, nil
		m.hideTodo(&t, talk)
		return protocol.HubAnswer{Handover: &protocol.TodoHanded{Todo: &t, Talk: talk}}, nil
	case protocol.HandoverLook:
		t, err := m.visibleTodo(ctx, me, h.TodoID)
		if err != nil {
			return none, err
		}
		return protocol.HubAnswer{Handover: &protocol.TodoHanded{Todo: &protocol.Todo{ID: t.ID, Title: m.hide(m.calledHere(ctx, t)), State: t.State, Place: m.placeFrom(t)}}}, nil
	case protocol.HandoverDone:
		t, err := m.opt.Store.Todo(ctx, h.TodoID)
		if err != nil || t.Moving == nil || t.Moving.DeviceID != me.device || t.Moving.TaskID != h.TaskID {
			return none, nil
		}
		// It is asked like anybody else who says so.
		m.pumps.Go(func() {
			if err := m.findMove(m.cloneCtx, t); err != nil && m.cloneCtx.Err() == nil {
				log.Printf("find out where %s is: %v", t.ID, err)
			}
		})
		return none, nil
	case protocol.HandoverCame:
		// In this order: what is no longer being taken in is on the board, or never will be.
		m.moveMu.Lock()
		soon := m.arriving[h.TodoID]
		_, left := m.gone[h.TaskID]
		m.moveMu.Unlock()
		out := protocol.TodoHanded{Came: protocol.CameNot}
		if soon {
			out.Came = protocol.CameSoon
			return protocol.HubAnswer{Handover: &out}, nil
		}
		t, err := m.opt.Store.Todo(ctx, h.TodoID)
		switch {
		case err == nil && t.Came == h.TaskID:
			// Also while it goes on from here: it did arrive.
			out.Came, out.TaskID = protocol.CameHere, t.TaskID
		case err != nil && !errors.Is(err, store.ErrNoTodo):
			return none, err
		case left:
			out.Came = protocol.CameLeft
		}
		return protocol.HubAnswer{Title: t.Title, Handover: &out}, nil
	}
	return none, &UserError{"请求格式不对"}
}

// startMoved is startHere for a thing that comes here from the device that asks for it.
func (m *Manager) startMoved(ctx context.Context, from protocol.Task, me kin, dir string, c protocol.HubCall) (protocol.Task, error) {
	var child protocol.Task
	h, req := *c.Handover, c.Request
	err := m.takeIn(ctx, me, h, func(ctx context.Context) (protocol.Todo, []protocol.TodoTalk, error) {
		t, talk, err := m.fetchThing(ctx, me, h, c.Caller)
		if err == nil && me.bossy() {
			// The same under another id may wait for the user here.
			err = m.notAround(ctx, me, protocol.AgentHubRequest{Title: t.Title, Text: req.Text})
		}
		t.Project, t.TaskID = dir, h.TaskID
		return t, talk, err
	}, func(ctx context.Context, t protocol.Todo) (err error) {
		req.TodoID, req.NewID, req.OffBoard = t.ID, h.TaskID, false
		child, err = m.startHere(ctx, from, me, dir, from.PermissionMode, c.Caller.Said, req)
		return err
	})
	if err == nil && child.ID == "" {
		return m.Task(ctx, h.TaskID)
	}
	return child, err
}

// takeIn puts a thing from another device on the board here and has begin make the task with h.TaskID for it; nil begin
// is for one that needs none. get fetches it. An error that is no *UserError means that it may be here all the same.
func (m *Manager) takeIn(ctx context.Context, me kin, h protocol.TodoHandover, get func(context.Context) (protocol.Todo, []protocol.TodoTalk, error), begin func(context.Context, protocol.Todo) error) error {
	if !todoID.MatchString(h.TodoID) || !newTaskID.MatchString(h.TaskID) || me.device == "" || m.opt.Peers == nil {
		return &UserError{"请求格式不对"}
	}
	m.moveMu.Lock()
	busy := m.arriving[h.TodoID]
	m.arriving[h.TodoID] = true
	m.moveMu.Unlock()
	// None of these is a no: the device that asks finds out where the thing is.
	if busy {
		return errors.New(h.TodoID + " is being taken in already")
	}
	defer func() {
		m.moveMu.Lock()
		delete(m.arriving, h.TodoID)
		m.moveMu.Unlock()
	}()
	was, err := m.opt.Store.Todo(ctx, h.TodoID)
	switch {
	case errors.Is(err, store.ErrNoTodo), err == nil && was.Moving != nil && was.Moving.DeviceID == me.device:
		// Not here, or on its way to where it now comes from.
	case err != nil:
		return err
	default:
		if _, there := m.kinship(h.TaskID); there && was.TaskID == h.TaskID {
			return nil
		}
		return errors.New(h.TodoID + " is here already")
	}
	t, talk, err := get(ctx)
	if err != nil {
		return err
	}
	t.Came = h.TaskID
	// What it replaces came here some time as well.
	m.noteLeft(was)
	if t, err = m.opt.Store.TakeTodo(ctx, t, talk); err != nil {
		return err
	}
	m.boardChanged(t)
	if begin == nil {
		return nil
	}
	if err = begin(ctx, t); err == nil {
		return nil
	}
	if there, merr := m.made(ctx, h.TaskID); merr == nil && !there {
		gone, uerr := m.opt.Store.UntakeTodo(ctx, t)
		if gone {
			t.State = protocol.TodoDropped
			m.boardChanged(t)
			return &UserError{inWords(err, "没能建好任务")}
		}
		if uerr != nil {
			log.Printf("give up %s: %v", t.ID, uerr)
		}
	}
	// It is here all the same, so this must not be taken for a no.
	log.Printf("begin %s, which came from another device: %v", t.ID, err)
	return errors.New("it is here, but did not begin")
}

// fetchThing gets the thing h is about from the board of the device that keeps it, for by, and looks at it as if anybody had
// written it.
func (m *Manager) fetchThing(ctx context.Context, me kin, h protocol.TodoHandover, by protocol.HubCaller) (t protocol.Todo, talk []protocol.TodoTalk, err error) {
	ask := protocol.HandoverGive
	if h.Ask == protocol.HandoverTake {
		ask = h.Ask
	}
	cctx, cancel := context.WithTimeout(ctx, doWait)
	defer cancel()
	ans, err := m.opt.Peers.Call(cctx, me.device, protocol.HubCall{Caller: by,
		Handover: &protocol.TodoHandover{Ask: ask, TodoID: h.TodoID, TaskID: h.TaskID}})
	var no *UserError
	if ask == protocol.HandoverTake && errors.As(err, &no) {
		return t, nil, err
	}
	if err != nil {
		log.Printf("fetch %s from %s: %v", h.TodoID, me.device, err)
		return t, nil, &UserError{"没能从「" + m.deviceName(me.device) + "」核对这件事，没有开始"}
	}
	if ans.Handover == nil || ans.Handover.Todo == nil || ans.Handover.Todo.ID != h.TodoID {
		return t, nil, &UserError{"没能从「" + m.deviceName(me.device) + "」核对这件事，没有开始"}
	}
	t, talk = *ans.Handover.Todo, ans.Handover.Talk
	m.hideTodo(&t, talk)
	t.Note = withoutWhy(t.Note)
	if err := written(protocol.TodoChange{Title: &t.Title, Text: &t.Text, Why: &t.Why, Major: &t.Major, Note: &t.Note}); err != nil {
		return t, nil, err
	}
	t.Begin = nil
	if mv := t.Moving; mv != nil && h.Ask == protocol.HandoverGive {
		t.Begin = &protocol.TodoBegin{Agreed: mv.Agreed, Later: mv.Later}
	}
	t.Moving, t.Queue, t.Ask, t.ReplacedBy, t.Card, t.Clash, t.Halt = nil, nil, nil, nil, nil, nil, nil
	t.Column, t.Shows, t.Wait, t.LastTaskID, t.DoneAt = "", "", "", "", ""
	// It has to be free, and agreed to when it is major.
	kept := t.Kept
	if err := takeable(&t, false); err != nil {
		return t, nil, err
	}
	// Until something is at it again only the user ends what they took back.
	t.Kept = kept && h.Ask == protocol.HandoverTake
	t.Approved = t.Approved && t.Major != ""
	if t.CategoryID != me.category {
		t.CategoryID = ""
	}
	if by := t.AddedBy; by != nil {
		if by.TaskID == "" {
			t.AddedBy = nil
		} else {
			x := *by
			if x.DeviceID = orElse(x.DeviceID, me.device); x.DeviceID == m.self() {
				x.DeviceID = ""
			}
			t.AddedBy = &x
		}
	}
	for i := range talk {
		talk[i].Seq = 0
		if by := talk[i].From; by != nil && by.DeviceID == "" {
			x := *by
			x.DeviceID = me.device
			talk[i].From = &x
		}
		if talk[i].Answer == "" {
			talk[i].Failed, talk[i].Answer = true, "这件事换了设备，没有等到回答，可以再问一次"
		}
	}
	t.Project, t.Place, t.TaskID = "", nil, ""
	t.Version++
	return t, talk, nil
}

// holdFor is holdTodo for the task that is to have the id task, which has what just came for it already.
func (m *Manager) holdFor(ctx context.Context, id, task string) (protocol.Todo, func(task string), error) {
	m.moveMu.Lock()
	arriving := task != "" && m.arriving[id]
	m.moveMu.Unlock()
	if !arriving {
		return m.holdTodo(ctx, id, false)
	}
	t, err := m.opt.Store.Todo(ctx, id)
	if err == nil && (t.State != protocol.TodoDoing || t.TaskID != task) {
		err = store.ErrTodoMoved
	}
	return t, func(string) {}, todoErr(err)
}

func (m *Manager) hideTodo(t *protocol.Todo, talk []protocol.TodoTalk) {
	for _, s := range []*string{&t.Title, &t.Text, &t.Why, &t.Major, &t.Note} {
		*s = m.hide(*s)
	}
	for i := range talk {
		talk[i].Question, talk[i].Answer = m.hide(talk[i].Question), m.hide(talk[i].Answer)
	}
}

// dropTodo forgets t, but not that it was here when it came from another device: that one may still ask.
func (m *Manager) dropTodo(ctx context.Context, t protocol.Todo) error {
	if t.Moving == nil {
		m.noteLeft(t)
	}
	return m.opt.Store.DeleteTodo(ctx, t.ID)
}

func (m *Manager) noteLeft(t protocol.Todo) {
	if t.Came == "" {
		return
	}
	m.moveMu.Lock()
	defer m.moveMu.Unlock()
	m.gone[t.Came] = m.now().UTC().Format(time.RFC3339)
	for len(m.gone) > maxLeft {
		oldest := ""
		for id, at := range m.gone {
			if oldest == "" || at < m.gone[oldest] {
				oldest = id
			}
		}
		delete(m.gone, oldest)
	}
	if m.opt.DataDir == "" {
		return
	}
	p := filepath.Join(m.opt.DataDir, leftFile)
	b, err := json.Marshal(m.gone)
	if err == nil {
		err = os.WriteFile(p+".tmp", b, 0o600)
	}
	if err == nil {
		err = os.Rename(p+".tmp", p)
	}
	if err != nil {
		log.Printf("keep what was on the board: %v", err)
	}
}

func loadLeft(dataDir string) map[string]string {
	out := map[string]string{}
	if dataDir == "" {
		return out
	}
	b, err := os.ReadFile(filepath.Join(dataDir, leftFile))
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("what was on the board: %v", strings.TrimSpace(err.Error()))
	}
	if out == nil {
		out = map[string]string{}
	}
	return out
}
