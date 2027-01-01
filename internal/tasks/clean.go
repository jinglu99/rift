package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rift/internal/boss"
	"rift/internal/policy"
	"rift/internal/protocol"
)

const (
	cleanEvery = 10 * time.Minute
	// cleanSettle is how long a task stays once the user said that it is right: they may think again.
	cleanSettle = 10 * time.Minute
	// sizeWait bounds how long the list waits for how much space the folders take. The rest comes when it is read again.
	sizeWait = time.Second
)

// Terminals are those the user has open for tasks (terminal.Manager in production).
type Terminals interface {
	Open(task string) bool
	CloseTask(task string)
}

var errNoClean = &UserError{"这台设备还不能清理任务"}

// cannotTell is said of a task that could not be looked at.
const cannotTell = "没能核对，稍后再试"

// judged is what is known of a finished task when it comes to cleaning it.
type judged struct {
	t protocol.Task
	// busy says why it cannot be cleaned now, open what the user may not be done with.
	busy string
	open []string
	// approved means that it is on the board and over there. waits, that it is there for the user to say that it is right.
	// taken is what is said of one that ended without the user's click: a boss went by what they said, or they had read it.
	// edits, that it changed files right in the project's folder.
	approved, waits, edits bool
	taken                  string
	// replaced is the one of open that says another thing on the board took its place.
	replaced string
	// finished is when it was over. worked is when the task itself last did something, whatever the user said of it since;
	// shown, when the user was last told that they can look at it.
	finished, worked, shown time.Time
	held
}

// workDone are the tasks here that a boss of category gave their work to and that are not at it. What helpers of those did
// is not among them, nor is anything the user began.
func (m *Manager) workDone(category string) []string {
	return m.idsWhere(func(t *task) bool {
		k := t.kin
		role, given := m.givenBy(k)
		return !active(t) && !k.archived && k.owner && !k.bossy() && k.place != "" && k.parent != "" && given && role.Bossy() && m.categoryOf(k) == category
	})
}

// idsWhere are the tasks is holds of, each asked with its lock held.
func (m *Manager) idsWhere(is func(t *task) bool) []string {
	m.mu.Lock()
	list := make([]*task, 0, len(m.tasks))
	for _, t := range m.tasks {
		list = append(list, t)
	}
	m.mu.Unlock()
	var out []string
	for _, t := range list {
		if t.lock() != nil {
			continue
		}
		if is(t) {
			out = append(out, t.t.ID)
		}
		t.mu.Unlock()
	}
	return out
}

// judge looks at one task without changing anything. Whatever it cannot find out keeps the task from being cleaned.
// match has the same changes in other commits count as merged.
func (m *Manager) judge(ctx context.Context, id string, match bool) (judged, error) {
	return m.judgeBy(ctx, nil, id, match)
}

// judgeBy is judge for the list when there are notes, which goes by what it found before where nothing changed.
func (m *Manager) judgeBy(ctx context.Context, n *gitNotes, id string, match bool) (j judged, err error) {
	if j, err = m.standing(ctx, id); err != nil || j.busy != "" || j.t.WorktreeOf == "" {
		return j, err
	}
	if j.busy, err = m.blockedBy(ctx, n, j.t); err != nil || j.busy != "" {
		return j, err
	}
	j.held = m.lookInto(ctx, j.t, match, n)
	return j, ctx.Err()
}

// standing is judge without a look at the folder.
func (m *Manager) standing(ctx context.Context, id string) (j judged, err error) {
	helps, err := m.helping(ctx, id)
	if err != nil {
		return j, err
	}
	t, err := m.lock(id)
	if err != nil {
		return j, err
	}
	defer t.mu.Unlock()
	return m.standingOf(ctx, t, helps)
}

// standingOf is standing with what is known of t's helpers. Caller holds t.mu.
func (m *Manager) standingOf(ctx context.Context, t *task, helps helpers) (j judged, err error) {
	id := t.t.ID
	j.t = t.t
	working := active(t)
	rests, err := m.finished(ctx, t)
	if err != nil {
		return j, err
	}
	pending, asked, cut := t.firstPending, t.sideBusy.Load(), t.t.CutOff
	// What was cut off never counts as finished; without this it would pass for a command that still runs.
	rests = rests || cut != nil && !working && !t.backgroundRunning()
	queue, err := m.opt.Store.Queue(ctx, id)
	if err != nil {
		return j, err
	}
	reports, err := m.opt.Store.Reports(ctx, id)
	if err != nil {
		return j, err
	}
	switch {
	case working:
		j.busy = statusWord(j.t)
	case cut != nil && cut.Going:
		j.busy = "正在等网络恢复，一连上就接着做"
	case len(queue) > 0:
		j.busy = "还有排队的消息没处理"
	case len(reports) > 0:
		j.busy = "还有别的任务的结果没看"
	case pending:
		j.busy = "还没开始做"
	case !rests:
		j.busy = "后台还有命令在跑"
	case asked:
		j.busy = "正在回答你的追问"
	case helps.busy:
		j.busy = "它派出的帮手还在做"
	}
	if helps.unheard != "" {
		j.open = append(j.open, helps.unheard)
	}
	todos, err := m.opt.Store.TodosOf(ctx, id)
	if err != nil {
		return j, err
	}
	j.finished = laterOf(j.finished, j.t.ActiveAt)
	j.worked, j.shown = j.finished, j.finished
	for _, x := range todos {
		switch {
		case x.State == protocol.TodoDropped && x.ReplacedBy != nil:
			// A boss may have said so: nobody looked at what is in the folder.
			j.finished = laterOf(j.finished, x.DoneAt)
			j.replaced = "这件事由「" + x.ReplacedBy.Title + "」取代了，它做到一半的要不要留由你定"
			j.open = append(j.open, j.replaced)
		case x.Settled != nil && x.State == protocol.TodoDone:
			// The user did not end it themselves: it waits as if they had not said so.
			j.waits, j.taken, j.shown = true, saysTaken, laterOf(j.shown, x.DoneAt)
			if x.Settled.By != protocol.SettledBySaid {
				j.taken = saysRead
			}
		case x.State == protocol.TodoDone || x.State == protocol.TodoDropped:
			j.approved, j.finished = true, laterOf(j.finished, x.DoneAt)
		case x.Ready != "":
			j.waits, j.shown = true, laterOf(j.shown, x.UpdatedAt)
		default:
			j.open = append(j.open, "任务板上这件事还没结束")
		}
	}
	switch j.t.Status {
	case protocol.TaskError:
		j.open = append(j.open, "它出错了，没做完")
	case protocol.TaskInterrupted:
		why := "它停在半路，没做完"
		if cut != nil {
			why = "它做到一半被打断了，你还没决定要不要继续"
		}
		j.open = append(j.open, why)
	}
	owed, err := m.opt.Store.Owed(ctx)
	if err != nil {
		return j, err
	}
	if slices.Contains(owed, id) {
		j.open = append(j.open, "结果还没告诉总管")
	}
	if j.t.PinnedAt != "" {
		j.open = append(j.open, "你把它置顶了")
	}
	if slices.Contains(m.cleans.read().Back, id) {
		j.open = append(j.open, "你把它找回来过")
	}
	if m.opt.Terminals != nil && m.opt.Terminals.Open(id) {
		j.open = append(j.open, "它的终端还开着")
	}
	if j.t.WorktreeOf == "" {
		tools, err := m.opt.Store.ToolsUsed(ctx, id)
		if err != nil {
			return j, err
		}
		j.edits = slices.ContainsFunc(tools, policy.Writes)
	}
	return j, nil
}

func laterOf(t time.Time, stamp string) time.Time {
	if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil && at.After(t) {
		return at
	}
	return t
}

// helpers is how the work stands that a task gave away: busy while some of it goes on here, unheard when word of its end
// has not come from another device. That may never come, so it is for the user to say.
type helpers struct {
	busy    bool
	unheard string
}

// helping looks after those id gave work to. It locks them in turn, so no task's mu may be held.
func (m *Manager) helping(ctx context.Context, id string) (h helpers, err error) {
	h.busy = len(m.idsWhere(func(t *task) bool {
		return t.kin.parent == id && (active(t) || t.backgroundRunning() || t.t.CutOff != nil && t.t.CutOff.Going)
	})) > 0
	away, err := m.opt.Store.AwayOf(ctx, id)
	if err != nil {
		return h, err
	}
	for _, a := range away {
		if a.Busy {
			h.unheard = "它派到「" + m.deviceName(a.DeviceID) + "」上的帮手还没说做完"
		}
	}
	return h, nil
}

// movedOn is whether something came up with j's task since it was looked at as was.
func (j judged) movedOn(was judged) bool {
	return j.t.LastSeq != was.t.LastSeq || slices.ContainsFunc(j.open, func(s string) bool { return !slices.Contains(was.open, s) })
}

const (
	saysWaits   = "你还没在任务板上点“没问题”"
	saysTaken   = "总管按你的话收走的，你没有亲手点过“没问题”"
	saysRead    = "它只有结论，你看过后收走的，你没有亲手点过“没问题”"
	saysMatched = "它在打开“比对内容”之前就结束了，认得对不对由你看"
)

// moreRules are the user's own rules of a category that let more go.
func moreRules(c protocol.Category) protocol.CleanMore {
	if c.CleanMore == nil {
		return protocol.CleanMore{}
	}
	return *c.CleanMore
}

// since is whether the task did its work after the user said so; what was over before is for them to clean.
func (j judged) since(stamps ...string) bool {
	for _, s := range stamps {
		at, err := time.Parse(time.RFC3339, s)
		if err != nil || j.worked.Before(at) {
			return false
		}
	}
	return true
}

// idleAt is when j may be cleaned although the user did not say that it is right; not ok when never.
func (j judged) idleAt(c protocol.Category) (at time.Time, ok bool) {
	more := moreRules(c)
	if !j.moved || c.Clean == nil || !c.Clean.On || more.IdleHours <= 0 || !j.since(c.Clean.Since, more.IdleSince) {
		return at, false
	}
	return j.shown.Add(time.Duration(more.IdleHours) * time.Hour), true
}

// unsure is what of j only the user can tell: whether it is right, and whether what looks merged is.
func (m *Manager) unsure(j judged, c protocol.Category) []string {
	var out []string
	if at, ok := j.idleAt(c); j.waits && (!ok || m.now().Before(at)) {
		out = append(out, orElse(j.taken, saysWaits))
	}
	if len(j.matched) > 0 && !j.since(moreRules(c).MatchSince) {
		out = append(out, saysMatched)
	}
	return out
}

// keeps says why j is not to be cleaned without the user's own click; empty when it may be. A boss the user asked goes by
// the same rules but for the time that has to pass.
func (m *Manager) keeps(j judged, c protocol.Category, by protocol.CleanedBy) string {
	switch why := slices.Concat(j.open, m.unsure(j, c), j.loses, j.unmerged); {
	case j.busy != "":
		return j.busy
	case len(why) > 0:
		return strings.Join(why, "；")
	case j.edits:
		return "它直接在项目文件夹里改过文件，分不清哪些是它改的"
	case j.finished.IsZero():
		return "不知道它是什么时候结束的"
	case by != protocol.CleanedByRift:
		return ""
	}
	if c.Clean == nil || !c.Clean.On {
		return "没有打开自动清理"
	}
	since, err := time.Parse(time.RFC3339, c.Clean.Since)
	if err != nil {
		return "没有打开自动清理"
	}
	if j.finished.Before(since) {
		return "打开自动清理之前就结束了，等你来清"
	}
	wait := time.Duration(c.Clean.AfterHours) * time.Hour
	if j.moved && j.approved {
		wait = min(wait, cleanSettle)
	}
	if left := wait - m.now().Sub(j.finished); left > 0 {
		return fmt.Sprintf("结束还不久，%s后清", spanWord(left))
	}
	return ""
}

func spanWord(d time.Duration) string {
	switch {
	case d <= time.Hour:
		return fmt.Sprintf("%d 分钟", int(d.Minutes())+1)
	case d < 48*time.Hour:
		return fmt.Sprintf("%d 小时", int(d.Hours())+1)
	}
	return fmt.Sprintf("%d 天", int(d.Hours()/24)+1)
}

// judgeAll looks at all that is done of a category, the latest first. It only is to be shown: before one of them is
// cleaned it is judged by itself.
func (m *Manager) judgeAll(ctx context.Context, category string, match bool) []judged {
	n := &gitNotes{}
	return m.judgeEach(category, func(id string) (judged, error) {
		if !m.sweeps.gate.enter(ctx, m.beside(lookWorkers, lookWorkersBeside)) {
			return judged{}, ctx.Err()
		}
		defer m.sweeps.gate.leave()
		return m.judgeBy(ctx, n, id, match)
	})
}

// Cleanable lists what is done of a category here, for the user to pick from, and what was cleaned before. match shows how
// it would be with the rule that the same changes count as merged, before the user has it so.
func (m *Manager) Cleanable(ctx context.Context, category string, match bool) (protocol.CleanList, error) {
	if err := m.cleanFor(category); err != nil {
		return protocol.CleanList{Items: []protocol.CleanItem{}, Records: []protocol.CleanRecord{}}, err
	}
	c, _ := m.opt.Bosses.Get(category)
	all := m.judgeAll(ctx, category, match || moreRules(c).Match)
	sctx, cancel := context.WithTimeout(ctx, sizeWait)
	defer cancel()
	return m.cleanList(ctx, sctx, category, c, all, nil)
}

// cleanList is all as the user is shown it, those in checking without what is not known yet. What is not measured when
// sctx is over comes later.
func (m *Manager) cleanList(ctx, sctx context.Context, category string, c protocol.Category, all []judged, checking map[string]bool) (protocol.CleanList, error) {
	out := protocol.CleanList{Items: []protocol.CleanItem{}, Records: []protocol.CleanRecord{}}
	measured := make([]*size, len(all))
	for i, j := range all {
		switch {
		case j.t.WorktreeOf == "" || missing(j.t.Workdir):
		case len(checking) == 0:
			measured[i] = m.sizeOf(j.t)
		default:
			measured[i] = m.sizeKnown(j.t)
		}
	}
	out.Items = make([]protocol.CleanItem, len(all))
	for i, j := range all {
		x := protocol.CleanItem{TaskID: j.t.ID, Title: j.t.Title, Project: m.projectOf(kinOf(j.t).place), Branch: j.t.Branch, State: m.stateOf(j, c),
			Why: append(append([]string{}, j.open...), m.unsure(j, c)...), Loses: append([]string{}, j.loses...), Unmerged: append([]string{}, j.unmerged...), Seen: j.mark, BranchUnmerged: j.onBranch, Matched: j.matched}
		if !j.finished.IsZero() && j.t.Status == protocol.TaskIdle {
			x.FinishedAt = j.finished.UTC().Format(time.RFC3339)
		}
		if x.LeftNothing = m.onlyReplaced(j, c); x.LeftNothing {
			before, _, _ := strings.Cut(j.replaced, "，")
			x.Why = []string{before + "，它的代码都在主线里，没有落下东西"}
		}
		if j.busy != "" {
			x.Why = []string{j.busy}
		}
		if !moreRules(c).Match {
			// They are asking what the rule would do: there is no before yet.
			x.Why = slices.DeleteFunc(x.Why, func(s string) bool { return s == saysMatched })
		}
		if x.Idle = j.busy == "" && j.waits && j.moved && len(j.open)+len(j.loses)+len(j.unmerged) == 0; x.Idle {
			if at, ok := j.idleAt(c); ok && (len(j.matched) == 0 || j.since(moreRules(c).MatchSince)) {
				x.AutoAt = at.UTC().Format(time.RFC3339)
			}
		}
		if s := measured[i]; s != nil {
			x.Folder = j.t.Workdir
			x.Bytes, x.Sizing = s.wait(sctx)
		} else if j.t.WorktreeOf != "" && !missing(j.t.Workdir) {
			x.Folder, x.Sizing = j.t.Workdir, true
		}
		if checking[j.t.ID] {
			x = protocol.CleanItem{TaskID: x.TaskID, Title: x.Title, Project: x.Project, Branch: x.Branch, FinishedAt: x.FinishedAt, Folder: x.Folder,
				State: protocol.CleanChecking, Why: []string{}, Loses: []string{}, Unmerged: []string{}}
		}
		out.Items[i] = x
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	for _, c := range slices.Backward(m.cleans.read().Done) {
		if c.CategoryID == category {
			out.Records = append(out.Records, c.CleanRecord)
		}
	}
	var err error
	out.Job, err = m.CleanJob(category)
	return out, err
}

// leftNothing means that all a task did is in the main branch by its own commits, and that its folder holds nothing else.
func (j judged) leftNothing() bool {
	return j.busy == "" && j.t.WorktreeOf != "" && len(j.tips) > 0 && !j.vague && len(j.loses)+len(j.unmerged)+len(j.apart)+len(j.matched) == 0
}

// onlyReplaced means that nothing speaks against cleaning j but that another thing took its place, and that it left
// nothing. A boss may have said that it was replaced, so neither riftd nor a boss cleans it for that; in the window the
// user opened there is nothing left for them to decide about (decision 0289).
func (m *Manager) onlyReplaced(j judged, c protocol.Category) bool {
	return j.replaced != "" && len(j.open) == 1 && len(m.unsure(j, c)) == 0 && j.leftNothing()
}

// lossesOf is all that is not merged or would be gone for good.
func lossesOf(j judged) string { return strings.Join(slices.Concat(j.loses, j.unmerged), "；") }

func (m *Manager) stateOf(j judged, c protocol.Category) protocol.CleanState {
	switch {
	case j.busy != "":
		return protocol.CleanBusy
	case len(j.loses)+len(j.unmerged) > 0:
		return protocol.CleanCareful
	case len(j.open)+len(m.unsure(j, c)) > 0:
		return protocol.CleanOpen
	}
	return protocol.CleanReady
}

// cleanFor refuses a category this device cannot clean for.
func (m *Manager) cleanFor(category string) error {
	if m.opt.Bosses == nil || m.cleans == nil {
		return errNoClean
	}
	if _, ok := m.opt.Bosses.Get(category); !ok {
		return boss.ErrNotFound
	}
	return nil
}

// Clean cleans the tasks the user picked. One that would lose something they were not shown stays.
func (m *Manager) Clean(ctx context.Context, category string, picks []protocol.CleanPick) (protocol.CleanResponse, error) {
	out := protocol.CleanResponse{Outcomes: []protocol.CleanOutcome{}}
	if err := m.cleanFor(category); err != nil {
		return out, err
	}
	// Once begun, a window that is closed does not leave half of them.
	ctx = context.WithoutCancel(ctx)
	mine := m.workDone(category)
	for _, p := range picks {
		if !slices.Contains(mine, p.TaskID) {
			out.Outcomes = append(out.Outcomes, protocol.CleanOutcome{TaskID: p.TaskID, Why: leftGone})
			continue
		}
		out.Outcomes = append(out.Outcomes, m.cleanOne(ctx, category, p.TaskID, protocol.CleanedByUser, p.DropBranch, m.agreed(p, nil)))
	}
	return out, nil
}

// cleanOne puts away one task if keep, asked right before with what is known and in force then, has nothing against it: its
// folder and merged branch go, its conversation to the archive. drop has its branch go although not all of it is merged.
func (m *Manager) cleanOne(ctx context.Context, category, id string, by protocol.CleanedBy, drop bool, keep func(judged, protocol.Category) string) protocol.CleanOutcome {
	out := protocol.CleanOutcome{TaskID: id}
	// Cleaned or not, what was found before does not go for it any more.
	defer m.forgetSweep(id)
	c, why, err := m.setAside(ctx, category, id, by, drop, keep)
	out.Title = c.Title
	switch {
	case err != nil:
		log.Printf("task %s: clean it: %v", id, err)
		out.Why = inWords(err, "没能清理，稍后再试")
		return out
	case why != "":
		out.Why = why
		return out
	}
	m.throwAway(&c)
	out.Done, out.Bytes = true, c.Bytes
	return out
}

// setAside does all of it but deleting the files, which takes long and hurts nobody.
func (m *Manager) setAside(ctx context.Context, category, id string, by protocol.CleanedBy, drop bool, keep func(judged, protocol.Category) string) (c cleaning, why string, err error) {
	m.dirMu.Lock()
	defer m.dirMu.Unlock()
	const stirred = "它刚刚又有了动静，先不清"
	var began time.Time
	look := func() (judged, string, error) {
		began = time.Now()
		// The user may have changed the rules since this began.
		rules, ok := m.opt.Bosses.Get(category)
		if !ok {
			return judged{}, "", boss.ErrNotFound
		}
		j, err := m.judge(ctx, id, moreRules(rules).Match)
		if err != nil {
			return j, "", err
		}
		return j, keep(j, rules), nil
	}
	j, why, err := look()
	first := j
	c.Title = j.t.Title
	if err != nil {
		return c, "", err
	}
	if why != "" {
		return c, why, nil
	}
	if by == protocol.CleanedByUser && m.opt.Terminals != nil {
		m.opt.Terminals.CloseTask(id)
	}
	t, err := m.lock(id)
	if err != nil {
		return c, "", err
	}
	if active(t) || t.backgroundRunning() || t.sideBusy.Load() || t.t.LastSeq != first.t.LastSeq {
		t.mu.Unlock()
		return c, stirred, nil
	}
	// Taken off first: a message that comes while the process ends starts another one instead of being lost with it.
	pumped := t.pumped
	sess := m.detach(t)
	t.mu.Unlock()
	if sess != nil || running(pumped) {
		// What its process does to the folder as it ends counts too, also when it was taken off before for being idle.
		if sess != nil {
			_ = sess.Close()
		}
		<-pumped
		if j, why, err = look(); err != nil {
			return c, "", err
		}
		if why != "" {
			return c, why, nil
		}
	}
	// The look at the folder took a while: how all else stands is asked again, now with nothing able to change it. These
	// two lock the other tasks, so they come before t.mu.
	inDir, onBranch := m.worktreeSharers(j.t)
	if j.t.WorktreeOf != "" && inDir > 0 {
		return c, sharedText(inDir), nil
	}
	helps, err := m.helping(ctx, id)
	if err != nil {
		return c, "", err
	}
	rules, ok := m.opt.Bosses.Get(category)
	if !ok {
		return c, "", boss.ErrNotFound
	}
	if err := t.lock(); err != nil {
		return c, "", err
	}
	defer t.mu.Unlock()
	now, err := m.standingOf(ctx, t, helps)
	if err != nil {
		return c, "", err
	}
	now.held = j.held
	if why := keep(now, rules); why != "" {
		return c, why, nil
	}
	if t.sess != nil || t.t.Archived || now.movedOn(first) {
		return c, stirred, nil
	}
	c = cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_" + randHex(8), TaskID: id, CategoryID: category, Title: j.t.Title, Project: m.projectOf(t.kin.place),
		Branch: j.t.Branch, At: m.now().UTC().Format(time.RFC3339), By: by, Lost: j.loses,
		Matched: len(j.matched) > 0, Idle: j.waits && by != protocol.CleanedByUser}, Tips: j.tips}
	if j.t.WorktreeOf != "" {
		for i := range c.Tips {
			if p := &c.Tips[i]; drop && p.Commit != "" && !p.Drop {
				p.Drop, p.Keep = true, true
			}
			c.Tips[i].Drop = c.Tips[i].Drop && onBranch == 0
		}
		if !missing(j.t.Workdir) {
			c.Folder, c.Aside = j.t.Workdir, filepath.Join(filepath.Dir(j.t.Workdir), ".cleaning-"+c.ID)
		}
		// From here on it is done as a whole, also when riftd is on its way out.
		if err := ctx.Err(); err != nil {
			return c, "", err
		}
		ctx = context.WithoutCancel(ctx)
		c.Unsure = c.Aside != ""
		if err := m.cleans.begin(c); err != nil {
			return c, "", err
		}
		if c.Aside != "" {
			if err := os.Rename(c.Folder, c.Aside); err != nil {
				return c, "", errors.Join(&UserError{"它的文件夹现在动不了，可能正被别的程序用着"}, err, m.cleans.drop(c.ID))
			}
			// Nobody can save anything there by its name any more. What was saved since the look began it may have missed.
			if changedSince(c.Aside, began) {
				if err := os.Rename(c.Aside, c.Folder); err != nil {
					return c, "", errors.Join(&UserError{"里面刚有新的改动，没有清。文件都在，但没能放回原来的位置，现在的位置写在 Rift 的日志里"}, err, m.cleans.drop(c.ID))
				}
				return c, stirred, m.cleans.drop(c.ID)
			}
			c.Unsure = false
			if err := m.cleans.note(c); err != nil {
				return c, "", errors.Join(err, os.Rename(c.Aside, c.Folder), m.cleans.drop(c.ID))
			}
		}
		m.unhook(ctx, &c)
		m.forgetFolder(ctx, j.t.Workdir)
		m.forgetLook(j.t.Workdir)
	}
	if _, err := m.saveArchived(context.WithoutCancel(ctx), t, true); err != nil {
		return c, "", err
	}
	m.notePut(&c)
	return c, "", nil
}

// running is whether the process whose last event closes pumped is still there; pumped is nil when there was none.
func running(pumped <-chan struct{}) bool {
	if pumped == nil {
		return false
	}
	select {
	case <-pumped:
		return false
	default:
		return true
	}
}

// notePut writes down that only the files of c are left to delete: whoever has its task go on by then is not to find it in
// the archive again.
func (m *Manager) notePut(c *cleaning) {
	c.Put = true
	if err := m.cleans.note(*c); err != nil {
		log.Printf("task %s: note that it is in the archive: %v", c.TaskID, err)
	}
}

// unhook has git forget the worktrees whose folder is gone, and deletes their branches if they are still where they were.
// What may be nowhere else is held on to first.
func (m *Manager) unhook(ctx context.Context, c *cleaning) {
	c.BranchKept, c.KeptUntil = false, ""
	// The log has those as well.
	c.Tips = slices.Clone(c.Tips)
	for i := range c.Tips {
		p := &c.Tips[i]
		if missing(p.Repo) {
			continue
		}
		if listed, err := worktreeRegistered(ctx, p.Repo, p.Dir); err == nil && listed {
			if _, err := git(ctx, p.Repo, nil, "worktree", "remove", "--force", "--", p.Dir); err != nil {
				log.Printf("task %s: take its worktree off the list: %v", c.TaskID, err)
			}
		}
		if p.Commit == "" {
			continue
		}
		if p.Keep = p.Keep && p.Drop; p.Keep {
			if err := keepTip(ctx, *p, c.ID); err != nil {
				log.Printf("task %s: its branch stays, as what is on it cannot be kept: %v", c.TaskID, err)
				p.Drop, p.Keep = false, false
			}
		}
		if (!p.Drop || !dropBranch(ctx, *p)) && hasLocalBranch(ctx, p.Repo, p.Branch) {
			c.BranchKept = true
			if p.Keep {
				letGoTip(ctx, *p, c.ID)
				p.Keep = false
			}
		}
		if p.Keep {
			c.KeptUntil = keptUntil(*c)
		}
	}
	// Deleting the folder may take more than one go, and by then this is all there is to know of its branches.
	if err := m.cleans.note(*c); err != nil {
		log.Printf("task %s: note what came of its branches: %v", c.TaskID, err)
	}
}

// dropBranch deletes p's branch unless it has moved or a worktree is on it.
func dropBranch(ctx context.Context, p tip) bool {
	list, err := git(ctx, p.Repo, nil, "worktree", "list", "--porcelain")
	if err != nil || slices.Contains(strings.Split(list, "\n"), "branch refs/heads/"+p.Branch) {
		return false
	}
	if _, err := git(ctx, p.Repo, nil, "update-ref", "-d", "refs/heads/"+p.Branch, p.Commit); err != nil {
		return false
	}
	_, _ = git(ctx, p.Repo, nil, "config", "--remove-section", "branch."+p.Branch)
	return true
}

// throwAway deletes the folder that was set aside and writes down that all is done. What cannot be deleted is tried again
// later.
func (m *Manager) throwAway(c *cleaning) {
	// Another one may be at it already.
	if _, on := m.jobs.deleting.LoadOrStore(c.ID, true); on {
		return
	}
	defer m.jobs.deleting.Delete(c.ID)
	if c.Aside != "" && !missing(c.Aside) {
		// What riftd is stopped in the middle of goes on when it is back.
		if c.Bytes = max(c.Bytes, spaceOf(m.cloneCtx, c.Aside)); m.cloneCtx.Err() != nil {
			return
		}
		if err := m.cleans.note(*c); err != nil {
			log.Printf("task %s: note how large its folder was: %v", c.TaskID, err)
		}
		if err := removeTree(m.cloneCtx, c.Aside); err != nil {
			log.Printf("task %s: cleaned, but its folder is still there: %v", c.TaskID, err)
			return
		}
	}
	if err := m.cleans.done(*c); err != nil {
		log.Printf("task %s: note that it was cleaned: %v", c.TaskID, err)
	}
}

// removeTree deletes dir, also where folders in it are read-only, as Go's module cache makes them. It stops when ctx is
// over.
func removeTree(ctx context.Context, dir string) error {
	if removeBits(ctx, dir, 4) == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// removeBits deletes what is in dir down to depth one by one, so that it can stop in between.
func removeBits(ctx context.Context, dir string, depth int) error {
	list, err := os.ReadDir(dir)
	if err != nil || depth == 0 {
		return os.RemoveAll(dir)
	}
	for _, d := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := filepath.Join(dir, d.Name())
		if d.IsDir() {
			err = removeBits(ctx, p, depth-1)
		} else {
			err = os.Remove(p)
		}
		if err != nil {
			return err
		}
	}
	return os.Remove(dir)
}

// goOnCleaning finishes what riftd was at as it stopped. Before the folder was moved nothing had happened.
func (m *Manager) goOnCleaning(ctx context.Context) error {
	if m.cleans == nil {
		return nil
	}
	for _, c := range m.cleans.read().Doing {
		id, task := c.ID, c.TaskID
		c, ok, err := m.carryOn(ctx, id)
		if err != nil {
			// It is tried again later, and is no reason to leave the others.
			log.Printf("task %s: go on cleaning it: %v", task, err)
			continue
		}
		if ok {
			m.cleanWG.Go(func() { m.throwAway(&c) })
		}
	}
	cut, err := m.endJobs()
	m.cutJobs = cut
	return err
}

// carryOn does what is still to do of one under way, up to deleting its files; ok means that those may go.
func (m *Manager) carryOn(ctx context.Context, id string) (c cleaning, ok bool, err error) {
	m.dirMu.Lock()
	defer m.dirMu.Unlock()
	doing := m.cleans.read().Doing
	i := slices.IndexFunc(doing, func(c cleaning) bool { return c.ID == id })
	if i < 0 {
		return c, false, nil
	}
	c = doing[i]
	back := c.Folder != "" && !missing(c.Folder)
	moved := c.Aside == "" || !missing(c.Aside) || folderGone(c.Folder)
	switch {
	case back && missing(c.Aside):
		return c, false, m.cleans.drop(c.ID)
	case !moved:
		// The disk it is on is away.
		return c, false, nil
	case back || c.Put:
		return c, true, nil
	case c.Unsure:
		if err := os.Rename(c.Aside, c.Folder); err != nil {
			return c, false, fmt.Errorf("put its folder back: %w", err)
		}
		return c, false, m.cleans.drop(c.ID)
	}
	t, err := m.lock(c.TaskID)
	if errors.Is(err, ErrNotFound) {
		m.unhook(ctx, &c)
		return c, true, nil
	}
	if err != nil {
		return c, false, err
	}
	defer t.mu.Unlock()
	if active(t) || t.sess != nil {
		return c, false, nil
	}
	m.unhook(ctx, &c)
	if _, err := m.saveArchived(ctx, t, true); err != nil {
		return c, false, err
	}
	m.notePut(&c)
	return c, true, nil
}

func (m *Manager) cleanLoop(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-m.cloneCtx.Done():
			return
		case <-tick.C:
			m.autoClean(m.cloneCtx)
		}
	}
}

// autoClean cleans, for each boss that is to, what the rules let go.
func (m *Manager) autoClean(ctx context.Context) {
	m.archiveEnded(ctx)
	if m.opt.Bosses == nil || m.cleans == nil {
		return
	}
	for _, c := range m.cleans.read().Doing {
		if ctx.Err() != nil || c.Put && missing(c.Aside) {
			// Whoever deletes its files is about to write down that it is done.
			continue
		}
		c, ok, err := m.carryOn(context.WithoutCancel(ctx), c.ID)
		if err != nil {
			log.Printf("task %s: go on cleaning it: %v", c.TaskID, err)
		}
		if ok {
			m.throwAway(&c)
		}
	}
	m.endKeeping(ctx)
	for _, c := range m.opt.Bosses.List() {
		if c.Off || c.Clean == nil || !c.Clean.On || m.outside(c.ID, "", "") != nil {
			continue
		}
		var gone []protocol.CleanOutcome
		rule := func(j judged, now protocol.Category) string { return m.keeps(j, now, protocol.CleanedByRift) }
		for _, id := range m.workDone(c.ID) {
			if ctx.Err() != nil || m.closing.Load() {
				return
			}
			j, err := m.standing(ctx, id)
			// The folder is only worth a look when all else is settled; until then it may have commits, which wait less.
			if j.moved = true; err != nil || rule(j, c) != "" {
				continue
			}
			o := m.cleanOne(ctx, c.ID, id, protocol.CleanedByRift, false, rule)
			if o.Done {
				gone = append(gone, o)
			}
		}
		m.sayCleaned(ctx, c.ID, gone)
	}
}

// sayCleaned leaves one line in the boss's conversation, when that is here.
func (m *Manager) sayCleaned(ctx context.Context, category string, gone []protocol.CleanOutcome) {
	device, id := m.theBoss(category, "")
	if len(gone) == 0 || id == "" || device != "" {
		return
	}
	t, err := m.lock(id)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: "自动清理了" + cleanedText(gone) + "。在电脑上点右上角“清理”能找回"}); err != nil {
		log.Printf("task %s: note what was cleaned: %v", id, err)
	}
}

// cleanedText names what was cleaned.
func cleanedText(gone []protocol.CleanOutcome) string {
	var names []string
	var sum int64
	for _, o := range gone {
		names, sum = append(names, "「"+o.Title+"」"), sum+o.Bytes
	}
	more := ""
	if len(names) > 5 {
		names, more = names[:5], "等"
	}
	out := fmt.Sprintf(" %d 个已结束的任务：%s%s", len(gone), strings.Join(names, ""), more)
	if sum > 0 {
		out += "，腾出约 " + sizeWord(sum)
	}
	return out
}

func sizeWord(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", max(1, n>>10))
}

// Restore brings back a task that was cleaned: its conversation, and its folder and branch where they were.
func (m *Manager) Restore(ctx context.Context, category, id string) (protocol.Task, error) {
	var none protocol.Task
	if err := m.cleanFor(category); err != nil {
		return none, err
	}
	done := m.cleans.read().Done
	i := slices.IndexFunc(done, func(c cleaning) bool { return c.ID == id && c.CategoryID == category })
	if i < 0 {
		return none, &UserError{"没有这条清理记录"}
	}
	c := done[i]
	if c.RestoredAt != "" {
		return none, &UserError{"它已经找回来了"}
	}
	ctx = context.WithoutCancel(ctx)
	m.dirMu.Lock()
	defer m.dirMu.Unlock()
	t, err := m.Task(ctx, c.TaskID)
	if errors.Is(err, ErrNotFound) {
		return none, &UserError{"这个会话后来被永久删除了，找不回来"}
	}
	if err != nil {
		return none, err
	}
	// Past that time only the conversation is sure to be there.
	over := m.keptOver(c)
	// A folder left there by a try that failed would be in the way of the next one.
	undo := func() {}
	if !over {
		if err := branchesFree(ctx, c); err != nil {
			return none, err
		}
		if c.Folder != "" {
			if err := bringBack(ctx, t, c); err != nil {
				return none, err
			}
			undo = func() { unmake(ctx, t, c) }
		}
		if err := branchesBack(ctx, c); err != nil {
			undo()
			return none, err
		}
	}
	back, err := m.unarchive(ctx, c.TaskID)
	if err != nil {
		undo()
		return none, err
	}
	if err := m.cleans.restored(c.ID, m.now().UTC().Format(time.RFC3339)); err != nil {
		return back, err
	}
	if !over {
		// Its branches hold it again.
		letGo(ctx, c)
	}
	return back, nil
}

// bringBack makes the worktrees of c anew, each at the commit it was at.
func bringBack(ctx context.Context, t protocol.Task, c cleaning) (err error) {
	if !missing(c.Folder) {
		return &UserError{"它原来的位置上已经有别的文件夹了：" + c.Folder}
	}
	if err := os.MkdirAll(filepath.Dir(c.Folder), 0o700); err != nil {
		return fmt.Errorf("make its folder: %w", err)
	}
	group := len(t.WorktreeRepos) > 0
	if group {
		if err := os.Mkdir(c.Folder, 0o700); err != nil {
			return fmt.Errorf("make its folder: %w", err)
		}
	}
	defer func() {
		if err != nil {
			unmake(ctx, t, c)
		}
	}()
	for _, p := range c.Tips {
		if p.Head == "" {
			continue // it was not there
		}
		args := []string{"worktree", "add", "--detach", "--", p.Dir, p.Head}
		switch {
		case p.Commit == "":
		case hasLocalBranch(ctx, p.Repo, p.Branch):
			if p.Keep && !p.there(ctx) {
				return errTaken(p)
			}
			args = []string{"worktree", "add", "--", p.Dir, p.Branch}
		default:
			args = []string{"worktree", "add", "--no-track", "-b", p.Branch, "--", p.Dir, p.Commit}
		}
		if _, err := git(ctx, p.Repo, nil, args...); err != nil {
			return err
		}
	}
	if group {
		return linkGroup(t.WorktreeOf, c.Folder)
	}
	return nil
}

// unmake takes back what bringBack has just made, so that it can be tried again. Its branches stay: they are where they
// were.
func unmake(ctx context.Context, t protocol.Task, c cleaning) {
	for _, p := range c.Tips {
		_, _ = git(ctx, p.Repo, nil, "worktree", "remove", "--force", "--", p.Dir)
	}
	if len(t.WorktreeRepos) > 0 {
		_ = os.RemoveAll(c.Folder)
	}
}

// Unarchive takes a task out of the archive; one that was cleaned up gets its folder and branch back with it.
func (m *Manager) Unarchive(ctx context.Context, id string) (protocol.Task, error) {
	if c, ok := m.cleaned(id); ok {
		t, err := m.Restore(ctx, c.CategoryID, c.ID)
		if err == nil {
			return t, nil
		}
		// The conversation is there to read all the same.
		log.Printf("task %s: bring its folder back: %v", id, err)
	}
	return m.SetArchived(ctx, id, false, false)
}

// cleaned is the record of a task that was cleaned up and whose folder has not come back since.
func (m *Manager) cleaned(id string) (cleaning, bool) {
	if m.cleans == nil {
		return cleaning{}, false
	}
	for _, c := range slices.Backward(m.cleans.read().Done) {
		if c.TaskID == id {
			return c, c.RestoredAt == "" && (c.Folder == "" || missing(c.Folder))
		}
	}
	return cleaning{}, false
}

// backToWork brings back the task that did a thing on the board, if that was cleaned up since: it is to go on with it.
func (m *Manager) backToWork(ctx context.Context, todo string) error {
	t, err := m.opt.Store.Todo(ctx, todo)
	if err != nil {
		return err
	}
	c, ok := m.cleaned(t.TaskID)
	if !ok {
		return nil
	}
	if task, err := m.Task(ctx, t.TaskID); err != nil || !task.Archived {
		return nil
	}
	_, err = m.Restore(ctx, c.CategoryID, c.ID)
	return err
}
