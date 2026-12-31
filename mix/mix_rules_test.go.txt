//go:build realtime

package integration

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// rulesGroup makes a project group with two real repositories and what a user may have at its top.
func rulesGroup(t *testing.T, r *riftd) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(r.home())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "team")
	for _, n := range []string{"api", "web"} {
		repo := filepath.Join(dir, n)
		for _, args := range [][]string{{"init", "-q", "-b", "main", repo},
			{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "begin"}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
	}
	for name, text := range rulesFiles() {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: dir}, nil); code != 200 {
		t.Fatalf("add the group = %d", code)
	}
	return dir
}

func rulesFiles() map[string]string {
	return map[string]string{"AGENTS.md": "用户的规范", "CLAUDE.md": "@AGENTS.md\n", "notes.md": "笔记", ".claude/settings.json": "{}"}
}

// rulesKept fails unless all the user has at the top of the group is as it was, but for AGENTS.md, which holds agents.
func rulesKept(t *testing.T, dir, agents, when string) {
	t.Helper()
	for name, text := range rulesFiles() {
		if name == "AGENTS.md" {
			text = agents
		}
		fi, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !fi.Mode().IsRegular() {
			t.Errorf("%s: %s: %v", when, name, err)
			continue
		}
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != text {
			t.Errorf("%s: %s holds %q", when, name, b)
		}
	}
	for _, n := range []string{"api", "web"} {
		if out, err := exec.Command("git", "-C", filepath.Join(dir, n), "log", "--oneline", "main").CombinedOutput(); err != nil {
			t.Errorf("%s: %s: %v %s", when, n, err, out)
		}
	}
}

// rulesTask begins a task with worktrees of the group on r, through device via unless that is empty.
func rulesTask(t *testing.T, r *riftd, via, dir, branch string) (x protocol.Task) {
	t.Helper()
	code, body := r.doRaw("POST", via+"/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hello " + branch, ClientMsgID: "ru-" + branch, Worktree: &protocol.NewWorktree{Branch: branch}}, &x)
	if code != 200 {
		t.Fatalf("begin %s = %d %s", branch, code, body)
	}
	within(t, 40*time.Second, branch+" is through", func() bool {
		var y protocol.Task
		r.do("GET", via+"/v1/tasks/"+x.ID, nil, &y)
		if y.Status == protocol.TaskIdle {
			x = y
		}
		return y.Status == protocol.TaskIdle
	})
	if x.Workdir == dir || len(x.WorktreeRepos) != 2 {
		t.Fatalf("%s works in %s with %+v", branch, x.Workdir, x.WorktreeRepos)
	}
	return x
}

// rulesLinks are the names of the links in a task's folder; each has to lead to the group's own.
func rulesLinks(t *testing.T, x protocol.Task, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(x.Workdir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if to, err := os.Readlink(filepath.Join(x.Workdir, e.Name())); err == nil {
			if to != filepath.Join(dir, e.Name()) {
				t.Errorf("%s leads to %s", e.Name(), to)
			}
			out = append(out, e.Name())
		}
	}
	return strings.Join(out, " ")
}

const (
	rulesAll     = ".claude AGENTS.md CLAUDE.md notes.md"
	rulesWithout = ".claude AGENTS.md notes.md"
)

// rulesExtras is what r would count as the user's own in the folder of x.
func rulesExtras(t *testing.T, r *riftd, x protocol.Task) []string {
	t.Helper()
	var st protocol.WorktreeStatus
	if code := r.do("GET", "/v1/tasks/"+x.ID+"/worktree-status", nil, &st); code != 200 || !st.Exists || st.Blocker != "" {
		t.Fatalf("status of %s = %d %+v", x.Branch, code, st)
	}
	if st.HasChanges != (len(st.ExtraFiles) > 0) {
		t.Errorf("status of %s: %+v", x.Branch, st)
	}
	return st.ExtraFiles
}

func rulesDrop(t *testing.T, r *riftd, x protocol.Task) (gone bool) {
	t.Helper()
	if code, body := r.doRaw("DELETE", "/v1/tasks/"+x.ID+"?delete_worktree=1&keep_dirty=1", nil, nil); code != 200 {
		t.Fatalf("delete %s = %d %s", x.Branch, code, body)
	}
	_, err := os.Lstat(x.Workdir)
	return os.IsNotExist(err)
}

// TestMixRulesFolders: the folders of a project group's tasks go from an earlier version to today's and back, with and
// without the link to a CLAUDE.md that only names AGENTS.md (decision 0283). Whichever version cleans up knows them for
// its own, keeps what an agent left there, and never touches the group's own files.
func TestMixRulesFolders(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		t.Run(old, func(t *testing.T) {
			t.Parallel()
			r := prepareRiftd(t, mixBuild(t, old), nil)
			buf := &lockedBuffer{}
			r.stderr = buf
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("its log:\n%s", buf.String())
				}
			})
			r.start()
			swap := func(ver string) {
				t.Helper()
				r.kill()
				r.bin = mixBin(t, ver, "riftd")
				r.start()
			}
			dir := rulesGroup(t, r)
			a, a2 := rulesTask(t, r, "", dir, "old-a"), rulesTask(t, r, "", dir, "old-b")
			for _, x := range []protocol.Task{a, a2} {
				if got := rulesLinks(t, x, dir); got != rulesAll {
					t.Fatalf("made by %s: %s", old, got)
				}
			}

			swap(today)
			var rules protocol.ProjectRules
			if code := r.do("GET", "/v1/project-rules?path="+url.QueryEscape(dir), nil, &rules); code != 200 || rules.ClaudeUses != protocol.UseOnly {
				t.Fatalf("the rules = %d %+v", code, rules)
			}
			if code, body := r.doRaw("PUT", "/v1/project-rules", protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "新的规范", Version: rules.Agents.Version}, &rules); code != 200 {
				t.Fatalf("save them = %d %s", code, body)
			}
			// The link of the earlier task leads to what was just saved.
			if b, err := os.ReadFile(filepath.Join(a.Workdir, "AGENTS.md")); err != nil || string(b) != "新的规范" {
				t.Errorf("the earlier task reads %q %v", b, err)
			}
			if got := rulesExtras(t, r, a); len(got) > 0 {
				t.Errorf("today's takes %v of an earlier folder for the user's", got)
			}
			b, c := rulesTask(t, r, "", dir, "new-a"), rulesTask(t, r, "", dir, "new-b")
			for _, x := range []protocol.Task{b, c} {
				if got := rulesLinks(t, x, dir); got != rulesWithout {
					t.Fatalf("made by today's: %s", got)
				}
				if got := rulesExtras(t, r, x); len(got) > 0 {
					t.Errorf("today's takes %v of its own folder for the user's", got)
				}
			}
			// With no link in the way an agent may leave a file of that name.
			own := filepath.Join(c.Workdir, "CLAUDE.md")
			if err := os.WriteFile(own, []byte("任务自己写的"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := rulesExtras(t, r, c); !slices.Equal(got, []string{"CLAUDE.md"}) {
				t.Errorf("today's sees %v left in the folder", got)
			}
			if !rulesDrop(t, r, a) {
				t.Error("today's left the earlier folder")
			}
			rulesKept(t, dir, "新的规范", "after today's cleaned up")

			if old == "v0.1.6" {
				// Its data cannot be opened by it any more; the user puts back a copy made before.
				if rulesDrop(t, r, c) {
					t.Error("what the task wrote is gone")
				}
				if !rulesDrop(t, r, a2) || !rulesDrop(t, r, b) {
					t.Error("a folder was left")
				}
				rulesKept(t, dir, "新的规范", "in the end")
				return
			}
			swap(old)
			for _, x := range []protocol.Task{a2, b} {
				if got := rulesExtras(t, r, x); len(got) > 0 {
					t.Errorf("%s takes %v in %s for the user's", old, got, x.Branch)
				}
			}
			if got := rulesExtras(t, r, c); !slices.Equal(got, []string{"CLAUDE.md"}) {
				t.Errorf("%s sees %v left in the folder", old, got)
			}
			// The task goes on in the folder it has.
			r.say(b.ID, "[[history]]")
			r.says(b.ID, "it goes on", "历史", "hello new-a")
			r.wait(b.ID, protocol.TaskIdle)
			if !rulesDrop(t, r, b) {
				t.Errorf("%s left today's folder", old)
			}
			if rulesDrop(t, r, c) {
				t.Errorf("%s took away what the task wrote", old)
			} else if text, _ := os.ReadFile(own); string(text) != "任务自己写的" {
				t.Errorf("%s left %q", old, text)
			}
			d := rulesTask(t, r, "", dir, "back-a")
			if got := rulesLinks(t, d, dir); got != rulesAll {
				t.Errorf("back on %s: %s", old, got)
			}
			rulesKept(t, dir, "新的规范", "after "+old+" cleaned up")

			swap(today)
			for _, x := range []protocol.Task{a2, d} {
				if got := rulesExtras(t, r, x); len(got) > 0 {
					t.Errorf("forward again it takes %v in %s for the user's", got, x.Branch)
				}
				if !rulesDrop(t, r, x) {
					t.Errorf("forward again it left %s", x.Branch)
				}
			}
			rulesKept(t, dir, "新的规范", "in the end")
		})
	}
}

// TestMixRulesAcross: the rules of a project group on a device of another version cannot be reached, which breaks nothing:
// they stay as they are, the other says so in words, and tasks in the group are begun and deleted from here as ever.
func TestMixRulesAcross(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		for _, c := range [][2]string{{today, old}, {old, today}} {
			t.Run(old+"_from_"+c[0], func(t *testing.T) {
				t.Parallel()
				a := mixTwo(t, serverNow, c[0], c[1])
				dir := rulesGroup(t, a.box)
				via := "/v1/devices/" + a.id[a.box]
				at := via + "/v1/project-rules"
				code, body := a.desk.doRaw("GET", at+"?path="+url.QueryEscape(dir), nil, nil)
				t.Logf("NOTE read from the other device = %d %s", code, body)
				if code < 400 || strings.Contains(body, "用户的规范") {
					t.Errorf("read = %d %s", code, body)
				}
				code, body = a.desk.doRaw("PUT", at, protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "别处写的", Clear: true}, nil)
				t.Logf("NOTE written from the other device = %d %s", code, body)
				if code < 400 {
					t.Errorf("write = %d %s", code, body)
				}
				var list []protocol.Device
				a.desk.do("GET", "/v1/devices", nil, &list)
				if d, ok := device(list, a.id[a.box]); !ok || !d.Online || (c[0] == today && d.Info.EditsRules) {
					t.Errorf("the other device: %v %+v", ok, d.Info)
				}
				x := rulesTask(t, a.desk, via, dir, "far")
				want := rulesAll
				if c[1] == today {
					want = rulesWithout
				}
				if got := rulesLinks(t, x, dir); got != want {
					t.Errorf("a task begun from there has %s", got)
				}
				var st protocol.WorktreeStatus
				if code := a.desk.do("GET", via+"/v1/tasks/"+x.ID+"/worktree-status", nil, &st); code != 200 || st.HasChanges || len(st.ExtraFiles) > 0 {
					t.Errorf("status from there = %d %+v", code, st)
				}
				if code, body := a.desk.doRaw("DELETE", via+"/v1/tasks/"+x.ID+"?delete_worktree=1&keep_dirty=1", nil, nil); code != 200 {
					t.Errorf("delete from there = %d %s", code, body)
				}
				if _, err := os.Lstat(x.Workdir); !os.IsNotExist(err) {
					t.Errorf("its folder: %v", err)
				}
				rulesKept(t, dir, "用户的规范", "in the end")
			})
		}
	}
}
