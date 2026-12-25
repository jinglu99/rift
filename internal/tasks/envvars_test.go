package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// envVarsStub is the device's variables: TOKEN and OTHER have values here, AWAY is on another device only.
// REGION is a plain one that is here.
type envVarsStub struct{ vals, plain map[string]string }

func (s envVarsStub) Values(names []string) (map[string]string, []string, []string, error) {
	out, plain, missing := map[string]string{}, []string(nil), []string(nil)
	for _, n := range names {
		if v, ok := s.plain[n]; ok {
			out[n], plain = v, append(plain, n)
		} else if v, ok := s.vals[n]; ok {
			out[n] = v
		} else {
			missing = append(missing, n)
		}
	}
	return out, plain, missing, nil
}

func (s envVarsStub) Plain() (map[string]string, error) { return s.plain, nil }

func (s envVarsStub) Known() []protocol.EnvVarRef {
	refs, _ := s.Refs(context.Background())
	return refs
}

func (s envVarsStub) Refs(context.Context) ([]protocol.EnvVarRef, error) {
	return []protocol.EnvVarRef{{Name: "TOKEN", Note: "查数用", HasValue: true}, {Name: "OTHER", HasValue: true}, {Name: "AWAY", Devices: []string{"Work"}},
		{Name: "REGION", Kind: protocol.EnvVarPlain, HasValue: true, Value: s.plain["REGION"]}}, nil
}

func (s envVarsStub) Save(_ context.Context, name, _, value string) error {
	s.vals[name] = value
	return nil
}

func envVarsEnv(t *testing.T) *env {
	t.Helper()
	e := setup(t)
	e.opt.AgentTools = &AgentTools{Command: "/opt/rift/riftd", Socket: "/s/riftd.sock"}
	e.opt.EnvVars = envVarsStub{map[string]string{"TOKEN": "token-value", "OTHER": "other-value"}, map[string]string{"REGION": "ap-southeast-1"}}
	e.opt.Shared = func(uid string) ([]string, bool) { return []string{e.workdir}, uid == "u_alice" }
	e.m.Close()
	e.m = e.newManager(t)
	return e
}

func (e *env) values(t *testing.T, id string, names ...string) (map[string]string, error) {
	t.Helper()
	got, err := e.m.EnvValues(context.Background(), tokenOf(t, e, id), names)
	return got.Values, err
}

func (e *env) allow(t *testing.T, id string, prefix string) {
	t.Helper()
	rid := waitingRequest(t, e, id)
	if _, err := e.m.Respond(context.Background(), id, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: prefix}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskIdle)
}

func wantDenied(t *testing.T, vals map[string]string, err error) {
	t.Helper()
	var d *EnvDeniedError
	if !errors.As(err, &d) || len(vals) != 0 {
		t.Errorf("values = %v, %v, want them denied", vals, err)
	}
}

func TestEnvAskedOncePerTask(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash rift-env TOKEN -- python q.py]]")
	rid := waitingRequest(t, e, task.ID)
	req := lastRequest(t, e, task.ID)
	if len(req.EnvVars) != 1 || req.EnvVars[0].Name != "TOKEN" || req.EnvVars[0].Note != "查数用" || !req.EnvVars[0].HasValue || req.SuggestedPrefix != "python" {
		t.Fatalf("request = %+v", req)
	}
	vals, err := e.values(t, task.ID, "TOKEN")
	wantDenied(t, vals, err)
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: "python"}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if vals, err := e.values(t, task.ID, "TOKEN"); err != nil || vals["TOKEN"] != "token-value" {
		t.Fatalf("approved, yet values = %v, %v", vals, err)
	}
	vals, err = e.values(t, task.ID, "TOKEN", "OTHER")
	wantDenied(t, vals, err)

	// The same variable again: the command inside goes by the usual rules, here an allowed prefix.
	e.send(t, task.ID, "[[bash rift-env TOKEN -- python r.py]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if r := lastRequest(t, e, task.ID); !r.Auto {
		t.Errorf("asked again: %+v", r)
	}
	e.send(t, task.ID, "[[bash rift-env TOKEN -- rm x]]")
	e.allow(t, task.ID, "")
	// Another variable is asked for though the prefix is allowed.
	e.send(t, task.ID, "[[bash rift-env TOKEN OTHER -- python r.py]]")
	e.allow(t, task.ID, "")
	if vals, err := e.values(t, task.ID, "TOKEN", "OTHER"); err != nil || len(vals) != 2 {
		t.Errorf("both approved, yet values = %v, %v", vals, err)
	}
	// Another task starts from nothing.
	other := e.create(t, protocol.PermissionAuto, "[[bash rift-env TOKEN -- python q.py]]")
	waitingRequest(t, e, other.ID)
	vals, err = e.values(t, other.ID, "TOKEN")
	wantDenied(t, vals, err)
}

func TestEnvDenied(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash rift-env TOKEN -- python q.py]]")
	rid := waitingRequest(t, e, task.ID)
	for _, p := range []string{"rift-env", "rift-env TOKEN"} {
		var ue *UserError
		if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: p}); !errors.As(err, &ue) {
			t.Errorf("always allowing %q = %v", p, err)
		}
	}
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	vals, err := e.values(t, task.ID, "TOKEN")
	wantDenied(t, vals, err)
	if err != nil && !strings.Contains(err.Error(), "rift-env TOKEN --") {
		t.Errorf("the agent is not told what to do: %v", err)
	}
	// A name that cannot be read off the command is approved as a command, never as a variable.
	e.send(t, task.ID, "[[bash N=TOKEN; rift-env $N -- python q.py]]")
	waitingRequest(t, e, task.ID)
	if r := lastRequest(t, e, task.ID); len(r.EnvVars) != 0 {
		t.Errorf("request = %+v", r)
	}
	e.allow(t, task.ID, "")
	vals, err = e.values(t, task.ID, "TOKEN")
	wantDenied(t, vals, err)
}

func TestEnvFullAccess(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAll, "[[bash rift-env TOKEN -- python q.py]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if r := lastRequest(t, e, task.ID); !r.Auto || len(r.EnvVars) != 1 {
		t.Errorf("request = %+v", r)
	}
	if vals, err := e.values(t, task.ID, "OTHER"); err != nil || vals["OTHER"] != "other-value" {
		t.Errorf("values = %v, %v", vals, err)
	}
	if _, err := e.m.SetPermissionMode(context.Background(), task.ID, protocol.PermissionAsk); err != nil {
		t.Fatal(err)
	}
	vals, err := e.values(t, task.ID, "OTHER")
	wantDenied(t, vals, err)
}

func TestEnvPlanMode(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAll, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.m.SetPlanMode(context.Background(), task.ID, true); err != nil {
		t.Fatal(err)
	}
	e.send(t, task.ID, "[[bash rift-env TOKEN -- python q.py]]")
	waitingRequest(t, e, task.ID)
	vals, err := e.values(t, task.ID, "TOKEN")
	wantDenied(t, vals, err)
}

func TestEnvValueErrors(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAll, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.m.EnvValues(context.Background(), "not-a-token", []string{"TOKEN"}); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a made-up token = %v", err)
	}
	if _, err := e.m.EnvRefs(context.Background(), "not-a-token"); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a made-up token lists = %v", err)
	}
	for name, says := range map[string]string{"AWAY": "Work", "NOPE": "没有叫 NOPE"} {
		vals, err := e.values(t, task.ID, "TOKEN", name)
		var m *EnvMissingError
		if !errors.As(err, &m) || len(vals) != 0 || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), "token-value") {
			t.Errorf("%s = %v, %v", name, vals, err)
		}
	}
	refs, err := e.m.EnvRefs(context.Background(), tokenOf(t, e, task.ID))
	if err != nil || len(refs) != 4 {
		t.Errorf("refs = %v, %v", refs, err)
	}
	tok := tokenOf(t, e, task.ID)
	e.m.Close()
	if _, err := e.m.EnvValues(context.Background(), tok, []string{"TOKEN"}); !errors.Is(err, ErrAgentToken) {
		t.Errorf("after its process ended = %v", err)
	}
}

func TestEnvSharedUser(t *testing.T) {
	e := envVarsEnv(t)
	task, err := e.m.CreateAs(context.Background(), Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{Workdir: e.workdir,
		Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll, Prompt: "[[bash rift-env TOKEN -- python q.py]]", ClientMsgID: "envshared"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if r := lastRequest(t, e, task.ID); len(res) != 1 || res[0].Decision != protocol.DecisionDeny || len(r.EnvVars) != 0 {
		t.Errorf("a shared user's command = %+v, %+v", r, res)
	}
	if vals, err := e.values(t, task.ID, "TOKEN"); err == nil || len(vals) != 0 {
		t.Errorf("a shared user's task got %v", vals)
	}
	if refs, err := e.m.EnvRefs(context.Background(), tokenOf(t, e, task.ID)); err == nil || len(refs) != 0 {
		t.Errorf("a shared user's task lists %v", refs)
	}
}

func TestEnvListNeedsNoApproval(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash rift-env --list]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if slices.Contains(e.types(t, task.ID), "status:waiting") {
		t.Error("listing the names asked the user")
	}
	e.send(t, task.ID, "[[bash rift-env --list; rm x]]")
	waitingRequest(t, e, task.ID)
}

func TestEnvReachesTheOwnersAgentOnly(t *testing.T) {
	// The tests may themselves run in a task of Rift.
	t.Setenv("RIFT_TASK_FILE", "")
	os.Unsetenv("RIFT_TASK_FILE")
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[env:PATH,RIFT_TASK_FILE,HOME]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	said := func(id string) string {
		evs := find(e.events(t, id), protocol.EventAssistantText)
		return evs[len(evs)-1].Text
	}
	dir := e.opt.DataDir
	if got := said(task.ID); !strings.Contains(got, "PATH="+dir+"/bin:") || !strings.Contains(got, "RIFT_TASK_FILE="+dir+"/agent-tools/"+task.ID+".json") || !strings.Contains(got, "HOME="+dir) {
		t.Errorf("the owner's agent sees %q", got)
	}
	shared, err := e.m.CreateAs(context.Background(), Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{Workdir: e.workdir,
		Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "[[env:PATH,RIFT_TASK_FILE]]", ClientMsgID: "envshared2"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, shared.ID, protocol.TaskIdle)
	if got := said(shared.ID); strings.Contains(got, dir+"/bin") || !strings.Contains(got, "RIFT_TASK_FILE=-") {
		t.Errorf("a shared user's agent sees %q", got)
	}
}

func TestListEnvToolNeedsNoApproval(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	tk, err := e.m.lock(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer tk.mu.Unlock()
	if o, _ := e.m.decide(tk, policy.ListEnv, nil); o != policy.Allow {
		t.Errorf("the owner's = %v", o)
	}
	tk.t.CreatedBy = "u_alice"
	if o, _ := e.m.decide(tk, policy.ListEnv, nil); o != policy.Deny {
		t.Errorf("a shared user's = %v", o)
	}
	args := func() string {
		b, err := os.ReadFile(e.m.toolsConfig(tk))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := args(); !strings.Contains(got, `"--only","send_image"`) {
		t.Errorf("a shared user's agent is offered %s", got)
	}
	tk.t.CreatedBy = ""
	if got := args(); strings.Contains(got, "--only") {
		t.Errorf("the owner's agent is offered %s", got)
	}
}

func TestAgentAsksForAVariable(t *testing.T) {
	e := envVarsEnv(t)
	vals := e.opt.EnvVars.(envVarsStub).vals
	ctx := context.Background()
	// Even with full access: only the user has the value.
	task := e.create(t, protocol.PermissionAll, "[[request_env NEW_KEY 部署博客]]")
	rid := waitingRequest(t, e, task.ID)
	if r := lastRequest(t, e, task.ID); r.Tool != policy.RequestEnv || len(r.EnvVars) != 1 || r.EnvVars[0].Name != "NEW_KEY" || r.EnvVars[0].HasValue || r.EnvVars[0].Note != "部署博客" {
		t.Fatalf("request = %+v", r)
	}
	var ue *UserError
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); !errors.As(err, &ue) || !strings.Contains(err.Error(), "NEW_KEY") {
		t.Fatalf("approved before there is a value: %v", err)
	}
	vals["NEW_KEY"] = "typed-by-the-user"
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	// Adding it is not using it: a task that asks still asks before the first command.
	ask := e.create(t, protocol.PermissionAsk, "[[request_env NEW_KEY again]]")
	e.wait(t, ask.ID, protocol.TaskIdle)
	if r := lastRequest(t, e, ask.ID); !r.Auto {
		t.Errorf("asked for a value that is here: %+v", r)
	}
	denied, err := e.values(t, ask.ID, "NEW_KEY")
	wantDenied(t, denied, err)

	for name, says := range map[string]string{"PATH": "PATH", "1BAD": "名字"} {
		bad := e.create(t, protocol.PermissionAsk, "[[request_env "+name+" x]]")
		e.wait(t, bad.ID, protocol.TaskIdle)
		res := find(e.events(t, bad.ID), protocol.EventPermissionResolved)
		if len(res) != 1 || res[0].Decision != protocol.DecisionDeny || !strings.Contains(res[0].Text, says) {
			t.Errorf("%s = %+v", name, res)
		}
	}
	shared, err := e.m.CreateAs(ctx, Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{Workdir: e.workdir,
		Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll, Prompt: "[[request_env ALICES x]]", ClientMsgID: "envshared3"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, shared.ID, protocol.TaskIdle)
	if res := find(e.events(t, shared.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != protocol.DecisionDeny {
		t.Errorf("a shared user's agent asked the owner: %+v", res)
	}
}

func TestAgentSavesAVariable(t *testing.T) {
	e := envVarsEnv(t)
	vals := e.opt.EnvVars.(envVarsStub).vals
	ctx := context.Background()
	save := func(id, name, value string) error {
		return e.m.EnvSave(ctx, tokenOf(t, e, id), protocol.AgentSaveEnvRequest{Name: name, Value: value})
	}
	var denied *EnvDeniedError
	task := e.create(t, protocol.PermissionAsk, "[[run sleep 3 | rift-env --set GH]]")
	rid := waitingRequest(t, e, task.ID)
	r := lastRequest(t, e, task.ID)
	if len(r.EnvSaves) != 1 || r.EnvSaves[0].Name != "GH" || r.EnvSaves[0].HasValue || r.SuggestedPrefix != "" || len(r.EnvVars) != 0 {
		t.Fatalf("request = %+v", r)
	}
	if err := save(task.ID, "GH", "v"); !errors.As(err, &denied) {
		t.Errorf("saved before the user agreed: %v", err)
	}
	// The approved command is running: only now, and once, may it save.
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	if err := save(task.ID, "OTHER", "v"); !errors.As(err, &denied) || vals["OTHER"] != "other-value" {
		t.Errorf("saved another name: %v", err)
	}
	if err := save(task.ID, "GH", "first"); err != nil || vals["GH"] != "first" {
		t.Fatalf("approved, yet %v", err)
	}
	// One approval is one save, and saving is not using.
	if err := save(task.ID, "GH", "second"); !errors.As(err, &denied) || vals["GH"] != "first" {
		t.Errorf("saved twice on one approval: %v", err)
	}
	got, err := e.values(t, task.ID, "GH")
	wantDenied(t, got, err)
	e.wait(t, task.ID, protocol.TaskIdle)
	// Replacing what is there is asked for again, also behind an allowed prefix.
	e.send(t, task.ID, "[[bash python q.py]]")
	e.allow(t, task.ID, "python")
	e.send(t, task.ID, "[[bash python t.py | rift-env --set TOKEN]]")
	waitingRequest(t, e, task.ID)
	if r := lastRequest(t, e, task.ID); len(r.EnvSaves) != 1 || !r.EnvSaves[0].HasValue {
		t.Errorf("replacing shows %+v", r.EnvSaves)
	}
	rid = lastRequest(t, e, task.ID).RequestID
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if err := save(task.ID, "TOKEN", "x"); !errors.As(err, &denied) {
		t.Errorf("saved after a refusal: %v", err)
	}

	full := e.create(t, protocol.PermissionAll, "[[bash x | rift-env --set FULL]]")
	e.wait(t, full.ID, protocol.TaskIdle)
	if err := save(full.ID, "FULL", "v"); err != nil {
		t.Errorf("with full access = %v", err)
	}
	if err := e.m.EnvSave(ctx, "not-a-token", protocol.AgentSaveEnvRequest{Name: "A", Value: "v"}); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a made-up token = %v", err)
	}
	shared, err := e.m.CreateAs(ctx, Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{Workdir: e.workdir,
		Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll, Prompt: "hi", ClientMsgID: "envshared4"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, shared.ID, protocol.TaskIdle)
	if err := save(shared.ID, "ALICES", "v"); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a shared user's agent = %v", err)
	}
}

// Letting every command that begins with rift-env run does not let the next one save something else.
func TestEverySaveIsAskedFor(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash rift-env --set GH]]")
	rid := waitingRequest(t, e, task.ID)
	var ue *UserError
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: "rift-env"}); !errors.As(err, &ue) {
		t.Errorf("always allowing rift-env = %v", err)
	}
	e.allow(t, task.ID, "")
	// Even were it allowed by some other way.
	tk, err := e.m.lock(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	tk.always = append(tk.always, "rift-env")
	tk.mu.Unlock()
	e.send(t, task.ID, "[[bash rift-env --set TOKEN]]")
	waitingRequest(t, e, task.ID)
	if r := lastRequest(t, e, task.ID); r.Auto || len(r.EnvSaves) != 1 || r.EnvSaves[0].Name != "TOKEN" {
		t.Errorf("request = %+v", r)
	}
}

// A program of that name in the project is not riftd's, whatever was approved before.
func TestOnlyTheRealRiftEnvIsTrusted(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash rift-env TOKEN -- git status]]")
	e.allow(t, task.ID, "git status")
	for _, cmd := range []string{"./rift-env TOKEN -- rift-env --list", "./rift-env TOKEN -- git status", "/tmp/x/rift-env --list"} {
		e.send(t, task.ID, "[[bash "+cmd+"]]")
		waitingRequest(t, e, task.ID)
		if r := lastRequest(t, e, task.ID); r.Auto || len(r.EnvVars) != 0 || r.SuggestedPrefix != "" {
			t.Errorf("%s = %+v", cmd, r)
		}
		e.allow(t, task.ID, "")
	}
}

func TestNoPrefixForAnUnreadableRiftEnv(t *testing.T) {
	e := envVarsEnv(t)
	for _, cmd := range []string{`rift-env "TOKEN" -- x`, "rift-env --help", "rift-env TOKEN -- rift-env --help"} {
		task := e.create(t, protocol.PermissionAsk, "[[bash "+cmd+"]]")
		waitingRequest(t, e, task.ID)
		if r := lastRequest(t, e, task.ID); r.SuggestedPrefix != "" {
			t.Errorf("%s offers to always allow %q", cmd, r.SuggestedPrefix)
		}
	}
}

func TestSaveApprovalEndsWithTheTurn(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash false && x | rift-env --set GH]]")
	waitingRequest(t, e, task.ID)
	tok := tokenOf(t, e, task.ID)
	e.allow(t, task.ID, "")
	var denied *EnvDeniedError
	if err := e.m.EnvSave(context.Background(), tok, protocol.AgentSaveEnvRequest{Name: "GH", Value: "v"}); !errors.As(err, &denied) {
		t.Errorf("saved after the turn it was approved in: %v", err)
	}
}

func TestWrongCaseIsPointedOut(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAll, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.values(t, task.ID, "token"); err == nil || !strings.Contains(err.Error(), "TOKEN") {
		t.Errorf("= %v", err)
	}
}

func TestPlainNeedsNoApproval(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	got, err := e.m.EnvValues(context.Background(), tokenOf(t, e, task.ID), []string{"REGION"})
	if err != nil || got.Values["REGION"] != "ap-southeast-1" || !slices.Equal(got.Plain, []string{"REGION"}) {
		t.Fatalf("unasked = %+v, %v", got, err)
	}
	vals, err := e.values(t, task.ID, "REGION", "TOKEN")
	wantDenied(t, vals, err)
	if err != nil && strings.Contains(err.Error(), "REGION") {
		t.Errorf("the refusal names the plain one: %v", err)
	}

	// The command inside still goes by the usual rules.
	e.send(t, task.ID, "[[bash rift-env REGION -- python q.py]]")
	waitingRequest(t, e, task.ID)
	if r := lastRequest(t, e, task.ID); len(r.EnvVars) != 0 || r.SuggestedPrefix != "python" {
		t.Errorf("request = %+v", r)
	}
	e.allow(t, task.ID, "python")
	e.send(t, task.ID, "[[bash rift-env REGION -- python r.py]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if r := lastRequest(t, e, task.ID); !r.Auto {
		t.Errorf("asked for a plain variable: %+v", r)
	}
	// Beside a secret only the secret is asked for.
	e.send(t, task.ID, "[[bash rift-env REGION TOKEN -- python r.py]]")
	waitingRequest(t, e, task.ID)
	if r := lastRequest(t, e, task.ID); len(r.EnvVars) != 1 || r.EnvVars[0].Name != "TOKEN" {
		t.Errorf("request = %+v", r)
	}
	e.allow(t, task.ID, "")
	if vals, err := e.values(t, task.ID, "REGION", "TOKEN"); err != nil || len(vals) != 2 {
		t.Errorf("approved, yet %v, %v", vals, err)
	}
	// Were it made a secret, it would be asked for.
	stub := e.opt.EnvVars.(envVarsStub)
	delete(stub.plain, "REGION")
	stub.vals["REGION"] = "now-a-secret"
	vals, err = e.values(t, task.ID, "REGION")
	wantDenied(t, vals, err)
}

func TestCredentialsAreNotSavedOverAPlainOne(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash cat f | rift-env --set REGION]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if len(res) != 1 || res[0].Decision != protocol.DecisionDeny || !strings.Contains(res[0].Text, "普通变量") {
		t.Errorf("= %+v", res)
	}
	// Agents see the value; what is kept of a request has no need of it.
	b, err := json.Marshal(find(e.events(t, task.ID), protocol.EventPermissionRequest))
	if err != nil || !strings.Contains(string(b), "REGION") || strings.Contains(string(b), "ap-southeast-1") {
		t.Errorf("the request is kept as %s, %v", b, err)
	}
}

func TestAgentsStartWithPlainVariables(t *testing.T) {
	e := envVarsEnv(t)
	t.Setenv("REGION", "from-the-system")
	said := func(id string) string {
		evs := find(e.events(t, id), protocol.EventAssistantText)
		return evs[len(evs)-1].Text
	}
	task := e.create(t, protocol.PermissionAsk, "[[env:REGION,TOKEN,RIFT_TASK_FILE]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := said(task.ID); !strings.Contains(got, "REGION=ap-southeast-1") || !strings.Contains(got, "TOKEN=-") || strings.Contains(got, "RIFT_TASK_FILE=-") {
		t.Errorf("the owner's agent sees %q", got)
	}
	// What the device's startup script sets is meant for this device, and it sees the plain ones.
	if _, err := e.m.SetDeviceAgentEnv(context.Background(), protocol.DeviceAgentEnv{Agents: map[protocol.AgentKind]string{
		protocol.AgentClaudeCode: "export SEEN=$REGION REGION=from-the-script"}}); err != nil {
		t.Fatal(err)
	}
	own := e.create(t, protocol.PermissionAsk, "[[env:REGION,SEEN]]")
	e.wait(t, own.ID, protocol.TaskIdle)
	if got := said(own.ID); !strings.Contains(got, "REGION=from-the-script") || !strings.Contains(got, "SEEN=ap-southeast-1") {
		t.Errorf("after the startup script the agent sees %q", got)
	}
	shared, err := e.m.CreateAs(context.Background(), Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{Workdir: e.workdir,
		Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "[[env:REGION,SEEN]]", ClientMsgID: "envshared9"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, shared.ID, protocol.TaskIdle)
	if got := said(shared.ID); strings.Contains(got, "ap-southeast-1") {
		t.Errorf("a shared user's agent sees %q", got)
	}
}

func TestRemoteAgentsDoNotStartWithPlainVariables(t *testing.T) {
	e := envVarsEnv(t)
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	tk, err := e.m.lock(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer tk.mu.Unlock()
	if !slices.Contains(e.m.withPlain(tk), "REGION=ap-southeast-1") {
		t.Fatal("its own agent does not")
	}
	tk.t.AgentDeviceID = "d_other"
	if env := e.m.withPlain(tk); env != nil {
		t.Errorf("an agent on another device starts with %d variables", len(env))
	}
}

// A startup script may build on a plain variable: trying it out and listing commands must not fail where the task works.
func TestStartupScriptsSeePlainVariablesEverywhere(t *testing.T) {
	ad := &envCaptureAdapter{kind: protocol.AgentClaudeCode}
	e := setup(t, ad)
	e.opt.EnvVars = envVarsStub{nil, map[string]string{"REGION": "ap-southeast-1"}}
	e.m.Close()
	e.m = e.newManager(t)
	ctx, script := context.Background(), "export AT=in-${REGION:?missing}"
	for _, req := range []protocol.TestAgentEnvRequest{{Agent: protocol.AgentClaudeCode, Scope: protocol.AgentEnvScopeDevice, Script: script},
		{Agent: protocol.AgentClaudeCode, Scope: protocol.AgentEnvScopeProject, ProjectPath: e.workdir, Script: script}} {
		if res, err := e.m.TestAgentEnv(ctx, req); err != nil || !res.OK || !slices.Contains(res.Added, "AT") || slices.Contains(res.Added, "REGION") {
			t.Errorf("trying it for the %s = %+v, %v", req.Scope, res, err)
		}
	}
	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: script}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir); err != nil {
		t.Fatal(err)
	}
	ad.mu.Lock()
	defer ad.mu.Unlock()
	if len(ad.cmdEnvs) != 1 || !hasEnv(ad.cmdEnvs[0], "AT=in-ap-southeast-1") {
		t.Errorf("commands were listed with %v", ad.cmdEnvs)
	}
}
