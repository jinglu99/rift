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
	// sizeWait bounds how long the list waits for how much space the folders take.
	sizeWait = 20 * time.Second
)

// Terminals are those the user has open for tasks (terminal.Manager in production).
type Terminals interface {
	Open(task string) bool
	CloseTask(task string)
}

var errNoClean = &UserError{"这台设备还不能清理任务"}

// judged is what is known of a finished task when it comes to cleaning it.
type judged struct {
	t protocol.Task
	// busy says why it cannot be cleaned now, open what the user may not be done with.
	busy string
	open []string
	// approved means that it is on the board and over there. edits, that it changed files right in the project's folder.
	approved, edits bool
	finished        time.Time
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
func (m *Manager) judge(ctx context.Context, id string) (j judged, err error) {
	if j, err = m.standing(ctx, id); err != nil || j.busy != "" || j.t.WorktreeOf == "" {
		return j, err
	}
	if j.busy, err = m.worktreeBlocked(ctx, j.t); err != nil || j.busy != "" {
		return j, err
	}
	j.held = m.lookInto(ctx, j.t)
	return j, ctx.Err()
}

// standing is judge without a look at the folder.
func (m *Manager) standing(ctx context.Context, id string) (j judged, err error) {
	t, err := m.lock(id)
	if err != nil {
		return j, err
	}
	j.t = t.t
	working := active(t)
	rests, err := m.finished(ctx, t)
	pending, asked, cut := t.firstPending, t.sideBusy.Load(), t.t.CutOff
	// What was cut off never counts as finished; without this it would pass for a command that still runs.
	rests = rests || cut != nil && !working && !t.backgroundRunning()
	t.mu.Unlock()
	if err != nil {
		return j, err
	}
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
	case m.helping(id):
		j.busy = "它派出的帮手还在做"
	}
	todos, err := m.opt.Store.TodosOf(ctx, id)
	if err != nil {
		return j, err
	}
	j.finished = laterOf(j.finished, j.t.ActiveAt)
	for _, x := range todos {
		switch {
		case x.State == protocol.TodoDropped && x.ReplacedBy != nil:
			// A boss may have said so: nobody looked at what is in the folder.
			j.finished = laterOf(j.finished, x.DoneAt)
			j.open = append(j.open, "这件事由「"+x.ReplacedBy.Title+"」取代了，它做到一半的要不要留由你定")
		case x.State == protocol.TodoDone || x.State == protocol.TodoDropped:
			j.approved, j.finished = true, laterOf(j.finished, x.DoneAt)
		case x.Ready != "":
			j.open = append(j.open, "你还没在任务板上点“没问题”")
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

// helping is whether a task that id gave work to is at it.
func (m *Manager) helping(id string) bool {
	return len(m.idsWhere(func(t *task) bool { return t.kin.parent == id && active(t) })) > 0
}

// keeps says why j is not to be cleaned without the user's own click; empty when it may be. A boss the user asked goes by
// the same rules but for the time that has to pass.
func (m *Manager) keeps(j judged, c protocol.AutoClean, by protocol.CleanedBy) string {
	switch why := slices.Concat(j.open, j.loses, j.unmerged); {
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
	since, err := time.Parse(time.RFC3339, c.Since)
	if !c.On || err != nil {
		return "没有打开自动清理"
	}
	if j.finished.Before(since) {
		return "打开自动清理之前就结束了，等你来清"
	}
	wait := time.Duration(c.AfterHours) * time.Hour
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

// judgeAll looks at all that is done of a category, the latest first.
func (m *Manager) judgeAll(ctx context.Context, category string) []judged {
	ids := m.workDone(category)
	out := make([]judged, len(ids))
	eachRepo(len(ids), func(i int) {
		var err error
		if out[i], err = m.judge(ctx, ids[i]); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("task %s: see whether it can be cleaned: %v", ids[i], err)
			out[i].busy = "没能核对，稍后再试"
		}
	})
	out = slices.DeleteFunc(out, func(j judged) bool { return j.t.ID == "" })
	slices.SortFunc(out, func(a, b judged) int { return b.finished.Compare(a.finished) })
	return out
}

// Cleanable lists what is done of a category here, for the user to pick from, and what was cleaned before.
func (m *Manager) Cleanable(ctx context.Context, category string) (protocol.CleanList, error) {
	out := protocol.CleanList{Items: []protocol.CleanItem{}, Records: []protocol.CleanRecord{}}
	if err := m.cleanFor(category); err != nil {
		return out, err
	}
	all := m.judgeAll(ctx, category)
	sctx, cancel := context.WithTimeout(ctx, sizeWait)
	defer cancel()
	out.Items = make([]protocol.CleanItem, len(all))
	eachRepo(len(all), func(i int) {
		j := all[i]
		x := protocol.CleanItem{TaskID: j.t.ID, Title: j.t.Title, Project: m.projectOf(kinOf(j.t).place), Branch: j.t.Branch, State: stateOf(j),
			Why: append([]string{}, j.open...), Loses: append([]string{}, j.loses...), Unmerged: append([]string{}, j.unmerged...), Seen: j.mark}
		if !j.finished.IsZero() && j.t.Status == protocol.TaskIdle {
			x.FinishedAt = j.finished.UTC().Format(time.RFC3339)
		}
		if j.busy != "" {
			x.Why = []string{j.busy}
		}
		if j.t.WorktreeOf != "" && !missing(j.t.Workdir) {
			x.Folder, x.Bytes = j.t.Workdir, spaceOf(sctx, j.t.Workdir)
		}
		out.Items[i] = x
	})
	if err := ctx.Err(); err != nil {
		return out, err
	}
	for _, c := range slices.Backward(m.cleans.read().Done) {
		if c.CategoryID == category {
			out.Records = append(out.Records, c.CleanRecord)
		}
	}
	return out, nil
}

func stateOf(j judged) protocol.CleanState {
	switch {
	case j.busy != "":
		return protocol.CleanBusy
	case len(j.loses)+len(j.unmerged) > 0:
		return protocol.CleanCareful
	case len(j.open) > 0:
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
			out.Outcomes = append(out.Outcomes, protocol.CleanOutcome{TaskID: p.TaskID, Why: "它不在已结束的任务里了，看一下最新的再清"})
			continue
		}
		out.Outcomes = append(out.Outcomes, m.cleanOne(ctx, category, p.TaskID, protocol.CleanedByUser, func(j judged) string {
			switch s := stateOf(j); {
			case s == protocol.CleanBusy:
				return j.busy
			case s == protocol.CleanCareful && !p.Lose:
				return "里面有没合并或没提交的改动，要单独勾选才清：" + strings.Join(slices.Concat(j.loses, j.unmerged), "；")
			case s == protocol.CleanCareful && p.Seen != j.mark:
				return "里面的改动和你刚才看到的不一样了，看一下最新的再清"
			}
			return ""
		}))
	}
	return out, nil
}

// cleanOne puts away one task if keep, asked right before with what is known then, has nothing against it: its folder and
// merged branch go, its conversation to the archive.
func (m *Manager) cleanOne(ctx context.Context, category, id string, by protocol.CleanedBy, keep func(judged) string) protocol.CleanOutcome {
	out := protocol.CleanOutcome{TaskID: id}
	c, why, err := m.setAside(ctx, category, id, by, keep)
	out.Title = c.Title
	switch {
	case err != nil:
		var ue *UserError
		if !errors.As(err, &ue) {
			log.Printf("task %s: clean it: %v", id, err)
		}
		out.Why = "没清成：" + err.Error()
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
func (m *Manager) setAside(ctx context.Context, category, id string, by protocol.CleanedBy, keep func(judged) string) (c cleaning, why string, err error) {
	m.dirMu.Lock()
	defer m.dirMu.Unlock()
	j, err := m.judge(ctx, id)
	c.Title = j.t.Title
	if err != nil {
		return c, "", err
	}
	if why := keep(j); why != "" {
		return c, why, nil
	}
	if by == protocol.CleanedByUser && m.opt.Terminals != nil {
		m.opt.Terminals.CloseTask(id)
	}
	t, err := m.lock(id)
	if err != nil {
		return c, "", err
	}
	sess, pumped := t.sess, t.pumped
	t.mu.Unlock()
	if sess != nil {
		// What its process does as it ends counts too.
		_ = sess.Close()
		if pumped != nil {
			<-pumped
		}
		if j, err = m.judge(ctx, id); err != nil {
			return c, "", err
		}
		if why := keep(j); why != "" {
			return c, why, nil
		}
	}
	// Counted before taking t.mu: worktreeSharers locks the other tasks.
	_, onBranch := m.worktreeSharers(j.t)
	if err := t.lock(); err != nil {
		return c, "", err
	}
	defer t.mu.Unlock()
	if active(t) || t.sess != nil || t.t.Archived || t.t.LastSeq != j.t.LastSeq {
		return c, "它刚刚又有了动静，先不清", nil
	}
	c = cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_" + randHex(8), TaskID: id, CategoryID: category, Title: j.t.Title, Project: m.projectOf(t.kin.place),
		Branch: j.t.Branch, At: m.now().UTC().Format(time.RFC3339), By: by, Lost: j.loses}, Tips: j.tips}
	if j.t.WorktreeOf != "" {
		for i := range c.Tips {
			c.Tips[i].Drop = c.Tips[i].Drop && onBranch == 0
		}
		if !missing(j.t.Workdir) {
			c.Folder, c.Aside = j.t.Workdir, filepath.Join(filepath.Dir(j.t.Workdir), ".cleaning-"+c.ID)
		}
		if err := m.cleans.begin(c); err != nil {
			return c, "", err
		}
		if c.Aside != "" {
			if err := os.Rename(c.Folder, c.Aside); err != nil {
				return c, "", errors.Join(&UserError{"文件夹动不了：" + err.Error()}, m.cleans.drop(c.ID))
			}
		}
		m.unhook(ctx, &c)
		m.forgetFolder(ctx, j.t.Workdir)
	}
	_, err = m.saveArchived(ctx, t, true)
	return c, "", err
}

// unhook has git forget the worktrees whose folder is gone, and deletes their branches if they are still where they were.
func (m *Manager) unhook(ctx context.Context, c *cleaning) {
	c.BranchKept = false
	for _, p := range c.Tips {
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
		if !p.Drop || !dropBranch(ctx, p) {
			c.BranchKept = c.BranchKept || hasLocalBranch(ctx, p.Repo, p.Branch)
		}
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
	if c.Aside != "" && !missing(c.Aside) {
		c.Bytes = spaceOf(context.Background(), c.Aside)
		if err := removeTree(c.Aside); err != nil {
			log.Printf("task %s: cleaned, but its folder is still there: %v", c.TaskID, err)
			return
		}
	}
	if err := m.cleans.done(*c); err != nil {
		log.Printf("task %s: note that it was cleaned: %v", c.TaskID, err)
	}
}

// removeTree deletes dir, also where folders in it are read-only, as Go's module cache makes them.
func removeTree(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// goOnCleaning finishes what riftd was at as it stopped. Before the folder was moved nothing had happened.
func (m *Manager) goOnCleaning(ctx context.Context) error {
	if m.cleans == nil {
		return nil
	}
	for _, c := range m.cleans.read().Doing {
		back := c.Folder != "" && !missing(c.Folder)
		moved := c.Aside == "" || !missing(c.Aside) || folderGone(c.Folder)
		switch {
		case back && missing(c.Aside):
			if err := m.cleans.drop(c.ID); err != nil {
				return err
			}
			continue
		case !moved:
			// The disk it is on is away.
			continue
		case !back:
			m.unhook(ctx, &c)
			if t, err := m.lock(c.TaskID); err == nil {
				_, err = m.saveArchived(ctx, t, true)
				t.mu.Unlock()
				if err != nil {
					return err
				}
			}
		}
		m.cleanWG.Go(func() { m.throwAway(&c) })
	}
	return nil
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
	if m.opt.Bosses == nil || m.cleans == nil {
		return
	}
	for _, c := range m.cleans.read().Doing {
		if c.Aside != "" && !missing(c.Aside) && ctx.Err() == nil {
			m.throwAway(&c)
		}
	}
	for _, c := range m.opt.Bosses.List() {
		if c.Off || c.Clean == nil || !c.Clean.On || m.outside(c.ID, "", "") != nil {
			continue
		}
		var gone []protocol.CleanOutcome
		for _, id := range m.workDone(c.ID) {
			if ctx.Err() != nil || m.closing.Load() {
				return
			}
			j, err := m.standing(ctx, id)
			// The folder is only worth a look when all else is settled; until then it may have commits, which wait less.
			if j.moved = true; err != nil || m.keeps(j, *c.Clean, protocol.CleanedByRift) != "" {
				continue
			}
			o := m.cleanOne(context.WithoutCancel(ctx), c.ID, id, protocol.CleanedByRift, func(j judged) string { return m.keeps(j, *c.Clean, protocol.CleanedByRift) })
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
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: "自动清理了" + cleanedText(gone) + "。右上角“清理”里能找回"}); err != nil {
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
	if c.Folder != "" {
		if err := bringBack(ctx, t, c); err != nil {
			return none, err
		}
	}
	if t, err = m.SetArchived(ctx, c.TaskID, false, false); err != nil {
		return none, err
	}
	return t, m.cleans.restored(c.ID, m.now().UTC().Format(time.RFC3339))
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
		if err == nil {
			return
		}
		for _, p := range c.Tips {
			_, _ = git(ctx, p.Repo, nil, "worktree", "remove", "--force", "--", p.Dir)
		}
		if group {
			_ = os.RemoveAll(c.Folder)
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
