package tasks

import (
	"context"
	"fmt"
	"slices"
	"time"

	"rift/internal/protocol"
)

// How much of what a boss gave away is at work (decision 0270). This is the one count of it: riftd begins by it what waits
// for room, and clients show it.

// atHand is that for one boss, or for a task and its helpers.
type atHand struct {
	busy []protocol.HandTask
	// asking are those that stopped half way for the user, waiting those of them that asked something and are not in busy.
	asking, waiting int
}

// room says why nothing more is to begin with so many at a time; empty when there is room.
func (h atHand) room(limit int) string {
	switch {
	case len(h.busy) >= limit:
		return fmt.Sprintf("同时做的已经满了（%d / %d）", len(h.busy), limit)
	case h.asking >= limit:
		// Once the user answers they all go on at once.
		return fmt.Sprintf("有 %d 件做到一半在等用户，等处理完几件再开新的", h.asking)
	}
	return ""
}

// works is whether t has yet to come to rest: its agent writes, or waits for a command or for the network.
func works(t protocol.Task) bool {
	return t.Status == protocol.TaskRunning || t.Status == protocol.TaskIdle && t.BackgroundRunning > 0 || t.CutOff != nil && t.CutOff.Going
}

// asksHalfway is whether t stopped in the middle of its work until the user says something.
func asksHalfway(t protocol.Task) bool {
	return t.Status == protocol.TaskWaiting || t.CutOff != nil && !t.CutOff.Going && !t.CutOff.Later ||
		t.Status == protocol.TaskInterrupted && t.CutOff == nil && t.LastError == askGone
}

// handsOf counts what id gave away.
func (m *Manager) handsOf(ctx context.Context, id string, me kin) (atHand, error) {
	var h atHand
	all, err := m.Tasks(ctx)
	if err != nil {
		return h, err
	}
	for _, t := range all {
		if t.Role.Bossy() || !m.gave(id, me, kinOf(t)) {
			continue
		}
		asks := asksHalfway(t) && m.likelyGoesOn(ctx, t)
		if asks {
			h.asking++
		}
		// One that has only just asked may go on in a moment: until then it keeps its place.
		if works(t) || asks && m.since(t.UpdatedAt) < m.opt.AskGrace {
			h.busy = append(h.busy, protocol.HandTask{TaskID: t.ID, Title: m.boardTitle(ctx, t)})
		} else if t.Status == protocol.TaskWaiting {
			h.waiting++
		}
	}
	away, err := m.opt.Store.AwayAtWork(ctx)
	if err != nil || len(away) == 0 || m.opt.Peers == nil {
		return h, err
	}
	for _, a := range away {
		if m.gaveAway(id, me, a.ParentID) && m.mayBeAtIt(a.DeviceID) && !m.isWaitingAway(a.TaskID) {
			h.busy = append(h.busy, protocol.HandTask{TaskID: a.TaskID, DeviceID: a.DeviceID, Title: a.Title})
		}
	}
	return h, nil
}

// oldCut is for how long something that was cut off is taken for work the user will have go on.
const oldCut = 24 * time.Hour

// likelyGoesOn is whether t, which stopped half way, is likely to go on: left alone for long, or put aside on the board, it
// must not hold up the line for good.
func (m *Manager) likelyGoesOn(ctx context.Context, t protocol.Task) bool {
	if t.Status == protocol.TaskWaiting {
		return true
	}
	if t.Archived || m.since(t.UpdatedAt) > oldCut {
		return false
	}
	todo, err := m.opt.Store.TodoOf(ctx, t.ID)
	return err != nil || todo.State == protocol.TodoDoing
}

func (m *Manager) since(stamp string) time.Duration {
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return time.Duration(1<<63 - 1)
	}
	return m.now().Sub(at)
}

// mayBeAtIt is whether another device may be doing what it was given: one that is off does nothing, and may stay off for
// long, but one that only just went is often back in a moment.
func (m *Manager) mayBeAtIt(device string) bool {
	if m.opt.Peers.Unlisted() {
		return true
	}
	list := m.opt.Peers.List()
	i := slices.IndexFunc(list, func(d protocol.Device) bool { return d.Info.DeviceID == device })
	if i < 0 {
		return false
	}
	m.lineMu.Lock()
	defer m.lineMu.Unlock()
	if list[i].Online {
		delete(m.wentOff, device)
		return true
	}
	at, known := m.wentOff[device]
	if !known {
		at = m.now()
		m.wentOff[device] = at
	}
	return m.now().Sub(at) < m.opt.AwayGrace
}

// bossHands is what clients are told of the bosses that live here.
func (m *Manager) bossHands(ctx context.Context, todos []protocol.Todo) ([]protocol.BossHands, error) {
	if m.opt.Bosses == nil {
		return nil, nil
	}
	var out []protocol.BossHands
	for _, c := range m.opt.Bosses.List() {
		id, me, ok := m.bossHere(c)
		if !ok {
			continue
		}
		h, err := m.handsOf(ctx, id, me)
		if err != nil {
			return nil, err
		}
		out = append(out, protocol.BossHands{CategoryID: c.ID, Limit: c.Ways.Hands, Busy: append([]protocol.HandTask{}, h.busy...), Asking: h.asking,
			Waiting: len(inLineFor(todos, c.ID)), Stops: m.opt.Bosses.Stops(c.ID)})
	}
	return out, nil
}

// bossHere is the boss of c, if it lives on this device.
func (m *Manager) bossHere(c protocol.Category) (id string, me kin, ok bool) {
	device, id := m.theBoss(c.ID, "")
	if id == "" || device != "" {
		return "", kin{}, false
	}
	me, ok = m.kinship(id)
	return id, me, ok
}
