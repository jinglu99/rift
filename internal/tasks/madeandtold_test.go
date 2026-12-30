package tasks

import (
	"context"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// What a talk beside the boss has made and done stays with it, also when that is on another device, and both know of the
// new project from then on.
func TestATalkHasAProjectMadeAndHearsOfTheWorkInIt(t *testing.T) {
	for _, on := range []string{"", "box"} {
		t.Run("on "+on, func(t *testing.T) {
			l := newHomes(t, "desk", "box")
			desk := l.devs["desk"]
			l.restart("desk")
			chat := desk.beside(t, "单聊里说的")
			desk.m.surveyProjects()

			req := newOne(notes, on)
			desk.consents(t, chat.ID, req)
			desk.must(t, chat.ID, req)
			for _, id := range []string{chat.ID, desk.boss.ID} {
				if line, n := lineOf(l.guide("desk", id), "- 读书笔记："); n != 1 || on != "" && !strings.Contains(line, "「box」（") {
					t.Errorf("%s is told of it %d times: %q", id, n, line)
				}
			}

			desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "先搭个网页", Title: "网页", Project: "读书笔记"})
			hears(t, desk.hubEnv, chat.ID, "先搭个网页")
			hearsNothing(t, desk.hubEnv, desk.boss.ID, "先搭个网页")
			eventuallyTrue(t, "the boss's own conversation has a line on it", func() bool { return desk.linesOn(t, chat.ID) == 1 })
		})
	}
}

// A project made from a talk does not disturb the boss in the middle of a turn, nor lose what waits or is said into it.
func TestAProjectMadeMeanwhileDoesNotDisturbTheBoss(t *testing.T) {
	for _, on := range []string{"", "box"} {
		t.Run("on "+on, func(t *testing.T) {
			l := newHomes(t, "desk", "box")
			desk, ctx := l.devs["desk"], context.Background()
			l.restart("desk")
			chat := desk.beside(t, "单聊里说的")
			desk.m.surveyProjects()
			sess := func() (s any) {
				desk.lockBoss(t, func(x *task) { s = x.sess })
				return s
			}
			turns := func() int { return len(find(desk.events(t, desk.boss.ID), protocol.EventTurnDone)) }
			desk.send(t, desk.boss.ID, "先认识一下")
			desk.wait(t, desk.boss.ID, protocol.TaskIdle)
			before, n := sess(), turns()

			desk.send(t, desk.boss.ID, "[[slow 2000]]")
			desk.wait(t, desk.boss.ID, protocol.TaskRunning)
			if r, err := desk.m.Send(ctx, desk.boss.ID, protocol.SendMessageRequest{Text: "排着的这句", ClientMsgID: "queued", Mode: protocol.SendQueue}); err != nil || r.Queued == nil {
				t.Fatalf("it does not wait its turn: %+v %v", r, err)
			}
			req := newOne(notes, on)
			desk.consents(t, chat.ID, req)
			desk.must(t, chat.ID, req)
			if _, err := desk.m.Send(ctx, desk.boss.ID, protocol.SendMessageRequest{Text: "插进来的这句", ClientMsgID: "steered", Mode: protocol.SendSteer}); err != nil {
				t.Fatal(err)
			}
			if sess() != before || turns() != n {
				t.Error("it was disturbed in the middle of a turn")
			}
			said := func(word string) (c int) {
				for _, ev := range find(desk.events(t, desk.boss.ID), protocol.EventUserMessage) {
					c += strings.Count(ev.Text, word)
				}
				return c
			}
			eventuallyTrue(t, "it is given both", func() bool { return said("排着的这句") == 1 && said("插进来的这句") == 1 })
			desk.wait(t, desk.boss.ID, protocol.TaskIdle)
			if sess() == before {
				t.Error("what waited did not go to one that knows of the project")
			}
			for _, ev := range desk.events(t, desk.boss.ID) {
				if ev.Type == protocol.EventError || ev.Type == protocol.EventStatus && (ev.Status == protocol.TaskInterrupted || ev.Status == protocol.TaskError) {
					t.Errorf("it was cut off: %+v", ev)
				}
			}
			desk.send(t, desk.boss.ID, "[[history]]")
			desk.wait(t, desk.boss.ID, protocol.TaskIdle)
			if last := lastAnswer(desk.events(t, desk.boss.ID)); !strings.Contains(last, "先认识一下") || !strings.Contains(last, "排着的这句") {
				t.Errorf("it forgot what was said: %q", last)
			}
		})
	}
}

// What a talk brought up and the user approved begins on the device it named, and what comes of it is for that talk.
func TestATalkHearsOfWhatWasApprovedForAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk := l.devs["desk"]
	l.restart("desk")
	chat := desk.beside(t, "单聊里说的")
	title := "删掉旧的登录方式"
	desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: &title, Text: ptr("老用户要重新登录一次"), Major: ptr("删掉的收不回来"), Project: ptr("app")}})
	list, err := desk.m.Todos(context.Background(), "", 0)
	if err != nil || len(list.Todos) != 1 {
		t.Fatalf("%+v %v", list.Todos, err)
	}
	id := list.Todos[0].ID
	has(t, "before the yes", desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: fullWords, TodoID: id, Device: "box"}), "还没有派出")
	desk.say(t, desk.at(t, id), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "it was given to box", func() bool {
		all, err := l.devs["box"].m.Tasks(context.Background())
		for _, x := range all {
			if err == nil && x.ParentTaskID == chat.ID && x.ParentDeviceID == "d_desk" {
				return true
			}
		}
		return false
	})
	eventuallyTrue(t, "the talk hears what came of it", func() bool {
		for _, ev := range desk.told(t, chat.ID) {
			if len(resultsIn(ev.From)) > 0 {
				return true
			}
		}
		return false
	})
	for _, ev := range desk.told(t, desk.boss.ID) {
		if len(resultsIn(ev.From)) > 0 {
			t.Errorf("the boss's own conversation was told: %s", ev.Text)
		}
	}
	eventuallyTrue(t, "the boss's own conversation has a line on it", func() bool { return desk.linesOn(t, chat.ID) == 1 })
}
