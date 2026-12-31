//go:build realtime

package integration

import (
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// What was left of working across devices (decisions 0285, 0286), beside earlier releases.

// A device that is off is told of as it last was, whichever release it has.
func TestMixAwayTold(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "v0.1.9", today} {
		t.Run(old, func(t *testing.T) {
			t.Parallel()
			a, boss, _ := movePair(t, old)
			shareSays(t, a.desk, boss.ID, "[[rift list_devices {}]]", "box", "命令")
			var info protocol.Info
			a.box.do("GET", "/v1/info", nil, &info)
			if old == "v0.1.9" || old == today {
				// It tells of its projects by itself, a while after both are there.
				time.Sleep(40 * time.Second)
				shareSays(t, a.desk, boss.ID, "[[rift list_devices {}]]", "命令")
			}
			a.box.kill()
			within(t, 2*time.Minute, "desk sees that box is off", func() bool {
				time.Sleep(2 * time.Second)
				var devs []protocol.Device
				a.desk.do("GET", "/v1/devices", nil, &devs)
				for _, d := range devs {
					if d.Info.DeviceID == a.id[a.box] {
						return !d.Online
					}
				}
				return false
			})
			words := []string{"上次的情况", "可能不是最新", "Rift " + info.RiftdVersion, "命令"}
			if old == "v0.1.9" || old == today {
				words = append(words, "归你管的项目：proj")
			}
			shareSays(t, a.desk, boss.ID, "[[rift list_devices {}]]", words...)
			// Also after a restart, and nothing goes there for it.
			a.desk.kill()
			a.desk.start()
			moveRests(t, a.desk, boss.ID)
			shareSays(t, a.desk, boss.ID, "[[rift list_devices {}]]", words...)
			shareSays(t, a.desk, boss.ID, `[[rift start_task {"text":"看看","project":"proj","device":"box"}]]`, "离线")
		})
	}
}

// The board of box asks whether something may be ended because of another; the user says to the boss on desk that they
// tried it. It takes both ends to end it so: beside an earlier release it waits for a click, as before.
func TestMixAwayReplace(t *testing.T) {
	for name, c := range map[string]struct {
		desk, box, want string
	}{
		"both_new": {today, today, "已按用户说的"},
		"old_box":  {today, "v0.1.9", "取代"},
		"old_boss": {"v0.1.9", today, "取代"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, _, _ := mixOn(t, serverNow, c.desk, c.box, "--trust-refresh=200ms")
			boss := moveBoss(t, a)
			x, by := shareAdd(t, a.box, "图片压缩更小", a.proj[a.box], false), shareAdd(t, a.box, "发布新版本", a.proj[a.box], false)
			shareSays(t, a.desk, boss.ID, `[[rift start_task {"text":"查一下","todo_id":"`+x.ID+`"}]]`, "已派出")
			within(t, 90*time.Second, "it waits for the user", func() bool {
				got, _ := moveOn(a.box, x.ID)
				return got.Ready != "" && got.TaskID != "" && len(mixTold(a.desk, boss.ID, got.TaskID)) > 0
			})
			moveRests(t, a.desk, boss.ID)
			shareSays(t, a.desk, boss.ID, `[[rift change_todo {"todo_id":"`+x.ID+`","replaced_by":"`+by.ID+`"}]]`)
			within(t, 30*time.Second, "the user is asked", func() bool { got, _ := moveOn(a.box, x.ID); return got.ReplaceAsk != nil })
			a.desk.say(boss.ID, "图片压缩试过了，可以了")
			moveRests(t, a.desk, boss.ID)
			shareSays(t, a.desk, boss.ID, `[[rift change_todo {"todo_id":"`+x.ID+`","state":"done","said":"`+escaped("图片压缩试过了，可以了")+`"}]]`, c.want)
			got, _ := moveOn(a.box, x.ID)
			if ended := got.State != protocol.TodoDoing; ended != (name == "both_new") || !ended && got.ReplaceAsk == nil {
				t.Errorf("%s: %s %+v", name, got.State, got.ReplaceAsk)
			}
		})
	}
}

// The answer to a start got lost, and the client asks for the same under the same id: no release makes a second one.
func TestMixAwayTwice(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "v0.1.9", today} {
		t.Run(old, func(t *testing.T) {
			t.Parallel()
			a, _, _ := movePair(t, old)
			via := "/v1/devices/" + a.id[a.box]
			req := protocol.CreateTaskRequest{Workdir: a.proj[a.box], Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll, Prompt: "只做一份", ClientMsgID: "same"}
			var first protocol.Task
			if code := a.desk.do("POST", via+"/v1/tasks", req, &first); code/100 != 2 {
				t.Fatalf("create = %d", code)
			}
			for range 2 {
				if code, said := a.desk.try("POST", via+"/v1/tasks", req); code != 409 || !strings.Contains(said, "创建过") {
					t.Errorf("again = %d %s", code, said)
				}
			}
			var all []protocol.Task
			a.box.do("GET", "/v1/tasks", nil, &all)
			n := 0
			for _, x := range all {
				if x.Title == "只做一份" {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%d tasks", n)
			}
			// What is said twice under one id is there once.
			a.box.wait(first.ID, protocol.TaskIdle)
			for range 2 {
				if code, said := a.desk.try("POST", via+"/v1/tasks/"+first.ID+"/messages", protocol.SendMessageRequest{Text: "再说一句", ClientMsgID: "m"}); code/100 != 2 {
					t.Errorf("say = %d %s", code, said)
				}
				a.box.wait(first.ID, protocol.TaskIdle)
			}
			n = 0
			for _, e := range a.box.events(first.ID) {
				if e.Type == protocol.EventUserMessage && e.Text == "再说一句" {
					n++
				}
			}
			if n != 1 {
				t.Errorf("said %d times", n)
			}
		})
	}
}
