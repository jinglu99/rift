package tasks

import (
	"context"
	"fmt"
	"strings"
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

func model(name string) func(*protocol.AgentHubRequest) {
	return func(req *protocol.AgentHubRequest) { req.Model = name }
}

// What waits in line goes by the limit as it is when its turn comes: one that is outside by then does not begin and says
// why, the others do, and it begins once it is allowed again.
func TestTheLineGoesByTheLimitOfNow(t *testing.T) {
	r := newLimitRig(t)
	r.hands(t, 1)
	r.limit(t, loginSource, haitang, pine)
	r.give(t, "首页加速", goesOn)
	out := r.give(t, "写说明", goesOn, model("青松 3"))
	r.give(t, "换短信服务商", goesOn, model("海棠 Large"))
	r.limit(t, loginSource, haitang)
	r.stop(t, "首页加速")
	if got := r.begins(t, "换短信服务商"); got.ProviderID != "p_haitang" {
		t.Errorf("the other went to %q", got.ProviderID)
	}
	why := r.stuck(t, out)
	mentions(t, why, "青松不在小北的名单里")
	lacks(t, why, "你改不了名单")
	if n := len(r.doneBy(t, "写说明")); n != 0 || r.heard(pine) != 0 {
		t.Fatalf("it began outside the limit: %d tasks, %d processes", n, r.heard(pine))
	}
	if r.noticed(t, "没派出去") != 0 {
		t.Error("the conversation says it each time it is tried")
	}
	eventuallyTrue(t, "the boss hears of it", func() bool {
		return strings.Contains(fmt.Sprint(r.told(t, r.boss.ID)), "青松不在小北的名单里")
	})
	r.stop(t, "换短信服务商")
	still(t, "it began outside the limit", func() bool { return len(r.doneBy(t, "写说明")) == 0 })
	r.limit(t, loginSource, haitang, pine)
	if got := r.begins(t, "写说明"); got.ProviderID != "p_pine" {
		t.Errorf("it went to %q", got.ProviderID)
	}
}

// Which model it goes to when nobody said is settled as it begins, not as it was written.
func TestTheLineGoesToWhatIsSetNow(t *testing.T) {
	r := newLimitRig(t)
	r.hands(t, 1)
	r.give(t, "首页加速", goesOn)
	r.give(t, "写说明", goesOn)
	r.set(t, "work", protocol.CategoryChange{WorkerModel: &protocol.ModelChoice{Agent: protocol.AgentClaudeCode, ProviderID: "p_haitang", Model: "haitang-large"}})
	r.stop(t, "首页加速")
	if got := r.begins(t, "写说明"); got.ProviderID != "p_haitang" || got.Model != "haitang-large" {
		t.Errorf("it went to %q %q", got.ProviderID, got.Model)
	}
}
