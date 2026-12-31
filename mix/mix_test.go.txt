//go:build realtime

package integration

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"rift/internal/protocol"
	"rift/internal/relay/relaytest"
)

// Temporary: Rift of today beside earlier ones. MIX_DIR holds <version>/riftd and <version>/rift-server.

// MIX_TODAY is new (this branch), or next: the same with the protocol raised to 5, as a later release may do.
var today = cmp.Or(os.Getenv("MIX_TODAY"), "new")

// The server that is in use today; 0.1.8 changed nothing in it.
const serverNow = "v0.1.7"

var mixed = []string{"v0.1.5", "v0.1.6", "v0.1.7", "v0.1.8", "dev"}

// quotes: what the user said goes with a report since decision 0257, which dev has and no release yet.
func quotes(ver string) bool { return ver == today || ver == "dev" }

func mixBin(t *testing.T, ver, name string) string {
	dir := os.Getenv("MIX_DIR")
	if dir == "" {
		t.Skip("MIX_DIR is not set")
	}
	return filepath.Join(dir, ver, name)
}

func mixBuild(t *testing.T, ver string) riftdBuild {
	bin := mixBin(t, ver, "riftd")
	fakes, err := filepath.Abs("../fake-agents")
	if err != nil {
		t.Fatal(err)
	}
	return riftdBuild{bin: bin, fakes: filepath.Dir(mixBin(t, "fakes", "claude")), shellFakes: fakes}
}

// tellsAtOnce: since 0.1.7 a boss hears at once that a task is through with its turn while something still runs.
func tellsAtOnce(ver string) bool { return ver == "v0.1.7" || ver == "v0.1.8" || ver == "dev" }

func hasBosses(ver string) bool { return ver != "v0.1.4" && ver != "v0.1.5" }

func mixServer(t *testing.T, ver string) string {
	t.Helper()
	for range 5 {
		if base := mixServe(t, ver); base != "" {
			return base
		}
	}
	t.Fatalf("server %s finds no port", ver)
	return ""
}

// mixServe is empty when somebody else took the port meanwhile: whoever answers there then is not this server, and two
// pairs of devices on one server know each other's bosses.
func mixServe(t *testing.T, ver string) string {
	t.Helper()
	bin, data := mixBin(t, ver, "rift-server"), t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	base := "http://" + addr
	initCmd := exec.Command(bin, "init", "--admin", adminLogin, "--data-dir", data, "--public-url", base)
	initCmd.Stdin = strings.NewReader(adminPassword + "\n" + adminPassword + "\n")
	initCmd.Env = append(os.Environ(), testIters)
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("init %s: %v\n%s", ver, err, out)
	}
	cmd := exec.Command(bin, "serve", "--addr", addr, "--data-dir", data, "--public-url", base)
	cmd.Env = append(os.Environ(), testIters)
	log := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(gone)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-gone
	})
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		select {
		case <-gone:
			t.Logf("NOTE server %s ended at once, another port: %s", ver, log.String())
			return ""
		default:
		}
		if strings.Contains(log.String(), "listening on") {
			if resp, err := http.Get(base + "/healthz"); err == nil {
				resp.Body.Close()
				// It says so before it has the port.
				select {
				case <-gone:
					continue
				case <-time.After(100 * time.Millisecond):
				}
				if resp.StatusCode == 200 {
					return base
				}
			}
		}
	}
	t.Fatalf("server %s does not answer: %s", ver, log.String())
	return ""
}

func within(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(d); !ok(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
	}
}

type mixPair struct {
	*envAccount
	proj map[*riftd]string
}

// mixTwo has desk of one version and box of another on a server of a third see each other.
func mixTwo(t *testing.T, server, desk, box string) *mixPair {
	t.Helper()
	a, _, _ := mixOn(t, server, desk, box, "--trust-refresh=200ms")
	return a
}

// mixOn is mixTwo with the network path of each.
func mixOn(t *testing.T, server, desk, box string, extra ...string) (pair *mixPair, deskPath, boxPath *relaytest.Path) {
	t.Helper()
	base := mixServer(t, server)
	addr := strings.TrimPrefix(base, "http://")
	deskPath, boxPath = relaytest.New(t, addr), relaytest.New(t, addr)
	a := &envAccount{t: t, id: map[*riftd]string{}, base: base}
	start := func(name, ver, url string) *riftd {
		r := prepareRiftd(t, mixBuild(t, ver), append([]string{"--name", name}, extra...))
		buf := &lockedBuffer{}
		r.stderr = buf
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("log of %s (%s):\n%s", name, ver, buf.String())
			}
		})
		r.start()
		login(t, r, url)
		var info protocol.Info
		r.do("GET", "/v1/info", nil, &info)
		a.id[r] = info.DeviceID
		return r
	}
	a.desk, a.box = start("desk", desk, deskPath.URL), start("box", box, boxPath.URL)
	within(t, 75*time.Second, "they see each other", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
	for r, o := range map[*riftd]*riftd{a.desk: a.box, a.box: a.desk} {
		var list []protocol.Device
		r.do("GET", "/v1/devices", nil, &list)
		if d, _ := device(list, a.id[o]); d.Error != "" || d.Path != protocol.PathServerRelay {
			t.Errorf("sees the other with %q over %q", d.Error, d.Path)
		}
	}
	return &mixPair{a, map[*riftd]string{a.desk: a.project(a.desk).proj, a.box: a.project(a.box).proj}}, deskPath, boxPath
}

func (a *envAccount) there(r, o *riftd) bool {
	var list []protocol.Device
	r.do("GET", "/v1/devices", nil, &list)
	d, ok := device(list, a.id[o])
	return ok && d.Online
}

// works has from start a task on to, approve a command, write once more and read what it said.
func (a *mixPair) works(t *testing.T, from, to *riftd) {
	t.Helper()
	via := "/v1/devices/" + a.id[to]
	var task protocol.Task
	if code := from.do("POST", via+"/v1/tasks", protocol.CreateTaskRequest{Workdir: a.proj[to], Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[bash go test ./...]]", ClientMsgID: fmt.Sprint("m1-", time.Now().UnixNano())}, &task); code != 200 {
		t.Fatalf("create over there = %d", code)
	}
	to.wait(task.ID, protocol.TaskWaiting)
	var evs []protocol.Event
	if code := from.do("GET", via+"/v1/tasks/"+task.ID+"/events", nil, &evs); code != 200 {
		t.Fatalf("events = %d", code)
	}
	rid := lastOf(evs, protocol.EventPermissionRequest).RequestID
	if code := from.do("POST", via+"/v1/tasks/"+task.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("approve = %d", code)
	}
	to.wait(task.ID, protocol.TaskIdle)
	if code := from.do("POST", via+"/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "再说一句", ClientMsgID: fmt.Sprint("m2-", time.Now().UnixNano())}, nil); code/100 != 2 {
		t.Fatalf("write = %d", code)
	}
	to.answered(task.ID, 2)
	if code := from.do("GET", via+"/v1/tasks/"+task.ID+"/events", nil, &evs); code != 200 || !strings.Contains(lastOf(evs, protocol.EventAssistantText).Text, "再说一句") {
		t.Errorf("read the answer = %d %+v", code, lastOf(evs, protocol.EventAssistantText))
	}
	// What only the new one knows is left out by the old one, not refused.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if code := from.do("PUT", via+"/v1/tasks/"+task.ID+"/seen", map[string]string{"seen_at": now, "read_to": now}, nil); code != 200 {
		t.Logf("NOTE seen with read_to = %d", code)
	}
}

func TestMixTwoDevices(t *testing.T) {
	for _, old := range mixed {
		servers := []string{today, old, serverNow}
		slices.Sort(servers)
		for _, server := range slices.Compact(servers) {
			t.Run(today+"_and_"+old+"_server_"+server, func(t *testing.T) {
				a := mixTwo(t, server, today, old)
				var info protocol.Info
				a.desk.do("GET", "/v1/info", nil, &info)
				if want := map[string]int{"new": 4, "next": 5}[today]; info.Protocol != 4 || info.ProtocolLatest != want {
					t.Fatalf("%s speaks %d to %d", today, info.Protocol, info.ProtocolLatest)
				}
				a.works(t, a.desk, a.box)
				a.works(t, a.box, a.desk)
				a.box.kill()
				eventually(t, "it is seen to go", func() bool {
					var list []protocol.Device
					a.desk.do("GET", "/v1/devices", nil, &list)
					d, ok := device(list, a.id[a.box])
					return ok && !d.Online
				})
				a.box.start()
				a.sees(a.desk, a.box)
			})
		}
	}
}

func mixWork(r *riftd) (c protocol.Category) {
	var cs []protocol.Category
	r.do("GET", "/v1/categories", nil, &cs)
	if i := slices.IndexFunc(cs, func(c protocol.Category) bool { return c.ID == "work" }); i >= 0 {
		c = cs[i]
	}
	return c
}

func mixTold(r *riftd, boss, child string) (out []protocol.Event) {
	for _, ev := range r.events(boss) {
		if ev.Type == protocol.EventUserMessage && len(ev.From) > 0 && ev.From[0].TaskID == child {
			out = append(out, ev)
		}
	}
	return out
}

// askedIn is what was written down in the boss's conversation of what the user said that led to child.
func askedIn(r *riftd, boss, child string) (out []protocol.AskedFor) {
	for _, ev := range r.events(boss) {
		if ev.Type != protocol.EventAsked {
			continue
		}
		for _, f := range ev.Asked {
			if f.TaskID == child {
				out = append(out, f)
			}
		}
	}
	return out
}

// saidFor: the last report of child carries the words of the user when the boss is of today, and nothing when it is
// not; the other device, whatever it is, reads the same conversation, and the task over there gets to see none of it.
func saidFor(t *testing.T, a *mixPair, boss, child string, wanted bool, words string) {
	t.Helper()
	report := lastOf(mixTold(a.desk, boss, child), protocol.EventUserMessage)
	if !wanted {
		if len(report.Asked) != 0 || len(askedIn(a.desk, boss, child)) != 0 {
			t.Errorf("an earlier boss quotes %+v", report.Asked)
		}
	} else if len(report.Asked) != 1 || report.Asked[0].TaskID != child || len(report.Asked[0].Words) != 1 || !strings.Contains(report.Asked[0].Words[0].Text, words) {
		t.Errorf("the report quotes %+v, want %q", report.Asked, words)
	} else {
		w := report.Asked[0].Words[0]
		if i := slices.IndexFunc(a.desk.events(boss), func(e protocol.Event) bool { return e.Seq == w.Seq }); i < 0 || a.desk.events(boss)[i].Type != protocol.EventUserMessage {
			t.Errorf("the quote leads to %d, which is no message", w.Seq)
		}
	}
	var there []protocol.Event
	if code := a.box.do("GET", "/v1/devices/"+a.id[a.desk]+"/v1/tasks/"+boss+"/events", nil, &there); code != 200 || len(there) == 0 {
		t.Errorf("the other device reads the boss's conversation = %d, %d events", code, len(there))
	}
	if !slices.ContainsFunc(there, func(e protocol.Event) bool { return e.Seq == report.Seq && e.Text == report.Text }) {
		t.Error("the other device does not get the report")
	}
	for _, e := range a.box.events(child) {
		if e.Type == protocol.EventAsked || len(e.Asked) > 0 {
			t.Errorf("the task got to see %+v", e)
		}
	}
	t.Logf("NOTE quoted %v: %+v", wanted, report.Asked)
}

// TestMixBoss: a boss on one has the other work and hears of it, with either of them the earlier one.
func TestMixBoss(t *testing.T) {
	for _, c := range [][3]string{
		{"v0.1.6", today, today}, {"v0.1.6", today, "v0.1.6"}, {"v0.1.6", "v0.1.6", today}, {"v0.1.6", "v0.1.6", "v0.1.6"},
		{"v0.1.7", today, today}, {"v0.1.7", today, "v0.1.7"}, {"v0.1.7", "v0.1.7", today}, {"v0.1.7", "v0.1.7", "v0.1.7"},
		{"v0.1.8", today, today}, {"v0.1.8", today, "v0.1.8"}, {"v0.1.8", "v0.1.8", today}, {"v0.1.8", "v0.1.8", "v0.1.8"},
		{"dev", today, today}, {"dev", today, "dev"}, {"dev", "dev", today}, {"dev", serverNow, "dev"},
		{today, serverNow, today},
	} {
		{
			old, server, bossOn := c[0], c[1], c[2]
			t.Run(old+"_server_"+server+"_boss_on_"+bossOn, func(t *testing.T) {
				t.Parallel()
				other := map[string]string{today: old, old: today}[bossOn]
				a := mixTwo(t, server, bossOn, other)
				repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
				if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
					t.Fatalf("sort the project = %d", code)
				}
				all := protocol.PermissionAll
				if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all}}, nil); code != 200 {
					t.Fatalf("worker mode = %d", code)
				}
				var boss protocol.Task
				if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
					t.Fatalf("start the boss = %d", code)
				}
				mixKnows(t, a, boss.ID, all)
				turns := 0
				give := func(text, title string) (child protocol.Task) {
					t.Helper()
					var had []protocol.Task
					a.box.do("GET", "/v1/tasks", nil, &had)
					a.desk.say(boss.ID, `[[rift start_task {"text":"`+text+`","project":"proj","device":"box","title":"`+title+`"}]]`)
					turns++
					eventually(t, "box does "+title, func() bool {
						var now []protocol.Task
						a.box.do("GET", "/v1/tasks", nil, &now)
						i := slices.IndexFunc(now, func(x protocol.Task) bool {
							return x.ParentTaskID == boss.ID && !slices.ContainsFunc(had, func(h protocol.Task) bool { return h.ID == x.ID })
						})
						if i >= 0 {
							child = now[i]
						}
						return i >= 0
					})
					return child
				}
				one := give("look-at-this", "看一眼")
				eventually(t, "the boss hears of it", func() bool { return len(mixTold(a.desk, boss.ID, one.ID)) == 1 })
				if ev := mixTold(a.desk, boss.ID, one.ID)[0]; ev.From[0].Kind != protocol.MessageDone || !strings.Contains(ev.Text, "look-at-this") || ev.From[0].DeviceID != a.id[a.box] {
					t.Errorf("told %+v", ev)
				}
				a.desk.wait(boss.ID, protocol.TaskIdle)
				saidFor(t, a, boss.ID, one.ID, quotes(bossOn), "look-at-this")

				// One that goes on in the background: the new one tells of it twice, the old one once at the end.
				two := give("[[longtask bash 4000 bg]]", "后台跑一会儿")
				want := 2
				if other == "v0.1.6" {
					want = 1
				}
				within(t, 50*time.Second, "the boss hears of the end of what ran in the background", func() bool { return len(mixTold(a.desk, boss.ID, two.ID)) >= want })
				for _, ev := range mixTold(a.desk, boss.ID, two.ID) {
					first, _, _ := strings.Cut(strings.TrimSpace(strings.Join(strings.Split(ev.Text, "\n")[1:], "\n")), "\n")
					t.Logf("NOTE boss on %s was told: waits=%v more=%v %q", bossOn, ev.From[0].Waits, ev.From[0].More, first)
				}
				a.desk.wait(boss.ID, protocol.TaskIdle)

				// The board of either has both.
				a.box.wait(two.ID, protocol.TaskIdle)

				// Off meanwhile: the word waits for it.
				a.box.wait(one.ID, protocol.TaskIdle)
				a.box.say(one.ID, "[[slow 3000]]")
				a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+one.ID+`","text":"one more thing"}]]`)
				eventually(t, "it waits its turn on box", func() bool {
					return slices.ContainsFunc(a.box.events(one.ID), func(e protocol.Event) bool { return e.Type == protocol.EventQueue && len(e.Queue) == 1 })
				})
				if quotes(bossOn) {
					eventually(t, "what led to it is written down", func() bool { return len(askedIn(a.desk, boss.ID, one.ID)) == 2 })
				}
				// A boss of 0.1.6 that is cut off in the middle of its turn waits for the user to have it go on (decision 0252 came
				// with 0.1.7).
				a.desk.wait(boss.ID, protocol.TaskIdle)
				a.desk.kill()
				a.box.answered(one.ID, 3)
				a.desk.start()
				t.Cleanup(func() {
					if t.Failed() {
						var b protocol.Task
						a.desk.do("GET", "/v1/tasks/"+boss.ID, nil, &b)
						t.Logf("NOTE the boss on %s is %s", bossOn, b.Status)
					}
				})
				within(t, 40*time.Second, "the boss hears of it once it is back", func() bool { return len(mixTold(a.desk, boss.ID, one.ID)) == 2 })
				saidFor(t, a, boss.ID, one.ID, quotes(bossOn), "one more thing")

				// The rules only the new one knows survive a round through the old one, which goes on without them.
				fresh, prior := a.desk, a.box
				if bossOn == old {
					fresh, prior = a.box, a.desk
				}
				day := 168
				if code := fresh.do("PUT", "/v1/categories/work", protocol.CategoryChange{CleanMore: &protocol.CleanMoreChange{IdleHours: &day}}, nil); code != 200 {
					t.Fatalf("clean more = %d", code)
				}
				if code := prior.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{AddWish: "先给我看"}}, nil); code != 200 {
					t.Fatalf("a wish = %d", code)
				}
				eventually(t, "the new one has the wish", func() bool { return slices.Contains(mixWork(fresh).Ways.Wishes, "先给我看") })
				if m := mixWork(fresh).CleanMore; m == nil || m.IdleHours != day {
					t.Errorf("its own rules are gone: %+v", m)
				}
				if m := mixWork(prior).CleanMore; m != nil && old == "v0.1.6" {
					t.Errorf("the old one says it knows them: %+v", m)
				}
				// The number of unread answers is the new one's alone; the boss is read over there with what an old client sends.
				var b protocol.Task
				a.desk.do("GET", "/v1/tasks/"+boss.ID, nil, &b)
				t.Logf("NOTE boss on %s: unread %d", bossOn, b.Unread)
				if code := a.box.do("PUT", "/v1/devices/"+a.id[a.desk]+"/v1/tasks/"+boss.ID+"/seen", map[string]string{"seen_at": b.UpdatedAt}, nil); code != 200 {
					t.Errorf("seen from the other = %d", code)
				}
				var read protocol.Task
				if a.desk.do("GET", "/v1/tasks/"+boss.ID, nil, &read); read.Unread != 0 {
					t.Errorf("read on the other, but %d unread", read.Unread)
				}

				if old != "v0.1.6" {
					return // both know how to speak into a turn
				}
				// Speaking into a turn, with one of the two not knowing how: it waits its turn, once, and the boss is told.
				a.desk.wait(boss.ID, protocol.TaskIdle)
				a.box.wait(one.ID, protocol.TaskIdle)
				a.box.say(one.ID, "[[slow 6000]]")
				a.box.wait(one.ID, protocol.TaskRunning)
				tell := func(input string, words ...string) {
					t.Helper()
					a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+one.ID+`",`+input+`}]]`)
					var got string
					within(t, 20*time.Second, "the boss is told what became of "+input, func() bool {
						got = lastOf(a.desk.events(boss.ID), protocol.EventToolResult).Text
						for _, w := range words {
							if !strings.Contains(got, w) {
								return false
							}
						}
						return true
					})
					t.Logf("NOTE boss on %s, task on %s: %q", bossOn, other, got)
				}
				if bossOn == today {
					tell(`"text":"not-that-way","steer":true`, "已经排队", "是旧版，不能立即插话")
					tell(`"withdraw":true`, "没有撤回")
				} else {
					tell(`"text":"not-that-way","steer":true`, "已经排队")
				}
				within(t, 30*time.Second, "it is seen once", func() bool { return a.seen(a.box, one.ID, "not-that-way") == 1 })
				a.box.wait(one.ID, protocol.TaskIdle)
				if n := a.seen(a.box, one.ID, "not-that-way"); n != 1 {
					t.Errorf("seen %d times", n)
				}
			})
		}
	}
}

func mixVersion(t *testing.T, r *riftd) (v int) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(r.home(), ".rift", "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

type mixKept struct {
	tasks  map[string]string
	events map[string]int
}

func mixAll(r *riftd) mixKept {
	k := mixKept{map[string]string{}, map[string]int{}}
	var all []protocol.Task
	r.do("GET", "/v1/tasks", nil, &all)
	for _, x := range all {
		k.tasks[x.ID] = x.Title + "|" + string(x.Role)
		k.events[x.ID] = len(r.events(x.ID))
	}
	return k
}

// TestMixUpgrade: what an earlier Rift kept is all there after the update, and an earlier one refuses it from then on.
func TestMixUpgrade(t *testing.T) {
	for _, old := range mixed {
		t.Run(old, func(t *testing.T) {
			was := mixBuild(t, old)
			r := prepareRiftd(t, was, nil)
			log := &lockedBuffer{}
			r.stderr = log
			r.start()
			dir := r.addProject()
			var chat protocol.Task
			if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "记得我", ClientMsgID: "u1"}, &chat); code/100 != 2 {
				t.Fatalf("create = %d", code)
			}
			r.say(chat.ID, "第二句")
			r.answered(chat.ID, 2)
			var boss, child protocol.Task
			if hasBosses(old) {
				var projects []protocol.Project
				r.do("GET", "/v1/projects", nil, &projects)
				r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}, Ways: &protocol.WaysChange{AddWish: "周五不要合并"}}, nil)
				if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
					t.Fatalf("boss = %d", code)
				}
				r.say(boss.ID, `[[rift start_task {"text":"修好登录","project":"proj","title":"登录"}]]`)
				r.answered(boss.ID, 2)
				// Done for now, but something still runs: what came of it is owed.
				r.say(boss.ID, `[[rift start_task {"text":"[[longtask bash 60000 bg]]","project":"proj","title":"欠着的"}]]`)
				r.answered(boss.ID, 3)
				eventually(t, "it rests with something in the background", func() bool {
					var all []protocol.Task
					r.do("GET", "/v1/tasks", nil, &all)
					for _, x := range all {
						if x.ParentTaskID == boss.ID && strings.Contains(x.Title, "longtask") && x.Status == protocol.TaskIdle {
							child = x
							return slices.ContainsFunc(r.events(x.ID), func(e protocol.Event) bool { return e.Type == protocol.EventTurnDone })
						}
					}
					return false
				})
				if tellsAtOnce(old) {
					// It tells at once that something still runs.
					eventually(t, "the boss hears that it is not done yet", func() bool { return len(mixTold(r, boss.ID, child.ID)) == 1 })
					r.answered(boss.ID, 4)
				}
			}
			before := mixAll(r)
			r.kill()
			from := mixVersion(t, r)

			r.bin = mixBuild(t, today).bin
			r.start()
			after := mixAll(r)
			for id, title := range before.tasks {
				if after.tasks[id] != title || after.events[id] < before.events[id] {
					t.Errorf("%s: %q with %d events became %q with %d", id, title, before.events[id], after.tasks[id], after.events[id])
				}
			}
			r.say(chat.ID, "[[recall]]")
			evs := r.answered(chat.ID, 3)
			if !strings.Contains(lastOf(evs, protocol.EventAssistantText).Text, "第二句") {
				t.Errorf("the conversation does not go on: %q", lastOf(evs, protocol.EventAssistantText).Text)
			}
			if hasBosses(old) {
				if w := mixWork(r).Ways.Wishes; !slices.Contains(w, "周五不要合并") || mixWork(r).BossTaskID != boss.ID {
					t.Errorf("the boss: %+v", mixWork(r))
				}
				var c protocol.Task
				within(t, 40*time.Second, "what was owed is told, or waits for the user", func() bool {
					r.do("GET", "/v1/tasks/"+child.ID, nil, &c)
					return len(mixTold(r, boss.ID, child.ID)) > 0 || c.CutOff != nil
				})
				t.Logf("NOTE from %s: owed one: status %s, cut off %v, told %d times", old, c.Status, c.CutOff != nil, len(mixTold(r, boss.ID, child.ID)))
				r.wait(boss.ID, protocol.TaskIdle)
				var b protocol.Task
				r.do("GET", "/v1/tasks/"+boss.ID, nil, &b)
				told := len(mixTold(r, boss.ID, child.ID))
				// What was said before the update counts as read; only the answer to the late report is new.
				if !tellsAtOnce(old) && b.Unread != told {
					t.Errorf("unread after the update: %d, with %d told since", b.Unread, told)
				}
				r.do("PUT", "/v1/tasks/"+boss.ID+"/seen", map[string]string{"seen_at": b.UpdatedAt, "read_to": b.UpdatedAt}, nil)
				var read protocol.Task
				if r.do("GET", "/v1/tasks/"+boss.ID, nil, &read); read.Unread != 0 {
					t.Errorf("read, but %d unread", read.Unread)
				}
				r.say(boss.ID, "在吗")
				r.answered(boss.ID, 4+told)
				eventually(t, "one is new", func() bool {
					var now protocol.Task
					r.do("GET", "/v1/tasks/"+boss.ID, nil, &now)
					return now.Unread == 1 || tellsAtOnce(old) && now.Unread > 0
				})
			}
			if hasBosses(old) {
				r.say(boss.ID, `[[rift start_task {"text":"新版派的","project":"proj","title":"新版派的"}]]`)
				eventually(t, "what the user asked for is written down and quoted", func() bool {
					evs := r.events(boss.ID)
					return lastOf(evs, protocol.EventAsked).Seq > 0 && slices.ContainsFunc(evs, func(e protocol.Event) bool {
						return e.Type == protocol.EventUserMessage && len(e.Asked) == 1 && strings.Contains(e.Asked[0].Words[0].Text, "新版派的")
					})
				})
				r.wait(boss.ID, protocol.TaskIdle)
				after = mixAll(r)
			}
			r.kill()
			to := mixVersion(t, r)
			t.Logf("NOTE schema %d -> %d", from, to)

			if from == to {
				// The same schema: the batch before goes on with the data as it is.
				r.bin = was.bin
				r.start()
				if got := mixAll(r); len(got.tasks) != len(after.tasks) || mixWork(r).BossTaskID != boss.ID {
					t.Errorf("back on %s: %d tasks of %d, %+v", old, len(got.tasks), len(after.tasks), mixWork(r))
				}
				if n := len(r.events(boss.ID)); n < after.events[boss.ID] {
					t.Errorf("back on %s the boss's conversation has %d events of %d", old, n, after.events[boss.ID])
				}
				r.say(boss.ID, "换回来了")
				eventually(t, "the boss goes on, on the earlier version", func() bool {
					return strings.Contains(lastOf(r.events(boss.ID), protocol.EventAssistantText).Text, "换回来了")
				})
				r.say(chat.ID, "[[recall]]")
				r.answered(chat.ID, 4)
				return
			}

			// The earlier one on the data of the new one.
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, was.bin, "up", "--socket", r.socket)
			cmd.Env = r.env
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			err := cmd.Run()
			t.Logf("NOTE %s on the new data: %v, %s", old, err, strings.TrimSpace(out.String()))
			if err == nil || ctx.Err() != nil {
				t.Errorf("it did not refuse: %v", err)
			}
			if v := mixVersion(t, r); v != to {
				t.Errorf("it changed the schema to %d", v)
			}
			r.start()
			if got := mixAll(r); fmt.Sprint(len(got.tasks)) != fmt.Sprint(len(after.tasks)) {
				t.Errorf("%d tasks left of %d", len(got.tasks), len(after.tasks))
			}
		})
	}
}

// seen is how often a task was told something, or has it waiting.
func (a *envAccount) seen(r *riftd, id, text string) (n int) {
	evs := r.events(id)
	for _, ev := range evs {
		if ev.Type == protocol.EventUserMessage && strings.Contains(ev.Text, text) {
			n++
		}
	}
	for _, q := range lastOf(evs, protocol.EventQueue).Queue {
		if strings.Contains(q.Text, text) {
			n++
		}
	}
	return n
}

// hold opens a stream and says when it ended; zero while it has not.
func hold(t *testing.T, r *riftd, path string) (ended func() time.Duration, stop func()) {
	t.Helper()
	body, cancel := sse(t, r, path)
	began, at := time.Now(), make(chan time.Duration, 1)
	go func() {
		_, _ = io.Copy(io.Discard, body)
		at <- time.Since(began)
	}()
	var end time.Duration
	return func() time.Duration {
		select {
		case end = <-at:
		default:
		}
		return end
	}, cancel
}

// TestMixIdle: beats only one side knows of must not have a good connection taken for a broken one (decision 0244).
func TestMixIdle(t *testing.T) {
	for _, old := range mixed {
		for _, server := range []string{today, old} {
			t.Run(old+"_server_"+server, func(t *testing.T) {
				t.Parallel()
				a, _, _ := mixOn(t, server, today, old)
				there, stopThere := hold(t, a.desk, "/v1/devices/"+a.id[a.box]+"/v1/events")
				defer stopThere()
				back, stopBack := hold(t, a.box, "/v1/devices/"+a.id[a.desk]+"/v1/events")
				defer stopBack()
				gone := 0
				for began := time.Now(); time.Since(began) < 130*time.Second; time.Sleep(time.Second) {
					if !a.there(a.desk, a.box) || !a.there(a.box, a.desk) {
						gone++
					}
				}
				t.Logf("NOTE two quiet minutes: seen offline %d times, streams ended after %s and %s (0 = never)", gone, there(), back())
				if gone > 0 || there() != 0 || back() != 0 {
					t.Error("a good connection was given up")
				}
				a.works(t, a.desk, a.box)
				a.works(t, a.box, a.desk)
			})
		}
	}
}

// TestMixBroken: how long it takes when the path of the new one breaks unnoticed, and when that of the old one does.
func TestMixBroken(t *testing.T) {
	for _, old := range []string{"v0.1.6"} {
		for _, server := range []string{today, old} {
			t.Run(old+"_server_"+server, func(t *testing.T) {
				t.Parallel()
				a, deskPath, boxPath := mixOn(t, server, today, old)
				info := "/v1/devices/" + a.id[a.box] + "/v1/info"
				within(t, 20*time.Second, "desk reaches box", func() bool { return a.desk.asks(info, 5*time.Second) })
				// An earlier server asks every 25 seconds; not before that does a device know that it does.
				time.Sleep(30 * time.Second)
				began := time.Now()
				deskPath.Break()
				within(t, 80*time.Second, "desk reaches box again", func() bool { return a.desk.asks(info, 2*time.Second) })
				t.Logf("NOTE the new one's path broke: it reaches the other again after %.1fs", time.Since(began).Seconds())
				within(t, 80*time.Second, "both are shown online", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
				t.Logf("NOTE both shown online by %.1fs", time.Since(began).Seconds())
				a.works(t, a.desk, a.box)

				began = time.Now()
				boxPath.Break()
				within(t, 100*time.Second, "the old one is seen to be gone", func() bool { return !a.there(a.desk, a.box) })
				t.Logf("NOTE the old one's path broke: seen after %.1fs", time.Since(began).Seconds())
				a.box.kill()
				a.box.start()
				within(t, 80*time.Second, "it is back once it was restarted", func() bool { return a.there(a.desk, a.box) && a.desk.asks(info, 2*time.Second) })
			})
		}
	}
}

// TestMixCutOff: what a boss writes and hands out while the path is broken arrives once or not at all, as it is told.
func TestMixCutOff(t *testing.T) {
	for _, c := range [][2]string{{today, today}, {today, "v0.1.8"}, {today, "v0.1.6"}, {"v0.1.7", "v0.1.7"}, {"v0.1.6", "v0.1.6"}} {
		t.Run("server_"+c[0]+"_task_on_"+c[1], func(t *testing.T) {
			t.Parallel()
			a, deskPath, _ := mixOn(t, c[0], today, c[1])
			repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
			all := protocol.PermissionAll
			for _, ch := range []protocol.CategoryChange{{Repos: &[]string{repo}}, {Ways: &protocol.WaysChange{WorkerMode: &all}}} {
				if code := a.desk.do("PUT", "/v1/categories/work", ch, nil); code != 200 {
					t.Fatalf("set up work = %d", code)
				}
			}
			var boss protocol.Task
			if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
				t.Fatalf("start the boss = %d", code)
			}
			within(t, 90*time.Second, "box knows the boss", func() bool {
				c := mixWork(a.box)
				return c.BossTaskID == boss.ID && len(c.Matched) == 1 && c.Ways.WorkerMode == all
			})
			children := func() (out []protocol.Task) {
				var now []protocol.Task
				a.box.do("GET", "/v1/tasks", nil, &now)
				for _, x := range now {
					if x.ParentTaskID == boss.ID {
						out = append(out, x)
					}
				}
				return out
			}
			results := func() int {
				n := 0
				for _, ev := range a.desk.events(boss.ID) {
					if ev.Type == protocol.EventToolResult {
						n++
					}
				}
				return n
			}
			// Told to do something, how it went by its own word, and after how long.
			do := func(prompt string) string {
				t.Helper()
				had, began := results(), time.Now()
				a.desk.say(boss.ID, prompt)
				within(t, 200*time.Second, "the boss gets an answer", func() bool { return results() > had })
				got := lastOf(a.desk.events(boss.ID), protocol.EventToolResult).Text
				t.Logf("NOTE after %.1fs: %q", time.Since(began).Seconds(), got)
				return got
			}
			do(`[[rift start_task {"text":"[[slow 600000]]","project":"proj","device":"box","title":"long"}]]`)
			within(t, 20*time.Second, "box is at it", func() bool { return len(children()) == 1 && children()[0].Status == protocol.TaskRunning })
			id := children()[0].ID
			info := "/v1/devices/" + a.id[a.box] + "/v1/info"
			for i, how := range []string{"", `,"steer":true`} {
				time.Sleep(30 * time.Second)
				word := fmt.Sprintf("word-%d", i)
				deskPath.Break()
				got := do(`[[rift message_task {"task_id":"` + id + `","text":"` + word + `"` + how + `}]]`)
				within(t, 80*time.Second, "desk reaches box again", func() bool { return a.desk.asks(info, 2*time.Second) })
				time.Sleep(3 * time.Second)
				n := a.seen(a.box, id, word)
				t.Logf("NOTE %s arrived %d times", word, n)
				sent := strings.Contains(got, "已经排队") || strings.Contains(got, "已经插话")
				if n > 1 || sent != (n == 1) && !strings.Contains(got, "不确定送到了没有") {
					t.Errorf("told %q, but it arrived %d times", got, n)
				}
			}
			time.Sleep(30 * time.Second)
			deskPath.Break()
			got := do(`[[rift start_task {"text":"hello-again","project":"proj","device":"box","title":"again"}]]`)
			within(t, 80*time.Second, "desk reaches box again", func() bool { return a.desk.asks(info, 2*time.Second) })
			time.Sleep(3 * time.Second)
			n := len(children()) - 1
			t.Logf("NOTE handed out %d times", n)
			if n > 1 || strings.Contains(got, "已派出") != (n == 1) && !strings.Contains(got, "不确定派成了没有") {
				t.Errorf("told %q, but there are %d", got, n)
			}
		})
	}
}

// TestMixUpgradeInPlace: the server stays on 0.1.7 while its devices move to today's Rift one after the other, still logged in.
func TestMixUpgradeInPlace(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8"} {
		t.Run(old, func(t *testing.T) {
			a := mixTwo(t, serverNow, old, old)
			for _, r := range []*riftd{a.desk, a.box} {
				r.kill()
				r.bin = mixBin(t, today, "riftd")
				r.start()
				within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
				var info protocol.Info
				if r.do("GET", "/v1/info", nil, &info); info.ProtocolLatest == 0 || info.DeviceID != a.id[r] {
					t.Fatalf("not upgraded in place: %+v", info)
				}
				a.works(t, a.desk, a.box)
				a.works(t, a.box, a.desk)
			}
		})
	}
}

// TestMixProjects: a boss beside a device of another version learns what it can of the projects there, says what it
// cannot see, and has work done in them all the same.
func TestMixProjects(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8"} {
		for _, pair := range [][2]string{{"new", old}, {old, "new"}} {
			t.Run(pair[0]+"_boss_"+pair[1]+"_project", func(t *testing.T) {
				a := mixTwo(t, serverNow, pair[0], pair[1])
				a.box.kept("junction", "https://code.example.com/acme/junction.git", true)
				var boss protocol.Task
				if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
					t.Fatalf("start the boss = %d", code)
				}
				last := func(n int, text string) string {
					a.desk.say(boss.ID, text)
					return lastOf(a.desk.answered(boss.ID, n), protocol.EventAssistantText).Text
				}
				if out := last(1, "[[rift list_devices {}]]"); !strings.Contains(out, "junction") {
					t.Errorf("the devices: %s", out)
				}
				out := last(2, `[[rift list_tasks {"project":"nowhere"}]]`)
				t.Logf("a project that is nowhere:\n%s", out)
				if pair[0] == "new" && strings.Contains(out, "请用户说明哪些项目归你管") {
					t.Error("what an older one says of itself is passed on")
				}
				_, shown, _ := strings.Cut(a.desk.brief(boss.ID), "- 管的项目")
				t.Logf("what the boss is told:\n- 管的项目%s", shown)
				if pair[0] == "new" && !strings.Contains(shown, "「box」上的 Rift 是旧版") {
					t.Error("it is not told that box cannot be seen")
				}
				if out = last(3, `[[rift start_task {"text":"look","project":"junction","title":"看一遍"}]]`); !strings.Contains(out, "在「box」上") {
					t.Fatalf("work for it: %s", out)
				}
				within(t, 30*time.Second, "the boss hears of it", func() bool {
					return slices.ContainsFunc(a.desk.events(boss.ID), func(e protocol.Event) bool {
						return e.Type == protocol.EventUserMessage && len(e.From) > 0 && e.From[0].Kind == protocol.MessageDone
					})
				})
			})
		}
	}
}

// mixKnows waits until box knows the boss on desk. Once in a long while it did not, and nobody knows why yet: then both
// say what they know and what they are waiting for.
func mixKnows(t *testing.T, a *mixPair, boss string, mode protocol.PermissionMode) {
	t.Helper()
	began := time.Now()
	for {
		c := mixWork(a.box)
		if c.BossTaskID == boss && len(c.Matched) == 1 && c.Ways.WorkerMode == mode {
			return
		}
		if time.Since(began) < 15*time.Second {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		for name, r := range map[string]*riftd{"desk": a.desk, "box": a.box} {
			var list []protocol.Device
			r.do("GET", "/v1/devices", nil, &list)
			w := mixWork(r)
			t.Logf("STUCK %s is %s, has boss %q (want %q), %d matched, mode %q, bosses %+v", name, a.id[r], w.BossTaskID, boss, len(w.Matched), w.Ways.WorkerMode, w.Bosses)
			for _, d := range list {
				t.Logf("STUCK %s sees %s online=%v mine=%v error=%q", name, d.Info.DeviceID, d.Online, d.Mine, d.Error)
			}
			_ = r.cmd.Process.Signal(syscall.SIGQUIT)
		}
		time.Sleep(2 * time.Second)
		t.Fatal("STUCK: box does not know the boss")
	}
}
