package tasks

import (
	"context"
	"fmt"
	"slices"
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
	// Where a client knows of no line the board says so all the same, and what it sends back is not kept.
	shown := r.at(t, out)
	mentions(t, shown.Text, "还没开始", "青松不在小北的名单里")
	r.say(t, shown, protocol.TodoChange{Title: ptr("写一版说明"), Text: &shown.Text})
	r.say(t, r.at(t, out), protocol.TodoChange{Title: ptr("写说明")})
	if kept, err := r.opt.Store.Todo(context.Background(), out); err != nil || kept.Text != "" {
		t.Errorf("%q %v", kept.Text, err)
	}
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
	usual := func(provider, name string) {
		r.set(t, "work", protocol.CategoryChange{WorkerModel: &protocol.ModelChoice{Agent: protocol.AgentClaudeCode, ProviderID: provider, Model: name}})
	}
	usual("p_pine", "pine-3")
	r.give(t, "首页加速", goesOn)
	r.give(t, "写说明", goesOn)
	usual("p_haitang", "haitang-large")
	r.stop(t, "首页加速")
	if got := r.begins(t, "写说明"); got.ProviderID != "p_haitang" || got.Model != "haitang-large" {
		t.Errorf("it went to %q %q", got.ProviderID, got.Model)
	}
}

// A project that goes to another boss takes the work in it under the limit of that one, at once.
func TestAProjectThatChangesHandsTakesItsWorkUnderTheNewLimit(t *testing.T) {
	r := newLimitRig(t)
	r.set(t, "personal", protocol.CategoryChange{Models: &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}}}})
	work := r.limitRigWorker(t, "写说明", goesOn, "青松 3")
	r.waitStreaming(t, work.ID)
	said, stop := r.m.Subscribe(1000)
	defer stop()
	r.set(t, "personal", protocol.CategoryChange{Projects: &[]string{r.blog, r.app}})
	got := r.wait(t, work.ID, protocol.TaskInterrupted)
	mentions(t, got.LastError, "青松不在", "的名单里，已经停下")
	before := r.heard(pine)
	if _, err := r.m.Send(context.Background(), work.ID, protocol.SendMessageRequest{Text: "继续", ClientMsgID: "on"}); offLimits(err) != "personal" {
		t.Errorf("it goes on: %v", err)
	}
	if r.heard(pine) != before {
		t.Error("it was started again")
	}
	eventuallyTrue(t, "clients hear whose limit holds now", func() bool {
		for {
			select {
			case n := <-said:
				if n.Task != nil && n.Task.ID == work.ID && slices.Contains(n.Task.KeptBy, "personal") {
					return true
				}
			default:
				return false
			}
		}
	})
}

// limitRigWorker is worker for a thing with a title, which goes on until it is stopped.
func (r *limitRig) limitRigWorker(t *testing.T, title, text, name string) protocol.Task {
	t.Helper()
	r.give(t, title, text, model(name))
	return r.begins(t, title)
}

// The same goes for what the user said of the project on another device.
func TestAProjectGivenAwayElsewhereTakesItsWorkUnderTheNewLimit(t *testing.T) {
	l, rigs := limitLan(t, "desk", "box")
	l.put("desk", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) {
		ch.Models = &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}}}
	})
	l.follow()
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: goesOn, Project: "app", Device: "box", Model: "青松 3"}); err != nil {
		t.Fatal(err)
	}
	list := l.children("box", "desk")
	if len(list) != 1 {
		t.Fatalf("%d tasks on box", len(list))
	}
	l.devs["box"].waitStreaming(t, list[0].ID)
	l.give("desk", "personal", l.devs["desk"].app)
	l.follow()
	l.belongs("given away", "personal", map[string]string{"desk": l.devs["desk"].app, "box": l.devs["box"].app})
	got := l.devs["box"].wait(t, list[0].ID, protocol.TaskInterrupted)
	mentions(t, got.LastError, "青松不在")
	if rigs["box"].heard(pine) != 1 {
		t.Error("it was started again")
	}
}

// Said apart from each other, the boss that is kept to some models counts as the stricter one, as one kept to some
// devices does.
func TestApartTheOneKeptToSomeModelsCounts(t *testing.T) {
	for _, first := range []string{"desk", "box"} {
		l := newLan(t, "desk", "box")
		at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction", junctionRepo, "")}
		l.put("desk", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) {
			ch.Models = &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}}}
		})
		l.follow()
		l.set(l.off, "box", true)
		l.give(first, "personal", at[first])
		for n := range at {
			if n != first {
				l.give(n, "work", at[n])
			}
		}
		l.set(l.off, "box", false)
		l.follow()
		l.belongs("given to both apart", "personal", at)
	}
}

// What was so before devices told each other of projects is not let out to more models by the first word of another.
func TestFollowingLetsNoModelInAtFirst(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.put("desk", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) {
		ch.Models = &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}}}
	})
	l.follow()
	desk := l.project("desk", "junction", junctionRepo, "personal")
	box := l.project("box", "junction", junctionRepo, "work")
	l.updated()
	l.follow()
	l.belongs("the stricter one", "personal", map[string]string{"desk": desk, "box": box})
}

// What waits for a boss that does not look after the project any more does not begin and says so, and the others do.
func TestWhatWaitsInAProjectOfAnotherBossDoesNotBegin(t *testing.T) {
	b := newLine(t, 1)
	b.set(t, "work", protocol.CategoryChange{Also: &[]string{b.blog}})
	b.give(t, "首页加速", goesOn)
	out := b.give(t, "会员年付", goesOn)
	b.give(t, "换短信服务商", goesOn, func(req *protocol.AgentHubRequest) { req.Project = "blog" })
	b.set(t, "personal", protocol.CategoryChange{Projects: &[]string{b.blog, b.app}})
	b.stop(t, "首页加速")
	b.begins(t, "换短信服务商")
	mentions(t, b.stuck(t, out), "这个项目现在归", "不归小北管了")
	if n := len(b.doneBy(t, "会员年付")); n != 0 {
		t.Fatal("it began in a project of another boss")
	}
	if _, err := b.m.StartTodo(context.Background(), out, 0); err == nil || !strings.Contains(err.Error(), "不归小北管了") {
		t.Errorf("the user has it begin: %v", err)
	}
	b.stop(t, "换短信服务商")
	b.set(t, "work", protocol.CategoryChange{Projects: &[]string{b.app}})
	b.begins(t, "会员年付")
}
