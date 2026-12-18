package tasks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// fakeExtensions hands owner tasks one skill and shared users' tasks only the host hidden, and records who asked.
type fakeExtensions struct {
	mu     sync.Mutex
	owners []bool
	host   bool
	skill  string
	skip   []string
}

func (f *fakeExtensions) ForTask(_ context.Context, _ protocol.AgentKind, owner bool) (*agent.Extensions, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owners = append(f.owners, owner)
	if !owner {
		return &agent.Extensions{ClaudePlugins: []string{"p@m"}}, nil
	}
	return &agent.Extensions{HostAllowed: f.host, Skills: []agent.SkillDir{{Name: "feishu", Dir: f.skill}}, Skipped: f.skip}, nil
}

func (f *fakeExtensions) ReadRoots(x *agent.Extensions) []string {
	var out []string
	for _, s := range x.Skills {
		out = append(out, s.Dir)
	}
	return out
}

func skillDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "feishu")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: feishu\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOwnerTaskGetsLibraryAndSharedUserNothing(t *testing.T) {
	e, share, _ := sharedEnv(t)
	cc := &specAdapter{kind: protocol.AgentClaudeCode}
	ext := &fakeExtensions{skill: skillDir(t)}
	e.m.Close()
	e.opt.Adapters, e.opt.Extensions = []agent.Adapter{cc}, ext
	e.m = e.newManager(t)

	if _, err := e.createAs(Creator{}, e.workdir, protocol.PermissionAsk, "hi"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.createAs(Creator{UserID: "u_amy", Name: "Amy"}, share, protocol.PermissionAsk, "hi"); err != nil {
		t.Fatal(err)
	}
	specs := cc.specs()
	if len(specs) != 2 || specs[0].Extensions == nil || len(specs[0].Extensions.Skills) != 1 {
		t.Fatalf("owner spec %+v", specs)
	}
	if x := specs[1].Extensions; x == nil || len(x.Skills) != 0 || x.HostAllowed || len(x.ClaudePlugins) != 1 {
		t.Fatalf("shared user's spec %+v", x)
	}
	if len(ext.owners) != 2 || !ext.owners[0] || ext.owners[1] {
		t.Fatalf("asked as owner %v", ext.owners)
	}
}

func TestAgyHomeIsKeptForResume(t *testing.T) {
	e := setup(t)
	agy := &specAdapter{kind: protocol.AgentAntigravity}
	e.m.Close()
	e.opt.Adapters, e.opt.Extensions = []agent.Adapter{agy}, &fakeExtensions{skill: skillDir(t)}
	e.m = e.newManager(t)
	ctx := context.Background()
	task, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentAntigravity,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "agy1"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(e.opt.DataDir, "agents", "agy")
	if specs := agy.specs(); len(specs) != 1 || specs[0].AgentHome != want {
		t.Fatalf("first start %+v", specs)
	}
	if got, _ := e.st.Task(ctx, task.ID); got.AgentHome != want {
		t.Fatalf("stored agent home %q", got.AgentHome)
	}

	// Turning the switch on later must not move a conversation agy keeps in the isolated folder.
	e.m.Close()
	e.opt.Extensions = &fakeExtensions{skill: skillDir(t), host: true}
	e.m = e.newManager(t)
	e.send(t, task.ID, "again")
	specs := agy.specs()
	if last := specs[len(specs)-1]; !last.Resume || last.AgentHome != want {
		t.Fatalf("resume %+v", last)
	}

	other, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentAntigravity,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "agy2"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := e.st.Task(ctx, other.ID); got.AgentHome != want {
		t.Fatalf("new task with the host allowed got agent home %q", got.AgentHome)
	}
}

func TestSharedUsersAgyHomeIsTheirOwn(t *testing.T) {
	e, share, _ := sharedEnv(t)
	agy := &specAdapter{kind: protocol.AgentAntigravity}
	e.m.Close()
	e.opt.Adapters, e.opt.Extensions = []agent.Adapter{agy}, &fakeExtensions{skill: skillDir(t)}
	e.m = e.newManager(t)
	msgN++
	if _, err := e.m.CreateAs(context.Background(), Creator{UserID: "u_amy", Name: "Amy"}, protocol.CreateTaskRequest{Workdir: share,
		Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: fmt.Sprint("c", msgN)}); err != nil {
		t.Fatal(err)
	}
	specs := agy.specs()
	owner := filepath.Join(e.opt.DataDir, "agents", "agy")
	if len(specs) != 1 || specs[0].AgentHome == "" || specs[0].AgentHome == owner || !strings.HasPrefix(specs[0].AgentHome, owner) {
		t.Fatalf("shared user's agy home %q", specs[0].AgentHome)
	}
}

func TestSkippedExtensionsAreNoted(t *testing.T) {
	e := setup(t, &specAdapter{kind: protocol.AgentClaudeCode})
	e.m.Close()
	e.opt.Extensions = &fakeExtensions{skill: skillDir(t), skip: []string{"find-skills 读不到，本次没有加载：文件夹不见了"}}
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAsk, "hi")
	notes := find(e.events(t, task.ID), protocol.EventNotice)
	if len(notes) != 1 || !strings.Contains(notes[0].Text, "find-skills") {
		t.Fatalf("notices %+v", notes)
	}
}

func TestExtensionReadRoots(t *testing.T) {
	skill := skillDir(t)
	e := setup(t)
	e.m.Close()
	e.opt.Extensions = &fakeExtensions{skill: skill}
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAll, "[[read "+filepath.Join(skill, "SKILL.md")+"]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != protocol.DecisionAllow {
		t.Fatalf("read of an injected skill %+v", res)
	}

	e.m.mu.Lock()
	tk := e.m.tasks[task.ID]
	e.m.mu.Unlock()
	tk.mu.Lock()
	defer tk.mu.Unlock()
	for _, c := range []struct {
		tool, path string
		want       bool
	}{
		{"Read", filepath.Join(skill, "SKILL.md"), true},
		{"Grep", skill, true},
		{"Write", filepath.Join(skill, "SKILL.md"), false},
		{"Edit", filepath.Join(skill, "SKILL.md"), false},
		{"Read", filepath.Join(filepath.Dir(skill), "other.md"), false},
	} {
		if got := e.m.toolAllows(tk, c.tool, c.path); got != c.want {
			t.Errorf("%s %s: %v", c.tool, c.path, got)
		}
	}
}

// audienceAdapter records whether each commands probe was for a shared user.
type audienceAdapter struct {
	specAdapter
	shared []bool
}

func (a *audienceAdapter) Commands(ctx context.Context, _ string) ([]protocol.SlashCommand, error) {
	a.shared = append(a.shared, agent.SharedUser(ctx))
	return []protocol.SlashCommand{{Name: "x"}}, nil
}

func TestCommandsProbePerAudienceAndForgotten(t *testing.T) {
	e, share, _ := sharedEnv(t)
	ad := &audienceAdapter{specAdapter: specAdapter{kind: protocol.AgentClaudeCode}}
	e.m.Close()
	e.opt.Adapters = []agent.Adapter{ad}
	e.m = e.newManager(t)
	ctx := context.Background()
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	if err := os.MkdirAll(filepath.Join(share, "p"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(share, "p")
	if _, err := e.wd.Add(share); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := e.m.CommandsAs(ctx, amy, protocol.AgentClaudeCode, dir); err != nil {
			t.Fatal(err)
		}
	}
	if len(ad.shared) != 2 || ad.shared[0] || !ad.shared[1] {
		t.Fatalf("probes %v", ad.shared)
	}
	// Importing, switching off or the switch changes what Claude loads, so the menu must be read again.
	e.m.ForgetCommands()
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, dir); err != nil || len(ad.shared) != 3 {
		t.Fatalf("after forgetting: %v, probes %v", err, ad.shared)
	}
}
