package tasks

import (
	"context"
	"testing"

	"rift/internal/agent"
	"rift/internal/agent/agy"
	"rift/internal/protocol"
)

const otherLogin = protocol.ModelSource("login:agy")

// newHandRig is a limitRig with a second agent to go on with what the first began.
func newHandRig(t *testing.T) (*limitRig, *actor) {
	t.Helper()
	second := newActor(string(protocol.AgentAntigravity), agy.New().Card())
	r := &limitRig{hosts: map[string]string{"p_haitang": "api.haitang.example", "p_pine": "api.pine.example"}}
	r.bossed = newBossed(t, r.serves, func(o *Options) { o.Adapters = append(o.Adapters, agent.Adapter(second)) })
	return r, second
}

func (r *limitRig) hand(id string, to protocol.AgentKind, provider, model string) error {
	_, err := r.m.SwitchAgent(context.Background(), id, protocol.SetTaskAgentRequest{Agent: to, ProviderID: provider, Model: model})
	return err
}

// The model a task uses now may have been taken from its boss: it can still leave it for an agent within the limit, and
// for no other.
func TestATaskOutsideItsLimitGoesOnWithAnAgentWithin(t *testing.T) {
	r, second := newHandRig(t)
	child := r.worker(t, "写说明", "青松 3")
	r.wait(t, child.ID, protocol.TaskIdle)
	r.limit(t, loginSource)
	if err := r.hand(child.ID, protocol.AgentAntigravity, "", "m"); offLimits(err) != "work" {
		t.Fatalf("handed to an agent outside the limit: %v", err)
	}
	r.limit(t, loginSource, otherLogin)
	if err := r.hand(child.ID, protocol.AgentAntigravity, "", "m"); err != nil {
		t.Fatalf("it cannot leave a model that was taken away: %v", err)
	}
	r.send(t, child.ID, "继续")
	r.wait(t, child.ID, protocol.TaskIdle)
	if len(second.specs) != 1 {
		t.Fatalf("the other agent was started %d times", len(second.specs))
	}
	before := r.heard(pine)
	if err := r.hand(child.ID, protocol.AgentClaudeCode, "p_pine", "pine-3"); offLimits(err) != "work" {
		t.Fatalf("handed back to what was taken away: %v", err)
	}
	if err := r.hand(child.ID, protocol.AgentClaudeCode, "", "opus"); err != nil {
		t.Fatalf("handed back to a login within the limit: %v", err)
	}
	if r.heard(pine) != before {
		t.Fatal("something went to a provider that was taken away")
	}
}

// Nothing of the conversation is told an agent that was taken away after it was chosen and before it heard anything.
func TestAnAgentTakenAwayBeforeItHeardAnythingIsNotTold(t *testing.T) {
	r, second := newHandRig(t)
	r.limit(t, loginSource, otherLogin)
	child := r.worker(t, "写说明", "")
	r.wait(t, child.ID, protocol.TaskIdle)
	if err := r.hand(child.ID, protocol.AgentAntigravity, "", "m"); err != nil {
		t.Fatal(err)
	}
	r.limit(t, loginSource)
	if _, err := r.m.Send(context.Background(), child.ID, protocol.SendMessageRequest{Text: "继续", ClientMsgID: "on"}); offLimits(err) != "work" {
		t.Fatalf("sent: %v", err)
	}
	if len(second.specs) != 0 {
		t.Fatal("it was started")
	}
	if err := r.hand(child.ID, protocol.AgentClaudeCode, "", "opus"); err != nil {
		t.Fatalf("it cannot go back: %v", err)
	}
	r.send(t, child.ID, "继续")
	r.wait(t, child.ID, protocol.TaskIdle)
}

// What the user began goes on with any agent, limit or not.
func TestTheUsersOwnTaskIsHandedToAnyAgent(t *testing.T) {
	r, _ := newHandRig(t)
	r.limit(t, loginSource)
	own, err := r.with(t, r.app, "", "opus", "你好")
	if err != nil {
		t.Fatal(err)
	}
	r.wait(t, own.ID, protocol.TaskIdle)
	if err := r.hand(own.ID, protocol.AgentAntigravity, "", "m"); err != nil {
		t.Fatal(err)
	}
}
