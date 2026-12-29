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
		o.AgentTools = &AgentTools{Command: "/opt/rift/riftd", Socket: "/s/riftd.sock"}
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

// A credential is asked for once in each conversation with a boss, even where nothing else is.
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

// What any task's command has to ask for, a boss's has to as well, whatever the mode.
func TestBossCommandsAreHeldToWhatTasksAre(t *testing.T) {
	b := commanding(t)
	b.lets(t, protocol.PermissionAll)
	if got, why := b.judges(t, b.boss.ID, "cat ~/.rift/provider-secrets.json"); got != policy.Deny || !strings.Contains(why, "密钥") {
		t.Errorf("a file with keys: %s %q", got, why)
	}
	if err := os.WriteFile(filepath.Join(b.opt.DataDir, "provider-secrets.json"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Its own folder is in riftd's.
	for cmd, want := range map[string]policy.Outcome{"cat ../../provider-secrets.json": policy.Deny, `find ../.. -type f -exec cat {} +`: policy.Deny, "cat notes.md": policy.Allow, `find . -type f -exec cat {} +`: policy.Allow} {
		if got, _ := b.judges(t, b.boss.ID, cmd); got != want {
			t.Errorf("%s: %s, want %s", cmd, got, want)
		}
	}
	b.lockBoss(t, func(x *task) {
		for path, want := range map[string]policy.Outcome{"": policy.Allow, b.opt.DataDir: policy.Deny} {
			if got, _ := b.m.decide(x, "Grep", map[string]any{"pattern": "x", "path": path}); got != want {
				t.Errorf("a search in %q: %s, want %s", path, got, want)
			}
		}
	})
	b.send(t, b.boss.ID, "[[slow 20000]]")
	b.wait(t, b.boss.ID, protocol.TaskRunning)
	c := b.calls(context.Background(), b.boss.ID)
	req := b.apiRequest(t, b.boss.ID, 1)
	if _, err := b.m.Respond(context.Background(), b.boss.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}); err != nil {
		t.Fatal(err)
	}
	if err := result(t, c); !denied(err) {
		t.Errorf("riftd's interface: %v", err)
	}
}

func TestWhatABossGoesWithout(t *testing.T) {
	b := commanding(t)
	b.lets(t, protocol.PermissionAll)
	b.lockBoss(t, func(x *task) {
		never := b.m.specOf(x, false).DisallowedTools
		if slices.Contains(never, "Bash") {
			t.Errorf("goes without %v", never)
		}
		for _, tool := range []string{"Write", "Edit", "MultiEdit", "NotebookEdit", "Agent", "Task", "Workflow", "Monitor"} {
			if got, _ := b.m.decide(x, tool, map[string]any{"file_path": filepath.Join(b.app, "a.go"), "command": "ls"}); got != policy.Deny || !slices.Contains(never, tool) {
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
}
