package tasks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"rift/internal/protocol"
)

// hangsUp is the context of a call whose caller is gone from the moment id is told something: the next one to look
// whether it still is there sees that.
type hangsUp struct {
	context.Context
	id   string
	mu   sync.Mutex
	seen <-chan Notice
	over bool
	gone chan struct{}
}

func (c *hangsUp) Done() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	for !c.over {
		select {
		case n := <-c.seen:
			if n.Event != nil && n.Event.TaskID == c.id && n.Event.Type == protocol.EventUserMessage {
				c.over = true
				close(c.gone)
			}
			continue
		default:
		}
		break
	}
	return c.gone
}

func (c *hangsUp) Err() error {
	select {
	case <-c.Done():
		return context.Canceled
	default:
		return nil
	}
}

// An agent that is ended while Rift passes on what it wrote takes nothing down with it: the other task is told, and is
// not left at work with nothing to do.
func TestAnAgentThatEndsLeavesNoTaskHalfTold(t *testing.T) {
	h := newHub(t)
	child := h.start(t, "先看看")
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	h.wait(t, child.ID, protocol.TaskIdle)
	me, err := h.m.get(h.boss.ID)
	if err != nil {
		t.Fatal(err)
	}
	me.mu.Lock()
	token := me.toolToken
	me.mu.Unlock()
	seen, stop := h.m.Subscribe(256)
	defer stop()
	ctx := &hangsUp{Context: context.Background(), id: child.ID, seen: seen, gone: make(chan struct{})}
	if _, err := h.m.AgentHub(ctx, token, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "再补一句"}); err != nil {
		t.Errorf("not passed on: %v", err)
	}
	eventuallyTrue(t, "the other task answers and is done", func() bool {
		return h.is(t, child.ID) == protocol.TaskIdle && strings.Contains(h.lastReply(t, child.ID), "再补一句")
	})
}

// What never got to the agent, as when the disk is full, leaves nobody at work: the next message goes out.
func TestWhatDoesNotReachTheAgentIsNoTurn(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	task := e.create(t, protocol.PermissionAll, "hi")
	ad.sess.events <- protocol.Event{Type: protocol.EventAssistantText, Text: "好"}
	ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	e.wait(t, task.ID, protocol.TaskIdle)
	ad.sess.send = func() error { return errors.New("no space left on device") }
	msg := protocol.SendMessageRequest{Text: "先说说别的", ClientMsgID: "lost"}
	if _, err := e.m.Send(context.Background(), task.ID, msg); err == nil {
		t.Fatal("it is said to have gone out")
	}
	if got := e.is(t, task.ID); got != protocol.TaskError {
		t.Fatalf("%s though nobody was told anything", got)
	}
	heard := 0
	ad.sess.send = func() error { heard++; return nil }
	msg.Mode = protocol.SendQueue
	if _, err := e.m.Send(context.Background(), task.ID, msg); err != nil {
		t.Fatal(err)
	}
	if got := e.is(t, task.ID); heard != 1 || got != protocol.TaskRunning {
		t.Errorf("sent again it was heard %d times, %s", heard, got)
	}
}

// Into a turn that goes on, the same is no end of that turn.
func TestWhatDoesNotGetIntoATurnDoesNotEndIt(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	task := e.create(t, protocol.PermissionAll, "hi")
	ad.sess.send = func() error { return errors.New("no space left on device") }
	if _, err := e.m.Send(context.Background(), task.ID, protocol.SendMessageRequest{Text: "再说一句", ClientMsgID: "lost", Mode: protocol.SendSteer}); err == nil {
		t.Fatal("it is said to have gone out")
	}
	if got := e.is(t, task.ID); got != protocol.TaskRunning {
		t.Errorf("%s while the turn goes on", got)
	}
}
