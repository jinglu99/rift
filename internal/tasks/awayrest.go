package tasks

import (
	"context"
	"errors"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// What another device was given keeps its place until word of its end comes back (decision 0270). There may never be any:
// when somebody else had it go on nobody asked for what came of that, and word can get lost. So that device is asked from
// time to time whether it is still at it (decision 0284). Only its answer frees a place: silence leaves all as it was.

// awayRest is for how long what an older Rift says of a task has to read as if it was over: that leaves out what runs in
// the background. It is asked that many times meanwhile.
const (
	awayRest  = time.Hour
	awayLooks = 6
)

// noTask begins what any release says of a task it does not have.
const noTask = "没有这个任务"

// overWords are how releases up to 0.1.9 begin what they say of a task that does nothing.
var overWords = regexp.MustCompile(`^(这一轮做完了|出错了|停下了|被打断了)`)

// oldLook is what an older Rift said of a task: when it was last asked, and since when that reads as if it was over.
type oldLook struct{ at, over time.Time }

// awayLoop asks the other devices what they are still at, now and then and whenever this one saw them anew.
func (m *Manager) awayLoop(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := m.lookWhatRests(m.cloneCtx); err != nil && m.cloneCtx.Err() == nil {
			log.Printf("look what other devices are still at: %v", err)
		}
		select {
		case <-m.cloneCtx.Done():
			return
		case <-tick.C:
		case <-m.awayCall:
		}
	}
}

// awaySoon has that done. It takes no lock and never waits.
func (m *Manager) awaySoon() {
	select {
	case m.awayCall <- struct{}{}:
	default:
	}
}

// busyAway notes that a task on another device was given more to do. What was asked of it before no longer counts.
func (m *Manager) busyAway(ctx context.Context, id string) error {
	m.awayMu.Lock()
	defer m.awayMu.Unlock()
	m.awayGiven++
	delete(m.oldLooks, id)
	return m.opt.Store.AwayBusy(ctx, id)
}

// waitsAway notes which of ids, all on device, only wait for a folder of a work there; true when that changed. Unless given
// is negative, it is from when that was asked, and nothing is noted if more was given or heard since.
func (m *Manager) waitsAway(device string, given int, ids, waits []string) (changed bool) {
	m.awayMu.Lock()
	defer m.awayMu.Unlock()
	if given >= 0 && m.awayGiven != given {
		return false
	}
	for _, id := range ids {
		_, was := m.awayWaits[id]
		switch is := slices.Contains(waits, id); {
		case is && !was:
			m.awayWaits[id], changed = device, true
		case !is && was:
			delete(m.awayWaits, id)
			changed = true
		}
	}
	return changed
}

func (m *Manager) isWaitingAway(id string) bool {
	m.awayMu.Lock()
	defer m.awayMu.Unlock()
	_, is := m.awayWaits[id]
	return is
}

// mayHaveBegun is that something came to its end on device: what waited there for the same folder may be at work by now. It
// counts as that until the device was asked again.
func (m *Manager) mayHaveBegun(device string) {
	m.awayMu.Lock()
	n := len(m.awayWaits)
	maps.DeleteFunc(m.awayWaits, func(_, at string) bool { return at == device })
	if n = n - len(m.awayWaits); n > 0 {
		// What is being asked now is from before.
		m.awayGiven++
	}
	m.awayMu.Unlock()
	if n > 0 {
		m.awaySoon()
	}
}

func (m *Manager) lookWhatRests(ctx context.Context) error {
	if m.opt.Peers == nil || m.opt.Peers.Unlisted() || m.closing.Load() {
		return nil
	}
	m.awayMu.Lock()
	given := m.awayGiven
	m.awayMu.Unlock()
	away, err := m.opt.Store.AwayAtWork(ctx)
	if err != nil {
		return err
	}
	m.forgetLooks(away)
	freed := false
	for _, d := range m.opt.Peers.List() {
		there := slices.DeleteFunc(slices.Clone(away), func(a store.Away) bool { return a.DeviceID != d.Info.DeviceID })
		if !d.Online || len(there) == 0 {
			continue
		}
		over := m.overThere
		if !d.Info.TellsWork {
			over = m.overOnOlder
		}
		ids, waits := over(ctx, d, there)
		if d.Info.TellsWork && waits != nil {
			var all []string
			for _, a := range there {
				all = append(all, a.TaskID)
			}
			freed = m.waitsAway(d.Info.DeviceID, given, all, *waits) || freed
		}
		if len(ids) == 0 {
			continue
		}
		ok, err := m.freeAway(ctx, given, ids)
		if err != nil {
			return err
		}
		freed = freed || ok
	}
	if freed {
		m.fillSoon()
		m.broadcast(Notice{Todos: true})
	}
	return nil
}

// freeAway frees the places of ids, unless something was given to do since given: the answer may be from before that.
func (m *Manager) freeAway(ctx context.Context, given int, ids []string) (bool, error) {
	m.awayMu.Lock()
	defer m.awayMu.Unlock()
	if m.awayGiven != given {
		return false, nil
	}
	for _, id := range ids {
		if err := m.opt.Store.AwayRests(ctx, id); err != nil {
			return false, err
		}
	}
	return true, nil
}

// overThere is what of all, which d was given, it is no longer at, and what of the rest only waits; nil waits when it did not
// answer.
func (m *Manager) overThere(ctx context.Context, d protocol.Device, all []store.Away) (over []string, waits *[]string) {
	c := protocol.HubCall{Caller: protocol.HubCaller{TaskID: all[0].ParentID, Mode: protocol.PermissionAsk}}
	for _, a := range all {
		c.AtWork = append(c.AtWork, a.TaskID)
	}
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	ans, err := m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
	if err != nil {
		return nil, nil
	}
	return slices.DeleteFunc(c.AtWork, func(id string) bool { return slices.Contains(ans.AtWork, id) }), &ans.AtWait
}

// overOnOlder is that for a Rift which can only be asked for what an agent would read of a task.
func (m *Manager) overOnOlder(ctx context.Context, d protocol.Device, all []store.Away) (over []string, _ *[]string) {
	for _, a := range all {
		m.awayMu.Lock()
		was, had := m.oldLooks[a.TaskID]
		m.awayMu.Unlock()
		if m.now().Sub(was.at) < m.opt.AwayRest/awayLooks {
			continue
		}
		was.at = m.now()
		if reads, known := m.readsOver(ctx, d, a); known && !reads {
			was.over = time.Time{}
		} else if known && was.over.IsZero() {
			was.over = was.at
		} else if known && was.at.Sub(was.over) >= m.opt.AwayRest {
			over = append(over, a.TaskID)
		}
		m.awayMu.Lock()
		// Unless it got more to do meanwhile.
		if _, has := m.oldLooks[a.TaskID]; has || !had {
			m.oldLooks[a.TaskID] = was
		}
		m.awayMu.Unlock()
	}
	return over, nil
}

// readsOver is whether what an older Rift says of a task reads as if it was over; known is false when it says nothing.
func (m *Manager) readsOver(ctx context.Context, d protocol.Device, a store.Away) (over, known bool) {
	from, err := m.Task(ctx, a.ParentID)
	k, ok := m.kinship(a.ParentID)
	if err != nil || !ok {
		return false, false
	}
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	ans, err := m.opt.Peers.Call(ctx, d.Info.DeviceID, protocol.HubCall{Caller: m.callerOf(from, k, m.categoryOf(k), ""),
		Request: protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: a.TaskID}})
	var no *UserError
	if errors.As(err, &no) {
		return true, strings.HasPrefix(no.Msg, noTask)
	}
	if err != nil {
		return false, false
	}
	return saysOver(ans.Text), true
}

// saysOver is whether that is what the head of such a text says, which goes 「title」 how it stands，when.
func saysOver(text string) bool {
	lines := strings.SplitN(text, "\n", 5)
	at := strings.LastIndex(lines[0], "」")
	if at < 0 {
		return false
	}
	how := lines[0][at+len("」"):]
	return overWords.MatchString(how) && !slices.ContainsFunc(lines[1:], func(s string) bool {
		return strings.HasPrefix(s, "还有 ") && strings.HasSuffix(s, "条消息排着没处理")
	})
}

// forgetLooks drops what is known of tasks that are not among away.
func (m *Manager) forgetLooks(away []store.Away) {
	m.awayMu.Lock()
	defer m.awayMu.Unlock()
	for id := range m.oldLooks {
		if !slices.ContainsFunc(away, func(a store.Away) bool { return a.TaskID == id }) {
			delete(m.oldLooks, id)
		}
	}
	for id := range m.awayWaits {
		if !slices.ContainsFunc(away, func(a store.Away) bool { return a.TaskID == id }) {
			delete(m.awayWaits, id)
		}
	}
}

// atWorkOf answers another device which of ids, given from there, are still to do something, and which of those only wait for
// a folder of a work: they take no place. One that is not here does nothing.
func (m *Manager) atWorkOf(ctx context.Context, ids []string) (out, waits []string, err error) {
	for _, id := range ids {
		if k, ok := m.kinship(id); !ok || !k.owner {
			continue
		}
		t, err := m.lock(id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		lines := !active(t) && t.waitsPlace && !t.paused
		keeps, err := lines, error(nil)
		if !lines {
			keeps, err = m.keepsPlace(ctx, t)
		}
		t.mu.Unlock()
		if err != nil {
			return nil, nil, err
		}
		if keeps {
			out = append(out, id)
		}
		if lines {
			waits = append(waits, id)
		}
	}
	return out, waits, nil
}

// keepsPlace is whether t is still at what it was given. One that has just come to rest keeps its place while word on it is
// on its way, which says more, or while it may go on in a moment; not for good, as neither may ever happen. Caller holds
// t.mu.
func (m *Manager) keepsPlace(ctx context.Context, t *task) (bool, error) {
	if works(t.t) || t.t.Status == protocol.TaskWaiting {
		return true, nil
	}
	if m.since(t.t.UpdatedAt) >= m.opt.AskGrace {
		return false, nil
	}
	if asksHalfway(t.t) || !m.atRest(t) {
		return true, nil
	}
	if done, err := m.finished(ctx, t); err != nil || !done {
		return true, err
	}
	return m.opt.Store.WordToCome(ctx, t.t.ID)
}
