package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
	reg "rift/internal/works"
)

const (
	// worksDir is where the folders of works go, in that for worktrees.
	worksDir = "works"
	// lowSpace is how much room there should be left for more copies: with less the user is told first. sizingWait bounds
	// how long it takes to find out how much they need.
	lowSpace   = 5 << 30
	sizingWait = 10 * time.Second
	// maxPlaces is how many projects one work may hold.
	maxPlaces = 20
	// goneName begins the name of a folder that is being deleted.
	goneName = ".gone-"
)

var (
	errNoWorks  = &UserError{"这台设备不能建工作"}
	latinWords  = regexp.MustCompile(`[a-z0-9]+`)
	workID      = regexp.MustCompile(`^w_[0-9a-f]{12}$`)
	badInFolder = regexp.MustCompile(`[/\\:\x00-\x1f\x7f]+`)
)

// keepsWorks is whether works can be made on this device.
func (m *Manager) keepsWorks() bool {
	return m.opt.Works != nil && m.worktreeRoot() != "" && m.opt.Bosses != nil
}

func workErr(err error) error {
	var broken *reg.BrokenError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, reg.ErrNotFound):
		return ErrNoWork
	case errors.Is(err, reg.ErrMoved):
		return &ConflictError{Msg: err.Error()}
	case errors.As(err, &broken):
		return &UserError{broken.Msg}
	}
	return err
}

// ErrNoWork means that there is no such work on this device.
var ErrNoWork = errors.New("没有这个工作")

// workPlan is a work about to be made: which conversation it has, and what goes in it.
type workPlan struct {
	id, title, goal, category string
	talk                      protocol.Asker
	// makeTalk has a conversation made for it, under the id of talk.
	makeTalk bool
	places   []placePlan
}

type placePlan struct {
	dir  string
	how  protocol.WorkHow
	base string
}

// makeWork makes all of p or nothing. What it is about to do is written down first, so that a riftd that is gone in the
// middle takes it back when it is there again.
func (m *Manager) makeWork(ctx context.Context, p workPlan) (_ reg.Work, err error) {
	if !m.keepsWorks() {
		return reg.Work{}, errNoWorks
	}
	if why := m.opt.Works.Broken(); why != "" {
		return reg.Work{}, &UserError{why}
	}
	// A client that hangs up must not leave half of it.
	ctx = context.WithoutCancel(ctx)
	w, plans, err := m.planWork(ctx, p)
	if err != nil {
		return reg.Work{}, err
	}
	var open []string
	for _, x := range w.Places {
		if x.How == protocol.WorkDirect {
			open = append(open, x.Real)
		}
	}
	// Someone may be at work right in such a folder: nobody else begins there before that is known.
	m.opt.Works.Shut(open...)
	defer func() {
		m.opt.Works.Opened(open...)
		m.pumps.Go(m.takeTurns)
	}()
	if err := m.opt.Works.Add(w); err != nil {
		return reg.Work{}, workErr(err)
	}
	defer func() {
		if err != nil {
			m.takeWorkBack(ctx, w.ID)
		}
	}()
	if err := os.MkdirAll(w.Root, 0o700); err != nil {
		return reg.Work{}, fmt.Errorf("make the folder of a work: %w", err)
	}
	for i, x := range w.Places {
		if x.How == protocol.WorkCopy {
			err = makeWorktree(ctx, plans[i])
		} else {
			err = os.Symlink(x.Project, x.Dir)
		}
		if err != nil {
			return reg.Work{}, inRepoNamed(x.Name, err)
		}
	}
	if p.makeTalk {
		if _, err := m.startBossChat(ctx, p.category, p.talk.TaskID, p.title); err != nil {
			return reg.Work{}, err
		}
	}
	for _, id := range m.idsWhere(func(t *task) bool { return active(t) || t.backgroundRunning() || stopsHalfway(t.t) && !t.t.Archived }) {
		if t, err := m.lock(id); err == nil {
			if active(t) || t.backgroundRunning() || stopsHalfway(t.t) {
				m.opt.Works.Adopt(id, realOrClean(t.t.Workdir))
			}
			t.mu.Unlock()
		}
	}
	w, err = m.opt.Works.Change(w.ID, 0, func(w *reg.Work) (bool, error) {
		for i := range w.Places {
			if p := &w.Places[i]; p.How == protocol.WorkCopy && len(p.Repos) == 0 {
				p.Start, _ = look(ctx, p.Dir, "rev-parse", "--verify", "HEAD^{commit}")
				p.Tip, p.Clean = p.Start, p.Start != ""
			}
		}
		w.Making = false
		return false, nil
	})
	if err != nil {
		return reg.Work{}, workErr(err)
	}
	m.chatMu.Lock()
	m.worktreeDirs = append(m.worktreeDirs, w.Root)
	m.chatMu.Unlock()
	m.worksChanged()
	return w, nil
}

// planWork checks all of p before anything is made.
func (m *Manager) planWork(ctx context.Context, p workPlan) (reg.Work, []worktreePlan, error) {
	none := reg.Work{}
	switch {
	case len(p.places) == 0:
		return none, nil, &UserError{"请写要放进哪些项目"}
	case len(p.places) > maxPlaces:
		return none, nil, &UserError{fmt.Sprintf("一个工作最多放 %d 个项目", maxPlaces)}
	}
	tag := m.freeTag(ctx, p, func() string { return randHex(2) })
	w := reg.Work{ID: p.id, Title: p.title, CategoryID: p.category, Talk: p.talk, Making: true,
		Root:   filepath.Join(m.worktreeRoot(), worksDir, slug(p.title)+"-"+tag),
		Record: protocol.WorkRecord{Goal: p.goal, Decided: []protocol.WorkDecided{}, Order: []string{}}, Tasks: []protocol.WorkTask{}}
	if _, err := os.Lstat(w.Root); err == nil {
		return none, nil, &UserError{"文件夹名撞了，再试一次"}
	}
	branch := "work/" + tag
	plans := make([]worktreePlan, len(p.places))
	for i, x := range p.places {
		real := realOrClean(x.dir)
		proj, ok := m.opt.Workdirs.ProjectFor(x.dir)
		if fi, err := os.Stat(x.dir); err != nil || !fi.IsDir() || !ok {
			return none, nil, &UserError{"这个目录不在允许的工作目录里：" + x.dir}
		}
		pl := reg.Place{WorkPlace: protocol.WorkPlace{ID: fmt.Sprintf("p%d", i+1), Name: orElse(proj.Name, filepath.Base(x.dir)), How: x.how, Project: x.dir}, Real: real}
		if slices.ContainsFunc(w.Places, func(o reg.Place) bool { return o.Project == x.dir }) {
			return none, nil, &UserError{"「" + pl.Name + "」写了两次"}
		}
		pl.Dir = filepath.Join(w.Root, folderName(pl.Name, w.Places))
		_, group := m.groupRepos(x.dir)
		switch x.how {
		case protocol.WorkCopy:
			base := x.base
			if base == "" && !group {
				base, _ = defaultBase(ctx, x.dir, proj.DefaultBranch)
			}
			plan, err := m.planWorktree(ctx, Creator{}, x.dir, protocol.NewWorktree{Branch: branch, Base: base})
			if err != nil {
				return none, nil, inRepoNamed(pl.Name, err)
			}
			plan.dir = pl.Dir
			pl.Real, pl.Branch, pl.Base, plans[i] = realOrClean(pl.Dir), branch, base, plan
			for _, r := range plan.repos {
				pl.Repos = append(pl.Repos, protocol.TaskRepo{Name: r.name, Base: r.base})
			}
		case protocol.WorkDirect:
			if _, err := look(ctx, x.dir, "rev-parse", "--git-dir"); err == nil || group {
				return none, nil, &UserError{"「" + pl.Name + "」是代码仓库，只能“单独改”（copy）或“只看”（look）：直接改没有合并前这一步，两个工作会互相踩"}
			}
		case protocol.WorkLook:
		default:
			return none, nil, &UserError{"how 只能是 copy、look 或 direct"}
		}
		w.Places = append(w.Places, pl)
		if x.how == protocol.WorkCopy {
			w.Record.Order = append(w.Record.Order, pl.ID)
		}
	}
	return w, plans, nil
}

// freeTag is what the folder and the branches of a new work are told apart by: short, so one may be in use already, also by
// what an archived work left behind. Should none be found, whoever asked is told of the one that is taken.
func (m *Manager) freeTag(ctx context.Context, p workPlan, draw func() string) (tag string) {
	for range 20 {
		tag = draw()
		taken := !missing(filepath.Join(m.worktreeRoot(), worksDir, slug(p.title)+"-"+tag))
		for _, x := range p.places {
			taken = taken || x.how == protocol.WorkCopy && hasLocalBranch(ctx, x.dir, "work/"+tag)
		}
		if !taken {
			break
		}
	}
	return tag
}

// slug is what of a title can go into the name of a folder that scripts have to cope with.
func slug(title string) string {
	words := latinWords.FindAllString(strings.ToLower(title), 4)
	if s := strings.Join(words, "-"); s != "" {
		return s[:min(len(s), 32)]
	}
	return "work"
}

// folderName is what the folder of a project called name is called in a work that has others.
func folderName(name string, others []reg.Place) string {
	name = strings.Trim(badInFolder.ReplaceAllString(name, "-"), ". ")
	if name == "" {
		name = "project"
	}
	taken := func(n string) bool {
		return slices.ContainsFunc(others, func(o reg.Place) bool { return strings.EqualFold(filepath.Base(o.Dir), n) })
	}
	out := name
	for i := 2; taken(out); i++ {
		out = fmt.Sprintf("%s-%d", name, i)
	}
	return out
}

// takeWorkBack undoes what there is of a work that did not come to be. Nobody was told of its folders yet, so nothing in
// them is anybody's. What cannot be taken away stays, and is said to.
func (m *Manager) takeWorkBack(ctx context.Context, id string) {
	w, err := m.opt.Works.Get(id)
	if err != nil {
		log.Printf("work %s: take it back: %v", id, err)
		return
	}
	var left []protocol.WorkFate
	for _, p := range w.Places {
		why := "登记的路径不对，没有动"
		if ownPlace(w, p) {
			why = undoPlace(ctx, p)
		}
		if why != "" {
			left = append(left, protocol.WorkFate{PlaceID: p.ID, Name: p.Name, Kind: protocol.WorkFateStays, Why: why, Dir: p.Dir})
		}
	}
	if talk, err := m.opt.Store.Task(ctx, w.Talk.TaskID); err == nil && w.Talk.DeviceID == "" && talk.Title == w.Title && talk.LastSeq == 0 {
		// It was made for this one, and nobody has said anything in it.
		if _, err := m.Delete(ctx, talk.ID, DeleteOptions{}); err != nil {
			log.Printf("work %s: delete its conversation: %v", id, err)
		}
	}
	// Goes only when it is empty.
	_ = os.Remove(w.Root)
	if len(left) == 0 {
		err = m.opt.Works.Forget(id)
	} else {
		_, err = m.opt.Works.Change(id, 0, func(w *reg.Work) (bool, error) {
			w.Making, w.ArchivedAt, w.Left = false, m.now().UTC().Format(stampForm), left
			return true, nil
		})
	}
	if err != nil {
		log.Printf("work %s: note that it was taken back: %v", id, err)
	}
	m.worksChanged()
}

// ownPlace is whether p is where riftd puts the folders of a work: only there does it delete any.
func ownPlace(w reg.Work, p reg.Place) bool {
	return filepath.IsAbs(p.Dir) && filepath.Clean(p.Dir) == p.Dir && filepath.Dir(p.Dir) == w.Root && filepath.Base(filepath.Dir(w.Root)) == worksDir
}

// undoPlace takes away what was made for p, and says why something of it is still there.
func undoPlace(ctx context.Context, p reg.Place) string {
	if p.How != protocol.WorkCopy {
		return dropLink(p.Dir)
	}
	type part struct{ src, dst string }
	parts := []part{{p.Project, p.Dir}}
	if len(p.Repos) > 0 {
		parts = nil
		for _, r := range p.Repos {
			parts = append(parts, part{filepath.Join(p.Project, r.Name), filepath.Join(p.Dir, r.Name)})
		}
	}
	for _, x := range parts {
		// A git that was killed in the middle leaves it locked.
		_, _ = git(ctx, x.src, nil, "worktree", "unlock", "--", x.dst)
		removeWorktree(ctx, x.src, x.dst, p.Branch)
		if hasLocalBranch(ctx, x.src, p.Branch) {
			return "分支 " + p.Branch + " 没能删掉"
		}
	}
	if err := os.RemoveAll(p.Dir); err != nil || !missing(p.Dir) {
		return "文件夹没能删掉"
	}
	return ""
}

// dropLink takes away a link, never what it leads to, and says why something is still there.
func dropLink(at string) string {
	fi, err := os.Lstat(at)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ""
	case err != nil:
		return "读不了它的文件夹"
	case fi.Mode()&fs.ModeSymlink == 0:
		return "它已经不是链接了，被换成了别的东西，没有动"
	}
	if err := os.Remove(at); err != nil {
		return "链接没能删掉"
	}
	return ""
}

// recoverWorks goes on with what the last riftd did not come to the end of. Until it has, nobody begins there: see
// works.Store.Take.
func (m *Manager) recoverWorks(ctx context.Context, found []reg.Work) {
	for _, w := range found {
		switch {
		case w.Making:
			m.takeWorkBack(ctx, w.ID)
		case w.Closing != nil:
			if _, err := m.closeWork(ctx, w.ID); err != nil {
				log.Printf("work %s: go on with archiving it: %v", w.ID, err)
			}
			m.takeTurns()
		case w.Ending:
			if err := m.endThings(ctx, w.ID); err != nil {
				log.Printf("work %s: go on with ending it: %v", w.ID, err)
			}
		}
	}
}

// worksChanged has clients read the works again.
func (m *Manager) worksChanged() { m.broadcast(Notice{Works: true}) }

// short says that there is little space left for the copies of p, and about how much they take; empty when there is enough.
// The dependencies are installed anew in each, so it goes by what the project takes as it is, without git's own files.
func (m *Manager) short(ctx context.Context, p workPlan) string {
	copies := slices.DeleteFunc(slices.Clone(p.places), func(x placePlan) bool { return x.how != protocol.WorkCopy })
	if len(copies) == 0 {
		return ""
	}
	dir := m.worktreeRoot()
	for missing(dir) && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
	}
	left, err := m.opt.FreeSpace(dir)
	if err != nil || left >= lowSpace {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, sizingWait)
	defer cancel()
	var need int64
	for _, x := range copies {
		need += spaceOf(ctx, x.dir)
		if git := filepath.Join(x.dir, ".git"); !missing(git) {
			need -= spaceOf(ctx, git)
		}
	}
	size := "照原来的文件夹估，大概要 " + sizeWord(max(need, 0))
	if ctx.Err() != nil {
		size = "项目很大，没能估出要多少，至少 " + sizeWord(max(need, 0))
	}
	return fmt.Sprintf("这台设备只剩 %s 空间，还没有建。%d 个单独改的项目各多占一份，依赖也要重装，%s", sizeWord(int64(left)), len(copies), size)
}

func freeSpace(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, fmt.Errorf("look how much space is left in %s: %w", dir, err)
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

const shortAsk = "。先告诉用户只剩多少、大概要多少，请他腾出空间；他说照样建，再带上 anyway 调用一次"

// lookedAfter keeps what is known of the folders task worked in, now that it is done with them for the time being.
func (m *Manager) lookedAfter(ctx context.Context, task string) {
	t, err := m.opt.Store.Task(ctx, task)
	if err != nil {
		return
	}
	dir := realOrClean(t.Workdir)
	for _, w := range m.opt.Works.All() {
		for _, p := range w.Places {
			if !w.Open() || p.How != protocol.WorkCopy || p.Dropped || len(p.Repos) > 0 || p.Real != dir || m.opt.Works.Holder(p.Real) != "" {
				continue
			}
			tip, err := look(ctx, p.Dir, "rev-parse", "--verify", "HEAD^{commit}")
			out, derr := look(ctx, p.Dir, "status", "--porcelain", "--untracked-files=all")
			if err != nil || derr != nil {
				continue
			}
			clean, merged := out == "", ""
			if clean && tip != p.Start && branchMerged(ctx, p.Project, p.Branch, p.Base) {
				if merged = p.MergedAt; merged == "" {
					merged = m.now().UTC().Format(stampForm)
				}
			}
			if _, err := m.opt.Works.Change(w.ID, 0, func(w *reg.Work) (bool, error) {
				for i := range w.Places {
					// Another one may have taken it meanwhile.
					if x := &w.Places[i]; x.ID == p.ID && !x.Dropped {
						x.Tip, x.Clean, x.MergedAt = tip, clean, merged
					}
				}
				return false, nil
			}); err != nil {
				log.Printf("work %s: note how %s is: %v", w.ID, p.Name, err)
			}
			m.worksChanged()
		}
	}
}

// bringPlaceBack makes the folder of a copy again that was deleted, as an older Rift does with one in which nothing was
// left to lose. It does not when something was lost by that, and says what.
func (m *Manager) bringPlaceBack(ctx context.Context, w reg.Work, p reg.Place) error {
	state, why := m.placeState(ctx, p)
	switch {
	case state == protocol.WorkPlaceFine:
		return nil
	case state != protocol.WorkPlaceGone || why != "":
		return &UserError{"「" + p.Name + "」现在用不了：" + orElse(why, "找不到它的文件夹")}
	}
	if len(p.Repos) > 0 {
		return &UserError{"「" + p.Name + "」的文件夹不见了，项目组的不能自动重建"}
	}
	args := []string{"worktree", "add", "--", p.Dir, p.Branch}
	if !hasLocalBranch(ctx, p.Project, p.Branch) {
		args = []string{"worktree", "add", "--no-track", "-b", p.Branch, "--", p.Dir, p.Tip}
	}
	// Git still has the one that is gone on its list.
	if listed, err := worktreeRegistered(ctx, p.Project, p.Dir); err == nil && listed {
		_, _ = git(ctx, p.Project, nil, "worktree", "remove", "--force", "--", p.Dir)
	}
	if err := os.MkdirAll(filepath.Dir(p.Dir), 0o700); err != nil {
		return fmt.Errorf("make the folder of a work: %w", err)
	}
	if _, err := git(ctx, p.Project, nil, args...); err != nil {
		return &UserError{"「" + p.Name + "」的文件夹不见了，重建没成：" + err.Error()}
	}
	_, err := m.opt.Works.Change(w.ID, 0, func(w *reg.Work) (bool, error) {
		for i := range w.Places {
			if w.Places[i].ID == p.ID {
				// What its init script had put there is gone as well.
				w.Places[i].SetUp = false
			}
		}
		return false, nil
	})
	return workErr(err)
}

// placeState is what is the matter with the folder of p; why says of one that is gone what was lost, and is empty when it
// can be made again as it was.
func (m *Manager) placeState(ctx context.Context, p reg.Place) (protocol.WorkPlaceState, string) {
	if p.Dropped {
		return protocol.WorkPlaceFine, ""
	}
	if _, ok := m.opt.Workdirs.ProjectFor(p.Project); !ok || folderGone(p.Project) {
		return protocol.WorkPlaceLost, "找不到原来的项目了"
	}
	if missing(p.Project) {
		return protocol.WorkPlaceAway, "它在的磁盘没有接上"
	}
	if p.How != protocol.WorkCopy || !missing(p.Dir) {
		return protocol.WorkPlaceFine, ""
	}
	// The folder above it goes along when nothing else is left in there.
	if root := filepath.Dir(filepath.Dir(p.Dir)); missing(root) && missing(filepath.Dir(root)) {
		return protocol.WorkPlaceAway, "它在的磁盘没有接上"
	}
	if !p.Clean {
		return protocol.WorkPlaceGone, "文件夹被删掉了，里面没提交的改动找不回来了"
	}
	if len(p.Repos) > 0 || hasLocalBranch(ctx, p.Project, p.Branch) {
		return protocol.WorkPlaceGone, ""
	}
	if _, err := look(ctx, p.Project, "cat-file", "-e", p.Tip+"^{commit}"); p.Tip == "" || err != nil {
		return protocol.WorkPlaceGone, "文件夹和分支都被删掉了，里面的提交也找不到了"
	}
	return protocol.WorkPlaceGone, ""
}

// startBossChat is StartBossChat under an id that was settled before, with a title of its own.
func (m *Manager) startBossChat(ctx context.Context, category, id, title string) (protocol.Task, error) {
	if t, err := m.Task(ctx, id); err == nil {
		return t, nil
	}
	return m.bossChat(ctx, category, id, title)
}

// queueFirst keeps what a new task is to begin with until its folder is free. Caller holds t.mu; t is stored and known.
func (m *Manager) queueFirst(ctx context.Context, t *task, prompt string, refs []protocol.AttachmentRef, from []protocol.MessageFrom) error {
	q, err := m.opt.Store.EnqueueFrom(ctx, t.t.ID, "q_"+randHex(8), prompt, from, refs...)
	if err != nil {
		return err
	}
	// As with a fork that has yet to begin, the project's init script comes before that.
	t.next, t.forkInit, t.paused = append(t.next, q.ID), true, false
	return m.emitQueue(ctx, t)
}

// beginQueued has t begin with the project's init script when what is queued is the first it is told.
func (m *Manager) beginQueued(ctx context.Context, t *task, q protocol.QueuedMessage) (begun bool, err error) {
	if err := m.restoreInit(ctx, t); err != nil || !t.forkInit {
		return false, err
	}
	t.forkInit = false
	proj, script := m.taskInitScript(t.t)
	if script == "" {
		return false, nil
	}
	t.firstPending, t.firstPrompt, t.firstAttachments, t.firstFrom = true, q.Text, q.Attachments, q.From
	if err := m.startInit(ctx, t, proj, script); err != nil {
		return false, err
	}
	if _, err := m.opt.Store.Dequeue(ctx, t.t.ID, q.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return true, err
	}
	return true, m.emitQueue(ctx, t)
}
