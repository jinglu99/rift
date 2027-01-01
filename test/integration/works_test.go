package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

var workIn = regexp.MustCompile(`w_[0-9a-f]{12}`)

// gitStop is a git that, once armed, kills riftd at its nth command: before it does anything, or after it did it.
const gitStop = `#!/bin/sh
if [ -f "$HOME/armed" ]; then
	n=$(($(cat "$HOME/count" 2>/dev/null || echo 0)+1))
	echo $n > "$HOME/count"
	if [ "$n" = "$(cat "$HOME/armed")" ]; then
		[ -f "$HOME/after" ] && "$RIFT_REAL_GIT" "$@"
		kill -9 $PPID
		exit 1
	fi
fi
exec "$RIFT_REAL_GIT" "$@"
`

// workRepo is a project of the boss in a repository with something committed.
func (r *riftd) workRepo(name string) string {
	r.t.Helper()
	dir := r.kept(name, "https://code.example.com/acme/"+name+".git", true)
	r.commit(dir, "first.txt")
	return dir
}

func (r *riftd) commit(dir, name string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.git(dir, "add", "-A")
	r.git(dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", name)
}

func (r *riftd) git(dir string, args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// folder is a project of the boss that is no repository.
func (r *riftd) folder(name string) string {
	r.t.Helper()
	dir := filepath.Join(r.home(), name)
	if err := os.MkdirAll(filepath.Join(dir, "in"), 0o700); err != nil {
		r.t.Fatal(err)
	}
	for _, f := range []string{"one.txt", "in/two.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(f), 0o600); err != nil {
			r.t.Fatal(err)
		}
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: dir}, nil); code != 200 {
		r.t.Fatalf("add %s = %d", name, code)
	}
	var ps []protocol.Project
	r.do("GET", "/v1/projects", nil, &ps)
	dir = ps[slices.IndexFunc(ps, func(p protocol.Project) bool { return filepath.Base(p.Path) == name })].Path
	var cs []protocol.Category
	r.do("GET", "/v1/categories", nil, &cs)
	c := cs[slices.IndexFunc(cs, func(c protocol.Category) bool { return c.ID == "work" })]
	all := append(c.Projects, dir)
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &all}, nil); code != 200 {
		r.t.Fatalf("give %s to the boss = %d", name, code)
	}
	return dir
}

func (r *riftd) works() []protocol.Work {
	r.t.Helper()
	var list protocol.WorkList
	if code := r.do("GET", "/v1/works?archived=1", nil, &list); code != 200 || list.Broken != "" {
		r.t.Fatalf("works = %d %s", code, list.Broken)
	}
	return list.Works
}

func (r *riftd) work(id string) protocol.Work {
	r.t.Helper()
	var w protocol.Work
	if code := r.do("GET", "/v1/works/"+id, nil, &w); code != 200 {
		r.t.Fatalf("work %s = %d", id, code)
	}
	return w
}

// tool has the boss use one of its tools and returns what that answered.
func (r *riftd) tool(boss, tool, input string) string {
	r.t.Helper()
	n := 0
	for _, ev := range r.events(boss) {
		if ev.Type == protocol.EventTurnDone {
			n++
		}
	}
	r.say(boss, "[[rift "+tool+" "+input+"]]")
	evs := r.answered(boss, n+1)
	// A result may have woken it since: what counts is what it said right after that.
	at := 0
	for i, ev := range evs {
		if ev.Type == protocol.EventUserMessage && len(ev.From) == 0 {
			at = i
		}
	}
	for _, ev := range evs[at:] {
		if ev.Type == protocol.EventAssistantText {
			return ev.Text
		}
	}
	r.t.Fatalf("%s was not answered", tool)
	return ""
}

// mayBeCut is say for a riftd that may be killed before it answers.
func (r *riftd) mayBeCut(id, text string) {
	r.t.Helper()
	b, err := json.Marshal(protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint(time.Now().UnixNano())})
	if err != nil {
		r.t.Fatal(err)
	}
	if resp, err := r.client.Post("http://riftd/v1/tasks/"+id+"/messages", "application/json", bytes.NewReader(b)); err == nil {
		resp.Body.Close()
	}
}

func (r *riftd) bossOf() string {
	r.t.Helper()
	var b protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &b); code != 200 {
		r.t.Fatalf("start the boss = %d", code)
	}
	return b.ID
}

// contents is every file below dir with what it holds and when it was last written.
func contents(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		out = append(out, fmt.Sprintf("%s %s %s", p, fi.ModTime(), b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

// newStopped is a riftd whose git can kill it, with two repositories and a folder that is only looked at.
func newStopped(t *testing.T) (r *riftd, app, api, design string) {
	t.Helper()
	r = prepareRiftd(t, buildRiftd(t, ""), nil)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.home(), "stop")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(gitStop), 0o700); err != nil {
		t.Fatal(err)
	}
	r.env[0] = strings.Replace(r.env[0], "PATH=", "PATH="+dir+":", 1)
	r.env = append(r.env, "RIFT_REAL_GIT="+git)
	r.start()
	return r, r.workRepo("app"), r.workRepo("api"), r.folder("design")
}

// arm has riftd killed at its nth git command from now on; odd ones are not carried out first, even ones are.
func (r *riftd) arm(n int) {
	r.t.Helper()
	_ = os.Remove(filepath.Join(r.home(), "count"))
	_ = os.Remove(filepath.Join(r.home(), "after"))
	if n%2 == 0 {
		if err := os.WriteFile(filepath.Join(r.home(), "after"), nil, 0o600); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.home(), "armed"), []byte(fmt.Sprint((n+1)/2)), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// disarm starts riftd again if it was killed, and says whether it was.
func (r *riftd) disarm(within time.Duration, over func() bool) (killed bool) {
	r.t.Helper()
	gone := make(chan struct{})
	go func() { _, _ = r.cmd.Process.Wait(); close(gone) }()
	armed := filepath.Join(r.home(), "armed")
	for end := time.Now().Add(within); !killed; {
		select {
		case <-gone:
			killed = true
			continue
		case <-time.After(30 * time.Millisecond):
		}
		if over() || time.Now().After(end) {
			if err := os.Remove(armed); err != nil {
				r.t.Fatal(err)
			}
			// It also looks over when it was killed just then.
			select {
			case <-gone:
				killed = true
			case <-time.After(300 * time.Millisecond):
				return false
			}
		}
	}
	_ = os.Remove(armed)
	r.cmd = nil
	r.start()
	return true
}

// Wherever riftd is killed while it makes a work, it is there as a whole afterwards or not at all.
func TestAWorkIsWholeOrGoneWhereverRiftdIsKilled(t *testing.T) {
	r, app, api, design := newStopped(t)
	boss := r.bossOf()
	before := contents(t, design)
	killed, whole := 0, 0
	for n := 1; ; n++ {
		if n > 200 {
			t.Fatal("it is never made")
		}
		was := len(r.works())
		var tasks []protocol.Task
		r.do("GET", "/v1/tasks", nil, &tasks)
		r.arm(n)
		r.mayBeCut(boss, `[[rift make_work {"title":"yearly","projects":[{"project":"app","how":"copy"},{"project":"design","how":"look"},{"project":"api","how":"copy"}]}]]`)
		stopped := r.disarm(20*time.Second, func() bool {
			b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "works.json"))
			return err == nil && strings.Count(string(b), `"id": "w_`) > was && !strings.Contains(string(b), `"making": true`)
		})
		if !stopped {
			r.wait(boss, protocol.TaskIdle)
			whole++
			break
		}
		killed++
		eventually(t, fmt.Sprintf("what was begun at %d is settled", n), func() bool {
			b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "works.json"))
			return err != nil || !strings.Contains(string(b), `"making": true`)
		})
		now := r.works()
		if len(now) > was {
			whole++
		}
		roots, branches := 0, 0
		if ents, err := os.ReadDir(filepath.Join(r.home(), "Rift", "worktrees", "works")); err == nil {
			roots = len(ents)
		}
		for _, dir := range []string{app, api} {
			branches += strings.Count(r.git(dir, "branch", "--list", "work/*"), "work/")
			if got := strings.Count(r.git(dir, "worktree", "list", "--porcelain"), "worktree "); got != 1+len(now) {
				t.Errorf("killed at %d: %s has %d worktrees, and there are %d works", n, filepath.Base(dir), got, len(now))
			}
		}
		if roots != len(now) || branches != 2*len(now) {
			t.Errorf("killed at %d: %d folders and %d branches for %d works", n, roots, branches, len(now))
		}
		var after []protocol.Task
		r.do("GET", "/v1/tasks", nil, &after)
		if len(after)-len(tasks) != len(now)-was {
			t.Errorf("killed at %d: %d conversations for %d works", n, len(after)-len(tasks), len(now)-was)
		}
		if contents(t, design) != before {
			t.Fatalf("killed at %d: what a link leads to changed", n)
		}
		if t.Failed() {
			t.FailNow()
		}
		// It was cut off in the middle as well; the fake takes a command only when nothing comes before it.
		r.tool(boss, "list_tasks", "{}")
	}
	if killed < 10 || whole == 0 {
		t.Errorf("killed %d times, made %d times", killed, whole)
	}
}

// Wherever riftd is killed while it archives one, nothing that is not in a project goes, and in the end it is archived.
func TestArchivingLosesNothingWhereverRiftdIsKilled(t *testing.T) {
	r, app, api, design := newStopped(t)
	boss := r.bossOf()
	before := contents(t, design)
	killed := 0
	for n := 1; ; n++ {
		if n > 200 {
			t.Fatal("it is never archived")
		}
		out := r.tool(boss, "make_work", `{"title":"yearly","projects":[{"project":"app","how":"copy"},{"project":"design","how":"look"},{"project":"api","how":"copy"}]}`)
		id := workIn.FindString(out)
		if id == "" {
			t.Fatal(out)
		}
		w := r.work(id)
		mine, theirs := w.Places[0], w.Places[2]
		// One is merged, in the other something is not even committed.
		r.commit(mine.Dir, fmt.Sprintf("merged-%d.txt", n))
		r.git(app, "merge", "-q", "--ff-only", mine.Branch)
		r.commit(theirs.Dir, "order.txt")
		if err := os.WriteFile(filepath.Join(theirs.Dir, "draft.txt"), []byte("draft"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.arm(n)
		done := make(chan struct{})
		go func() {
			defer close(done)
			resp, err := r.client.Post("http://riftd/v1/works/"+id+"/archive", "application/json", strings.NewReader(fmt.Sprintf(`{"version":%d,"confirm":true}`, w.Version)))
			if err == nil {
				resp.Body.Close()
			}
		}()
		stopped := r.disarm(20*time.Second, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		<-done
		if stopped {
			killed++
			eventually(t, fmt.Sprintf("what was begun at %d is settled", n), func() bool {
				b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "works.json"))
				return err == nil && !strings.Contains(string(b), `"closing"`)
			})
		}
		if b, err := os.ReadFile(filepath.Join(theirs.Dir, "draft.txt")); err != nil || string(b) != "draft" {
			t.Fatalf("killed at %d: what was not merged is gone: %v", n, err)
		}
		if contents(t, design) != before {
			t.Fatalf("killed at %d: what a link leads to changed", n)
		}
		now := r.work(id)
		_, gone := os.Stat(mine.Dir)
		switch {
		case now.ArchivedAt == "" && gone != nil:
			t.Fatalf("killed at %d: a folder is gone although it is not archived", n)
		case now.ArchivedAt != "" && gone == nil:
			t.Fatalf("killed at %d: archived, but what is merged is still there", n)
		case now.ArchivedAt != "" && (len(now.Left) != 1 || now.Left[0].Dir != theirs.Dir):
			t.Fatalf("killed at %d: %+v", n, now.Left)
		case now.ArchivedAt == "":
			// It had not been decided on yet.
			var ans protocol.ArchiveWorkResponse
			if code := r.do("POST", "/v1/works/"+id+"/archive", protocol.ArchiveWorkRequest{Version: now.Version, Confirm: true}, &ans); code != 200 || ans.Work.ArchivedAt == "" {
				t.Fatalf("killed at %d: archive it then = %d %+v", n, code, ans)
			}
		}
		if ents, _ := os.ReadDir(w.Root); len(ents) != 1 {
			t.Fatalf("killed at %d: left in its folder: %v", n, ents)
		}
		if r.git(app, "branch", "--list", mine.Branch) != "" || r.git(api, "branch", "--list", theirs.Branch) == "" {
			t.Fatalf("killed at %d: the wrong branch is gone", n)
		}
		if !stopped {
			break
		}
	}
	if killed < 10 {
		t.Errorf("killed only %d times", killed)
	}
}

// The boss is on desk, all the projects on box: box keeps the work and minds who changes what, desk has the conversation.
func TestAWorkOnAnotherDeviceThanItsBoss(t *testing.T) {
	a := newEnvAccount(t)
	app, api := a.box.workRepo("app"), a.box.workRepo("api")
	boss := a.desk.bossOf()
	eventually(t, "desk knows what box has, and box the boss", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return strings.Contains(a.desk.tool(boss, "list_devices", "{}"), "app") && slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.BossTaskID == boss })
	})
	out := a.desk.tool(boss, "make_work", `{"title":"会员能买年付","goal":"能买一年","projects":[{"project":"app","how":"copy"},{"project":"api","how":"copy"}]}`)
	id := workIn.FindString(out)
	if id == "" || !strings.Contains(out, "已建好") {
		t.Fatal(out)
	}
	w := a.box.work(id)
	if w.Places[0].Project != app || w.Places[1].Project != api || w.Talk.DeviceID != a.id[a.desk] || len(a.desk.works()) != 0 {
		t.Fatalf("%+v", w)
	}
	var talk protocol.Task
	if code := a.desk.do("GET", "/v1/tasks/"+w.Talk.TaskID, nil, &talk); code != 200 || talk.Work == nil || talk.Work.ID != id || talk.Work.DeviceID != a.id[a.box] || !talk.Work.Talk {
		t.Fatalf("its conversation = %d %+v", code, talk.Work)
	}
	start := func(change, text string) protocol.Task {
		t.Helper()
		said := a.desk.tool(boss, "start_in_work", fmt.Sprintf(`{"work":%q,"change":%q,"title":%q,"text":%q}`, id, change, text, text))
		var x protocol.Task
		for _, y := range a.box.work(id).Tasks {
			if y.Title == text {
				a.box.do("GET", "/v1/tasks/"+y.TaskID, nil, &x)
			}
		}
		if x.ID == "" {
			t.Fatal(said)
		}
		return x
	}
	one, two := start("app", "[[slow 3000]]"), start("app", "第二件")
	if one.Workdir != w.Places[0].Dir || one.ParentTaskID != talk.ID || one.ParentDeviceID != a.id[a.desk] {
		t.Errorf("%+v", one)
	}
	if two.WaitsFor == nil || two.WaitsFor.TaskID != one.ID || two.Status != protocol.TaskIdle {
		t.Errorf("the second does not wait: %s %+v", two.Status, two.WaitsFor)
	}
	// What comes of both is told in the conversation of the work, and nothing of it is taken for a failure.
	eventually(t, "both are told of", func() bool {
		said := fmt.Sprint(a.desk.events(talk.ID))
		return strings.Contains(said, one.ID) && strings.Contains(said, two.ID)
	})
	if said := fmt.Sprint(a.desk.events(boss)); strings.Contains(said, string(protocol.MessageFailed)) {
		t.Errorf("the boss was told of a failure: %s", said)
	}
	// What the work's conversation was told is put before its next message, where the fake agent looks for no orders.
	n := 0
	for _, ev := range a.desk.events(boss) {
		if ev.Type == protocol.EventTurnDone {
			n++
		}
	}
	a.desk.say(boss, "知道了")
	a.desk.answered(boss, n+1)
	if text := a.desk.tool(boss, "read_task", `{"task_id":"`+id+`"}`); !strings.Contains(text, "第二件") || !strings.Contains(text, "能买一年") {
		t.Error(text)
	}
	if said := a.desk.tool(boss, "change_work", `{"work":"`+id+`","decided":["一次付清"]}`); !strings.Contains(said, "记下了") {
		t.Error(said)
	}
	if got := a.box.work(id).Record.Decided; len(got) != 1 || !strings.Contains(got[0].Said, "一次付清") {
		t.Errorf("%+v", got)
	}
	// The user gets to it through desk.
	var ans protocol.ArchiveWorkResponse
	path := "/v1/devices/" + a.id[a.box] + "/v1/works/" + id
	if code := a.desk.do("POST", path+"/archive", protocol.ArchiveWorkRequest{Version: a.box.work(id).Version}, &ans); code != 200 || len(ans.Fates) != 2 {
		t.Errorf("what would become of it = %d %+v", code, ans)
	}
	if code := a.desk.do("PATCH", path, protocol.ChangeWorkRequest{Version: 999}, nil); code/100 != 4 {
		t.Errorf("changed as it was not looked at = %d", code)
	}
	// Archived there, its conversation here is as well.
	eventually(t, "it is archived", func() bool {
		var ans protocol.ArchiveWorkResponse
		return a.desk.do("POST", path+"/archive", protocol.ArchiveWorkRequest{Version: a.box.work(id).Version, Confirm: true}, &ans) == 200 && ans.Work.ArchivedAt != ""
	})
	for end := time.Now().Add(40 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if a.desk.do("GET", "/v1/tasks/"+talk.ID, nil, &talk); talk.Archived {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the conversation of a work that is archived is still open")
		}
	}
}

// An agent's commands get nowhere near what is the user's to say of a work, whatever was approved.
func TestAgentsCannotEndOrArchiveAWork(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	for _, c := range [][2]string{{"GET", "/v1/works"}, {"POST", "/v1/works/w_0123456789ab/end"}, {"POST", "/v1/works/w_0123456789ab/archive"}, {"PATCH", "/v1/works/w_0123456789ab"}, {"POST", "/v1/tasks/t_1/let-others"}} {
		task := r.runs(dir, r.curl(c[0], c[1], `{"version":1,"confirm":true}`))
		r.wait(task.ID, protocol.TaskIdle)
		if said := fmt.Sprint(r.events(task.ID)); !strings.Contains(said, "这个操作只能由用户自己来做") {
			t.Errorf("%v: %s", c, said)
		}
	}
}
