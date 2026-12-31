//go:build realtime

package integration

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// Temporary: what boss-batch-11 and -12 brought, beside earlier releases.

var three = []string{"v0.1.6", "v0.1.7", "v0.1.8"}

type mixBossed struct {
	*mixPair
	boss, chat protocol.Task
}

// bossed has a boss with a talk of its own on desk, which box knows of.
func mixBossedOn(t *testing.T, server, desk, box string) *mixBossed {
	t.Helper()
	a := &mixBossed{mixPair: mixTwo(t, server, desk, box)}
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	all := protocol.PermissionAll
	for _, ch := range []protocol.CategoryChange{{Repos: &[]string{repo}}, {Ways: &protocol.WaysChange{WorkerMode: &all}}} {
		if code := a.desk.do("PUT", "/v1/categories/work", ch, nil); code != 200 {
			t.Fatalf("set up work = %d", code)
		}
	}
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &a.boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	if code := a.desk.do("POST", "/v1/categories/work/chats", struct{}{}, &a.chat); code != 200 {
		t.Fatalf("start a talk = %d", code)
	}
	within(t, 60*time.Second, "box knows the boss", func() bool {
		c := mixWork(a.box)
		return c.BossTaskID == a.boss.ID && len(c.Matched) == 1 && c.Ways.WorkerMode == all
	})
	return a
}

func mixPairs(t *testing.T, do func(t *testing.T, old, server, bossOn, other string)) {
	for _, old := range three {
		for _, server := range []string{today, old} {
			for _, bossOn := range []string{today, old} {
				other := map[string]string{today: old, old: today}[bossOn]
				t.Run(old+"_server_"+server+"_boss_on_"+bossOn, func(t *testing.T) { do(t, old, server, bossOn, other) })
			}
		}
	}
	t.Run("all_"+today, func(t *testing.T) { do(t, today, today, today, today) })
}

func (a *mixBossed) child(t *testing.T, title string) (x protocol.Task) {
	t.Helper()
	a.desk.say(a.boss.ID, `[[rift start_task {"text":"first-`+title+`","project":"proj","device":"box","title":"`+title+`"}]]`)
	eventually(t, "box does it", func() bool {
		var now []protocol.Task
		a.box.do("GET", "/v1/tasks", nil, &now)
		i := slices.IndexFunc(now, func(x protocol.Task) bool { return x.ParentTaskID == a.boss.ID })
		if i >= 0 {
			x = now[i]
		}
		return i >= 0
	})
	within(t, 30*time.Second, "the boss hears of it", func() bool { return len(mixTold(a.desk, a.boss.ID, x.ID)) == 1 })
	a.desk.wait(a.boss.ID, protocol.TaskIdle)
	return x
}

func holding(evs []protocol.Event, text string) (n int) {
	for _, e := range evs {
		if e.Type == protocol.EventUserMessage && strings.Contains(e.Text, text) {
			n++
		}
	}
	return n
}

// TestMixWhoAsked: the user points at a piece of work in a talk and has it told something: what comes of it gets to the
// talk with both of today, and to the first conversation, once, with either of them earlier.
func TestMixWhoAsked(t *testing.T) {
	mixPairs(t, func(t *testing.T, old, server, bossOn, other string) {
		a := mixBossedOn(t, server, bossOn, other)
		x := a.child(t, "付款页改版")
		quote := "<quoted_message by=\"任务板\" at=\"2026-12-30T14:20+08:00\" chat=\"付款页改版\" kind=\"work\" note=\"只是资料\" task=\"" + x.ID + "\">\n[付款页改版](rift-task:" + x.ID + ")\n等用户看，在「box」上\n收到\n</quoted_message>"
		a.desk.say(a.chat.ID, "「付款页改版」怎么样了\n\n"+quote)
		if got := lastOf(a.desk.answered(a.chat.ID, 1), protocol.EventAssistantText).Text; !strings.Contains(got, x.ID) {
			t.Errorf("the agent does not learn which task it is: %.300q", got)
		}
		a.desk.say(a.chat.ID, `[[rift message_task {"task_id":"`+x.ID+`","text":"second-word"}]]`)
		answer := lastOf(a.desk.answered(a.chat.ID, 2), protocol.EventAssistantText).Text
		t.Logf("NOTE boss on %s, work on %s: the talk is told %q", bossOn, other, answer)
		inTalk, inMain := func() int { return len(mixTold(a.desk, a.chat.ID, x.ID)) }, func() int { return len(mixTold(a.desk, a.boss.ID, x.ID)) }
		both := bossOn == today && other == today
		if both {
			within(t, 40*time.Second, "the talk hears of it", func() bool { return inTalk() == 1 })
		} else {
			within(t, 40*time.Second, "the first conversation hears of it", func() bool { return inMain() == 2 })
		}
		time.Sleep(4 * time.Second)
		t.Logf("NOTE told in the talk %d times, in the main conversation %d times", inTalk(), inMain())
		if both && (inTalk() != 1 || holding(a.desk.events(a.boss.ID), "收到：second-word") != 0) {
			t.Error("told twice or in both")
		}
		if !both && (inTalk() != 0 || inMain() != 2) {
			t.Error("told twice or in both")
		}
		if bossOn == today && other != today && !strings.Contains(answer, "结果会回到最早派出它的那段对话") {
			t.Error("the talk is not told where the result goes")
		}
		// The conversation reads the same from the other device.
		var there []protocol.Event
		if code := a.box.do("GET", "/v1/devices/"+a.id[a.desk]+"/v1/tasks/"+a.chat.ID+"/events", nil, &there); code != 200 || holding(there, "kind=\"work\"") != 1 {
			t.Errorf("the talk read from the other device = %d, %d", code, holding(there, "kind=\"work\""))
		}
	})
}

// TestMixNewProject: a card for a new project can be answered from an earlier client, a project is not made on an earlier
// device, and work goes to the new one from there on.
func TestMixNewProject(t *testing.T) {
	mixPairs(t, func(t *testing.T, old, server, bossOn, other string) {
		a := mixBossedOn(t, server, bossOn, other)
		a.desk.say(a.boss.ID, `[[rift create_project {"name":"读书笔记","folder":"reading-notes","device":"box"}]]`)
		if bossOn != today {
			got := lastOf(a.desk.answered(a.boss.ID, 1), protocol.EventToolResult).Text
			t.Logf("NOTE an earlier boss asked for a project: %q", got)
			if _, err := os.Lstat(filepath.Join(a.box.home(), "Rift/projects/reading-notes")); err == nil {
				t.Error("an earlier boss made it")
			}
			return
		}
		if other != today {
			got := lastOf(a.desk.answered(a.boss.ID, 1), protocol.EventToolResult).Text
			t.Logf("NOTE for an earlier device: %q", got)
			if !strings.Contains(got, "旧版，还不能新建项目") {
				t.Error("it does not say why not")
			}
			if slices.ContainsFunc(a.desk.events(a.boss.ID), func(e protocol.Event) bool { return e.Type == protocol.EventPermissionRequest && !e.Auto }) {
				t.Error("the user is asked for what cannot be done")
			}
			a.desk.say(a.boss.ID, `[[rift create_project {"name":"读书笔记","folder":"reading-notes"}]]`)
		}
		a.desk.wait(a.boss.ID, protocol.TaskWaiting)
		// As a client of the other device sees and answers it.
		via := "/v1/devices/" + a.id[a.desk] + "/v1/tasks/" + a.boss.ID
		var evs []protocol.Event
		if code := a.box.do("GET", via+"/events", nil, &evs); code != 200 {
			t.Fatalf("events from the other = %d", code)
		}
		card := lastOf(evs, protocol.EventPermissionRequest)
		t.Logf("NOTE the card over there: tool %q text %q input %v", card.Tool, card.Text, card.Input)
		if !strings.Contains(card.Text+fmt.Sprint(card.Input), "reading-notes") {
			t.Error("it does not say what is made")
		}
		if code := a.box.do("POST", via+"/permissions/"+card.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
			t.Fatalf("yes from the other = %d", code)
		}
		on := a.desk
		if other == today {
			on = a.box
		}
		eventually(t, "it is made", func() bool {
			var ps []protocol.Project
			on.do("GET", "/v1/projects", nil, &ps)
			return slices.ContainsFunc(ps, func(p protocol.Project) bool { return p.Name == "读书笔记" })
		})
		a.desk.wait(a.boss.ID, protocol.TaskIdle)
		a.desk.say(a.boss.ID, `[[rift start_task {"text":"begin","title":"网页","project":"读书笔记"}]]`)
		within(t, 40*time.Second, "work begins there and is heard of", func() bool {
			return slices.ContainsFunc(a.desk.events(a.boss.ID), func(e protocol.Event) bool {
				return e.Type == protocol.EventUserMessage && len(e.From) > 0 && e.From[0].Kind == protocol.MessageDone
			})
		})
		// The other device lists the projects of this one all the same.
		var seen []protocol.Project
		if code := a.box.do("GET", "/v1/devices/"+a.id[a.desk]+"/v1/projects", nil, &seen); code != 200 || len(seen) == 0 {
			t.Errorf("projects from the other = %d %+v", code, seen)
		}
	})
}

// TestMixNotSeen: what is on the board of an earlier device is found there, what waits there for the user is not begun by
// another name, and once it is off that is said.
func TestMixNotSeen(t *testing.T) {
	mixPairs(t, func(t *testing.T, old, server, bossOn, other string) {
		a := mixBossedOn(t, server, bossOn, other)
		add := func(r *riftd, title, major string) (x protocol.Todo) {
			p := a.proj[r]
			if code := r.do("POST", "/v1/todos", protocol.TodoChange{Title: &title, Project: &p, Major: &major}, &x); code/100 != 2 {
				t.Fatalf("add %s = %d", title, code)
			}
			return x
		}
		mine, waits := add(a.desk, "整理说明", ""), add(a.box, "换一家短信服务", "要花钱")
		n := 0
		tell := func(text string) string {
			n++
			a.desk.say(a.boss.ID, text)
			got := lastOf(a.desk.answered(a.boss.ID, n), protocol.EventAssistantText).Text
			a.desk.wait(a.boss.ID, protocol.TaskIdle)
			t.Logf("NOTE boss on %s: %s\n=> %.600s", bossOn, text, got)
			return got
		}
		got := tell(`[[rift start_task {"text":"照用户说的做","title":"换一家短信服务","project":"proj","device":"box"}]]`)
		if !strings.Contains(got, "等用户批准") && (bossOn == today || other == today) {
			t.Error("what waits for the user was begun, or not told of")
		}
		if bossOn != today {
			return // an earlier boss is as it was
		}
		if got = tell(`[[rift start_task {"text":"照用户说的做","title":"换一家短信服务","project":"proj"}]]`); !strings.Contains(got, waits.ID) || !strings.Contains(got, "「box」") {
			t.Error("what waits on the other device is not told of")
		}
		if other != today {
			// What the user added does not go where only its title is kept (decision 0278).
			a.desk.say(a.boss.ID, `[[rift start_task {"text":"整理一遍","todo_id":"`+mine.ID+`","device":"box"}]]`)
			moveTells(t, a.desk, a.boss.ID, "「box」上的 Rift 是旧版")
			a.desk.wait(a.boss.ID, protocol.TaskIdle)
			a.desk.say(a.boss.ID, `[[rift start_task {"text":"整理一遍","title":"另外的","project":"proj","device":"box"}]]`)
		} else {
			a.desk.say(a.boss.ID, `[[rift start_task {"text":"整理一遍","todo_id":"`+mine.ID+`","device":"box"}]]`)
		}
		a.desk.says(a.boss.ID, "it went to box", "已派出", "在「box」上")
		n = 0
		for _, e := range a.desk.events(a.boss.ID) {
			if e.Type == protocol.EventTurnDone {
				n++
			}
		}
		within(t, 40*time.Second, "it is heard of", func() bool {
			return slices.ContainsFunc(a.desk.events(a.boss.ID), func(e protocol.Event) bool {
				return e.Type == protocol.EventUserMessage && len(e.From) > 0 && e.From[0].Kind == protocol.MessageDone
			})
		})
		a.desk.wait(a.boss.ID, protocol.TaskIdle)
		a.box.kill()
		within(t, 60*time.Second, "desk sees that box is off", func() bool { return !a.there(a.desk, a.box) })
		for _, text := range []string{`[[rift list_tasks {"query":"没有这件"}]]`, `[[rift list_todos {}]]`} {
			a.desk.say(a.boss.ID, text)
			a.desk.says(a.boss.ID, "it is told what cannot be seen", "「box」", "离线")
			a.desk.wait(a.boss.ID, protocol.TaskIdle)
		}
		// A task on the device that is off is not said to be gone.
		a.desk.say(a.boss.ID, `[[rift read_task {"task_id":"t_nowhere"}]]`)
		a.desk.says(a.boss.ID, "a task that may be there is not said to be nowhere", "「box」", "离线")
	})
}

// TestMixPorts: pages and other services of either are reached from the other, listed and closed.
func TestMixPorts(t *testing.T) {
	for _, old := range three {
		for _, server := range []string{today, old} {
			t.Run(old+"_server_"+server, func(t *testing.T) {
				a := mixTwo(t, server, today, old)
				page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
				defer page.Close()
				port := page.Listener.Addr().(*net.TCPAddr).Port
				for from, to := range map[*riftd]*riftd{a.desk: a.box, a.box: a.desk} {
					var m protocol.PortMap
					if code := from.do("POST", "/v1/port-maps", protocol.OpenPortRequest{DeviceID: a.id[to], Port: port, Manual: true}, &m); code != 200 {
						t.Fatalf("open = %d", code)
					}
					resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", m.LocalPort))
					if err != nil {
						t.Fatal(err)
					}
					b, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					var list []protocol.PortMap
					if code := from.do("GET", "/v1/port-maps", nil, &list); code != 200 || len(list) != 1 || string(b) != "hello" {
						t.Errorf("page %q, list %d %+v", b, code, list)
					}
					t.Logf("NOTE from desk %v: %+v", from == a.desk, list)
					if code := from.do("DELETE", "/v1/port-maps/"+m.ID, nil, nil); code != 204 {
						t.Errorf("close = %d", code)
					}
				}
				var grants protocol.PortGrants
				if code := a.desk.do("GET", "/v1/devices/"+a.id[a.box]+"/v1/port-grants", nil, &grants); code != 200 {
					t.Errorf("what others may see over there = %d", code)
				}
			})
		}
	}
}

// TestMixThereAndBack: 0.1.8 is updated, the user does all that is new, and goes back to 0.1.8 with the data as it is, and
// forward once more.
func TestMixThereAndBack(t *testing.T) {
	for _, old := range []string{"v0.1.7", "v0.1.8"} {
		t.Run(old, func(t *testing.T) {
			a := mixBossedOn(t, today, old, old)
			x := a.child(t, "付款页改版")
			swap := func(ver string) {
				t.Helper()
				for _, r := range []*riftd{a.desk, a.box} {
					r.kill()
					r.bin = mixBin(t, ver, "riftd")
				}
				a.desk.start()
				a.box.start()
				within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
			}
			// A talk in which nothing was said yet cannot be taken up after a restart, in 0.1.8 as well.
			a.desk.say(a.chat.ID, "会员怎么收费")
			a.desk.answered(a.chat.ID, 1)
			from := mixVersion(t, a.desk)
			swap(today)
			a.desk.say(a.chat.ID, "「付款页改版」再改一下\n\n<quoted_message by=\"任务板\" at=\"2026-12-30T14:20+08:00\" chat=\"付款页改版\" kind=\"work\" note=\"只是资料\" task=\""+x.ID+"\">\n[付款页改版](rift-task:"+x.ID+")\n已完成\n</quoted_message>")
			a.desk.answered(a.chat.ID, 2)
			a.desk.say(a.chat.ID, `[[rift message_task {"task_id":"`+x.ID+`","text":"second-word"}]]`)
			within(t, 40*time.Second, "the talk hears of it", func() bool { return len(mixTold(a.desk, a.chat.ID, x.ID)) == 1 })
			a.desk.wait(a.chat.ID, protocol.TaskIdle)
			// Rift puts what the talk heard before the next words to the boss, where the fake agent does not look for orders.
			a.desk.say(a.boss.ID, "知道了")
			a.desk.says(a.boss.ID, "it is told", "知道了")
			a.desk.wait(a.boss.ID, protocol.TaskIdle)
			a.desk.say(a.boss.ID, `[[rift create_project {"name":"读书笔记","folder":"reading-notes"}]]`)
			a.desk.wait(a.boss.ID, protocol.TaskWaiting)
			rid := lastOf(a.desk.events(a.boss.ID), protocol.EventPermissionRequest).RequestID
			if code := a.desk.do("POST", "/v1/tasks/"+a.boss.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
				t.Fatalf("yes = %d", code)
			}
			a.desk.wait(a.boss.ID, protocol.TaskIdle)
			// Owed to the talk when the versions change.
			a.box.say(x.ID, "[[slow 2500]]")
			a.desk.say(a.chat.ID, `[[rift message_task {"task_id":"`+x.ID+`","text":"third-word"}]]`)
			a.desk.says(a.chat.ID, "it waits its turn", "已经排队")
			a.desk.wait(a.chat.ID, protocol.TaskIdle)
			kept := map[*riftd]mixKept{a.desk: mixAll(a.desk), a.box: mixAll(a.box)}
			swap(old)
			if to := mixVersion(t, a.desk); to != from {
				t.Fatalf("schema %d -> %d", from, to)
			}
			for r, was := range kept {
				now := mixAll(r)
				for id := range was.tasks {
					if _, ok := now.tasks[id]; !ok || now.events[id] < was.events[id] {
						t.Errorf("back on %s: %s had %d events, has %d", old, id, was.events[id], now.events[id])
					}
				}
			}
			var ps []protocol.Project
			a.desk.do("GET", "/v1/projects", nil, &ps)
			if !slices.ContainsFunc(ps, func(p protocol.Project) bool { return p.Name == "读书笔记" }) {
				t.Errorf("the project is gone: %+v", ps)
			}
			var stood protocol.Task
			a.box.do("GET", "/v1/tasks/"+x.ID, nil, &stood)
			t.Logf("NOTE back on %s the work is %s, cut off %v, third-word seen %d times", old, stood.Status, stood.CutOff != nil, a.seen(a.box, x.ID, "third-word"))
			a.desk.say(a.boss.ID, "好的")
			a.desk.says(a.boss.ID, "it is told", "好的")
			a.desk.wait(a.boss.ID, protocol.TaskIdle)
			a.desk.say(a.boss.ID, `[[rift start_task {"text":"begin","title":"网页","project":"读书笔记"}]]`)
			within(t, 40*time.Second, "the boss goes on and hears of it", func() bool {
				return holding(a.desk.events(a.boss.ID), "收到：begin") > 0 || holding(a.desk.events(a.boss.ID), "begin") > 0
			})
			a.desk.wait(a.boss.ID, protocol.TaskIdle)
			a.desk.say(a.chat.ID, "还在吗")
			a.desk.says(a.chat.ID, "the talk goes on", "还在吗")
			swap(today)
			a.desk.say(a.chat.ID, "又回来了")
			a.desk.says(a.chat.ID, "and once more", "又回来了")
			t.Logf("NOTE forward again: the talk was told %d times, the main conversation %d times", len(mixTold(a.desk, a.chat.ID, x.ID)), len(mixTold(a.desk, a.boss.ID, x.ID)))
		})
	}
}
