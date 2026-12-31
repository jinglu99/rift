//go:build realtime

package integration

import (
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (a *mixPair) putWork(r *riftd, ch protocol.CategoryChange) (int, string) {
	return r.doRaw("PUT", "/v1/categories/work", ch, nil)
}

// TestMixLimit: a boss of today is held to some models beside a device of an earlier version. That one is left out by a
// rule it keeps itself, and takes part again once it was updated in place.
func TestMixLimit(t *testing.T) {
	const login = protocol.ModelSource("login:claude-code")
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		t.Run(old, func(t *testing.T) {
			a := mixTwo(t, serverNow, today, old)
			desk, box := a.id[a.desk], a.id[a.box]
			repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
			all := protocol.PermissionAll
			if code, body := a.putWork(a.desk, protocol.CategoryChange{Repos: &[]string{repo}, Ways: &protocol.WaysChange{WorkerMode: &all}}); code != 200 {
				t.Fatalf("set up = %d %s", code, body)
			}
			var pine protocol.ProviderView
			key := "sk-mix-only"
			if code := a.desk.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "青松", BaseURL: "https://gw.example.invalid",
				Models: []protocol.ModelInfo{{ID: "pine-3", Name: "青松 3"}}, APIKey: key}, &pine); code != 200 {
				t.Fatalf("a provider = %d", code)
			}
			var boss protocol.Task
			if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
				t.Fatalf("start the boss = %d", code)
			}
			eventually(t, "box knows the boss", func() bool { return mixWork(a.box).BossTaskID == boss.ID && len(mixWork(a.box).Matched) == 1 })

			limit := &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: login}}}
			if code, body := a.putWork(a.desk, protocol.CategoryChange{Models: limit}); code/100 != 4 || !strings.Contains(body, "太旧") {
				t.Fatalf("a limit with an old device in = %d %s", code, body)
			}
			// On the old one nothing says that it does not know of it.
			if code, body := a.putWork(a.desk, protocol.CategoryChange{Models: limit, Devices: &[]string{desk}}); code != 200 {
				t.Fatalf("a limit with it left out = %d %s", code, body)
			}
			eventually(t, "box is told to keep out", func() bool { return slices.Equal(mixWork(a.box).Devices, []string{desk}) })

			onBox := func() (out []protocol.Task) {
				var list []protocol.Task
				a.box.do("GET", "/v1/tasks", nil, &list)
				for _, x := range list {
					if x.ParentTaskID == boss.ID {
						out = append(out, x)
					}
				}
				return out
			}
			turns := 0
			give := func(more string) string {
				a.desk.say(boss.ID, `[[rift start_task {"text":"一件事","project":"proj","device":"box","off_board":true`+more+`}]]`)
				turns++
				return lastOf(a.desk.answered(boss.ID, turns), protocol.EventAssistantText).Text
			}
			out := give("")
			t.Logf("NOTE work for the old one: %s", out)
			if len(onBox()) != 0 {
				t.Fatal("work got to it")
			}
			// It keeps out by itself, too, also of what the user begins there in a project of that boss.
			if code, body := a.box.doRaw("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: a.proj[a.box], Agent: protocol.AgentClaudeCode,
				PermissionMode: protocol.PermissionAuto, Prompt: "x", ClientMsgID: "own-1"}, nil); code/100 != 4 {
				t.Errorf("a task in that project on it = %d %s", code, body)
			}
			// What the old one changes and passes on does not take the limit along.
			hands := 3
			if code, body := a.putWork(a.box, protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: &hands}}); code != 200 {
				t.Fatalf("a change on the old one = %d %s", code, body)
			}
			eventually(t, "desk hears of that", func() bool { return mixWork(a.desk).Ways.Hands == 3 })
			if m := mixWork(a.desk).Models; m == nil || !m.On || len(m.Sources) != 1 {
				t.Fatalf("the limit on desk is now %+v", m)
			}
			if out := give(`,"model":"青松 3"`); !strings.Contains(out, "青松不在小北的名单里") {
				t.Errorf("a model outside: %s", out)
			}
			if code, body := a.putWork(a.desk, protocol.CategoryChange{Devices: &[]string{desk, box}}); code/100 != 4 {
				t.Errorf("the old one let in again = %d %s", code, body)
			}

			a.box.kill()
			a.box.bin = mixBin(t, today, "riftd")
			a.box.start()
			within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
			within(t, 75*time.Second, "it may take part again", func() bool {
				code, _ := a.putWork(a.desk, protocol.CategoryChange{Devices: &[]string{desk, box}})
				return code == 200
			})
			eventually(t, "box has the limit", func() bool {
				c := mixWork(a.box)
				return c.Models != nil && c.Models.On && len(c.Models.Sources) == 1 && len(c.Devices) == 2
			})
			if out := give(`,"model":"青松 3"`); !strings.Contains(out, "青松不在小北的名单里") || len(onBox()) != 0 {
				t.Errorf("a model outside, after the update: %s", out)
			}
			give("")
			within(t, 30*time.Second, "box does the work", func() bool { return len(onBox()) == 1 })
			if x := onBox()[0]; x.ProviderID != "" || !slices.Equal(x.KeptBy, []string{"work"}) {
				t.Errorf("box does %+v", x)
			}
		})
	}
}

// TestMixLimitOldHome: a boss that lives on an earlier version cannot be held to models at all.
func TestMixLimitOldHome(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		t.Run(old, func(t *testing.T) {
			a := mixTwo(t, serverNow, old, today)
			var boss protocol.Task
			if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
				t.Fatalf("start the boss = %d", code)
			}
			eventually(t, "box knows the boss", func() bool { return mixWork(a.box).BossTaskID == boss.ID })
			limit := &protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: "login:claude-code"}}}
			for _, ch := range []protocol.CategoryChange{{Models: limit}, {Models: limit, Devices: &[]string{a.id[a.box]}}} {
				if code, body := a.putWork(a.box, ch); code/100 != 4 {
					t.Errorf("a limit = %d %s", code, body)
				}
			}
			if m := mixWork(a.box).Models; m == nil || m.On {
				t.Errorf("the limit is %+v", m)
			}
		})
	}
}
