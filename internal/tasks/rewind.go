package tasks

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

var (
	ErrRewindUnsupported = errors.New("只有在这台设备上运行的 Claude Code 任务能回退")
	ErrRewindBusy        = errors.New("任务正在运行，等这一轮结束再回退")
	ErrRewindBackground  = errors.New("后台还有命令在跑，等它结束再回退")
)

const rewindTimeout = 30 * time.Second

// rewindPoint is a message a task can go back to, and what stands in the way of each kind of rewind.
type rewindPoint struct {
	target protocol.Event
	// resumeAt is the agent's id of the message the conversation goes on after; empty starts a new conversation.
	resumeAt   string
	turns      int
	convReason string
	codeReason string
}

// visibleEvents leaves out what rewinds of the conversation went back on.
func visibleEvents(events []protocol.Event) []protocol.Event {
	type span struct{ from, to int64 }
	var hide []span
	for _, ev := range events {
		if ev.Type == protocol.EventRewound && ev.Rewind != nil && ev.Rewind.Conversation {
			hide = append(hide, span{ev.Rewind.ToSeq, ev.Seq})
		}
	}
	out := make([]protocol.Event, 0, len(events))
next:
	for _, ev := range events {
		for _, h := range hide {
			if ev.Seq >= h.from && ev.Seq < h.to {
				continue next
			}
		}
		out = append(out, ev)
	}
	return out
}

func turnEnded(ev protocol.Event) bool {
	switch ev.Type {
	case protocol.EventTurnDone:
		return true
	case protocol.EventStatus:
		return ev.Status == protocol.TaskIdle || ev.Status == protocol.TaskInterrupted || ev.Status == protocol.TaskError
	}
	return false
}

// findRewindPoint checks that the user_message at seq opened a turn that has not been rewound already.
func findRewindPoint(events []protocol.Event, seq int64) (rewindPoint, error) {
	vis := visibleEvents(events)
	i := indexOf(vis, seq)
	if i < 0 {
		if indexOf(events, seq) >= 0 {
			return rewindPoint{}, &UserError{"这条消息已经回退掉了"}
		}
		return rewindPoint{}, &UserError{"找不到这条消息"}
	}
	p := rewindPoint{target: vis[i]}
	if p.target.Type != protocol.EventUserMessage || p.target.ParentToolUseID != "" {
		return rewindPoint{}, &UserError{"只能回退到你发的消息"}
	}
	for j := i - 1; j >= 0; j-- {
		ev := vis[j]
		if ev.ParentToolUseID != "" {
			continue
		}
		if ev.Type == protocol.EventUserMessage {
			return rewindPoint{}, &UserError{"只能回退到开启一轮的消息，这条是在一轮进行中发的"}
		}
		if turnEnded(ev) {
			break
		}
	}
	// The conversation goes on after the turn before it, which the agent must have finished and named.
	for j := i - 1; j >= 0; j-- {
		ev := vis[j]
		if ev.ParentToolUseID != "" {
			continue
		}
		if ev.Type == protocol.EventUserMessage {
			p.convReason = "前一轮没有正常结束，不能回退对话"
			break
		}
		if ev.Type == protocol.EventTurnDone {
			if p.resumeAt = ev.AgentMsgID; p.resumeAt == "" {
				p.convReason = "前一轮早于回退功能，不能回退对话"
			}
			break
		}
	}
	if p.target.AgentMsgID == "" {
		p.codeReason = "这条消息早于回退功能，不能回退代码"
	}
	open := false
	for _, ev := range vis[i:] {
		switch {
		case ev.ParentToolUseID != "":
		case ev.Type == protocol.EventUserMessage && !open:
			p.turns, open = p.turns+1, true
		case turnEnded(ev):
			open = false
		}
	}
	return p, nil
}

// rewindable says why by cannot rewind t now. Caller holds t.mu.
func rewindable(by Creator, t *task) error {
	switch {
	case t.t.CreatedBy != by.UserID:
		return ErrNotFound
	case t.t.Agent != protocol.AgentClaudeCode || t.t.AgentDeviceID != "":
		return ErrRewindUnsupported
	case chatArchived(t):
		return ErrChatArchived
	case active(t):
		return ErrRewindBusy
	case t.backgroundRunning():
		return ErrRewindBackground
	case t.sideBusy.Load():
		return ErrSideBusy
	}
	return initBlocked(t)
}

// pointOf loads t's history and finds the message at seq. Caller holds t.mu.
func (m *Manager) pointOf(ctx context.Context, by Creator, t *task, seq int64) (rewindPoint, error) {
	if err := rewindable(by, t); err != nil {
		return rewindPoint{}, err
	}
	events, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
	if err != nil {
		return rewindPoint{}, err
	}
	if err := beforeSwitch(events, seq); err != nil {
		return rewindPoint{}, err
	}
	p, err := findRewindPoint(events, seq)
	if err == nil && firstSinceSwitch(events, seq) {
		p.convReason = "前面是另一个 Agent 做的，对话不能回退到换之前"
	}
	return p, err
}

// RewindOptions says whether task id can go back to its message at seq, and which files that would put back.
func (m *Manager) RewindOptions(ctx context.Context, by Creator, id string, seq int64) (protocol.RewindOptions, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.RewindOptions{}, err
	}
	defer t.mu.Unlock()
	p, err := m.pointOf(ctx, by, t, seq)
	if err != nil {
		return protocol.RewindOptions{}, err
	}
	opts := protocol.RewindOptions{ConversationOK: p.convReason == "", ConversationReason: p.convReason, CodeReason: p.codeReason}
	if p.codeReason != "" {
		return opts, nil
	}
	fr, err := m.fileRewind(ctx, t, p.target.AgentMsgID, true)
	if err != nil {
		opts.CodeReason = "没能问到 Claude Code 改过哪些文件，请稍后再试"
		return opts, nil
	}
	if !fr.CanRewind {
		opts.CodeReason = fr.Reason
		return opts, nil
	}
	if reason := m.outsideShare(t, fr.Files); reason != "" {
		opts.CodeReason = reason
		return opts, nil
	}
	opts.CodeOK, opts.Files, opts.Insertions, opts.Deletions = true, relFiles(t.t.Workdir, fr.Files), fr.Insertions, fr.Deletions
	return opts, nil
}

// Rewind takes task id back to its message at req.AtSeq: the files first, so that a refusal changes nothing, then the
// conversation, which the next message continues from the turn before.
func (m *Manager) Rewind(ctx context.Context, by Creator, id string, req protocol.RewindRequest) (protocol.Task, error) {
	if !req.Conversation && !req.Code {
		return protocol.Task{}, &UserError{"请选择回退对话还是代码"}
	}
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	var old agent.Session
	defer func() {
		t.mu.Unlock()
		// Close waits for the process, whose pump needs t.mu.
		if old != nil {
			go old.Close()
		}
	}()
	if req.Code {
		// Files are put back without a turn.
		defer m.notBegunIn(t)
		if err := m.occupy(ctx, t); err != nil {
			return protocol.Task{}, m.notRestored(t, err)
		}
	}
	p, err := m.pointOf(ctx, by, t, req.AtSeq)
	if err != nil {
		return protocol.Task{}, err
	}
	switch {
	case req.Conversation && p.convReason != "":
		return protocol.Task{}, &UserError{p.convReason}
	case req.Code && p.codeReason != "":
		return protocol.Task{}, &UserError{p.codeReason}
	}
	info := protocol.RewindInfo{ToSeq: req.AtSeq}
	if req.Code {
		dry, err := m.fileRewind(ctx, t, p.target.AgentMsgID, true)
		if err != nil {
			return protocol.Task{}, err
		}
		if !dry.CanRewind {
			return protocol.Task{}, &UserError{dry.Reason}
		}
		if reason := m.outsideShare(t, dry.Files); reason != "" {
			return protocol.Task{}, &UserError{reason}
		}
		done, err := m.fileRewind(ctx, t, p.target.AgentMsgID, false)
		if err != nil {
			return protocol.Task{}, err
		}
		if !done.CanRewind {
			return protocol.Task{}, &agent.RefusedError{Msg: done.Reason}
		}
		info.Code, info.Files = true, relFiles(t.t.Workdir, dry.Files)
	}
	if req.Conversation {
		from, _, err := m.opt.Store.PendingFork(ctx, t.t.ID)
		if err != nil {
			return protocol.Task{}, err
		}
		if from == "" {
			from = t.t.AgentSessionID
		}
		if err := m.opt.Store.SetPendingFork(ctx, t.t.ID, from, p.resumeAt); err != nil {
			return protocol.Task{}, err
		}
		// What was cut off is no longer part of it.
		t.t.AgentSessionID, t.t.CutOff, t.forking, t.lost = newUUID(), nil, false, nil
		if err := m.saveTask(ctx, t); err != nil {
			return protocol.Task{}, err
		}
		old = m.detach(t)
		info.Conversation, info.Turns = true, p.turns
	}
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventRewound, Text: p.target.Text, Rewind: &info}); err != nil {
		return protocol.Task{}, err
	}
	return t.t, nil
}

// notRestored says that files cannot be put back while another task is changing them. Caller holds t.mu.
func (m *Manager) notRestored(t *task, err error) error {
	var held *heldError
	if !errors.As(err, &held) {
		return err
	}
	m.waitsOnlyWithWords(t)
	return &ConflictError{Msg: "现在不能恢复文件：" + held.Error()}
}

// fileRewind asks the agent to put back, or with dryRun list, the files it changed since msgID, starting it when its
// process is gone; a start that fails is a reason, not an error. Caller holds t.mu.
func (m *Manager) fileRewind(ctx context.Context, t *task, msgID string, dryRun bool) (agent.FileRewind, error) {
	if t.sess == nil {
		if fi, err := os.Stat(t.t.Workdir); err != nil || !fi.IsDir() {
			return agent.FileRewind{Reason: "任务的目录不在了"}, nil
		}
		sess, release, err := m.start(ctx, t, t.started)
		if err != nil {
			return agent.FileRewind{Reason: "没能启动 Claude Code：" + err.Error()}, nil
		}
		m.attach(t, sess, release)
		m.armIdle(t, sess)
	}
	r, ok := t.sess.(agent.FileRewinder)
	if !ok {
		return agent.FileRewind{Reason: "这个 Agent 不能恢复文件"}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, rewindTimeout)
	defer cancel()
	return r.RewindFiles(ctx, msgID, dryRun)
}

// outsideShare names the first file a shared user's task may not change; the owner's tasks may change any.
func (m *Manager) outsideShare(t *task, files []string) string {
	if t.t.CreatedBy == "" {
		return ""
	}
	for _, f := range files {
		p := f
		if !filepath.IsAbs(p) {
			p = filepath.Join(t.t.Workdir, p)
		}
		if !m.allowed(t.t.CreatedBy, p, "") && !m.inOwnWorktree(t.t, p, "") {
			return "有文件不在分享给你的目录里：" + f
		}
	}
	return ""
}

// relFiles writes the files inside dir relative to it.
func relFiles(dir string, files []string) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f
		if rel, err := filepath.Rel(dir, f); err == nil && filepath.IsAbs(f) && !strings.HasPrefix(rel, "..") {
			out[i] = rel
		}
	}
	return out
}

// retire is detach for a process that may have left something running in the background, which ends with it. Caller holds
// t.mu.
func (m *Manager) retire(ctx context.Context, t *task) agent.Session {
	if t.sess == nil {
		return nil
	}
	if err := m.endSteps(ctx, t); err != nil {
		log.Printf("task %s: %v", t.t.ID, err)
	}
	return m.detach(t)
}

// detach takes the process off t, so that the next message starts a new one; the caller closes it once t.mu is let
// go. Caller holds t.mu.
func (m *Manager) detach(t *task) agent.Session {
	sess := t.sess
	if sess == nil {
		return nil
	}
	t.sess = nil
	t.dropPending()
	if t.idle != nil {
		t.idle.Stop()
	}
	if t.killer != nil {
		t.killer.Stop()
	}
	return sess
}
