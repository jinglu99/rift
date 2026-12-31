package tasks

import (
	"context"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"rift/internal/protocol"
)

// What the user has cleaned goes on in the background, one task after the other, with the window closed as well. Each is
// looked into anew right before; what is not as the user saw it stays. Whatever was not begun when riftd stops is for the
// user to say again (decision 0289).

const (
	leftStopped = "你停下了，还没轮到它，没有动"
	leftCut     = "Rift 重启了，还没轮到它，没有动"
	leftBack    = "刚要清它时 Rift 重启了，没有清，文件都在"
	leftMoved   = "你勾了以后它又有了动静，先留着"
	leftAside   = "没清成：文件都在，但没能放回原来的位置。Rift 会再试，现在的位置写在 Rift 的日志里"
	leftHalf    = "清到一半出了错，Rift 会接着清完"
	leftGone    = "它不在已结束的任务里了，看一下最新的再清"

	// holdUpdate is how long an update that installs itself waits for the next task to be cleaned: past that it is stuck.
	holdUpdate = 10 * time.Minute
)

// jobs are the user's cleanings that are under way, by category. What came of the last one of each is in cleanLog.
type jobs struct {
	mu sync.Mutex
	on map[string]*cleaningJob
	// over are those whose end could not be written down.
	over map[string]protocol.CleanJob
	// deleting are the records whose files are being deleted.
	deleting sync.Map
}

type cleaningJob struct {
	job  protocol.CleanJob
	todo []jobPick
	stop bool
	// moved is when it last came to another task.
	moved time.Time
}

// jobPick is what the user said of one task, and how it stood then.
type jobPick struct {
	protocol.CleanPick
	was judged
}

func (j *cleaningJob) of(id string) *protocol.CleanJobItem {
	i := slices.IndexFunc(j.job.Items, func(x protocol.CleanJobItem) bool { return x.TaskID == id })
	if i < 0 {
		return nil
	}
	return &j.job.Items[i]
}

// keepJob writes down how j stands. Caller holds jobs.mu.
func (m *Manager) keepJob(category string, j protocol.CleanJob) error {
	j.Items = slices.Clone(j.Items)
	return m.cleans.change(func(f *cleanFile) {
		f.Jobs = append(slices.DeleteFunc(f.Jobs, func(x keptJob) bool { return x.CategoryID == category }), keptJob{category, j})
	})
}

// CleanLater begins to clean what the user picked, or adds it to what is being cleaned already.
func (m *Manager) CleanLater(ctx context.Context, category string, picks []protocol.CleanPick) (protocol.CleanJob, error) {
	if err := m.cleanFor(category); err != nil {
		return protocol.CleanJob{}, err
	}
	mine := m.workDone(category)
	was := make([]judged, len(picks))
	for i, p := range picks {
		if slices.Contains(mine, p.TaskID) {
			var err error
			if was[i], err = m.standing(ctx, p.TaskID); err != nil {
				return protocol.CleanJob{}, err
			}
		}
	}
	s := &m.jobs
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.closing.Load() {
		return protocol.CleanJob{}, &UserError{"Rift 正在退出，没有开始清"}
	}
	on, going := s.on[category]
	next := &cleaningJob{job: protocol.CleanJob{ID: "job_" + randHex(8), At: m.now().UTC().Format(time.RFC3339Nano)}}
	if going {
		// A copy, so that nothing is begun that could not be written down.
		*next = *on
		next.job.Items, next.todo = slices.Clone(on.job.Items), slices.Clone(on.todo)
	}
	for i, p := range picks {
		it := protocol.CleanJobItem{TaskID: p.TaskID, Title: was[i].t.Title, State: protocol.CleanWaiting}
		if was[i].t.ID == "" {
			it.State, it.Why = protocol.CleanLeft, leftGone
		} else {
			it.Project = m.projectOf(kinOf(was[i].t).place)
		}
		if x := next.of(p.TaskID); x == nil {
			next.job.Items = append(next.job.Items, it)
		} else if x.State != protocol.CleanLeft && x.State != protocol.CleanUntouched {
			continue // it is on its way already
		} else {
			*x = it
		}
		if it.State == protocol.CleanWaiting {
			next.todo = append(next.todo, jobPick{p, was[i]})
		}
	}
	next.stop, next.moved = false, m.now()
	if err := m.keepJob(category, next.job); err != nil {
		return protocol.CleanJob{}, err
	}
	if going {
		*on = *next
		return m.jobNow(on), nil
	}
	if s.on == nil {
		s.on = map[string]*cleaningJob{}
	}
	s.on[category] = next
	delete(s.over, category)
	m.cloneWG.Go(func() { m.cleanJob(m.cloneCtx, category, next) })
	return m.jobNow(next), nil
}

func (m *Manager) jobNow(j *cleaningJob) protocol.CleanJob {
	out := j.job
	out.Items = slices.Clone(j.job.Items)
	return out
}

func (m *Manager) cleanJob(ctx context.Context, category string, j *cleaningJob) {
	s := &m.jobs
	for {
		s.mu.Lock()
		if ctx.Err() != nil {
			s.mu.Unlock()
			return // what is written down tells the next riftd
		}
		if j.stop || len(j.todo) == 0 {
			j.job.Ended = protocol.CleanEndDone
			if j.stop {
				j.job.Ended = protocol.CleanEndStopped
				leave(&j.job, leftStopped)
			}
			j.job.EndedAt = m.now().UTC().Format(time.RFC3339)
			delete(s.on, category)
			over := m.jobNow(j)
			if err := m.keepJob(category, j.job); err != nil {
				log.Printf("category %s: note what was cleaned: %v", category, err)
				if s.over == nil {
					s.over = map[string]protocol.CleanJob{}
				}
				s.over[category] = over
			}
			s.mu.Unlock()
			m.tellJob(ctx, category, over)
			return
		}
		p := j.todo[0]
		j.todo = j.todo[1:]
		j.of(p.TaskID).State, j.moved = protocol.CleanCleaning, m.now()
		err := m.keepJob(category, j.job)
		s.mu.Unlock()

		o := protocol.CleanOutcome{TaskID: p.TaskID, Why: leftGone}
		switch {
		case err != nil:
			// Without that a restart could not tell what became of it.
			log.Printf("category %s: note what is being cleaned: %v", category, err)
			o.Why = "没能记下要清它，先留着"
		case slices.Contains(m.workDone(category), p.TaskID):
			o = m.cleanOne(ctx, category, p.TaskID, protocol.CleanedByUser, p.DropBranch, m.agreed(p.CleanPick, &p.was))
		}
		if ctx.Err() != nil && !o.Done {
			return
		}
		s.mu.Lock()
		it := j.of(p.TaskID)
		it.State, it.Why, it.Bytes = protocol.CleanLeft, o.Why, o.Bytes
		if o.Done {
			it.State = protocol.CleanCleaned
		}
		if err := m.keepJob(category, j.job); err != nil {
			log.Printf("category %s: note what was cleaned: %v", category, err)
		}
		s.mu.Unlock()
	}
}

// Cleaning is whether an update that would install itself has to wait for the user's cleaning to come to its end.
func (m *Manager) Cleaning() bool {
	m.jobs.mu.Lock()
	defer m.jobs.mu.Unlock()
	for _, j := range m.jobs.on {
		if m.now().Sub(j.moved) < holdUpdate {
			return true
		}
	}
	return false
}

// leave says why the ones of j stay that it has not come to.
func leave(j *protocol.CleanJob, why string) {
	for i := range j.Items {
		if j.Items[i].State == protocol.CleanWaiting {
			j.Items[i].State, j.Items[i].Why = protocol.CleanUntouched, why
		}
	}
}

// agreed says what the user has not agreed to of a task they picked as p. was is how it stood then, when that is a while
// ago.
func (m *Manager) agreed(p protocol.CleanPick, was *judged) func(judged, protocol.Category) string {
	return func(j judged, c protocol.Category) string {
		switch s := m.stateOf(j, c); {
		case s == protocol.CleanBusy:
			return j.busy
		case was != nil && j.movedOn(*was):
			return leftMoved
		case s == protocol.CleanCareful && !p.Lose:
			if was != nil {
				return "你勾了以后，里面多了没合并或没提交的改动，先留着：" + lossesOf(j)
			}
			return "里面有没合并或没提交的改动，要单独勾选才清：" + lossesOf(j)
		case p.Seen != j.mark && (s == protocol.CleanCareful || was != nil && p.Seen != ""):
			return "里面的改动和你刚才看到的不一样了，看一下最新的再清"
		}
		return ""
	}
}

// StopCleaning has what is being cleaned come to its end, and leaves the rest.
func (m *Manager) StopCleaning(category string) (*protocol.CleanJob, error) {
	if err := m.cleanFor(category); err != nil {
		return nil, err
	}
	s := &m.jobs
	s.mu.Lock()
	if j := s.on[category]; j != nil {
		j.stop, j.todo = true, nil
		leave(&j.job, leftStopped)
		if err := m.keepJob(category, j.job); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	s.mu.Unlock()
	return m.CleanJob(category)
}

// CleanJob is what the user had cleaned last, or is having cleaned; nil when there was nothing yet. One that nobody is at
// has ended, whatever is written down: a window that waited for its end could not be used any more.
func (m *Manager) CleanJob(category string) (*protocol.CleanJob, error) {
	if err := m.cleanFor(category); err != nil {
		return nil, err
	}
	s := &m.jobs
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.on[category]; j != nil {
		now := m.jobNow(j)
		return &now, nil
	}
	if j, ok := s.over[category]; ok {
		return &j, nil
	}
	kept := m.cleans.read()
	for _, j := range kept.Jobs {
		if j.CategoryID == category {
			m.endCut(&j.CleanJob, kept)
			return &j.CleanJob, nil
		}
	}
	return nil, nil
}

// endCut ends j if it has not, by what is written down of its tasks.
func (m *Manager) endCut(j *protocol.CleanJob, f cleanFile) bool {
	if j.Ended != "" {
		return false
	}
	j.Items = slices.Clone(j.Items)
	for k := range j.Items {
		it := &j.Items[k]
		if it.State != protocol.CleanCleaning {
			continue
		}
		it.State, it.Why = protocol.CleanLeft, leftBack
		for _, c := range f.Doing {
			switch {
			case !c.of(it.TaskID, j.At):
			case c.Unsure:
				it.Why = leftAside
			case !c.Put:
				it.Why = leftHalf
			default:
				it.State, it.Why, it.Bytes = protocol.CleanCleaned, "", c.Bytes
			}
		}
		for _, c := range f.Done {
			if c.of(it.TaskID, j.At) {
				it.State, it.Why, it.Bytes = protocol.CleanCleaned, "", c.Bytes
			}
		}
	}
	leave(j, leftCut)
	j.Ended, j.EndedAt = protocol.CleanEndCut, m.now().UTC().Format(time.RFC3339)
	return true
}

// of is whether c is what came of the user's picking task in a job that began at.
func (c cleaning) of(task, at string) bool {
	return c.TaskID == task && c.By == protocol.CleanedByUser && c.RestoredAt == "" && !before(c.At, at)
}

// endJobs tells what became of the jobs riftd was at as it stopped, once what had begun is finished or taken back.
func (m *Manager) endJobs() (cut []keptJob, err error) {
	kept := m.cleans.read()
	if !slices.ContainsFunc(kept.Jobs, func(j keptJob) bool { return j.Ended == "" }) {
		return nil, nil
	}
	err = m.cleans.change(func(f *cleanFile) {
		for i := range f.Jobs {
			if m.endCut(&f.Jobs[i].CleanJob, *f) {
				cut = append(cut, f.Jobs[i])
			}
		}
	})
	return cut, err
}

// tellJob leaves a line about a job that ended where the boss is, so that the user need not keep the window open.
func (m *Manager) tellJob(ctx context.Context, category string, j protocol.CleanJob) {
	n := protocol.CleanedNote{CategoryID: category, Job: j.ID, Ended: j.Ended}
	for _, it := range j.Items {
		if it.State == protocol.CleanCleaned {
			n.Cleaned, n.Bytes = n.Cleaned+1, n.Bytes+it.Bytes
		} else {
			n.Left++
		}
	}
	home, boss := m.theBoss(category, "")
	if boss == "" {
		return
	}
	var err error
	if home == "" {
		err = m.sayJob(ctx, n, "")
	} else if m.opt.Peers != nil && slices.ContainsFunc(m.opt.Peers.List(), func(d protocol.Device) bool {
		return d.Info.DeviceID == home && d.Online && d.Info.HearsCleaned
	}) {
		ctx, cancel := context.WithTimeout(ctx, lookWait)
		defer cancel()
		_, err = m.opt.Peers.Call(ctx, home, protocol.HubCall{ID: "call_" + randHex(12), Caller: protocol.HubCaller{TaskID: boss, Mode: protocol.PermissionAsk}, Cleaned: &n})
	}
	if err != nil && ctx.Err() == nil {
		log.Printf("category %s: tell what was cleaned: %v", category, err)
	}
}

// sayJob writes that line. device is the one it was cleaned on, empty for this one.
func (m *Manager) sayJob(ctx context.Context, n protocol.CleanedNote, device string) error {
	home, id := m.theBoss(n.CategoryID, "")
	if home != "" || id == "" {
		return &UserError{"这个总管不在这台设备上"}
	}
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	at := ""
	if device != "" {
		at = "在「" + m.deviceName(device) + "」上"
	}
	return m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: jobWords(n, at), CleanJob: n.Job})
}

func jobWords(n protocol.CleanedNote, at string) string {
	size, left := "", ""
	if n.Bytes > 0 {
		size = "，腾出约 " + sizeWord(n.Bytes)
	}
	if n.Left > 0 {
		left = fmt.Sprintf("；%d 个没清", n.Left)
	}
	switch n.Ended {
	case protocol.CleanEndStopped:
		return fmt.Sprintf("你停下了%s清理：清了 %d 个%s%s", at, n.Cleaned, size, left)
	case protocol.CleanEndCut:
		return fmt.Sprintf("%s清到一半 Rift 重启了：清了 %d 个%s%s", at, n.Cleaned, size, left)
	}
	if n.Cleaned == 0 {
		return fmt.Sprintf("你%s清理了 %d 个已结束的任务，都没清成", at, n.Left)
	}
	return fmt.Sprintf("你%s清理了 %d 个已结束的任务%s%s", at, n.Cleaned, size, left)
}

// before is whether stamp a is before b, both as precise as a second.
func before(a, b string) bool {
	x, err1 := time.Parse(time.RFC3339Nano, a)
	y, err2 := time.Parse(time.RFC3339Nano, b)
	return err1 == nil && err2 == nil && x.Before(y.Truncate(time.Second))
}
