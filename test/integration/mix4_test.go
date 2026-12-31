//go:build realtime

package integration

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixFirstTurns: a fork, a rewound task and a talk beside a boss whose first turn an earlier version was ended in the
// middle of (decision 0276). cut is taken up by today's at once; broken was tried again on the earlier one before.
func TestMixFirstTurns(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		for _, how := range []string{"cut", "broken"} {
			t.Run(old+"_"+how, func(t *testing.T) {
				t.Parallel()
				r := prepareRiftd(t, mixBuild(t, old), nil)
				log := &lockedBuffer{}
				r.stderr = log
				t.Cleanup(func() {
					if t.Failed() {
						t.Log(log.String())
					}
				})
				r.start()
				dir := r.addProject()
				task := func() string {
					var made protocol.Task
					if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
						PermissionMode: protocol.PermissionAsk, Prompt: "前情", ClientMsgID: fmt.Sprint(time.Now().UnixNano())}, &made); code/100 != 2 {
						t.Fatalf("create: %d", code)
					}
					r.answered(made.ID, 1)
					return made.ID
				}
				var fork, boss, chat protocol.Task
				src := task()
				if code := r.do("POST", "/v1/tasks/"+src+"/fork", protocol.ForkTaskRequest{AtSeq: lastOf(r.events(src), protocol.EventTurnDone).Seq, ClientMsgID: "f"}, &fork); code/100 != 2 {
					t.Fatalf("fork: %d", code)
				}
				back := task()
				r.say(back, "不要的")
				at := lastOf(r.answered(back, 2), protocol.EventUserMessage).Seq
				if code := r.do("POST", "/v1/tasks/"+back+"/rewind", protocol.RewindRequest{AtSeq: at, Conversation: true}, nil); code != 200 {
					t.Fatalf("rewind: %d", code)
				}
				if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
					t.Fatalf("start the boss: %d", code)
				}
				r.say(boss.ID, "前情")
				r.answered(boss.ID, 1)
				if code := r.do("POST", "/v1/categories/work/chats", nil, &chat); code/100 != 2 {
					t.Fatalf("start a talk beside it: %d", code)
				}
				written := func() int {
					found, err := filepath.Glob(filepath.Join(r.home(), ".claude", "projects", "*", "*.jsonl"))
					if err != nil {
						t.Fatal(err)
					}
					return len(found)
				}
				ids := map[string]string{"a fork": fork.ID, "a rewound task": back, "a talk beside a boss": chat.ID}
				all := written() + len(ids)
				for _, id := range ids {
					r.say(id, "[[slow 9000]]")
				}
				within(t, 15*time.Second, "they are written down", func() bool { return written() >= all })
				r.stop()
				ended := func(id string) (n int) {
					for _, ev := range r.events(id) {
						if ev.Type == protocol.EventTurnDone {
							n++
						}
					}
					return n
				}
				fails := func(id string) (n int) {
					for _, ev := range r.events(id) {
						if ev.Type == protocol.EventError {
							n++
						}
					}
					return n
				}
				if how == "broken" {
					r.start()
					for who, id := range ids {
						r.wait(id, protocol.TaskInterrupted)
						n := fails(id)
						r.say(id, "没人理的一句")
						within(t, 20*time.Second, who+" fails on the earlier one", func() bool { return fails(id) > n })
						t.Logf("NOTE %s on %s: %q", who, old, lastOf(r.events(id), protocol.EventError).Text)
					}
					r.stop()
				}
				r.bin = mixBuild(t, today).bin
				r.start()
				for who, id := range ids {
					n := ended(id)
					r.say(id, "接着")
					r.answered(id, n+1)
					r.say(id, "[[history]]")
					got := lastOf(r.answered(id, n+2), protocol.EventAssistantText).Text
					t.Logf("NOTE %s: %q", who, got)
					if !strings.HasPrefix(got, "历史：前情 | ") {
						t.Errorf("%s knows %q", who, got)
					}
					if how == "broken" && strings.Count(got, "没人理的一句") != 1 {
						t.Errorf("%s was told %d times what went nowhere: %q", who, strings.Count(got, "没人理的一句"), got)
					}
				}
			})
		}
	}
}

// TestMixEnded: something finished is ended without a check and taken back again (decision 0273), from either and on either.
func TestMixEnded(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		for _, c := range [][2]string{{today, old}, {old, today}} {
			t.Run(c[0]+"_has_the_board_"+c[1]+"_ends", func(t *testing.T) {
				t.Parallel()
				a := mixTwo(t, serverNow, c[0], c[1])
				repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
				if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
					t.Fatalf("sort the project = %d", code)
				}
				boss := lineBoss(t, a.desk, 3)
				a.desk.say(boss.ID, `[[rift start_task {"text":"[[edit one.go package x]]","project":"proj","title":"看一眼"}]]`)
				via := "/v1/devices/" + a.id[a.desk]
				var was protocol.Todo
				within(t, 60*time.Second, "it is finished", func() bool {
					was = lineTodo(a.box, via, "看一眼")
					return was.Result != "" && was.TaskID != "" && (c[0] == "v0.1.6" || was.Shows == protocol.ColumnFinished)
				})
				a.desk.wait(was.TaskID, protocol.TaskIdle)
				a.desk.wait(boss.ID, protocol.TaskIdle)
				was = lineTodo(a.box, via, "看一眼")
				done, next, none := protocol.TodoDone, protocol.TodoNext, ""
				var now protocol.Todo
				if code := a.box.do("PATCH", via+"/v1/todos/"+was.ID, protocol.TodoChange{Version: was.Version, State: &done}, &now); code != 200 || now.State != done || now.DoneAt == "" {
					t.Fatalf("end it = %d %+v", code, now)
				}
				if code := a.box.do("PATCH", via+"/v1/todos/"+was.ID, protocol.TodoChange{Version: was.Version, State: &done}, nil); code/100 != 4 {
					t.Errorf("ended twice from the same state = %d", code)
				}
				if code := a.box.do("PATCH", via+"/v1/todos/"+was.ID, protocol.TodoChange{Version: now.Version, State: &next, RemindAt: &none}, &now); code != 200 {
					t.Fatalf("take it back = %d", code)
				}
				if now.State != was.State || now.Column != was.Column || now.TaskID != was.TaskID || now.Result != was.Result {
					t.Errorf("it was %+v\nand is %+v", was, now)
				}
			})
		}
	}
}
