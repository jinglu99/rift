package tasks

import (
	"context"
	"fmt"
	"strings"

	"rift/internal/protocol"
	"rift/internal/store"
)

// inTurn is whether o is in a turn that who may speak into. One that somebody else stopped is not, even while its agent
// goes on by itself: a message would undo the stop. Caller holds o.mu.
func (o *task) inTurn(who store.Stop) bool {
	return o.t.Status == protocol.TaskRunning && !o.stopping() && (o.stop == nil || o.stoppedBy(who)) && initBlocked(o) == nil
}

// takeBack withdraws notes, which who wrote to o and o has not seen yet. Caller holds o.mu.
func (m *Manager) takeBack(ctx context.Context, o *task, who store.Stop, notes []protocol.QueuedMessage) (string, error) {
	if len(notes) == 0 {
		return "没有可撤回的：你之前发的已经不在排队了。", nil
	}
	said, _, _ := merged(notes, nil, nil)
	for _, q := range notes {
		if err := m.withdraw(ctx, o, q.ID); err != nil {
			return "", err
		}
	}
	if o.stop != nil && o.stop.Wanted && o.stoppedBy(who) {
		// What it was to go on with once it has stopped is gone.
		by := *o.stop
		by.Wanted = false
		if err := m.setStop(ctx, o, &by); err != nil {
			return "", err
		}
	}
	out := fmt.Sprintf("已撤回你之前发的、还排着的 %d 条，它不会看到。", len(notes))
	if len(said) > 0 {
		out += "里面带着用户的原话，也一起撤回了，还有效的要转告它：\n" + clipped(strings.Join(said, "\n\n"), hubRead) +
			"\n下次只是换个说法，就把 withdraw 和 text 一起发，原话和图会自动带过去。\n"
	}
	return out, nil
}

// interject says into o's turn what put adds to its queue. What the sender wrote before and o has not seen goes first:
// seen later, it would read as the newer word. Caller holds o.mu, o being inTurn.
func (m *Manager) interject(ctx context.Context, o *task, sender string, put func() (string, error)) (string, error) {
	if _, err := put(); err != nil {
		return "", err
	}
	queue, err := m.opt.Store.Queue(ctx, o.t.ID)
	if err != nil {
		return "", err
	}
	all := notesOf(queue, sender)
	for _, x := range all {
		if err := m.steer(ctx, o, x.ID, true); err != nil {
			return "", &UserError{"没能插进去：" + err.Error() + "。没送到的还排着，不用再发一遍，要用户在那个任务里点“继续”才会送出"}
		}
	}
	text := "已经插话，它做完手上这一步就会看到，不用等这一轮结束。"
	if o.t.Agent != protocol.AgentClaudeCode {
		text = "已经插话，交给了正在做的这一轮。它用的不是 Claude Code，不保证做到一半就看到，可能要等这一轮结束。"
	}
	if n := len(all) - 1; n > 0 {
		text += fmt.Sprintf("你更早发的、还排着的 %d 条也按先后一起送到了，排在这条前面。", n)
	}
	return text, nil
}
