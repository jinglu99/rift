package integration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"rift/internal/protocol"
)

// riftd stops, or is killed, while it cleans what the user picked: every folder is there as a whole or gone with a record
// of it, and what had not had its turn stays until they say so again (decision 0289).
func TestStoppedInTheMiddleOfCleaning(t *testing.T) {
	for _, c := range []struct {
		name  string
		after time.Duration
		end   func(r *riftd)
	}{
		{"killed at once", 0, (*riftd).kill},
		{"killed", 60 * time.Millisecond, (*riftd).kill},
		{"killed later", 250 * time.Millisecond, (*riftd).kill},
		{"stopped at once", 0, (*riftd).stop},
		{"stopped", 60 * time.Millisecond, (*riftd).stop},
		{"stopped later", 250 * time.Millisecond, (*riftd).stop},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRiftd(t)
			dir := r.addProject()
			run := func(at string, args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", at, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
			}
			run(dir, "init", "-q", "-b", "main")
			if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("node_modules/\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			run(dir, "add", "-A")
			run(dir, "commit", "-qm", "first")
			var projects []protocol.Project
			r.do("GET", "/v1/projects", nil, &projects)
			if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
				t.Fatalf("put it into work: %d", code)
			}
			var boss protocol.Task
			if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
				t.Fatalf("start the boss: %d", code)
			}
			const n = 5
			var all []protocol.Task
			var req protocol.CleanRequest
			for i := range n {
				branch := fmt.Sprintf("work/%d", i)
				r.say(boss.ID, `[[rift start_task {"text":"do-`+branch+`","project":"proj","title":"`+branch+`","branch":"`+branch+`"}]]`)
				r.answered(boss.ID, 2*(i+1))
				var now []protocol.Task
				r.do("GET", "/v1/tasks", nil, &now)
				k := slices.IndexFunc(now, func(x protocol.Task) bool { return x.Branch == branch })
				if k < 0 {
					t.Fatalf("%s was not begun", branch)
				}
				x := r.wait(now[k].ID, protocol.TaskIdle)
				for f := range 1500 {
					p := filepath.Join(x.Workdir, "node_modules", fmt.Sprintf("p%d", f/10), fmt.Sprintf("f%d.js", f))
					if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte(branch), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				all, req.Tasks = append(all, x), append(req.Tasks, protocol.CleanPick{TaskID: x.ID})
			}
			req.Background = true
			var begun protocol.CleanResponse
			if code := r.do("POST", "/v1/categories/work/cleanup", req, &begun); code != 200 || begun.Job == nil || len(begun.Job.Items) != n {
				t.Fatalf("clean: %d %+v", code, begun)
			}
			time.Sleep(c.after)
			c.end(r)
			r.start()

			job := func() protocol.CleanJob {
				t.Helper()
				var got protocol.CleanJobReply
				if code := r.do("GET", "/v1/categories/work/cleanup?job=1", nil, &got); code != 200 || got.Job == nil {
					t.Fatalf("the job: %d", code)
				}
				return *got.Job
			}
			list := func() (l protocol.CleanList) {
				t.Helper()
				if code := r.do("GET", "/v1/categories/work/cleanup", nil, &l); code != 200 {
					t.Fatalf("the list: %d", code)
				}
				return l
			}
			first := job()
			if first.ID != begun.Job.ID || first.Ended == "" || len(first.Items) != n {
				t.Fatalf("%+v", first)
			}
			// Nothing goes on that had not begun.
			time.Sleep(time.Second)
			cleaned := 0
			for i, it := range job().Items {
				x := all[i]
				if it.TaskID != x.ID || it.State != first.Items[i].State {
					t.Errorf("%+v, right after the start %+v", it, first.Items[i])
				}
				var now protocol.Task
				r.do("GET", "/v1/tasks/"+x.ID, nil, &now)
				record := slices.ContainsFunc(list().Records, func(c protocol.CleanRecord) bool { return c.TaskID == x.ID })
				switch it.State {
				case protocol.CleanCleaned:
					cleaned++
					eventually(t, "its files are gone", func() bool { _, err := os.Stat(x.Workdir); return os.IsNotExist(err) })
					if !now.Archived || !record {
						t.Errorf("%s is said to be cleaned: archived %v, a record %v", x.Branch, now.Archived, record)
					}
				case protocol.CleanLeft, protocol.CleanUntouched:
					if it.Why == "" || now.Archived || record {
						t.Errorf("%+v: archived %v, a record %v", it, now.Archived, record)
					}
					for f := range 1500 {
						p := filepath.Join(x.Workdir, "node_modules", fmt.Sprintf("p%d", f/10), fmt.Sprintf("f%d.js", f))
						if b, err := os.ReadFile(p); err != nil || string(b) != x.Branch {
							t.Fatalf("%s is not as it was: %q %v", p, b, err)
						}
					}
					run(x.Workdir, "status")
				default:
					t.Errorf("%+v", it)
				}
			}
			t.Logf("%s: %d of %d cleaned, the job %s", c.name, cleaned, n, first.Ended)
			eventually(t, "nothing is left on the side", func() bool {
				aside, _ := filepath.Glob(filepath.Join(filepath.Dir(all[0].Workdir), ".cleaning-*"))
				return len(aside) == 0
			})
			if recs := list().Records; cleaned > 0 {
				if code := r.do("POST", "/v1/categories/work/cleanup/"+recs[0].ID+"/restore", struct{}{}, nil); code != 200 {
					t.Errorf("bring one back: %d", code)
				}
			}
		})
	}
}
