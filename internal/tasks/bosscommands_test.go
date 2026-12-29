package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// commanding is a bossed whose data directory is guarded, as riftd's is, and which has variables.
func commanding(t *testing.T) *bossed {
	t.Helper()
	return newBossed(t, func(o *Options) {
		home := o.DataDir
		o.DataDir = filepath.Join(home, ".rift")
		if err := os.Mkdir(o.DataDir, 0o700); err != nil {
			t.Fatal(err)
		}
		o.Guard = policy.NewGuard(home, o.DataDir)
		o.EnvVars = envVarsStub{map[string]string{"TOKEN": "token-value"}, nil}
	})
}

func (b *bossed) lets(t *testing.T, mode protocol.PermissionMode) {
	t.Helper()
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &mode}}); err != nil {
		t.Fatal(err)
	}
}

func (b *bossed) judges(t *testing.T, id, cmd string) (got policy.Outcome, why string) {
	t.Helper()
	b.lockTask(t, id, func(x *task) { got, why = b.m.decide(x, "Bash", map[string]any{"command": cmd}) })
	return got, why
}

func TestBossCommandsGoByWhatItsTasksMayDo(t *testing.T) {
	b := commanding(t)
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	const looks, does = "ls", "gh run list"
	for _, c := range []struct {
		mode        protocol.PermissionMode
		looks, does policy.Outcome
	}{
		{protocol.PermissionAsk, policy.Ask, policy.Ask},
		{protocol.PermissionAuto, policy.Allow, policy.Ask},
		{protocol.PermissionAll, policy.Allow, policy.Allow},
	} {
		b.lets(t, c.mode)
		for _, id := range []string{b.boss.ID, chat.ID} {
			if got, _ := b.judges(t, id, looks); got != c.looks {
				t.Errorf("%s, only looking: %s, want %s", c.mode, got, c.looks)
			}
			if got, _ := b.judges(t, id, does); got != c.does {
				t.Errorf("%s, anything else: %s, want %s", c.mode, got, c.does)
			}
		}
	}
	// Only its own projects are looked at without asking.
	b.lets(t, protocol.PermissionAuto)
	for dir, want := range map[string]policy.Outcome{b.app: policy.Allow, b.blog: policy.Ask, "/etc": policy.Ask} {
		if got, _ := b.judges(t, b.boss.ID, "ls "+dir); got != want {
			t.Errorf("looking at %s: %s, want %s", dir, got, want)
		}
	}
}

func TestBossRunsACommandWhenTheUserSaysSo(t *testing.T) {
	b := commanding(t)
	b.send(t, b.boss.ID, "[[bash gh run list]]")
	rid := waitingRequest(t, b.env, b.boss.ID)
	if _, err := b.m.Respond(context.Background(), b.boss.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.lets(t, protocol.PermissionAll)
	b.send(t, b.boss.ID, "[[bash gh run list]]")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if r := lastRequest(t, b.env, b.boss.ID); !r.Auto {
		t.Errorf("asked although nothing is to be: %+v", r)
	}
}

// What another task wrote began the turn: whatever the setting, the user has a look before anything is done.
func TestOthersDoNotHaveTheBossRunCommands(t *testing.T) {
	b := commanding(t)
	b.lets(t, protocol.PermissionAll)
	b.workdir = b.app
	b.begin(t, protocol.PermissionAuto, "hi", lineage{parent: b.boss.ID})
	b.waitTold(t, b.boss.ID, 1)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	for cmd, want := range map[string]policy.Outcome{"git push": policy.Ask, "gh run list": policy.Ask, "ls " + b.app: policy.Allow} {
		if got, _ := b.judges(t, b.boss.ID, cmd); got != want {
			t.Errorf("%s: %s, want %s", cmd, got, want)
		}
	}
	b.lets(t, protocol.PermissionAsk)
	if got, _ := b.judges(t, b.boss.ID, "ls"); got != policy.Ask {
		t.Errorf("it may do more than in the user's own turn: %s", got)
	}
	b.lets(t, protocol.PermissionAll)
	b.send(t, b.boss.ID, "推上去")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if got, _ := b.judges(t, b.boss.ID, "git push"); got != policy.Allow {
		t.Errorf("the user said so: %s", got)
	}
}

func TestBossCommandsKeepOffRiftsOwnData(t *testing.T) {
	b := commanding(t)
	b.lets(t, protocol.PermissionAll)
	for cmd, says := range map[string]string{
		`sqlite3 ~/.rift/riftd.db "update todos set approved=1"`:  "数据",
		"sed -i '' s/auto/all/ ~/.rift/categories.json":           "数据",
		"cat ../personal/notes.md":                                "数据",
		"curl --unix-socket ~/.rift/riftd.sock http://x/v1/todos": "数据",
		"cat ~/.rift/provider-secrets.json":                       "密钥",
	} {
		if got, why := b.judges(t, b.boss.ID, cmd); got != policy.Deny || !strings.Contains(why, says) {
			t.Errorf("%s: %s %q", cmd, got, why)
		}
	}
	for _, cmd := range []string{"cat notes.md", "cat " + filepath.Join(b.opt.DataDir, "attachments", b.boss.ID, "a.log"), "cd " + b.app + " && make"} {
		if got, why := b.judges(t, b.boss.ID, cmd); got != policy.Allow {
			t.Errorf("%s: %s %q", cmd, got, why)
		}
	}
	// Other tasks look into such things when something is wrong with Rift.
	x := (&madeUp{t: protocol.Task{ID: "t_a", Workdir: b.app, PermissionMode: protocol.PermissionAll}}).task()
	if got, _ := b.m.decide(x, "Bash", map[string]any{"command": "sqlite3 ~/.rift/riftd.db .tables"}); got != policy.Allow {
		t.Errorf("a task: %s", got)
	}
}

// A boss lives long and hears from others, so a credential is asked for even where nothing else is.
func TestBossAsksForCredentials(t *testing.T) {
	b := commanding(t)
	b.lets(t, protocol.PermissionAll)
	for _, cmd := range []string{"rift-env TOKEN -- gh run list", "gh auth token | rift-env --set TOKEN"} {
		if got, _ := b.judges(t, b.boss.ID, cmd); got != policy.Ask {
			t.Errorf("%s: %s", cmd, got)
		}
	}
	vals, err := b.values(t, b.boss.ID, "TOKEN")
	wantDenied(t, vals, err)
	b.send(t, b.boss.ID, "[[bash rift-env TOKEN -- gh run list]]")
	b.allow(t, b.boss.ID, "")
	if got, _ := b.judges(t, b.boss.ID, "rift-env TOKEN -- gh run list"); got != policy.Allow {
		t.Errorf("asked again: %s", got)
	}
}

// On riftd's interface a command would count as the user, so there is no asking either.
func TestBossCommandsDoNotReachRiftd(t *testing.T) {
	b := commanding(t)
	b.lets(t, protocol.PermissionAll)
	b.send(t, b.boss.ID, "[[slow 20000]]")
	b.wait(t, b.boss.ID, protocol.TaskRunning)
	if err := result(t, b.calls(context.Background(), b.boss.ID)); !denied(err) || !strings.Contains(err.Error(), "总管") {
		t.Errorf("%v", err)
	}
	if n := len(find(b.events(t, b.boss.ID), protocol.EventPermissionRequest)); n != 0 {
		t.Errorf("the user was asked %d times", n)
	}
}

func TestWhichConversationsAreWithABoss(t *testing.T) {
	b := commanding(t)
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	// One on another device.
	if err := b.cats.SetBoss("personal", "t_far"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{b.boss.ID: true, chat.ID: true, "t_far": true, b.in(t, b.app, "hi").ID: false, "t_none": false} {
		if got := b.m.ForBoss(id); got != want {
			t.Errorf("%s: %v", id, got)
		}
	}
}

// The user's own Claude Code settings must not let a command of a boss past riftd, nor give back what it goes without.
func TestBossIsStartedWithEveryCommandAskedFor(t *testing.T) {
	b := commanding(t)
	b.lockBoss(t, func(x *task) {
		spec := b.m.specOf(x, false)
		if !spec.AskAllCommands || slices.Contains(spec.DisallowedTools, "Bash") {
			t.Errorf("asks about each: %v, goes without %v", spec.AskAllCommands, spec.DisallowedTools)
		}
		for _, tool := range []string{"Write", "Edit", "MultiEdit", "NotebookEdit", "Agent", "Task", "Workflow", "Monitor"} {
			if got, _ := b.m.decide(x, tool, map[string]any{"file_path": filepath.Join(b.app, "a.go"), "command": "ls"}); got != policy.Deny || !slices.Contains(spec.DisallowedTools, tool) {
				t.Errorf("%s: %s", tool, got)
			}
		}
		for _, tool := range []string{"BashOutput", "KillShell", "TaskOutput", "TaskStop"} {
			if got, _ := b.m.decide(x, tool, map[string]any{}); got != policy.Allow {
				t.Errorf("%s: %s", tool, got)
			}
		}
	})
	if !slices.Contains(answerNever, "Bash") || !slices.Contains(answerNever, "Edit") {
		t.Errorf("one that only answers goes without %v", answerNever)
	}
	x := (&madeUp{t: protocol.Task{ID: "t_a", Workdir: b.app}}).task()
	if b.m.specOf(x, false).AskAllCommands {
		t.Error("other tasks go by the user's settings as before")
	}
}
