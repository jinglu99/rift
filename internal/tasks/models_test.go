package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/policy"
	"rift/internal/protocol"
)

const (
	loginSource = protocol.ModelSource("login:claude-code")
	haitang     = protocol.ModelSource("provider:p_haitang")
	pine        = protocol.ModelSource("provider:p_pine")
)

// tap notes with which provider each process of an agent is started: what it is told goes there and nowhere else.
type tap struct {
	agent.Adapter
	r *limitRig
}

func (a tap) Card() protocol.AgentCard { return claude.New().Card() }

func (a tap) Detect(ctx context.Context) protocol.AgentInfo {
	info := a.Adapter.Detect(ctx)
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	info.LoggedIn, info.SendsTo = !a.r.silent, a.r.sendsTo
	return info
}

func (a tap) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	to := string(loginSource)
	for _, kv := range spec.Env {
		if id, ok := strings.CutPrefix(kv, "ANTHROPIC_API_KEY=tok-"); ok {
			to = "provider:" + id
		}
	}
	a.r.mu.Lock()
	a.r.started = append(a.r.started, protocol.ModelSource(to))
	a.r.mu.Unlock()
	return a.Adapter.Start(ctx, spec)
}

// limitRig is a bossed env with two providers, one the boss may use and one it may not.
type limitRig struct {
	*bossed
	mu      sync.Mutex
	started []protocol.ModelSource
	hosts   map[string]string
	// sendsTo is what this device says of its login, and silent that it does not answer.
	sendsTo *protocol.Recipient
	silent  bool
}

// login sets who gets what is said to the login of the device: nil is its maker.
func (r *limitRig) login(to *protocol.Recipient) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sendsTo, r.silent = to, false
}

func (r *limitRig) allow(t *testing.T, sources ...protocol.AllowedSource) error {
	t.Helper()
	_, err := r.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Models: &protocol.ModelLimit{On: true, Sources: sources}})
	return err
}

func (r *limitRig) providers() []protocol.ProviderConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return []protocol.ProviderConfig{
		{ID: "p_haitang", Name: "海棠云", BaseURL: "https://" + r.hosts["p_haitang"], Models: []protocol.ModelInfo{{ID: "haitang-large", Name: "海棠 Large"}, {ID: "haitang-fast", Name: "海棠 Fast"}}},
		{ID: "p_pine", Name: "青松", BaseURL: "https://" + r.hosts["p_pine"], Models: []protocol.ModelInfo{{ID: "pine-3", Name: "青松 3"}}},
	}
}

func (r *limitRig) serves(o *Options) {
	o.Providers = func(context.Context) ([]protocol.ProviderConfig, error) { return r.providers(), nil }
	o.Provider = func(_ context.Context, _, id string, _ []string) (ProviderRoute, error) {
		for _, p := range r.providers() {
			if p.ID == id {
				return ProviderRoute{Host: protocol.HostOf(p.BaseURL), Env: []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:1", "ANTHROPIC_API_KEY=tok-" + id}, Switch: func(string, string) {}}, nil
			}
		}
		return ProviderRoute{}, errors.New("找不到这个模型供应商")
	}
	o.Adapters = []agent.Adapter{tap{o.Adapters[0], r}}
}

func newLimitRig(t *testing.T) *limitRig {
	t.Helper()
	r := &limitRig{hosts: map[string]string{"p_haitang": "api.haitang.example", "p_pine": "api.pine.example"}}
	r.bossed = newBossed(t, r.serves)
	return r
}

func (r *limitRig) limit(t *testing.T, sources ...protocol.ModelSource) {
	t.Helper()
	l := protocol.ModelLimit{On: true}
	for _, s := range sources {
		l.Sources = append(l.Sources, protocol.AllowedSource{Source: s})
	}
	r.set(t, "work", protocol.CategoryChange{Models: &l})
}

// heard is how many processes were started that send what they are told to a source.
func (r *limitRig) heard(s protocol.ModelSource) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, x := range r.started {
		if x == s {
			n++
		}
	}
	return n
}

// off fails unless err is about the limit and nothing has reached the pine provider.
func (r *limitRig) off(t *testing.T, what string, err error) {
	t.Helper()
	if offLimits(err) != "work" && (err == nil || !strings.Contains(err.Error(), "不在小北的名单里")) {
		t.Errorf("%s: %v", what, err)
	}
	if n := r.heard(pine); n != 0 {
		t.Fatalf("%s: %d processes were started that send to it", what, n)
	}
}

func (r *limitRig) with(t *testing.T, dir, provider, model, prompt string) (protocol.Task, error) {
	t.Helper()
	msgN++
	return r.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, ProviderID: provider, Model: model,
		PermissionMode: protocol.PermissionAuto, Prompt: prompt, ClientMsgID: fmt.Sprint("lim", msgN)})
}

func (r *limitRig) worker(t *testing.T, text, model string) protocol.Task {
	t.Helper()
	before := r.workers(t)
	r.must(t, r.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, Project: "app", Model: model, OffBoard: true})
	for _, x := range r.workers(t) {
		if !slices.ContainsFunc(before, func(o protocol.Task) bool { return o.ID == x.ID }) {
			return x
		}
	}
	t.Fatal("nothing was given away")
	return protocol.Task{}
}

func TestWithoutALimitAnyModelGoes(t *testing.T) {
	r := newLimitRig(t)
	if c, _ := r.cats.Get("work"); c.Models == nil || c.Models.On || c.WorkerModel == nil || c.WorkerModel.Agent != "" {
		t.Errorf("at first %+v %+v", c.Models, c.WorkerModel)
	}
	child := r.worker(t, "写说明", "青松 3")
	if child.ProviderID != "p_pine" || child.Model != "pine-3" {
		t.Errorf("it went to %q %q", child.ProviderID, child.Model)
	}
	if usual := r.worker(t, "别的事", ""); usual.ProviderID != "" || usual.Model != r.boss.Model {
		t.Errorf("without a word it went to %q %q", usual.ProviderID, usual.Model)
	}
}

// Each way by which something could be sent to a model the boss may not use ends before anything is.
func TestWorkOfABossKeepsToItsModels(t *testing.T) {
	r := newLimitRig(t)
	ctx := context.Background()
	r.limit(t, loginSource, haitang)
	start := func(from string, req protocol.AgentHubRequest) error {
		req.Action, req.Text, req.Project = protocol.HubStart, "写说明", "app"
		_, err := r.call(from, req)
		return err
	}
	r.off(t, "work given away", start(r.boss.ID, protocol.AgentHubRequest{Model: "青松 3"}))
	r.off(t, "by its ID", start(r.boss.ID, protocol.AgentHubRequest{Model: "pine-3"}))
	if len(r.workers(t)) != 0 {
		t.Error("a task was made all the same")
	}
	if n := r.notices(t, r.boss.ID); len(n) == 0 || !strings.Contains(n[len(n)-1], "没派出去：青松不在小北的名单里") {
		t.Errorf("the user reads %q", n)
	}
	_, err := r.m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true, ProviderID: "p_pine", Model: "pine-3"})
	r.off(t, "the boss itself", err)
	if c, _ := r.cats.Get("work"); c.BossTaskID != r.boss.ID {
		t.Fatal("a refused change replaced the boss")
	}
	child := r.worker(t, "写说明", "海棠 Large")
	if child.ProviderID != "p_haitang" {
		t.Fatalf("what it may use went to %q", child.ProviderID)
	}
	r.wait(t, child.ID, protocol.TaskIdle)
	_, err = r.m.SetProvider(ctx, child.ID, "p_pine", "pine-3")
	r.off(t, "another provider in its work, by the user", err)
	r.off(t, "a helper", start(child.ID, protocol.AgentHubRequest{Model: "青松 3"}))
	helper := func() protocol.Task {
		if err := start(child.ID, protocol.AgentHubRequest{}); err != nil {
			t.Fatal(err)
		}
		all, _ := r.m.Tasks(ctx)
		return all[slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == child.ID })]
	}()
	r.wait(t, helper.ID, protocol.TaskIdle)
	_, err = r.m.SetProvider(ctx, helper.ID, "p_pine", "pine-3")
	r.off(t, "another provider in the work of a helper", err)
	chat, err := r.m.StartBossChat(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	r.send(t, chat.ID, "聊一件事")
	r.wait(t, chat.ID, protocol.TaskIdle)
	r.off(t, "work given away in a talk aside", start(chat.ID, protocol.AgentHubRequest{Model: "青松 3"}))
	// It is still so once riftd was started anew.
	r.restart(t)
	_, err = r.m.SetProvider(ctx, helper.ID, "p_pine", "pine-3")
	r.off(t, "after a restart", err)
}

func TestTheUsersOwnTasksAreFree(t *testing.T) {
	r := newLimitRig(t)
	ctx := context.Background()
	r.limit(t, loginSource, haitang)
	own, err := r.with(t, r.app, "p_pine", "pine-3", "自己试试")
	if err != nil || r.heard(pine) != 1 {
		t.Fatalf("a task of the user's own in the same project: %v", err)
	}
	r.wait(t, own.ID, protocol.TaskIdle)
	if _, err := r.call(own.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "帮一下"}); err != nil {
		t.Errorf("its helper: %v", err)
	}
	child := r.worker(t, "写说明", "海棠 Large")
	r.wait(t, child.ID, protocol.TaskIdle)
	fork := r.fork(t, child.ID, r.turnEnds(t, child.ID)[0])
	if _, err := r.m.SetProvider(ctx, fork.ID, "p_pine", "pine-3"); err != nil {
		t.Errorf("what the user forked off: %v", err)
	}
}

func TestANameNobodyKnowsBeginsNothing(t *testing.T) {
	r := newLimitRig(t)
	_, err := r.call(r.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x", Project: "app", Model: "海棠 Huge"})
	refused(t, "an unknown model", err, "没有「海棠 Huge」这个模型")
	if err != nil && !strings.Contains(err.Error(), "海棠 Large（海棠云）") {
		t.Errorf("it is not told which there are: %v", err)
	}
	if len(r.workers(t)) != 0 {
		t.Error("a task was made all the same")
	}
	for want, model := range map[string]string{"claude-opus-5-6": "claude-opus-5-6", "Claude Opus 4.6": "claude-opus-4-6", "opus": "opus"} {
		if got := r.worker(t, "一件事", want); got.ProviderID != "" || got.Model != model {
			t.Errorf("%s went to %q %q", want, got.ProviderID, got.Model)
		}
	}
}

func TestWorkGoesToWhatTheUserSet(t *testing.T) {
	r := newLimitRig(t)
	set := protocol.ModelChoice{Agent: protocol.AgentClaudeCode, ProviderID: "p_haitang", Model: "haitang-fast"}
	r.set(t, "work", protocol.CategoryChange{WorkerModel: &set})
	if got := r.worker(t, "一件事", ""); got.ProviderID != "p_haitang" || got.Model != "haitang-fast" {
		t.Errorf("it went to %q %q", got.ProviderID, got.Model)
	}
	if got := r.worker(t, "点名的事", "claude-opus-5-6"); got.ProviderID != "" || got.Model != "claude-opus-5-6" {
		t.Errorf("what was asked for went to %q %q", got.ProviderID, got.Model)
	}
	x := r.next(t, r.app, "任务板上的事", protocol.TodoChange{})
	done, err := r.m.StartTodo(context.Background(), x.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := r.m.Task(context.Background(), done.TaskID); got.Model != "haitang-fast" {
		t.Errorf("from the board it went to %q", got.Model)
	}
	// Left out of the limit it is no longer set.
	r.limit(t, loginSource)
	if c, _ := r.cats.Get("work"); c.WorkerModel.Agent != "" {
		t.Errorf("still set to %+v", c.WorkerModel)
	}
}

// What the user did last in the project on a model of their own choice is no model for what a boss has done there.
func TestTheBoardDoesNotTakeTheUsersModel(t *testing.T) {
	r := newLimitRig(t)
	ctx := context.Background()
	r.limit(t, loginSource, haitang)
	own, err := r.with(t, r.app, "p_pine", "pine-3", "自己试试")
	if err != nil {
		t.Fatal(err)
	}
	r.wait(t, own.ID, protocol.TaskIdle)
	before := r.heard(pine)
	x := r.next(t, r.app, "任务板上的事", protocol.TodoChange{})
	done, err := r.m.StartTodo(ctx, x.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.m.Task(ctx, done.TaskID)
	if got.ProviderID == "p_pine" || r.heard(pine) != before {
		t.Errorf("it went to %q", got.ProviderID)
	}
	if _, err := r.m.SetProvider(ctx, done.TaskID, "p_pine", "pine-3"); err == nil {
		t.Error("what was begun from the board is not held to the limit")
	}
}

func (r *limitRig) agrees(t *testing.T, req protocol.AgentHubRequest) {
	t.Helper()
	r.lockBoss(t, func(x *task) {
		if got := r.m.decideHub(x, req); got != policy.Ask {
			t.Errorf("before a yes: %s", got)
		}
		tool := "mcp__rift__message_task"
		if req.Action == protocol.HubAsk {
			tool = "mcp__rift__ask_task"
		}
		r.m.approveHub(x, tool, map[string]any{"task_id": req.TaskID, "text": req.Text})
	})
}

func TestWordsGoOutsideTheLimitOnlyOnceTheUserReadThem(t *testing.T) {
	r := newLimitRig(t)
	r.set(t, "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: ptr(protocol.PermissionAll)}})
	r.limit(t, loginSource)
	own, err := r.with(t, r.app, "p_pine", "pine-3", "写首页文案")
	if err != nil {
		t.Fatal(err)
	}
	r.wait(t, own.ID, protocol.TaskIdle)
	for _, action := range []protocol.HubAction{protocol.HubMessage, protocol.HubAsk} {
		req := protocol.AgentHubRequest{Action: action, TaskID: own.ID, Text: "语气要一致"}
		was := len(r.userTexts(t, own.ID))
		_, err := r.call(r.boss.ID, req)
		refused(t, string(action)+" before a yes", err, "先经用户批准")
		// Not even with the word of the agent that they were shown.
		req.Shown = true
		_, err = r.call(r.boss.ID, req)
		refused(t, string(action)+" by its own word", err, "先经用户批准")
		req.Shown = false
		if now := len(r.userTexts(t, own.ID)); now != was {
			t.Fatalf("%s: it heard %d", action, now-was)
		}
		r.agrees(t, req)
		other := req
		other.Text = "别的话"
		_, err = r.call(r.boss.ID, other)
		refused(t, string(action)+" with other words", err, "先经用户批准")
		if _, err := r.call(r.boss.ID, req); err != nil {
			t.Fatalf("%s after a yes: %v", action, err)
		}
		r.wait(t, own.ID, protocol.TaskIdle)
		_, err = r.call(r.boss.ID, req)
		refused(t, string(action)+" a second time", err, "先经用户批准")
	}
	// Where the model is one it may use, nothing changed.
	fine, err := r.with(t, r.app, "", "", "别的事")
	if err != nil {
		t.Fatal(err)
	}
	r.wait(t, fine.ID, protocol.TaskIdle)
	r.lockBoss(t, func(x *task) {
		if err := r.m.carries(context.Background(), x.t.ID, x.kin, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: fine.ID, Text: "补充一句"}); err != nil {
			t.Errorf("to a task on a model it may use: %v", err)
		}
	})
}

func TestTakingAModelAwayStopsWhatUsesIt(t *testing.T) {
	r := newLimitRig(t)
	ctx := context.Background()
	child := r.worker(t, "[[slow 8000]]", "青松 3")
	r.wait(t, child.ID, protocol.TaskRunning)
	idle := r.worker(t, "写完了", "青松 3")
	r.wait(t, idle.ID, protocol.TaskIdle)
	own, err := r.with(t, r.app, "p_pine", "pine-3", "[[slow 1500]]")
	if err != nil {
		t.Fatal(err)
	}
	r.limit(t, loginSource, haitang)
	got := r.wait(t, child.ID, protocol.TaskInterrupted)
	if !strings.Contains(got.LastError, "青松不在小北的名单里，已经停下") || got.CutOff != nil {
		t.Errorf("it stopped with %q %+v", got.LastError, got.CutOff)
	}
	r.wait(t, own.ID, protocol.TaskIdle)
	before := r.heard(pine)
	for _, id := range []string{child.ID, idle.ID} {
		if _, err := r.m.Send(ctx, id, protocol.SendMessageRequest{Text: "继续", ClientMsgID: "go-" + id}); offLimits(err) != "work" {
			t.Errorf("the user going on: %v", err)
		}
		_, err := r.call(r.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: "继续"})
		if err == nil {
			t.Error("the boss got through to it")
		}
	}
	if r.heard(pine) != before {
		t.Error("it was started again")
	}
	if _, err := r.m.SetProvider(ctx, child.ID, "p_haitang", "haitang-large"); err != nil {
		t.Fatal(err)
	}
	r.send(t, child.ID, "继续")
	r.wait(t, child.ID, protocol.TaskIdle)
	if r.heard(haitang) == 0 {
		t.Error("it does not go on with another model")
	}
}

func TestTheBossIsNotLeftWithoutItsModel(t *testing.T) {
	r := newLimitRig(t)
	_, err := r.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Models: &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: haitang}}}})
	refused(t, "leaving out what the boss uses", err, "先给小北换一个")
	// Another device may have done so all the same: then nothing works, and nothing goes elsewhere.
	if _, err := r.cats.Update("work", protocol.CategoryChange{Models: &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: "provider:p_gone"}}}}); err != nil {
		t.Fatal(err)
	}
	r.m.BossesChanged(context.Background())
	was := len(r.userTexts(t, r.boss.ID))
	if _, err := r.m.Send(context.Background(), r.boss.ID, protocol.SendMessageRequest{Text: "在吗", ClientMsgID: "in-1"}); offLimits(err) != "work" {
		t.Errorf("the boss: %v", err)
	}
	if len(r.userTexts(t, r.boss.ID)) != was {
		t.Error("it heard that")
	}
	r.lockBoss(t, func(x *task) {
		if x.sess != nil {
			t.Error("its process goes on")
		}
	})
}

func TestAProviderThatMovedIsAnotherOne(t *testing.T) {
	r := newLimitRig(t)
	r.limit(t, loginSource, haitang)
	child := r.worker(t, "一件事", "海棠 Large")
	r.wait(t, child.ID, protocol.TaskIdle)
	if err := r.m.MayAsk(child.ID, "p_haitang", "api.haitang.example"); err != nil {
		t.Errorf("where it was: %v", err)
	}
	if err := r.m.MayAsk(child.ID, "p_haitang", "elsewhere.example"); err == nil || !strings.Contains(err.Error(), "换了服务地址") {
		t.Errorf("elsewhere: %v", err)
	}
	if err := r.m.MayAsk(child.ID, "p_pine", "api.pine.example"); offLimits(err) != "work" {
		t.Errorf("another provider: %v", err)
	}
	r.lockTask(t, child.ID, func(x *task) { go r.m.detach(x).Close() })
	r.mu.Lock()
	r.hosts["p_haitang"] = "elsewhere.example"
	r.mu.Unlock()
	before := r.heard(haitang)
	msgN++
	if _, err := r.m.Send(context.Background(), child.ID, protocol.SendMessageRequest{Text: "继续", ClientMsgID: fmt.Sprint("mv", msgN)}); err == nil {
		t.Error("it went on at the other address")
	}
	if r.heard(haitang) != before {
		t.Error("a process was started")
	}
	// The user allows it anew.
	r.limit(t, loginSource, haitang)
	r.send(t, child.ID, "继续")
	r.wait(t, child.ID, protocol.TaskIdle)
}

func TestAProjectOfTwoKeepsToBothLimits(t *testing.T) {
	r := newLimitRig(t)
	r.limit(t, loginSource, haitang)
	r.set(t, "personal", protocol.CategoryChange{Also: &[]string{r.app}})
	other, err := r.m.StartBoss(context.Background(), "personal", protocol.StartBossRequest{})
	if err != nil {
		t.Fatal(err)
	}
	r.send(t, other.ID, "你好")
	r.wait(t, other.ID, protocol.TaskIdle)
	_, err = r.call(other.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x", Project: "app", Model: "青松 3"})
	r.off(t, "the boss without a limit, in a project of one with", err)
	if _, err := r.call(other.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x", Project: "blog", Model: "青松 3"}); err != nil {
		t.Errorf("in its own project: %v", err)
	}
}

func TestHelpDoesNotLeaveTheLimit(t *testing.T) {
	b, _ := two(t)
	ask := func() policy.Outcome {
		var got policy.Outcome
		b.lockBoss(t, func(x *task) { got = b.m.decideHub(x, askOf("阿满", "看一下写法")) })
		return got
	}
	if got := ask(); got != policy.Allow {
		t.Fatalf("while both may use anything: %s", got)
	}
	b.set(t, "work", protocol.CategoryChange{Models: &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}}}})
	if got := ask(); got != policy.Ask {
		t.Errorf("to one that may use more: %s", got)
	}
	b.set(t, "work", protocol.CategoryChange{Reach: map[string]protocol.ReachMode{"personal": protocol.ReachFree}})
	if got := ask(); got != policy.Allow {
		t.Errorf("once the user said so: %s", got)
	}
	b.set(t, "personal", protocol.CategoryChange{Models: &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}}}})
	b.set(t, "work", protocol.CategoryChange{Reach: map[string]protocol.ReachMode{"personal": protocol.ReachFree}})
	b.set(t, "personal", protocol.CategoryChange{Models: &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}, {Source: pine}}}})
	if got := ask(); got != policy.Ask {
		t.Errorf("after the other was allowed more: %s", got)
	}
}

func TestACommandIsNoWayAroundTheLimit(t *testing.T) {
	r := newLimitRig(t)
	ctx := context.Background()
	r.limit(t, loginSource)
	own, err := r.with(t, r.app, "p_pine", "pine-3", "自己的事")
	if err != nil {
		t.Fatal(err)
	}
	r.wait(t, own.ID, protocol.TaskIdle)
	for what, err := range map[string]error{
		"a new task":           r.m.AgentMay(ctx, r.boss.ID, "", protocol.AgentClaudeCode, "p_pine"),
		"a message to another": r.m.AgentMay(ctx, r.boss.ID, own.ID, "", ""),
	} {
		if offLimits(err) != "work" {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := r.m.AgentMay(ctx, r.boss.ID, "t_nowhere", "", ""); err == nil {
		t.Error("a message to a task nothing is known of")
	}
	if err := r.m.AgentMay(ctx, own.ID, "", protocol.AgentClaudeCode, "p_pine"); err != nil {
		t.Errorf("the user's own task: %v", err)
	}
}

// limitLan is a lan whose boss may only use the login and the first provider, on all devices.
func limitLan(t *testing.T, names ...string) (*lan, map[string]*limitRig) {
	t.Helper()
	l := one(t, names...)
	rigs := map[string]*limitRig{}
	for _, n := range slices.Backward(names) {
		r := &limitRig{bossed: l.devs[n], hosts: map[string]string{"p_haitang": "api.haitang.example", "p_pine": "api.pine.example"}}
		r.serves(&l.devs[n].opt)
		rigs[n] = r
		b := l.devs[n]
		b.m.Close()
		m := b.newManager(t)
		l.mu.Lock()
		b.m = m
		l.mu.Unlock()
	}
	t.Setenv("HOME", l.devs["desk"].opt.DataDir)
	l.devs["desk"].send(t, l.devs["desk"].boss.ID, "你好")
	l.devs["desk"].wait(t, l.devs["desk"].boss.ID, protocol.TaskIdle)
	return l, rigs
}

func TestTheLimitHoldsOnOtherDevices(t *testing.T) {
	l, rigs := limitLan(t, "desk", "box")
	ctx := context.Background()
	rigs["desk"].limit(t, loginSource, haitang)
	l.agree("desk", "box")
	if c, _ := l.devs["box"].cats.Get("work"); !c.Models.On || len(c.Models.Sources) != 2 || c.Models.Sources[1].Host != "api.haitang.example" {
		t.Fatalf("box knows %+v", c.Models)
	}
	start := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "一件事", Project: "app", Device: "box"}
	bad := start
	bad.Model = "青松 3"
	_, err := l.boss("desk", bad)
	rigs["desk"].off(t, "from here", err)
	// The other device does not take the word of the one that asks.
	boss := l.devs["desk"].boss
	call := protocol.HubCall{ID: "call_x", Caller: protocol.HubCaller{TaskID: boss.ID, Title: "小北", Role: protocol.RoleBoss, CategoryID: "work", Agent: protocol.AgentClaudeCode,
		ProviderID: "p_pine", Model: "pine-3", Mode: protocol.PermissionAuto}, Place: &protocol.HubPlace{Repo: "code.example.com/team/app"}, Request: protocol.AgentHubRequest{Action: protocol.HubStart, Text: "一件事"}}
	_, err = l.devs["box"].m.HubCall(ctx, "d_desk", call)
	rigs["box"].off(t, "there", err)
	call.ID, call.Caller.Role, call.Caller.TaskID = "call_y", "", "t_worker"
	_, err = l.devs["box"].m.HubCall(ctx, "d_desk", call)
	rigs["box"].off(t, "for one it cannot tell who began", err)
	// The user began this one.
	call.ID, call.Caller.Users = "call_z", true
	ans, err := l.devs["box"].m.HubCall(ctx, "d_desk", call)
	if err != nil {
		t.Fatalf("for a task of the user's own: %v", err)
	}
	if _, err := l.devs["box"].m.SetProvider(ctx, ans.TaskID, "p_haitang", "haitang-large"); err != nil {
		t.Errorf("what helps it is held to a limit: %v", err)
	}
	was := rigs["box"].heard(haitang)
	good := start
	good.Model = "海棠 Fast"
	if _, err := l.boss("desk", good); err != nil {
		t.Fatal(err)
	}
	if got := l.children("box", "desk"); len(got) != 1 || got[0].ProviderID != "p_haitang" || got[0].Model != "haitang-fast" || rigs["box"].heard(haitang) != was+1 {
		t.Errorf("box does %+v", got)
	}
	// Nothing is said to a task there on a model outside the limit, whichever of the two sees it first.
	if _, err := l.devs["box"].m.SetProvider(ctx, ans.TaskID, "p_pine", "pine-3"); err != nil {
		t.Fatal(err)
	}
	told := len(l.devs["box"].userTexts(t, ans.TaskID))
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: ans.TaskID, Text: "补充"}); err == nil {
		t.Error("a message went to a task elsewhere")
	}
	if _, err := l.devs["box"].m.HubCall(ctx, "d_desk", protocol.HubCall{ID: "call_m", Caller: protocol.HubCaller{TaskID: boss.ID, Title: "小北", Role: protocol.RoleBoss, CategoryID: "work",
		Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAll}, Request: protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: ans.TaskID, Text: "补充"}}); err == nil || !strings.Contains(err.Error(), "先给用户看原文") {
		t.Errorf("the other device lets it through: %v", err)
	}
	if now := len(l.devs["box"].userTexts(t, ans.TaskID)); now != told {
		t.Errorf("it heard %d messages", now-told)
	}
}

func TestADeviceThatKnowsNoLimitIsLeftOut(t *testing.T) {
	l, rigs := limitLan(t, "desk", "box")
	ctx := context.Background()
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	limit := &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: loginSource}}}
	_, err := l.devs["desk"].m.UpdateCategory(ctx, "work", protocol.CategoryChange{Models: limit})
	refused(t, "a limit box would not keep to", err, "「box」上的 Rift 太旧")
	if c, _ := l.devs["desk"].cats.Get("work"); c.Models.On {
		t.Fatal("it holds all the same")
	}
	if _, err := l.devs["desk"].m.UpdateCategory(ctx, "work", protocol.CategoryChange{Models: limit, Devices: &[]string{"d_desk"}}); err != nil {
		t.Fatal(err)
	}
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "一件事", Project: "app", Device: "box"})
	if err == nil || rigs["box"].heard(loginSource) != 0 {
		t.Errorf("work went there: %v", err)
	}
	_, err = l.devs["desk"].m.UpdateCategory(ctx, "work", protocol.CategoryChange{Devices: &[]string{"d_desk", "d_box"}})
	refused(t, "letting it in again", err, "太旧")
	l.set(l.old, "box", false)
	if _, err := l.devs["desk"].m.UpdateCategory(ctx, "work", protocol.CategoryChange{Devices: &[]string{"d_desk", "d_box"}}); err != nil {
		t.Errorf("once it was updated: %v", err)
	}
}

var elsewhere = &protocol.Recipient{To: "models.elsewhere.example"}

func TestALoginGoesByWhoGetsIt(t *testing.T) {
	r := newLimitRig(t)
	ctx := context.Background()
	hait := protocol.AllowedSource{Source: haitang}
	// The boss is on a provider, so that only its work is about the login.
	fresh, err := r.m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true, ProviderID: "p_haitang", Model: "haitang-large"})
	if err != nil {
		t.Fatal(err)
	}
	r.boss = fresh
	r.send(t, r.boss.ID, "你好")
	r.wait(t, r.boss.ID, protocol.TaskIdle)
	if err := r.allow(t, hait, protocol.AllowedSource{Source: loginSource}); err != nil {
		t.Fatal(err)
	}
	give := func() error {
		_, err := r.call(r.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "写说明", Project: "app", Model: "opus", OffBoard: true})
		return err
	}
	was := r.heard(loginSource)
	if err := give(); err != nil || r.heard(loginSource) != was+1 {
		t.Fatalf("its maker is allowed: %v", err)
	}
	child := r.workers(t)[0]
	r.wait(t, child.ID, protocol.TaskIdle)
	was = r.heard(loginSource)
	shut := func(what, says string) {
		t.Helper()
		if err := give(); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s, given away: %v", what, err)
		}
		if _, err := r.m.Send(ctx, child.ID, protocol.SendMessageRequest{Text: "继续", ClientMsgID: "on-" + what}); offLimits(err) != "work" {
			t.Errorf("%s, going on: %v", what, err)
		}
		if n := r.heard(loginSource); n != was || len(r.workers(t)) != 1 {
			t.Errorf("%s: %d processes and %d tasks were started", what, n-was, len(r.workers(t))-1)
		}
		n := r.notices(t, r.boss.ID)
		if len(n) == 0 || !strings.Contains(n[len(n)-1], "没派出去：Claude Code 登录的账号"+says) {
			t.Errorf("%s: the user reads %q", what, n)
		}
	}
	r.login(elsewhere)
	shut("somebody else", "（内容发给 models.elsewhere.example）不在小北的名单里")
	r.login(&protocol.Recipient{To: "127.0.0.1:8080"})
	shut("a program here", "（内容交给同一台设备上的转发程序，最后发给谁 Rift 不知道，127.0.0.1:8080）不在小北的名单里")
	r.login(&protocol.Recipient{})
	shut("not known", "（不知道内容会发给谁）不在小北的名单里")
	r.login(nil)
	r.mu.Lock()
	r.silent = true
	r.mu.Unlock()
	shut("no answer", "（不知道内容会发给谁）不在小北的名单里")

	r.login(elsewhere)
	if err := r.allow(t, hait, protocol.AllowedSource{Source: loginSource, Host: protocol.UnknownHost}); err == nil {
		t.Error("what nobody knows was allowed")
	}
	if err := r.allow(t, hait, protocol.AllowedSource{Source: loginSource, Host: elsewhere.To}); err != nil {
		t.Fatal(err)
	}
	if err := give(); err != nil || r.heard(loginSource) != was+1 {
		t.Errorf("the one that was allowed: %v", err)
	}
	was = r.heard(loginSource)
	r.login(nil)
	if err := give(); err == nil || r.heard(loginSource) != was {
		t.Errorf("only somebody else is allowed, not the maker: %v", err)
	}
}

func TestAProgramOnTheDeviceIsKnownByItsAddress(t *testing.T) {
	for host, want := range map[string]bool{"127.0.0.1:8080": true, "127.0.0.1": true, "localhost:80": true, "[::1]:80": true, "::1": true,
		"localhost.example.com": false, "10.0.0.1:80": false, "models.example": false, "Amazon Bedrock": false, "": false, protocol.UnknownHost: false} {
		if passedOn(host) != want {
			t.Errorf("%q is taken for %v", host, !want)
		}
	}
}

func TestABossIsNotLeftOnALoginThatGoesElsewhere(t *testing.T) {
	r := newLimitRig(t)
	r.login(elsewhere)
	refused(t, "the maker, while it goes elsewhere", r.allow(t, protocol.AllowedSource{Source: loginSource}), "小北自己正在用Claude Code 登录的账号（内容发给 models.elsewhere.example），不在这份名单里")
	if err := r.allow(t, protocol.AllowedSource{Source: loginSource, Host: elsewhere.To}); err != nil {
		t.Fatal(err)
	}
	r.send(t, r.boss.ID, "你好")
	r.wait(t, r.boss.ID, protocol.TaskIdle)
	was := r.heard(loginSource)
	r.login(&protocol.Recipient{})
	if _, err := r.m.Send(context.Background(), r.boss.ID, protocol.SendMessageRequest{Text: "你好", ClientMsgID: "unknown"}); offLimits(err) != "work" || r.heard(loginSource) != was {
		t.Errorf("the boss itself went on: %v", err)
	}
}

func TestEachDeviceGoesByItsOwnLogin(t *testing.T) {
	l, rigs := limitLan(t, "desk", "box")
	rigs["desk"].limit(t, loginSource, haitang)
	l.agree("desk", "box")
	start := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "一件事", Project: "app"}
	on := start
	on.Device = "box"
	rigs["box"].login(elsewhere)
	_, err := l.boss("desk", on)
	if err == nil || !strings.Contains(err.Error(), "「box」Claude Code 登录的账号（内容发给 models.elsewhere.example）不在小北的名单里") || rigs["box"].heard(loginSource) != 0 {
		t.Errorf("work went to a login that goes elsewhere: %v", err)
	}
	if n := rigs["desk"].notices(t, l.devs["desk"].boss.ID); len(n) == 0 || !strings.Contains(n[len(n)-1], "没派出去：Claude Code 登录的账号（内容发给 models.elsewhere.example）") {
		t.Errorf("the user reads %q", n)
	}
	// It is the other way round now: what this device may not do is done where it may.
	rigs["box"].login(nil)
	rigs["desk"].login(elsewhere)
	was := rigs["desk"].heard(loginSource)
	if _, err := l.boss("desk", start); err != nil {
		t.Fatal(err)
	}
	if rigs["box"].heard(loginSource) != 1 || rigs["desk"].heard(loginSource) != was {
		t.Errorf("box began %d, desk %d", rigs["box"].heard(loginSource), rigs["desk"].heard(loginSource)-was)
	}
}

func TestWordsForTheUsersOwnTaskGoByWhoGetsThem(t *testing.T) {
	r := newLimitRig(t)
	r.limit(t, loginSource, haitang)
	own, err := r.with(t, r.app, "", "opus", "写首页")
	if err != nil {
		t.Fatal(err)
	}
	r.wait(t, own.ID, protocol.TaskIdle)
	r.login(elsewhere)
	me, _ := r.m.kinship(r.boss.ID)
	err = r.m.carries(context.Background(), r.boss.ID, me, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: own.ID, Text: "补充"})
	if offLimits(err) != "work" {
		t.Fatalf("the user is not asked: %v", err)
	}
	if note := r.m.carryNote(context.Background(), err, own.ID); strings.Count(note, "models.elsewhere.example") != 2 || !strings.Contains(note, "，不在小北的名单里。") {
		t.Errorf("the card says %q", note)
	}
	// The user's own goes on all the same.
	r.send(t, own.ID, "继续")
	r.wait(t, own.ID, protocol.TaskIdle)
}
