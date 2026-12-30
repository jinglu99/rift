package tasks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/workdirs"
)

var (
	ErrForkUnsupported = errors.New("只有在这台设备上运行的 Claude Code 任务能分叉")
	// ErrWorktreeOwnerOnly: making a worktree runs git on the device, and only its owner may run commands.
	ErrWorktreeOwnerOnly = errors.New("只有设备主人能新建 worktree")
)

var attachmentURL = regexp.MustCompile(regexp.QuoteMeta(protocol.AttachmentURLPrefix) + `([A-Za-z0-9_-]+)`)

// forkSource returns task id when by may fork it.
func (m *Manager) forkSource(by Creator, id string) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	src := t.t
	t.mu.Unlock()
	switch {
	case src.CreatedBy != by.UserID:
		return protocol.Task{}, ErrNotFound
	case src.Agent != protocol.AgentClaudeCode || src.AgentDeviceID != "":
		return protocol.Task{}, ErrForkUnsupported
	// A chat's fork shares its folder, as Claude Code's /branch shares the working directory.
	case src.Chat:
		if fi, err := os.Stat(src.Workdir); err != nil || !fi.IsDir() {
			return protocol.Task{}, ErrChatFolderGone
		}
	case !m.allowed(by.UserID, src.Workdir, "") && !m.inOwnWorktree(src, src.Workdir, ""):
		return protocol.Task{}, &UserError{"这个目录不在允许的工作目录里：" + src.Workdir}
	}
	return src, nil
}

// inOwnWorktree reports whether p is inside t's own worktree while its project is still allowed to t's creator.
func (m *Manager) inOwnWorktree(t protocol.Task, p, base string) bool {
	return t.WorktreeOf != "" && workdirs.Within(p, base, []string{t.Workdir}) && m.allowed(t.CreatedBy, t.WorktreeOf, "")
}

// worktreeRefusal says why by cannot fork src into a new worktree, or "" when they can.
func (m *Manager) worktreeRefusal(ctx context.Context, by Creator, src protocol.Task) string {
	if src.Chat {
		return "对话不能新建 worktree"
	}
	if _, group := m.groupRepos(src.Workdir); group || len(src.WorktreeRepos) > 0 {
		return "项目组的任务暂时不能分叉到新的 worktree"
	}
	return m.worktreeRefusalIn(ctx, by, src.Workdir)
}

// ForkOptions tells the fork dialog whether id can fork into a new worktree.
func (m *Manager) ForkOptions(ctx context.Context, by Creator, id string) (protocol.ForkOptions, error) {
	src, err := m.forkSource(by, id)
	if err != nil {
		return protocol.ForkOptions{}, err
	}
	opts := protocol.ForkOptions{DefaultBranch: "rift/" + randHex(3)}
	if opts.WorktreeReason = m.worktreeRefusal(ctx, by, src); opts.WorktreeReason != "" {
		return opts, nil
	}
	opts.WorktreeOK = true
	opts.Dirty, err = dirty(ctx, src.Workdir)
	return opts, err
}

// Fork creates a new task with the history of id up to the turn that ended at req.AtSeq, in the same
// directory or a new worktree; its agent starts from a copy of that conversation at the first message.
func (m *Manager) Fork(ctx context.Context, by Creator, id string, req protocol.ForkTaskRequest) (_ protocol.Task, err error) {
	if req.ClientMsgID == "" {
		return protocol.Task{}, &UserError{"缺少 client_msg_id"}
	}
	m.making.Add(1)
	defer m.making.Add(-1)
	defer func() {
		if err == nil {
			return
		}
		// A source deleted meanwhile explains whatever went wrong while copying it.
		if _, gone := m.get(id); gone != nil {
			err = gone
		}
	}()
	if req.Worktree == nil {
		// The fork works in its source's folder, which must not go when the source is archived or deleted meanwhile.
		m.dirMu.Lock()
		defer m.dirMu.Unlock()
	}
	src, err := m.forkSource(by, id)
	if err != nil {
		return protocol.Task{}, err
	}
	if k, ok := m.kinship(src.ID); ok {
		if err := m.beyond(k, src.AgentDeviceID, ""); err != nil {
			return protocol.Task{}, err
		}
	}
	if wt := req.Worktree; wt != nil {
		if by.UserID != "" {
			return protocol.Task{}, ErrWorktreeOwnerOnly
		}
		if reason := m.worktreeRefusal(ctx, by, src); reason != "" {
			return protocol.Task{}, &UserError{reason}
		}
		if err := checkBranch(ctx, src.Workdir, wt.Branch); err != nil {
			return protocol.Task{}, err
		}
	}
	events, err := m.opt.Store.Events(ctx, src.ID, 0, 0)
	if err != nil {
		return protocol.Task{}, err
	}
	if indexOf(visibleEvents(events), req.AtSeq) < 0 && indexOf(events, req.AtSeq) >= 0 {
		return protocol.Task{}, &UserError{"这一轮已经回退掉了，不能从这里分叉"}
	}
	var end *protocol.Event
	for i := range events {
		if events[i].Seq == req.AtSeq {
			end = &events[i]
		}
	}
	switch {
	case end == nil || end.Type != protocol.EventTurnDone || end.ParentToolUseID != "":
		return protocol.Task{}, &UserError{"只能从一轮回答结束的地方分叉"}
	case end.AgentMsgID == "":
		return protocol.Task{}, &UserError{"这一轮早于分叉功能，不能从这里分叉"}
	}
	if err := beforeSwitch(events, req.AtSeq); err != nil {
		return protocol.Task{}, err
	}
	session, err := m.sessionAt(ctx, src, req.AtSeq)
	if err != nil {
		return protocol.Task{}, err
	}
	fresh, err := m.opt.Store.ClaimClientMsg(ctx, "", req.ClientMsgID)
	if err != nil {
		return protocol.Task{}, err
	}
	if !fresh {
		return protocol.Task{}, ErrDuplicate
	}
	abandon := func(err error) (protocol.Task, error) {
		return protocol.Task{}, errors.Join(err, m.opt.Store.ReleaseClientMsg(ctx, "", req.ClientMsgID))
	}
	f := &task{pending: map[string]pendingReq{}, t: protocol.Task{
		ID: "t_" + randHex(12), Title: src.Title + "（分叉）", Agent: src.Agent, Workdir: src.Workdir,
		PermissionMode: src.PermissionMode, Status: protocol.TaskIdle, AgentSessionID: newUUID(), Model: src.Model,
		CreatedBy: by.UserID, CreatedByName: by.Name, ProviderID: src.ProviderID, Effort: src.Effort,
		ForkedFromTaskID: src.ID, ForkedFromSeq: req.AtSeq, WorktreeOf: src.WorktreeOf, Branch: src.Branch, Chat: src.Chat,
		WorktreeBase: src.WorktreeBase, WorktreeRepos: src.WorktreeRepos,
	}}
	undo := func() {}
	if wt := req.Worktree; wt != nil {
		project := src.WorktreeOf
		if project == "" {
			project = src.Workdir
		}
		dir := worktreeDir(m.worktreeRoot(), project, wt.Branch)
		if err := addWorktree(ctx, src.Workdir, dir, wt.Branch, "HEAD", wt.CarryChanges); err != nil {
			return abandon(err)
		}
		undo = func() { removeWorktree(context.Background(), src.Workdir, dir, wt.Branch) }
		f.t.Workdir, f.t.WorktreeOf, f.t.Branch, f.t.WorktreeBase, f.forkInit = dir, project, wt.Branch, "", true
	}
	copies, err := m.copyAttachments(ctx, src.ID, f.t.ID, events[:indexOf(events, req.AtSeq)+1])
	if err != nil {
		undo()
		return abandon(err)
	}
	turns := 0
	for _, ev := range visibleEvents(events) {
		if ev.Seq > req.AtSeq {
			break
		}
		if ev.Type == protocol.EventTurnDone && ev.ParentToolUseID == "" {
			turns++
		}
	}
	created, err := m.opt.Store.CreateFork(ctx, f.t, store.Fork{SourceID: src.ID, UpTo: req.AtSeq, SessionID: session,
		At: end.AgentMsgID, Attachments: copies, Note: src.Title, Turns: turns})
	if err != nil {
		if root, rerr := m.attachmentsRoot(); rerr == nil && len(copies) > 0 {
			_ = os.RemoveAll(filepath.Join(root, f.t.ID))
		}
		undo()
		return abandon(err)
	}
	f.t = created
	if f.t.WorktreeOf != "" {
		m.chatMu.Lock()
		m.worktreeDirs = append(m.worktreeDirs, f.t.Workdir)
		m.chatMu.Unlock()
	}
	m.know(f)
	m.mu.Lock()
	m.tasks[f.t.ID] = f
	m.mu.Unlock()
	snap := f.t
	m.broadcast(Notice{Task: &snap})
	return created, nil
}

func indexOf(events []protocol.Event, seq int64) int {
	for i, ev := range events {
		if ev.Seq == seq {
			return i
		}
	}
	return -1
}

// sessionAt is the agent session that holds the turn ending at seq: a turn copied into a fork happened in its source.
func (m *Manager) sessionAt(ctx context.Context, t protocol.Task, seq int64) (string, error) {
	// Until its next start a rewound or forked task's turns are in the conversation it will continue.
	if from, at, err := m.opt.Store.PendingFork(ctx, t.ID); err != nil {
		return "", err
	} else if from != "" && at != "" {
		return from, nil
	}
	for t.ForkedFromTaskID != "" && seq <= t.ForkedFromSeq {
		parent, err := m.opt.Store.Task(ctx, t.ForkedFromTaskID)
		if errors.Is(err, store.ErrNotFound) {
			return "", &UserError{"这一轮所在的原任务已经删除，不能从这里分叉"}
		}
		if err != nil {
			return "", err
		}
		t = parent
	}
	switches, err := m.opt.Store.Switches(ctx, t.ID)
	if err != nil {
		return "", err
	}
	return sessionIn(t, switches, seq), nil
}

// copyAttachments gives the fork its own copy of every attachment of from the events use, returning old id → new id.
func (m *Manager) copyAttachments(ctx context.Context, from, to string, events []protocol.Event) (map[string]string, error) {
	ids := map[string]bool{}
	for _, ev := range events {
		for _, a := range slices.Concat(ev.Attachments, ev.Handover) {
			ids[a.ID] = true
		}
		for _, sub := range attachmentURL.FindAllStringSubmatch(ev.Text, -1) {
			ids[sub[1]] = true
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	root, err := m.attachmentsRoot()
	if err != nil {
		return nil, err
	}
	dst := filepath.Join(root, to)
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return nil, fmt.Errorf("create fork attachments dir: %w", err)
	}
	out := map[string]string{}
	for id := range ids {
		rec, err := m.opt.Store.Attachment(ctx, id)
		if errors.Is(err, store.ErrNotFound) || (err == nil && rec.TaskID != from) {
			continue
		}
		if err == nil && !validSegment(rec.DiskName) {
			err = fmt.Errorf("attachment %s has a bad file name", id)
		}
		if err == nil {
			err = linkOrCopy(filepath.Join(root, from, rec.DiskName), filepath.Join(dst, rec.DiskName))
		}
		if err != nil {
			_ = os.RemoveAll(dst)
			return nil, fmt.Errorf("copy attachment %s: %w", id, err)
		}
		// What riftd wrote for an agent keeps the mark of that.
		out[id] = id[:strings.Index(id, "_")+1] + randHex(8)
	}
	return out, nil
}

// linkOrCopy shares the file's data when the file system allows; attachments are never written after they are saved.
func linkOrCopy(src, dst string) error {
	if fi, err := os.Lstat(src); err != nil {
		return err
	} else if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filepath.Base(src))
	}
	if os.Link(src, dst) == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
