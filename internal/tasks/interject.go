package tasks

import (
	"context"
	"fmt"
	"slices"

	"rift/internal/protocol"
	"rift/internal/store"
)

// inTurn is whether o is in a turn that who may speak into. One that somebody else stopped is not, even while its agent
// goes on by itself: a message would undo the stop. Caller holds o.mu.
func (o *task) inTurn(who store.Stop) bool {
	return o.t.Status == protocol.TaskRunning && !o.stopping() && (o.stop == nil || o.stoppedBy(who)) && initBlocked(o) == nil
}

// waitingFrom is what the task sender wrote to o and o has not seen yet, oldest first. Caller holds o.mu.
func (m *Manager) waitingFrom(ctx context.Context, o *task, sender string) ([]protocol.QueuedMessage, error) {
	q, err := m.opt.Store.Queue(ctx, o.t.ID)
	return slices.DeleteFunc(q, func(x protocol.QueuedMessage) bool {
		return len(x.From) != 1 || x.From[0].TaskID != sender || x.From[0].Kind != protocol.MessageNote
	}), err
}

// takeBack withdraws what who wrote to o and o has not seen yet. Caller holds o.mu.
func (m *Manager) takeBack(ctx context.Context, o *task, who store.Stop) (int, error) {
	mine, err := m.waitingFrom(ctx, o, who.ByTask)
	if err != nil || len(mine) == 0 {
		return 0, err
	}
	for _, q := range mine {
		if err := m.withdraw(ctx, o, q.ID); err != nil {
			return 0, err
		}
	}
	if o.stop != nil && o.stop.Wanted && o.stoppedBy(who) {
		// What it was to go on with once it has stopped is gone.
		by := *o.stop
		by.Wanted = false
		if err := m.setStop(ctx, o, &by); err != nil {
			return 0, err
		}
	}
	return len(mine), nil
}

// interject says body into o's turn. What the sender wrote before and o has not seen goes first: seen later, it would
// read as the newer word. Caller holds o.mu, o being inTurn.
func (m *Manager) interject(ctx context.Context, o *task, from protocol.MessageFrom, body string, images ...protocol.AttachmentRef) (string, error) {
	all, err := m.waitingFrom(ctx, o, from.TaskID)
	if err != nil {
		return "", err
	}
	q, err := m.opt.Store.EnqueueFrom(ctx, o.t.ID, "q_"+randHex(8), body, []protocol.MessageFrom{from}, images...)
	if err != nil {
		return "", err
	}
	for _, x := range append(all, q) {
		if err := m.steer(ctx, o, x.ID, true); err != nil {
			return "", &UserError{"没能插进去：" + err.Error() + "。没送到的还排着，不用再发一遍，要用户在那个任务里点“继续”才会送出"}
		}
	}
	text := "已经插话，它做完手上这一步就会看到，不用等这一轮结束。"
	if o.t.Agent != protocol.AgentClaudeCode {
		text = "已经插话，交给了正在做的这一轮。它用的不是 Claude Code，不保证做到一半就看到，可能要等这一轮结束。"
	}
	if len(all) > 0 {
		text += fmt.Sprintf("你更早发的、还排着的 %d 条也按先后一起送到了，排在这条前面。", len(all))
	}
	return text, nil
}
