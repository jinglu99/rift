package tasks

import (
	"context"
	"log"
	"slices"
	"strconv"
	"strings"

	"rift/internal/protocol"
	"rift/internal/store"
)

// What comes of a turn goes to whoever asked for it, which need not be the conversation that gave the task its work
// (decision 0259). Each turn says in the task's own conversation who that is, so that it survives a restart.

// hearer is where word for an asker goes now.
type hearer struct {
	protocol.Asker
	device, task string
	// stoodIn is set when that is another conversation than the talk that asked.
	stoodIn bool
}

// owes notes that t owes a report from now on. Who is to hear of what came before has to be known first. Caller holds
// t.mu.
func (m *Manager) owes(ctx context.Context, t *task) error {
	if err := m.recallAskers(ctx, t); err != nil {
		return err
	}
	return m.opt.Store.SetOwed(ctx, t.t.ID)
}

// recallAskers finds out whom t is at something for, if riftd was started since. Caller holds t.mu.
func (m *Manager) recallAskers(ctx context.Context, t *task) error {
	if t.askersKnown || t.kin.parent == "" {
		return nil
	}
	owed, err := m.opt.Store.Owes(ctx, t.t.ID)
	if err != nil {
		return err
	}
	talk, err := m.opt.Store.Talk(ctx, t.t.ID)
	if err != nil {
		return err
	}
	giver := []protocol.Asker{{TaskID: t.kin.parent, DeviceID: t.kin.parentDevice}}
	now, last := giver, giver
	noted := false
	for _, ev := range visibleEvents(talk) {
		if ev.Type != protocol.EventUserMessage || ev.ParentToolUseID != "" {
			continue
		}
		// One without any, once they are noted, was the user's own.
		if noted = noted || len(ev.Askers) > 0; noted {
			now = ev.Askers
		}
		if len(ev.Askers) > 0 {
			last = ev.Askers
		}
	}
	t.askersKnown, t.askedLast = true, slices.Clone(last)
	if owed {
		t.askers = slices.Clone(now)
	}
	return nil
}

// askersIn are those among from who are to hear what comes of a message to t.
func (t *task) askersIn(from []protocol.MessageFrom) []protocol.Asker {
	var out []protocol.Asker
	for _, f := range from {
		// One queued before that was noted, or what t was made for, does not say so.
		if t.kin.parent != "" && f.Kind == protocol.MessageNote && (f.Asks || f.TaskID == t.kin.parent) {
			out = append(out, protocol.Asker{TaskID: f.TaskID, DeviceID: f.DeviceID})
		}
	}
	return out
}

func joined(list, more []protocol.Asker) []protocol.Asker {
	for _, a := range more {
		if !slices.Contains(list, a) {
			list = append(list, a)
		}
	}
	return list
}

// takesOn has t be at ev for those who ask in it as well, and notes on it for whom that is. Caller holds t.mu.
func (m *Manager) takesOn(ctx context.Context, t *task, ev *protocol.Event) error {
	if t.kin.parent == "" {
		return nil
	}
	if err := m.recallAskers(ctx, t); err != nil {
		return err
	}
	t.askers = joined(t.askers, t.askersIn(ev.From))
	if len(t.askers) > 0 {
		ev.Askers, t.askedLast = slices.Clone(t.askers), slices.Clone(t.askers)
	}
	return nil
}

// reportFirst tells those t was at something for what came of that before it is at something for by, who are to hear
// only of their own. Caller holds t.mu.
func (m *Manager) reportFirst(ctx context.Context, t *task, by []protocol.Asker) error {
	if err := m.recallAskers(ctx, t); err != nil {
		return err
	}
	if len(t.askers) == 0 || !m.atRest(t) || len(joined(slices.Clone(t.askers), by)) == len(t.askers) {
		return nil
	}
	told, err := m.report(ctx, t, true)
	if err != nil || len(told) == 0 {
		return err
	}
	m.pumps.Go(func() {
		for _, c := range told {
			// Once riftd starts again it tells what is on record.
			if !m.closing.Load() {
				m.hearOf(context.Background(), c)
			}
		}
	})
	return nil
}

// hearers are the conversations to be told now what became of what t was at, each once, the boss's own first. When t is
// held, so are those who wait for what is queued: nothing comes of that for now. Caller holds t.mu.
func (m *Manager) hearers(ctx context.Context, t *task, held bool) ([]hearer, error) {
	if err := m.recallAskers(ctx, t); err != nil {
		return nil, err
	}
	q, err := m.opt.Store.Queue(ctx, t.t.ID)
	if err != nil {
		return nil, err
	}
	var queued []protocol.Asker
	for _, x := range q {
		queued = joined(queued, t.askersIn(x.From))
	}
	list := slices.Clone(t.askers)
	if held || len(list) == 0 {
		list = joined(list, queued)
	}
	if len(list) == 0 {
		list = t.askedLast
	}
	var out []hearer
	for _, a := range list {
		h := hearer{Asker: a}
		h.device, h.task = m.whereHears(t.kin, a)
		h.stoodIn = h.task != a.TaskID && a.DeviceID == "" && m.isTalk(a.TaskID)
		if i := slices.IndexFunc(out, func(o hearer) bool { return o.device == h.device && o.task == h.task }); i >= 0 {
			if out[i].stoodIn && !h.stoodIn {
				out[i] = h
			}
			continue
		}
		out = append(out, h)
	}
	device, boss := m.theBoss(m.categoryOf(t.kin), "")
	slices.SortStableFunc(out, func(a, b hearer) int {
		rank := func(h hearer) int {
			if h.device == device && h.task == boss {
				return 0
			}
			return 1
		}
		return rank(a) - rank(b)
	})
	return out, nil
}

// whereHears is who is to hear of the work of k in the place of a, or a itself.
func (m *Manager) whereHears(k kin, a protocol.Asker) (device, task string) {
	if a.TaskID == k.parent && a.DeviceID == k.parentDevice {
		return m.hears(k)
	}
	if a.DeviceID != "" {
		return m.bossNow(m.categoryOf(k), a.DeviceID, a.TaskID)
	}
	if _, ok := m.kinship(a.TaskID); ok {
		return m.inCharge(a.TaskID)
	}
	if device, task = m.theBoss(m.categoryOf(k), ""); task != "" {
		return device, task
	}
	return m.hears(k)
}

// isTalk is whether id is a talk beside a boss, as far as is known: one that is gone may have been.
func (m *Manager) isTalk(id string) bool {
	k, ok := m.kinship(id)
	return !ok || k.role == protocol.RoleBossChat
}

const again = "_again"

// isAgain is whether a report went to another conversation on the same device as well, before this one.
func isAgain(id string) bool { return strings.Contains(id, again) }

// copiesFor is a report for each of to; id names it.
func copiesFor(to []hearer, id string, from protocol.MessageFrom, text string) []store.Copy {
	var out []store.Copy
	if len(to) > 1 {
		from.Report = id
	}
	for i, h := range to {
		c := store.Copy{ID: id, DeviceID: h.device, ParentID: h.task, From: from, Text: text}
		if i > 0 {
			c.ID += "_" + strconv.Itoa(i)
			if slices.ContainsFunc(to[:i], func(o hearer) bool { return o.device == h.device }) {
				c.ID = id + again + strconv.Itoa(i)
			}
		}
		if h.stoodIn {
			c.From.AskedBy = h.TaskID
		}
		out = append(out, c)
	}
	return out
}

// sendAll has the copies for other devices sent and returns the others.
func (m *Manager) sendAll(copies []store.Copy) (here []store.Copy) {
	for _, c := range copies {
		if c.DeviceID == "" {
			here = append(here, c)
		}
	}
	if len(here) < len(copies) {
		m.pumps.Go(func() { m.sendOut(context.Background()) })
	}
	return here
}

// hearOf has a conversation here told of a report that waits for it. Caller holds no task's lock.
func (m *Manager) hearOf(ctx context.Context, c store.Copy) {
	m.aside(ctx, c.ParentID, c.From)
	m.bringReported(m.cloneCtx, c.ParentID)
	p, err := m.lock(c.ParentID)
	if err != nil {
		return
	}
	defer p.mu.Unlock()
	if err := m.tell(ctx, p); err != nil {
		log.Printf("task %s: tell it what became of its work: %v", c.ParentID, err)
	}
}

// hasReport is whether conversation id has a copy of the report from is of.
func (m *Manager) hasReport(ctx context.Context, id string, from protocol.MessageFrom) bool {
	if from.Report == "" {
		return false
	}
	has, err := m.opt.Store.Has(ctx, id, from.Report)
	if err != nil {
		log.Printf("task %s: %v", id, err)
	}
	return has
}

// takenBy is who is to hear of a report from another device: the conversation it names if that is here and may, else
// whoever the work is of.
func (m *Manager) takenBy(ctx context.Context, device string, r protocol.HubReport) (to, task string, err error) {
	a, away, err := m.opt.Store.AwayTask(ctx, r.From.TaskID)
	if err != nil {
		return "", "", err
	}
	away = away && a.DeviceID == r.From.DeviceID
	k, here := m.kinship(r.ParentTaskID)
	switch {
	case here && (!away || m.gaveAway(r.ParentTaskID, k, a.ParentID)):
		to, task = m.inCharge(r.ParentTaskID)
	case away:
		to, task = m.inCharge(a.ParentID)
	case !here && r.CategoryID != "":
		if in := m.devicesOf(r.CategoryID); len(in) == 0 || slices.Contains(in, device) {
			to, task = m.theBoss(r.CategoryID, r.ParentTaskID)
		}
	}
	return to, orElse(task, r.ParentTaskID), nil
}
