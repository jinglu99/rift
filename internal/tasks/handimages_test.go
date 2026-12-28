package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/agenttools"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// looks has the agent of a task look at an image, as its tool does.
func (b *bossed) looks(t *testing.T, id, address string) error {
	t.Helper()
	token := ""
	b.lockTask(t, id, func(x *task) { token = x.toolToken })
	_, data, err := b.m.ViewImage(context.Background(), token, address)
	if err == nil && !bytes.Equal(data, pngHead) {
		err = errors.New("not the image")
	}
	return err
}

// sends has the user write to a conversation with files.
func (b *bossed) sends(t *testing.T, id, text string, files ...string) []protocol.AttachmentRef {
	t.Helper()
	ctx := context.Background()
	var refs []protocol.AttachmentRef
	var ids []string
	for _, name := range files {
		data := pngHead
		if !strings.HasSuffix(name, ".png") {
			data = []byte("something else: " + name)
		}
		ref, err := b.m.UploadTaskAttachment(ctx, id, Creator{}, name, "", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		refs, ids = append(refs, ref), append(ids, ref.ID)
	}
	msgN++
	if _, err := b.m.Send(ctx, id, protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint("h", msgN), AttachmentIDs: ids}); err != nil {
		t.Fatal(err)
	}
	return refs
}

func imagesOf(evs []protocol.Event) (names []string) {
	for _, ev := range evs {
		if ev.Type == protocol.EventUserMessage && len(ev.From) > 0 {
			for _, a := range ev.Attachments {
				names = append(names, a.Name)
			}
		}
	}
	return names
}

func TestABossLooksAtImages(t *testing.T) {
	b, other := two(t)
	child := b.child(t)
	url := b.picture(t, child.ID, b.app)
	theirs := b.in(t, b.blog, "博客的事")
	apart := protocol.AttachmentURLPrefix + b.shows(t, theirs.ID, b.blog)
	kept := b.picture(t, child.ID, b.app)

	told := b.asks(t, child.ID, "发图 "+show(url))
	own := protocol.AttachmentURLPrefix + imageIn(t, told)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	for _, address := range []string{own, url, show(own), " " + imageIn(t, told) + " "} {
		if err := b.looks(t, b.boss.ID, address); err != nil {
			t.Errorf("%q: %v", address, err)
		}
	}
	note, err := b.m.UploadTaskAttachment(context.Background(), b.boss.ID, Creator{}, "note.txt", "", strings.NewReader("只是文字"))
	if err != nil {
		t.Fatal(err)
	}
	for what, address := range map[string]string{
		"another boss's": apart, "never handed over": kept, "a guess": protocol.AttachmentURLPrefix + "a_0123456789abcdef",
		"a file of the task": filepath.Join(b.app, "plan.png"), "outside": "/etc/hosts", "no image": protocol.AttachmentURLPrefix + note.ID, "nothing": "",
	} {
		if err := b.looks(t, b.boss.ID, address); !isUserError(err) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := b.looks(t, other.ID, own); !isUserError(err) {
		t.Errorf("the other boss: %v", err)
	}
	if _, _, err := b.m.ViewImage(context.Background(), "", own); !errors.Is(err, ErrAgentToken) {
		t.Errorf("no token: %v", err)
	}
}

func TestWhoIsGivenTheToolForImages(t *testing.T) {
	b := newBossed(t)
	b.lockBoss(t, func(x *task) {
		if got, why := b.m.decide(x, policy.ViewImage, map[string]any{"image": "x"}); got != policy.Allow {
			t.Errorf("a boss: %s %s", got, why)
		}
		has := func() bool {
			return slices.Contains(strings.Split(b.m.hubToolsOf(x), ","), agenttools.ViewImageName)
		}
		if !has() {
			t.Error("a boss has not got it")
		}
		x.t.Agent = protocol.AgentAntigravity
		if has() {
			t.Error("agy has")
		}
		x.t.Agent, x.t.CreatedBy = protocol.AgentClaudeCode, "u_amy"
		if has() {
			t.Error("a shared user's agent has")
		}
		if got, _ := b.m.decide(x, policy.ViewImage, map[string]any{"image": "x"}); got != policy.Deny {
			t.Errorf("a shared user's agent: %s", got)
		}
		x.t.CreatedBy = ""
	})
}

// A boss reads what the user attached to its own conversation, and still nothing of others.
func TestABossReadsWhatIsAttachedToItsConversation(t *testing.T) {
	b := newBossed(t)
	child := b.child(t)
	ref := b.sends(t, b.boss.ID, "看看", "notes.txt")[0]
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if _, err := b.m.UploadTaskAttachment(context.Background(), child.ID, Creator{}, "theirs.txt", "", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(b.opt.DataDir, "attachments")
	theirs, _ := filepath.Glob(filepath.Join(dir, child.ID, "*theirs.txt"))
	b.lockBoss(t, func(x *task) {
		for p, want := range map[string]policy.Outcome{
			filepath.Join(dir, b.boss.ID, ref.ID+"-notes.txt"): policy.Allow, theirs[0]: policy.Deny, dir: policy.Deny, filepath.Join(b.opt.DataDir, "agent-tools", b.boss.ID+".json"): policy.Deny,
		} {
			if got, _ := b.m.decide(x, "Read", map[string]any{"file_path": p}); got != want {
				t.Errorf("%s: %s", p, got)
			}
		}
	})
}

// What the user shows a boss goes along with what the boss gives away and writes because of it, here; later on it goes
// where the boss names it.
func TestTheUsersImagesGoAlong(t *testing.T) {
	b := newBossed(t)
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "先做别的", Project: "app"})
	first := b.waitTold(t, b.boss.ID, 1)[0].From[0].TaskID
	b.wait(t, b.boss.ID, protocol.TaskIdle)

	sent := b.sends(t, b.boss.ID, "[[slow 1500]]", "bug.png", "photo.heic", "log.txt")
	out := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: first, Text: "照图修"})
	if !strings.Contains(out, "没有带过去") || !strings.Contains(out, "photo.heic") || strings.Contains(out, "bug.png") {
		t.Errorf("the boss is told %q", out)
	}
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "照图做个新的", Project: "app"})
	all, err := b.m.Tasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second := all[slices.IndexFunc(all, func(x protocol.Task) bool { return x.Title == "照图做个新的" })].ID
	for _, id := range []string{first, second} {
		eventuallyTrue(t, "the image is there", func() bool { return slices.Equal(imagesOf(b.events(t, id)), []string{"bug.png"}) })
		got := b.told(t, id)
		msg := got[len(got)-1]
		if address := protocol.AttachmentURLPrefix + msg.Attachments[0].ID; !strings.Contains(msg.Text, "![bug.png]("+address+")") {
			t.Errorf("it cannot tell which image it is: %q", msg.Text)
		}
		if err := b.looks(t, id, msg.Attachments[0].ID); err != nil {
			t.Errorf("its agent: %v", err)
		}
		if n := b.copies(t, id); n != 1 {
			t.Errorf("%d files", n)
		}
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if last := lastAnswer(b.events(t, b.boss.ID)); strings.Contains(last, "log.txt") {
		t.Errorf("a file is no image: %q", last)
	}

	// The next thing the user says came without it.
	b.wait(t, first, protocol.TaskIdle)
	b.send(t, b.boss.ID, "[[slow 1500]]")
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: first, Text: "再快一点"})
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: first, Text: "就是这张 " + protocol.AttachmentURLPrefix + sent[0].ID})
	eventuallyTrue(t, "both arrive", func() bool { return len(b.told(t, first)) == 4 })
	got := b.told(t, first)
	if len(got[2].Attachments) != 0 || len(got[3].Attachments) != 1 || !strings.Contains(got[3].Text, copyID(first, sent[0].ID)) {
		t.Errorf("%+v\n%+v", got[2], got[3])
	}
}

// The user did not send what a task's word brings: a boss that acts on that sends only what it names.
func TestImagesOfTasksGoWhereTheBossSendsThem(t *testing.T) {
	b := newBossed(t)
	child := b.child(t)
	b.sends(t, b.boss.ID, "看", "bug.png")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	url := b.picture(t, child.ID, b.app)
	b.must(t, child.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: b.boss.ID, Text: "[[slow 1500]] " + show(url)})
	told := b.told(t, b.boss.ID)
	msg := told[len(told)-1]
	if len(msg.Attachments) != 1 || msg.Attachments[0].Name != "plan.png" {
		t.Fatalf("the boss does not see it: %+v", msg)
	}
	x := b.child2(t, "另一件")
	gives := protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: x.ID, Text: "没有图"}
	b.lockBoss(t, func(x *task) { x.t.PermissionMode = protocol.PermissionAll })
	b.must(t, b.boss.ID, gives)
	gives.Text = "照这张 " + show(protocol.AttachmentURLPrefix+msg.Attachments[0].ID)
	b.must(t, b.boss.ID, gives)
	eventuallyTrue(t, "both arrive", func() bool { return len(b.told(t, x.ID)) == 2 })
	if got := b.told(t, x.ID); len(got[0].Attachments) != 0 || len(got[1].Attachments) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestNamingAnImageHandsOverNothingElse(t *testing.T) {
	b := newBossed(t)
	child := b.child(t)
	theirs := b.in(t, b.blog, "博客的事")
	apart := protocol.AttachmentURLPrefix + b.shows(t, theirs.ID, b.blog)
	n := b.copies(t, child.ID)
	out := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "看 " + show(apart), Images: []string{strings.TrimPrefix(apart, protocol.AttachmentURLPrefix)}})
	if !strings.Contains(out, "没有带过去") || !strings.Contains(out, "不是你能看的") || b.copies(t, child.ID) != n {
		t.Errorf("%q", out)
	}
	var many []string
	for range MaxMessageAttachments + 1 {
		many = append(many, show(b.picture(t, child.ID, b.app)))
	}
	b.asks(t, child.ID, strings.Join(many, " "))
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	out = b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "照这些做 " + strings.Join(many, " "), Project: "app"})
	if !strings.Contains(out, "一次最多带 5 张") {
		t.Errorf("%q", out)
	}
	all, _ := b.m.Tasks(context.Background())
	job := all[slices.IndexFunc(all, func(x protocol.Task) bool { return strings.HasPrefix(x.Title, "照这些做") })].ID
	if got := imagesOf(b.events(t, job)); len(got) != MaxMessageAttachments {
		t.Errorf("%d images", len(got))
	}
}

func TestImagesGoToAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.blind = map[string]bool{}
	d, b := l.devs["desk"], l.devs["box"]
	child, url := l.farChild(t)
	d.asks(t, child.ID, "发图 "+show(url))
	d.wait(t, d.boss.ID, protocol.TaskIdle)
	if err := d.looks(t, d.boss.ID, url); err != nil {
		t.Errorf("the boss does not see box's image: %v", err)
	}

	d.sends(t, d.boss.ID, "[[slow 3000]]", "bug.png")
	write := protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "照图修"}
	start := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "照图做个新的", Project: "app", Device: "box"}
	for _, req := range []protocol.AgentHubRequest{write, start} {
		if out := d.must(t, d.boss.ID, req); strings.Contains(out, "没有带到") {
			t.Errorf("%s: %q", req.Action, out)
		}
	}
	job := func() string {
		kids := l.children("box", "desk")
		if i := slices.IndexFunc(kids, func(x protocol.Task) bool { return x.Title == "照图做个新的" }); i >= 0 {
			return kids[i].ID
		}
		return ""
	}
	for _, id := range []string{child.ID, job()} {
		eventuallyTrue(t, "it is on box", func() bool { return slices.Equal(imagesOf(b.events(t, id)), []string{"bug.png"}) })
	}

	// desk cannot be asked for it, as when the way back is cut, or box has a Rift from before: the boss is told.
	l.set(l.blind, "desk", true)
	if out := d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "没有图的那个", Project: "app", Device: "box"}); !strings.Contains(out, "有 1 张图没有带到「box」") {
		t.Errorf("%q", out)
	}
	d.wait(t, d.boss.ID, protocol.TaskIdle)
}

func TestTheBossIsToldWhyItCannotSee(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.blind = map[string]bool{"box": true}
	d := l.devs["desk"]
	child, url := l.farChild(t)
	d.asks(t, child.ID, "发图 "+show(url))
	d.wait(t, d.boss.ID, protocol.TaskIdle)
	if out := d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child.ID}); !strings.Contains(out, "有图没取到，不是没有图") {
		t.Errorf("read_task: %s", out)
	}
	l.set(l.off, "box", true)
	if err := d.looks(t, d.boss.ID, url); !isUserError(err) || !strings.Contains(err.Error(), "图在「box」上，现在连不上") {
		t.Errorf("%v", err)
	}
	l.set(l.off, "box", false)
	l.set(l.blind, "box", false)
	if err := d.looks(t, d.boss.ID, url); err != nil {
		t.Errorf("once it is back: %v", err)
	}
}

// The result of looking at an image has that image, not a second file of it.
func TestLookingKeepsNoSecondCopy(t *testing.T) {
	b := newBossed(t)
	child := b.child(t)
	url := b.picture(t, child.ID, b.app)
	own := imageIn(t, b.asks(t, child.ID, show(url)))
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	n := b.copies(t, b.boss.ID)
	b.lockBoss(t, func(x *task) {
		for _, ev := range []protocol.Event{
			{Type: protocol.EventToolCall, ToolUseID: "u1", Tool: policy.ViewImage, Input: map[string]any{"image": url}},
			{Type: protocol.EventToolResult, ToolUseID: "u1", Images: []protocol.InlineImage{{Data: pngHead}}},
		} {
			if err := b.m.handle(context.Background(), x, x.sess, ev); err != nil {
				t.Fatal(err)
			}
		}
	})
	res := find(b.events(t, b.boss.ID), protocol.EventToolResult)
	if got := res[len(res)-1].Attachments; len(got) != 1 || got[0].ID != own || b.copies(t, b.boss.ID) != n {
		t.Errorf("%+v, %d files", got, b.copies(t, b.boss.ID))
	}
}

// Taking back a message leaves the images other messages show.
func TestAnImageShownTwiceSurvivesWithdrawing(t *testing.T) {
	b := newBossed(t)
	child := b.child(t)
	url := b.picture(t, child.ID, b.app)
	own := imageIn(t, b.asks(t, child.ID, show(url)))
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.send(t, b.boss.ID, "[[slow 3000]]")
	b.must(t, child.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: b.boss.ID, Text: "又是它 " + show(url)})
	q, err := b.opt.Store.Queue(context.Background(), b.boss.ID)
	if err != nil || len(q) != 1 || len(q[0].Attachments) != 1 {
		t.Fatalf("%+v %v", q, err)
	}
	if err := b.m.WithdrawQueued(context.Background(), b.boss.ID, q[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, rc, err := b.m.OpenAttachment(context.Background(), b.boss.ID, own); err != nil {
		t.Error(err)
	} else {
		_ = rc.Close()
	}
}
