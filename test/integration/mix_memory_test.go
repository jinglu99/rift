//go:build realtime

package integration

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixMemories: what the user picked by hand goes on beside an earlier Rift, nothing new goes to one, both updated a
// project's memories are where it is, and going back to the earlier one works.
func TestMixMemories(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8"} {
		t.Run(old, func(t *testing.T) {
			t.Parallel()
			a := mixTwo(t, old, old, old)
			const second, only = "repo:code.example.com/acme/second#", "repo:code.example.com/acme/only-there#"
			for _, r := range []*riftd{a.desk, a.box} {
				r.kept("second", "https://code.example.com/acme/second.git", false)
			}
			a.box.kept("only-there", "https://code.example.com/acme/only-there.git", false)
			a.desk.note(appScope, "one")
			a.desk.note(second, "alone")
			a.shareMemory(a.desk, a.desk, a.box)
			eventually(t, "picked by hand", func() bool { return a.remembers(a.box) == "one" })

			// 0.1.6 does not open the riftd.db of any later release; only that file is put back, not what this is about.
			kept := map[*riftd]string{}
			become := func(r *riftd, ver string) {
				t.Helper()
				r.stop()
				db := filepath.Join(r.home(), ".rift", "riftd.db")
				if ver == today && kept[r] == "" {
					kept[r] = t.TempDir()
					for _, x := range []string{"", "-wal", "-shm"} {
						if b, err := os.ReadFile(db + x); err == nil {
							_ = os.WriteFile(filepath.Join(kept[r], "db"+x), b, 0o600)
						}
					}
				} else if ver == "v0.1.6" {
					for _, x := range []string{"", "-wal", "-shm"} {
						_ = os.Remove(db + x)
						if b, err := os.ReadFile(filepath.Join(kept[r], "db"+x)); err == nil {
							_ = os.WriteFile(db+x, b, 0o600)
						}
					}
				}
				r.bin = mixBin(t, ver, "riftd")
				r.start()
				a.sees(a.desk, a.box)
				a.sees(a.box, a.desk)
			}
			for _, first := range []*riftd{a.desk, a.box} {
				other := map[*riftd]*riftd{a.desk: a.box, a.box: a.desk}[first]
				if first == a.box {
					become(a.desk, old)
					become(a.box, old)
				}
				n := map[*riftd]string{a.desk: "d", a.box: "b"}[first]
				become(first, today)
				first.note(appScope, n+"-new-side")
				other.note(appScope, n+"-old-side")
				eventually(t, "what was picked goes on, both ways", func() bool {
					x, y := a.remembers(a.desk), a.remembers(a.box)
					return x == y && strings.Contains(x, n+"-new-side") && strings.Contains(x, n+"-old-side")
				})
				first.note(second, n+"-not-for-old")
				if first == a.desk {
					var plan protocol.MemoryPlan
					eventually(t, "it shows the earlier one as such", func() bool {
						plan = protocol.MemoryPlan{}
						a.desk.do("GET", "/v1/memory-plan", nil, &plan)
						i := slices.IndexFunc(plan.Projects, func(p protocol.MemoryPlanProject) bool { return p.Scope == second })
						return i >= 0 && !plan.Begun && slices.ContainsFunc(plan.Projects[i].Devices, func(d protocol.MemoryPlanDevice) bool { return d.DeviceID == a.id[a.box] && d.Why == protocol.MemoryOld })
					})
				}
				time.Sleep(2 * time.Second)
				if first == a.desk && a.knows(a.box, second) != "" {
					t.Errorf("an earlier Rift got what nobody picked for it: %s", a.knows(a.box, second))
				}
				if first == a.desk && a.why(a.desk, a.box, second) != "old" {
					t.Errorf("shown as %q", a.why(a.desk, a.box, second))
				}
				become(other, today)
				if first == a.desk {
					first.note(appScope, "before-the-word")
					eventually(t, "updated too, what was picked goes on", func() bool { return strings.Contains(a.remembers(other), "before-the-word") })
					// Neither starting again nor a boss that comes and goes begins it.
					var ps []protocol.Project
					a.desk.do("GET", "/v1/projects", nil, &ps)
					at := ps[slices.IndexFunc(ps, func(p protocol.Project) bool { return p.Repo == "code.example.com/acme/second" })].Path
					for _, list := range [][]string{{at}, {}} {
						if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &list}, nil); code != 200 {
							t.Fatalf("give the project = %d", code)
						}
						time.Sleep(700 * time.Millisecond)
					}
					become(a.box, today)
					become(a.desk, today)
					time.Sleep(time.Second)
					if got := a.knows(a.box, second); got != "" {
						t.Errorf("something began by itself: %q", got)
					}
					a.begin(a.box)
				}
				eventually(t, "both updated they share what both have", func() bool {
					x := a.knows(a.desk, second)
					return x == a.knows(a.box, second) && strings.Contains(x, "alone") && strings.Contains(x, n+"-not-for-old")
				})
				first.note(appScope, n+"-after")
				eventually(t, "and what was picked before", func() bool { return strings.Contains(a.remembers(other), n+"-after") })
			}
			a.box.note(only, "stays")
			time.Sleep(time.Second)
			if a.knows(a.desk, only) != "" {
				t.Error("it went to a device without the project")
			}

			// Back to the earlier one, first one of them, then both: it starts, has everything, and goes on.
			all := a.remembers(a.desk)
			become(a.desk, old)
			if got := a.remembers(a.desk); got != all {
				t.Errorf("back on %s desk has %q, not %q", old, got, all)
			}
			a.desk.note(appScope, "back-on-old")
			eventually(t, "it goes on with one of today", func() bool { return strings.Contains(a.remembers(a.box), "back-on-old") })
			become(a.box, old)
			a.box.note(appScope, "both-back")
			eventually(t, "both back go on", func() bool { return strings.Contains(a.remembers(a.desk), "both-back") })
			become(a.desk, today)
			become(a.box, today)
			a.box.note(second, "again")
			eventually(t, "and forward again", func() bool { return strings.Contains(a.knows(a.desk, second), "again") })
			if x, y := a.remembers(a.desk), a.remembers(a.box); x != y {
				t.Errorf("they differ in the end: %q and %q", x, y)
			}
		})
	}
}

// TestMixLooking: a boss of today says of an earlier Rift that it cannot look there, and an earlier boss is none the worse.
func TestMixLooking(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8"} {
		for _, bossOn := range []string{today, old} {
			t.Run(old+"_boss_on_"+bossOn, func(t *testing.T) {
				t.Parallel()
				a := mixTwo(t, serverNow, bossOn, map[string]string{today: old, old: today}[bossOn])
				var boss protocol.Task
				if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
					t.Fatalf("start the boss = %d", code)
				}
				a.box.kept("webshop", "https://code.example.com/acme/webshop.git", true)
				a.box.note("repo:code.example.com/acme/webshop#", "look-at-the-logs")
				if bossOn == today {
					a.begin(a.desk)
				}
				time.Sleep(time.Second)
				a.desk.say(boss.ID, `[[rift search_memory {"query":"logs"}]]`)
				said := lastOf(a.desk.answered(boss.ID, 1), protocol.EventAssistantText).Text
				t.Logf("NOTE %s", said)
				if strings.Contains(said, "look-at-the-logs") || bossOn == today && !strings.Contains(said, "旧版") {
					t.Errorf("it says %s", said)
				}
			})
		}
	}
}
