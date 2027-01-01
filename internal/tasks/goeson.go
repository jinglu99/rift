package tasks

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// goesOn has t at work again when its agent does something after its turn ended: Claude Code goes on by itself, as when
// a command it left in the background is done. Caller holds t.mu.
func (m *Manager) goesOn(ctx context.Context, t *task, ev protocol.Event) error {
	if ev.ParentToolUseID != "" {
		return nil
	}
	switch ev.Type {
	case protocol.EventAssistantText, protocol.EventTextDelta, protocol.EventThinking, protocol.EventThinkingDelta, protocol.EventToolCall, protocol.EventPermissionRequest:
	default:
		return nil
	}
	t.silent = false
	if active(t) {
		return nil
	}
	defer m.notBegunIn(t)
	if err := m.occupy(ctx, t); err != nil {
		return m.stopsAgain(ctx, t, err)
	}
	if t.idle != nil {
		t.idle.Stop()
	}
	m.begins(t)
	if t.told {
		// What was told of was not the end of it.
		if err := m.owes(ctx, t); err != nil {
			return err
		}
		t.told, t.askers = false, slices.Clone(t.askedLast)
	}
	return m.setStatus(ctx, t, protocol.TaskRunning, "")
}

// stopsAgain ends the process of t, whose agent went on by itself while its folder was another task's. What it does not
// know of are commands in the background, for which it would have kept the folder: Claude Code can also set itself a time to
// go on at. Caller holds t.mu.
func (m *Manager) stopsAgain(ctx context.Context, t *task, why error) error {
	var held *heldError
	if !errors.As(why, &held) {
		return why
	}
	m.opt.Works.Unwait(t.t.ID)
	t.waitsPlace = false
	if sess := m.retire(ctx, t); sess != nil {
		go sess.Close()
	}
	return errors.Join(errNotItsTurn, m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice,
		Text: "它想自己接着做，先停下了：" + held.Error() + "。要它接着做，等那边停下再发一句"}))
}

// onlyLeftovers is whether the turn that ended was about steps an earlier process left behind and not about the message
// that was sent, which Claude Code takes up next: resumed, it first hears that they were stopped, in a turn of its own.
// Caller holds t.mu.
func (m *Manager) onlyLeftovers(t *task, sess agent.Session, ev protocol.Event) bool {
	if !t.silent || !t.leftover || !active(t) || ev.IsError || t.turnErr != "" || t.interrupting {
		return false
	}
	t.leftover = false
	if t.hush != nil {
		t.hush.Stop()
	}
	var hush *time.Timer
	hush = time.AfterFunc(m.opt.HushTimeout, func() {
		if t.lock() != nil {
			return
		}
		defer t.mu.Unlock()
		if t.hush != hush || t.sess != sess || !t.silent || !active(t) {
			return
		}
		t.leftover = false
		if err := m.handle(context.Background(), t, sess, ev); err != nil {
			log.Printf("task %s: %v", t.t.ID, err)
		}
	})
	t.hush = hush
	return true
}
