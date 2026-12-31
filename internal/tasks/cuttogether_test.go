package tasks

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/wake"
)

// napping gives the computer of b a clock with which it can sleep.
func (h *hubEnv) napping(t *testing.T) *bed {
	t.Helper()
	b := &bed{wall: time.Now()}
	h.m.Close()
	h.opt.Clock = b.clock
	h.m = h.newManager(t)
	h.send(t, h.boss.ID, "你好")
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	return b
}

// What waits for the user to say whether it goes on is left alone by all but the user, who is told what it is.
func TestCleaningAsksAboutWhatWasCutOff(t *testing.T) {
	d := newTidy(t)
	b := d.napping(t)
	d.turnOn(t)
	ctx := context.Background()
	x := d.over(t, "cut")
	d.send(t, x.ID, "[[retry 0 10 100]]")
	cut := d.slept(t, b, x.ID)
	c, _ := d.cats.Get("work")
	j, err := d.m.judge(ctx, x.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, by := range []protocol.CleanedBy{protocol.CleanedByRift, protocol.CleanedByBoss} {
		if why := d.m.keeps(j, c, by); !strings.Contains(why, "被打断") {
			t.Errorf("%s keeps it because %q", by, why)
		}
	}
	d.later(30 * 24 * time.Hour)
	d.intact(t, "cut off", x)
	if it := d.item(t, x.ID); it.State != protocol.CleanOpen || it.FinishedAt != "" || !slices.ContainsFunc(it.Why, func(s string) bool { return strings.Contains(s, "你还没决定要不要继续") }) {
		t.Errorf("the user is told %+v", it)
	}

	// Waiting for the network it is as good as at work.
	going := *cut.CutOff
	going.Going = true
	set := func(c *protocol.CutOff) {
		t.Helper()
		var err error
		d.lockTask(t, x.ID, func(y *task) { err = d.m.setCut(ctx, y, c) })
		if err != nil {
			t.Fatal(err)
		}
	}
	set(&going)
	if got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: x.ID, Lose: true}}); err != nil || got.Outcomes[0].Done || !strings.Contains(got.Outcomes[0].Why, "网络") {
		t.Errorf("about to go on: %+v %v", got, err)
	}
	set(cut.CutOff)

	if got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: x.ID}}); err != nil || !got.Outcomes[0].Done {
		t.Fatalf("picked by the user: %+v %v", got, err)
	}
	if !d.gone(t, x) || !missing(x.Workdir) {
		t.Error("it is still there")
	}
	list, err := d.m.Cleanable(ctx, "work", false)
	if err != nil || len(list.Records) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	back, err := d.m.Restore(ctx, "work", list.Records[0].ID)
	if err != nil || back.CutOff == nil || back.CutOff.ID != cut.CutOff.ID {
		t.Fatalf("brought back as %+v %v", back, err)
	}
	if got, err := d.m.Continue(ctx, x.ID, cut.CutOff.ID); err != nil || got.Status != protocol.TaskRunning {
		t.Fatalf("%+v %v", got, err)
	}
}

// Only the user has a task go on that they stopped or that was cut off: what a boss writes to it waits, also over a
// restart, and is worked on once and in order after they said so.
func TestABossDoesNotGetRoundTheUser(t *testing.T) {
	for _, again := range []bool{false, true} {
		h := newBossed(t)
		b := h.napping(t)
		ctx := context.Background()
		given := []protocol.Task{h.child(t)}
		h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "写说明", Project: "app"})
		second := h.waitTold(t, h.boss.ID, 2)[1].From[0].TaskID
		h.wait(t, h.boss.ID, protocol.TaskIdle)
		given = append(given, h.wait(t, second, protocol.TaskIdle))
		stopped, cutOff := given[0], given[1]
		h.send(t, stopped.ID, "[[slow 60000]]")
		h.wait(t, stopped.ID, protocol.TaskRunning)
		if err := h.m.Interrupt(ctx, stopped.ID); err != nil {
			t.Fatal(err)
		}
		h.wait(t, stopped.ID, protocol.TaskInterrupted)
		h.send(t, cutOff.ID, "[[retry 0 10 100]]")
		h.slept(t, b, cutOff.ID)

		was := len(h.told(t, stopped.ID)) + len(h.told(t, cutOff.ID))
		// Nor by stopping first what does not run.
		if _, err := h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: cutOff.ID}); err == nil {
			t.Error("stopped what does not run")
		}
		for x, why := range map[string]string{stopped.ID: "这是用户停下的", cutOff.ID: "被打断了"} {
			for _, text := range []string{"先做甲", "再做乙"} {
				mentions(t, h.apartTo(t, x, text), "没有开始", why, "先问用户", "“继续”")
			}
		}
		if again {
			h.m.Close()
			h.m = h.newManager(t)
		}
		time.Sleep(200 * time.Millisecond)
		for _, x := range given {
			if got, err := h.m.Task(ctx, x.ID); err != nil || got.Status != protocol.TaskInterrupted {
				t.Errorf("after a restart %v: %+v %v", again, got, err)
			}
		}
		if n := len(h.told(t, stopped.ID)) + len(h.told(t, cutOff.ID)); n != was {
			t.Errorf("after a restart %v: %d messages got through", again, n-was)
		}
		now, err := h.m.Task(ctx, cutOff.ID)
		if err != nil || now.CutOff == nil {
			t.Fatalf("%+v %v", now, err)
		}
		n := len(h.told(t, cutOff.ID))
		if _, err := h.m.Continue(ctx, cutOff.ID, now.CutOff.ID); err != nil {
			t.Fatal(err)
		}
		eventuallyTrue(t, "both are worked on", func() bool { return len(h.told(t, cutOff.ID)) == n+2 })
		if got := h.told(t, cutOff.ID)[n:]; !strings.Contains(got[0].Text, "先做甲") || !strings.Contains(got[1].Text, "再做乙") {
			t.Errorf("%+v", got)
		}
	}
}

// A yes to something major starts its work, and no more than that: the boss it was cut off from waits for its own.
func TestAYesDoesNotWakeABossThatWasCutOff(t *testing.T) {
	h := newBossed(t)
	b := h.napping(t)
	x := h.brings(t, "删掉旧数据")
	if err := h.giveOut(x.ID, "删掉旧数据，先备份"); err == nil {
		t.Fatal("begun without a yes")
	}
	h.send(t, h.boss.ID, "[[retry 0 10 100]]")
	cut := h.slept(t, b, h.boss.ID)
	h.say(t, h.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "the work begins", func() bool { return len(h.workers(t)) == 1 })
	time.Sleep(200 * time.Millisecond)
	if got, err := h.m.Task(context.Background(), h.boss.ID); err != nil || got.CutOff == nil || got.CutOff.ID != cut.CutOff.ID {
		t.Fatalf("the boss: %+v %v", got, err)
	}
	if _, err := h.m.Continue(context.Background(), h.boss.ID, cut.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "the boss hears of the yes", func() bool { return len(h.answers(t)) > 0 })
}

// Going on is still about what the user said, with the images they sent along.
func TestImagesStillGoAlongAfterGoingOn(t *testing.T) {
	h := newBossed(t)
	b := h.napping(t)
	child := h.child(t)
	// What is written below it for the image must not become part of its numbers.
	h.sends(t, h.boss.ID, "[[retry 0 10 100 ]]", "bug.png")
	cut := h.slept(t, b, h.boss.ID)
	h.m.Close()
	h.m = h.newManager(t)
	if _, err := h.m.Continue(context.Background(), h.boss.ID, cut.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "照图修"})
	eventuallyTrue(t, "the image is there", func() bool { return slices.Contains(imagesOf(h.events(t, child.ID)), "bug.png") })
}

// What a boss was shown is its own: cleaning the task takes the folder, not the image.
func TestImagesStayAfterCleaning(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "drawn")
	url := d.picture(t, x.ID, x.Workdir)
	own := imageIn(t, d.asks(t, x.ID, "发图 "+show(url)))
	d.wait(t, d.boss.ID, protocol.TaskIdle)
	d.settled(t, x.ID)
	d.right(t, x)
	if err := os.Remove(x.Workdir + "/plan.png"); err != nil {
		t.Fatal(err)
	}
	if got, err := d.m.Clean(context.Background(), "work", []protocol.CleanPick{{TaskID: x.ID}}); err != nil || !got.Outcomes[0].Done {
		t.Fatalf("%+v %v", got, err)
	}
	if !missing(x.Workdir) {
		t.Fatal("its folder is still there")
	}
	for _, id := range []string{own, strings.TrimPrefix(url, protocol.AttachmentURLPrefix)} {
		if err := d.seen(d.boss.ID, id); err != nil {
			t.Errorf("the user: %v", err)
		}
		if err := d.looks(t, d.boss.ID, id); err != nil {
			t.Errorf("the boss: %v", err)
		}
	}
}

// Being told to stop is not being cut off, whatever becomes of the turn: nothing brings it up to go on, not even all at
// once with the others.
func TestWhatWasToldToStopIsNotCutOff(t *testing.T) {
	ctx := context.Background()
	for _, who := range []string{"user", "boss"} {
		stop := func(t *testing.T, h *hubEnv, id string) {
			t.Helper()
			if who == "boss" {
				h.stop(t, id)
			} else if err := h.m.Interrupt(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		t.Run(who+", and the computer is gone at once", func(t *testing.T) {
			ad := &scriptedAdapter{}
			h, child := scriptedHub(t, ad)
			stop(t, h, child.ID)
			h.tellTo(t, child.ID, "新的")
			was, err := h.m.Task(ctx, child.ID)
			if err != nil || was.Status != protocol.TaskRunning {
				t.Fatalf("%+v %v", was, err)
			}
			h.m.Close()
			if _, err := h.st.UpdateTask(ctx, was); err != nil {
				t.Fatal(err)
			}
			h.m = h.newManager(t)
			if who == "boss" {
				// That is what its boss had wanted already.
				eventuallyTrue(t, "it is at the new thing", func() bool { return slices.Equal(h.got(t, child.ID), []string{"新的"}) })
				return
			}
			h.staysAt(t, child.ID, protocol.TaskInterrupted)
			if got, err := h.m.Task(ctx, child.ID); err != nil || got.CutOff != nil {
				t.Errorf("%+v %v", got, err)
			}
		})
		t.Run(who+", and it sleeps while the agent goes on by itself", func(t *testing.T) {
			ad := &scriptedAdapter{}
			h, child := scriptedHub(t, ad)
			b := &bed{wall: time.Now()}
			h.m.naps = wake.New(b.clock)
			inBackground(t, h, ad, child.ID, func() { stop(t, h, child.ID) })
			ad.sess.events <- protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "u", AgentTaskID: "b", StepStatus: protocol.StepCompleted}
			ad.sess.events <- says
			h.wait(t, child.ID, protocol.TaskRunning)
			b.asleep(8 * time.Hour)
			h.m.naps.Look()
			for _, ev := range []protocol.Event{noAnswer, apiError, badEnd} {
				ad.sess.events <- ev
			}
			h.wait(t, child.ID, protocol.TaskError)
			if got, err := h.m.Task(ctx, child.ID); err != nil || got.CutOff != nil {
				t.Errorf("%+v %v", got, err)
			}
			mentions(t, h.tellTo(t, child.ID, "新的"), "没有开始")
			h.staysAt(t, child.ID, protocol.TaskError)
		})
	}
}

// What a boss sends to work that was cut off before it even began waits with it, and comes after it.
func TestCutOffBeforeItBegan(t *testing.T) {
	h := newHub(t)
	h.withScript(t, "echo run >> runs; [ $(wc -l < runs) -gt 1 ] || sleep 20")
	child := h.begin(t, protocol.PermissionAll, "最初的", lineage{parent: h.boss.ID})
	eventuallyTrue(t, "the script runs", func() bool { return h.runs(t) == 1 })
	h.tellTo(t, child.ID, "还有这个")
	h.restart(t)
	h.send(t, h.boss.ID, "你好")
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	mentions(t, h.apartTo(t, child.ID, "再加这个"), "没有开始", "被打断了", "“继续”")
	got, err := h.m.Task(context.Background(), child.ID)
	if err != nil || got.CutOff == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := h.m.Continue(context.Background(), child.ID, got.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	h.waitGot(t, child.ID, "还有这个", "再加这个")
}

// What has to wait for the user's yes begins with the images that were there when the boss asked, once they gave it.
func TestApprovedWorkHasItsImages(t *testing.T) {
	b := newBossed(t)
	x := b.brings(t, "照图改登录页")
	b.sends(t, b.boss.ID, "照这张改", "login.png")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if err := b.giveOut(x.ID, "照图改"); !isUserError(err) {
		t.Fatalf("given away without the user: %v", err)
	}
	if n := len(b.workers(t)); n != 0 {
		t.Fatalf("%d tasks before the user agreed", n)
	}
	b.send(t, b.boss.ID, "先说别的")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.say(t, b.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "it begins with the image", func() bool {
		w := b.workers(t)
		return len(w) == 1 && slices.Equal(imagesOf(b.events(t, w[0].ID)), []string{"login.png"})
	})
}
