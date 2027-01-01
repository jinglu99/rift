package tasks

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

var (
	ErrDeleteRunning = errors.New("任务正在运行，等它做完或先停下再删除")
	ErrDeleteWaiting = errors.New("任务在等你处理，处理完再删除")
)

// DeleteOptions are the choices a deletion leaves to whoever asks for it.
type DeleteOptions struct {
	// Worktree deletes the task's worktree too; with KeepDirty one holding uncommitted changes stays.
	Worktree  bool
	KeepDirty bool
	// StopBackground also deletes a task whose agent still works on something in the background, ending that work.
	StopBackground bool
	// StopTerminals ends the task's terminals; called once no new one can start.
	StopTerminals func()
}

// Delete removes a task and what riftd keeps for it: its rows, attachments and agent config, a chat's folder once no
// other chat needs it, and its worktree when asked. Project files stay (decision 0129). The task is gone even when a
// folder could not be deleted; the answer says which one is still there and why.
func (m *Manager) Delete(ctx context.Context, id string, opt DeleteOptions) (protocol.DeleteTaskResponse, error) {
	var none protocol.DeleteTaskResponse
	t, err := m.lock(id)
	if err != nil {
		return none, err
	}
	if err := deletable(t, opt.StopBackground); err != nil {
		t.mu.Unlock()
		return none, err
	}
	t.deleting.Store(true)
	sess, pumped := t.sess, t.pumped
	t.mu.Unlock()

	// The task is out of everyone's reach now, so a client that hangs up must not leave it half deleted.
	ctx = context.WithoutCancel(ctx)
	if opt.StopTerminals != nil {
		opt.StopTerminals()
	}
	if sess != nil {
		_ = sess.Close()
	}
	// Once its last event is handled nothing writes about the task any more.
	if pumped != nil {
		<-pumped
	}
	t.mu.Lock()
	snap, token := t.t, t.toolToken
	t.mu.Unlock()

	// A folder riftd made for a task, unlike a project's, may have to go with it and must stay out of shared users' reach
	// for as long as it exists.
	ownFolder := snap.Chat || snap.WorktreeOf != ""
	if ownFolder {
		m.dirMu.Lock()
		defer m.dirMu.Unlock()
	}
	var maker, inUse string
	if snap.Chat {
		if maker, inUse, err = m.chatFolderUsers(ctx, snap); err != nil {
			m.undelete(t)
			return none, err
		}
	}
	var keep store.KeptDir
	if ownFolder {
		keep = store.KeptDir{Path: snap.Workdir, Maker: maker}
	}
	gone := m.reportGone(ctx, t, snap)
	if t.kin.role == protocol.RoleBossChat && !t.kin.archived {
		if home, main := m.theBoss(t.kin.category, ""); main != "" {
			if err := m.passReports(ctx, id, home, main); err != nil {
				log.Printf("task %s: pass on what it was not told yet: %v", id, err)
			}
		}
	}
	switches, err := m.opt.Store.Switches(ctx, id)
	if err != nil {
		m.undelete(t)
		return none, err
	}
	if err := m.opt.Store.DeleteTask(ctx, id, keep); err != nil {
		m.undelete(t)
		return none, err
	}
	m.mu.Lock()
	delete(m.tasks, id)
	m.mu.Unlock()
	m.kinMu.Lock()
	delete(m.kins, id)
	m.kinMu.Unlock()
	m.tokMu.Lock()
	delete(m.tokens, token)
	m.tokMu.Unlock()

	if t.kin.role == protocol.RoleBoss && m.opt.Bosses != nil {
		if err := m.opt.Bosses.Lose(t.kin.category, id); err != nil {
			log.Printf("task %s: note that the boss is gone: %v", id, err)
		}
	}
	m.letGo(ctx, id)
	m.letPlace(id)
	m.todoLoses(id)
	m.forgetEdits(id)
	m.deleteFiles(ctx, snap, switches)
	var resp protocol.DeleteTaskResponse
	if snap.Chat {
		resp.ChatFolder = m.dropChatFolder(snap.Workdir, maker, inUse)
	}
	if opt.Worktree && snap.WorktreeOf != "" {
		resp.Worktree = m.dropDeletedWorktree(ctx, snap, opt.KeepDirty)
	}
	if ownFolder {
		m.forgetFolder(ctx, snap.Workdir)
	}
	m.broadcast(Notice{Removed: &snap})
	for _, c := range gone {
		m.rested(c.ParentID)
	}
	return resp, nil
}

// reportGone tells everyone who waits for what t is at that it was deleted, and returns what is for conversations here.
func (m *Manager) reportGone(ctx context.Context, t *task, snap protocol.Task) []store.Copy {
	if t.kin.parent == "" {
		return nil
	}
	t.mu.Lock()
	to, err := m.hearers(ctx, t, true)
	t.mu.Unlock()
	ok := false
	var copies []store.Copy
	if err == nil {
		copies = copiesFor(to, "r_"+randHex(12), protocol.MessageFrom{TaskID: snap.ID, Title: m.boardTitle(ctx, snap), Kind: protocol.MessageGone}, "它没有交出结果。")
		ok, err = m.opt.Store.Report(ctx, snap.ID, false, copies...)
	}
	if err != nil {
		log.Printf("task %s: tell those who wait for it that it is gone: %v", snap.ID, err)
	}
	if !ok {
		return nil
	}
	return m.sendAll(copies)
}

// deletable says why a task cannot be deleted now, if it cannot. Caller holds t.mu.
func deletable(t *task, stopBackground bool) error {
	switch {
	case t.t.Status == protocol.TaskRunning:
		return ErrDeleteRunning
	case t.t.Status == protocol.TaskWaiting:
		return ErrDeleteWaiting
	case !stopBackground && t.backgroundRunning():
		return &ConflictError{Msg: "这个任务在后台还有命令或子 Agent 在运行", Code: protocol.ErrorBackgroundRunning}
	}
	return nil
}

// undelete gives back a task whose deletion could not be stored: only its agent has stopped, the next message starts it.
func (m *Manager) undelete(t *task) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.deleting.Store(false)
	snap := t.t
	m.broadcast(Notice{Task: &snap})
}

// deleteFiles removes what riftd and the agent keep outside the database for a deleted task. Nothing here can fail the
// deletion: these are riftd's own files, which no one else can reach.
func (m *Manager) deleteFiles(ctx context.Context, t protocol.Task, switches []protocol.Event) {
	report := func(err error) {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("task %s: deleted, but not all of its files: %v", t.ID, err)
		}
	}
	if m.opt.DataDir != "" && validSegment(t.ID) {
		report(os.RemoveAll(filepath.Join(m.opt.DataDir, "attachments", t.ID)))
		report(os.Remove(filepath.Join(m.opt.DataDir, "agent-tools", t.ID+".json")))
	}
	if !m.ownAgentHome(t.AgentHome) {
		return
	}
	drop := func(kind protocol.AgentKind, session string) {
		if d, ok := m.adapters[kind].(agent.RecordDeleter); ok {
			report(d.DeleteRecord(ctx, t.AgentHome, session))
		}
	}
	drop(t.Agent, t.AgentSessionID)
	for _, ev := range switches {
		// A fork's source keeps the conversations of its own agents.
		if r := ev.Switched.From; ev.Seq > t.ForkedFromSeq && r.SessionID != t.AgentSessionID {
			drop(r.Agent, r.SessionID)
		}
	}
}

// ownAgentHome reports whether dir is one of the homes withExtensions picks: anything else, such as the user's own
// ~/.gemini, is not riftd's to delete from.
func (m *Manager) ownAgentHome(dir string) bool {
	if m.opt.DataDir == "" {
		return false
	}
	agents := filepath.Join(m.opt.DataDir, "agents")
	dir = filepath.Clean(dir)
	return dir == filepath.Join(agents, "agy") || filepath.Dir(dir) == filepath.Join(agents, "agy-users")
}

// dropDeletedWorktree deletes the worktree of a task that is already gone, unless another task works in it or it holds
// changes the user wants kept; nil when there was no folder. Caller holds dirMu.
func (m *Manager) dropDeletedWorktree(ctx context.Context, t protocol.Task, keepDirty bool) *protocol.FolderOutcome {
	gone := folderGone(t.Workdir)
	reason, err := m.worktreeBlocked(ctx, t)
	if err == nil && reason == "" && keepDirty && !gone {
		var changed bool
		if changed, err = taskDirty(ctx, t); changed {
			reason = "里面有没提交的改动"
		}
	}
	if err == nil && reason == "" {
		_, onBranch := m.worktreeSharers(t)
		err = dropTaskWorktree(ctx, t, onBranch > 0)
	}
	switch {
	case gone:
		return nil
	case err != nil:
		return &protocol.FolderOutcome{State: protocol.FolderFailed, Reason: err.Error()}
	case reason != "":
		return &protocol.FolderOutcome{State: protocol.FolderKept, Reason: reason}
	}
	return &protocol.FolderOutcome{State: protocol.FolderDeleted}
}

// forgetFolder stops keeping a deleted task's folder in mind once it is gone.
func (m *Manager) forgetFolder(ctx context.Context, dir string) {
	if !folderGone(dir) {
		return
	}
	if err := m.opt.Store.DropKeptDir(ctx, dir); err != nil {
		log.Printf("tasks: %v", err)
	}
}

// folderGone reports that dir was deleted; one missing along with its parent may be on a disk that comes back.
func folderGone(dir string) bool { return missing(dir) && !missing(filepath.Dir(dir)) }

// folderAway is said of a folder that is missing but not gone.
const folderAway = "找不到这个文件夹，它所在的磁盘可能没接上"

func missing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}
