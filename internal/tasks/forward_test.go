package tasks

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/store"
)

// picture has the agent of a task in dir hand an image over and returns its address.
func (b *bossed) picture(t *testing.T, id, dir string) string {
	t.Helper()
	write(t, filepath.Join(dir, "plan.png"), pngHead)
	token := ""
	b.lockTask(t, id, func(x *task) { token = x.toolToken })
	got, err := b.m.PublishImage(context.Background(), token, filepath.Join(dir, "plan.png"))
	if err != nil {
		t.Fatal(err)
	}
	return got.URL
}

func show(url string) string { return "![图](" + url + ")" }

// shows has the user ask a task for a picture and the task answer with one; its id is returned.
func (b *bossed) shows(t *testing.T, id, dir string) string {
	t.Helper()
	url := b.picture(t, id, dir)
	b.send(t, id, "画好了 "+show(url))
	b.wait(t, id, protocol.TaskIdle)
	return strings.TrimPrefix(url, protocol.AttachmentURLPrefix)
}

// asks has the boss tell a task of its something, which the task repeats when it reports.
func (b *bossed) asks(t *testing.T, id, text string) string {
	t.Helper()
	n := len(b.told(t, b.boss.ID))
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text})
	return b.waitTold(t, b.boss.ID, n+1)[n].Text
}

func (b *bossed) child(t *testing.T) protocol.Task {
	t.Helper()
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "画设计图", Project: "app"})
	job := b.waitTold(t, b.boss.ID, 1)[0].From[0].TaskID
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	child, err := b.m.Task(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	return child
}

func imageIn(t *testing.T, text string) string {
	t.Helper()
	ids := imagesIn(text)
	if len(ids) != 1 {
		t.Fatalf("%d images in %q", len(ids), text)
	}
	return ids[0]
}

// seen is what the user gets to see of an image in a conversation.
func (b *bossed) seen(id, image string) error {
	_, rc, err := b.m.OpenShown(context.Background(), id, image)
	if err != nil {
		return err
	}
	defer rc.Close()
	if data, err := io.ReadAll(rc); err != nil || !bytes.Equal(data, pngHead) {
		return errors.Join(err, errors.New("not the image"))
	}
	return nil
}

func (b *bossed) copies(t *testing.T, id string) int {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(b.opt.DataDir, "attachments", id))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(ents)
}

// Whichever way a boss gets to know of an image, it is its own conversation's from then on, and there once.
func TestImagesComeAlongWithWhatABossIsTold(t *testing.T) {
	b := newBossed(t)
	child := b.child(t)
	url := b.picture(t, child.ID, b.app)
	theirs := strings.TrimPrefix(url, protocol.AttachmentURLPrefix)

	own := imageIn(t, b.asks(t, child.ID, "发图 "+show(url)))
	if own == theirs || b.copies(t, b.boss.ID) != 1 {
		t.Fatalf("the report has the task's own address, or no copy came along: %s", own)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if got := imageIn(t, lastAnswer(b.events(t, b.boss.ID))); got != own {
		t.Errorf("the boss passes on %s", got)
	}
	if got := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child.ID}); !strings.Contains(got, own) || strings.Contains(got, theirs) {
		t.Errorf("read_task: %s", got)
	}
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubAsk, TaskID: child.ID, Text: "是这张吗 " + show(url)})
	if got := imageIn(t, b.answer(t, b.boss.ID, 1).Text); got != own {
		t.Errorf("ask_task: %s", got)
	}
	b.must(t, child.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: b.boss.ID, Text: "先看这张 " + show(url)})
	if got := b.told(t, b.boss.ID); imageIn(t, got[len(got)-1].Text) != own {
		t.Errorf("message_task: %s", got[len(got)-1].Text)
	}
	if n := b.copies(t, b.boss.ID); n != 1 {
		t.Errorf("%d copies of one image", n)
	}

	// The task goes, the image stays.
	if _, err := b.m.SetArchived(context.Background(), child.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if err := b.seen(b.boss.ID, own); err != nil {
		t.Errorf("archived: %v", err)
	}
	if _, err := b.m.Delete(context.Background(), child.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.seen(b.boss.ID, own); err != nil {
		t.Errorf("deleted: %v", err)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if _, err := b.m.Delete(context.Background(), b.boss.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
	if n := b.copies(t, b.boss.ID); n != 0 {
		t.Errorf("%d copies are left of a conversation that is gone", n)
	}
}

// A boss may still write an address it learned otherwise: before copies were made, or, beside the boss's own
// conversation, from that. It shows as long as the image is there.
func TestAnAddressTheBossKnewBefore(t *testing.T) {
	b := newBossed(t)
	child := b.child(t)
	url := b.picture(t, child.ID, b.app)
	theirs := strings.TrimPrefix(url, protocol.AttachmentURLPrefix)
	own := imageIn(t, b.asks(t, child.ID, "发图 "+show(url)))
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{theirs, own} {
		if err := b.seen(chat.ID, id); err != nil {
			t.Errorf("beside the boss: %v", err)
		}
	}
	other := b.child2(t, "再画一张")
	late := b.shows(t, other.ID, b.app)
	if err := b.seen(b.boss.ID, late); err != nil {
		t.Fatalf("in what it did not hear of: %v", err)
	}
	if _, err := b.m.Delete(context.Background(), other.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.seen(b.boss.ID, late); err != nil {
		t.Errorf("once seen it is kept: %v", err)
	}
	if err := b.seen(chat.ID, late); !errors.Is(err, ErrAttachmentNotFound) {
		t.Errorf("never seen here, and gone: %v", err)
	}
}

func (b *bossed) child2(t *testing.T, text string) protocol.Task {
	t.Helper()
	old := b.workdir
	b.workdir = b.app
	defer func() { b.workdir = old }()
	x := b.begin(t, protocol.PermissionAuto, text, lineage{})
	b.wait(t, x.ID, protocol.TaskIdle)
	return x
}

// Knowing or guessing an address opens nothing that the boss could not have been shown.
func TestAddressesOpenNothingElse(t *testing.T) {
	b, other := two(t)
	ctx := context.Background()
	mine := b.child2(t, "我的")
	theirs := b.in(t, b.blog, "博客的事")
	kept := strings.TrimPrefix(b.picture(t, mine.ID, b.app), protocol.AttachmentURLPrefix)
	apart := b.shows(t, theirs.ID, b.blog)
	sent, err := b.m.UploadTaskAttachment(ctx, mine.ID, Creator{}, "note.txt", "", strings.NewReader("只给它看"))
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, mine.ID, "看 "+protocol.AttachmentURLPrefix+sent.ID)
	b.wait(t, mine.ID, protocol.TaskIdle)
	staged, err := b.m.UploadStaging(ctx, Creator{}, "a.png", "", bytes.NewReader(pngHead))
	if err != nil {
		t.Fatal(err)
	}
	for what, id := range map[string]string{
		"an image never handed over": kept, "another boss's task": apart, "a file": sent.ID, "not sent yet": staged.ID,
		"a guess": "a_0123456789abcdef", "a path": "../" + mine.ID + "/x", "hidden": ".x", "nothing": "",
	} {
		if err := b.seen(b.boss.ID, id); !errors.Is(err, ErrAttachmentNotFound) && !errors.Is(err, ErrImageGone) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := b.seen(other.ID, apart); err != nil {
		t.Errorf("its own boss: %v", err)
	}
	// The other way round, and by what one boss writes to the other.
	word := protocol.MessageFrom{TaskID: other.ID, Kind: protocol.MessageAsked}
	if err := b.m.opt.Store.QueueReports(ctx, b.boss.ID, 0, "q_1", show(protocol.AttachmentURLPrefix+apart), []protocol.MessageFrom{word}); err != nil {
		t.Fatal(err)
	}
	if err := b.seen(b.boss.ID, apart); err == nil {
		t.Error("another boss's word opens its task's image")
	}
	if n := b.copies(t, b.boss.ID); n != 0 {
		t.Errorf("%d copies were made", n)
	}
	// Named in what it is told by a task the image is not of.
	if got, _ := b.m.bring(ctx, b.boss.ID, protocol.MessageFrom{TaskID: mine.ID}, show(protocol.AttachmentURLPrefix+apart)); imageIn(t, got) != apart || b.copies(t, b.boss.ID) != 0 {
		t.Errorf("brought along: %s", got)
	}
}

// A shared user reads their own tasks; no address there leads to the owner's.
func TestASharedUsersConversationOpensOnlyItsOwn(t *testing.T) {
	e, share, _ := sharedEnv(t)
	e.m.Close()
	e.opt.AgentTools = &AgentTools{Command: "/bin/true", Socket: "/nowhere"}
	e.m = e.newManager(t)
	b := &bossed{hubEnv: &hubEnv{env: e}}
	mine := e.create(t, protocol.PermissionAuto, "我的")
	b.wait(t, mine.ID, protocol.TaskIdle)
	id := b.shows(t, mine.ID, e.workdir)
	amy, err := e.createAs(Creator{UserID: "u_amy", Name: "Amy"}, share, protocol.PermissionAsk, "看 "+show(protocol.AttachmentURLPrefix+id))
	if err != nil {
		t.Fatal(err)
	}
	b.wait(t, amy.ID, protocol.TaskIdle)
	if err := b.seen(amy.ID, id); !errors.Is(err, ErrAttachmentNotFound) {
		t.Errorf("a shared user sees it: %v", err)
	}
	if got, _ := b.m.bring(context.Background(), amy.ID, protocol.MessageFrom{TaskID: mine.ID}, show(protocol.AttachmentURLPrefix+id)); imageIn(t, got) != id {
		t.Errorf("brought along: %s", got)
	}
}

// farChild is a task of desk's boss on box, with an image box's agent has made but not shown yet.
func (l *lan) farChild(t *testing.T) (child protocol.Task, url string) {
	t.Helper()
	b := l.devs["box"]
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "画图", Project: "app", Device: "box"}); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	child = l.children("box", "desk")[0]
	b.wait(t, child.ID, protocol.TaskIdle)
	d := l.devs["desk"]
	d.waitTold(t, d.boss.ID, 1)
	d.wait(t, d.boss.ID, protocol.TaskIdle)
	return child, b.picture(t, child.ID, b.app)
}

func TestImagesOfAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	d := l.devs["desk"]
	child, url := l.farChild(t)
	theirs := strings.TrimPrefix(url, protocol.AttachmentURLPrefix)
	own := imageIn(t, d.asks(t, child.ID, "发图 "+show(url)))
	if got := d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child.ID}); !strings.Contains(got, own) || strings.Contains(got, theirs) {
		t.Errorf("read_task: %s", got)
	}
	d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubAsk, TaskID: child.ID, Text: "是这张吗 " + show(url)})
	if got := imageIn(t, d.answer(t, d.boss.ID, 1).Text); got != own {
		t.Errorf("ask_task: %s", got)
	}
	// What another boss wrote is no result: its images are its own business.
	kept := l.devs["box"].picture(t, child.ID, l.devs["box"].app)
	word := protocol.MessageFrom{TaskID: child.ID, DeviceID: "d_box", Kind: protocol.MessageAsked}
	if err := d.opt.Store.QueueReports(context.Background(), d.boss.ID, 0, "q_1", show(kept), []protocol.MessageFrom{word}); err != nil {
		t.Fatal(err)
	}
	d.send(t, d.boss.ID, "看看")
	eventuallyTrue(t, "it is in the conversation", func() bool { return strings.Contains(l.told("desk"), kept) })
	if err := d.seen(d.boss.ID, strings.TrimPrefix(kept, protocol.AttachmentURLPrefix)); !errors.Is(err, ErrAttachmentNotFound) {
		t.Errorf("by another boss's word: %v", err)
	}
	// Its device goes off, or for good.
	l.set(l.off, "box", true)
	if err := d.seen(d.boss.ID, own); err != nil {
		t.Errorf("with box off: %v", err)
	}
	// An address the device never told of is not asked for there.
	calls := len(l.calls)
	if err := d.seen(d.boss.ID, "a_0123456789abcdef"); !errors.Is(err, ErrAttachmentNotFound) || len(l.calls) != calls {
		t.Errorf("a guess: %v", err)
	}
}

func TestImagesThatCannotBeHadNow(t *testing.T) {
	l := newLan(t, "desk", "box")
	d, b := l.devs["desk"], l.devs["box"]
	l.blind = map[string]bool{}
	child, url := l.farChild(t)
	theirs := strings.TrimPrefix(url, protocol.AttachmentURLPrefix)
	l.set(l.blind, "box", true)
	if got := imageIn(t, d.asks(t, child.ID, "发图 "+show(url))); got != theirs {
		t.Fatalf("no copy, but its address changed to %s", got)
	}
	why := func(want string) {
		t.Helper()
		var ue *UserError
		if err := d.seen(d.boss.ID, theirs); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "图在「box」上") || !strings.Contains(ue.Msg, want) {
			t.Errorf("want %q: %v", want, err)
		}
	}
	why("没有回应")
	l.set(l.off, "box", true)
	why("连不上")
	l.set(l.gone, "box", true)
	why("连不上")
	l.set(l.gone, "box", false)
	l.set(l.off, "box", false)
	l.set(l.blind, "box", false)
	// The boss's work is kept to desk: nothing comes from box any more.
	d.set(t, "work", protocol.CategoryChange{Devices: &[]string{"d_desk"}})
	if err := d.seen(d.boss.ID, theirs); !errors.Is(err, ErrImageGone) {
		t.Errorf("from a device its work must not be on: %v", err)
	}
	d.set(t, "work", protocol.CategoryChange{Devices: &[]string{}})
	if err := d.seen(d.boss.ID, theirs); err != nil {
		t.Errorf("once box is back: %v", err)
	}

	second := b.picture(t, child.ID, b.app)
	l.set(l.blind, "box", true)
	d.wait(t, d.boss.ID, protocol.TaskIdle)
	d.asks(t, child.ID, "再发一张 "+show(second))
	l.set(l.blind, "box", false)
	if _, err := b.m.Delete(context.Background(), child.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.seen(d.boss.ID, strings.TrimPrefix(second, protocol.AttachmentURLPrefix)); !errors.Is(err, ErrImageGone) {
		t.Errorf("gone there: %v", err)
	}
}

// What another device sends is looked at again: only an image of the usual size and kind is kept.
func TestOnlyImagesAreTakenFromAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	d := l.devs["desk"]
	from := protocol.MessageFrom{TaskID: "t_1", DeviceID: "d_box", Kind: protocol.MessageDone}
	for name, sent := range map[string][]byte{
		"page.png": []byte("<html><script>x</script></html>"), "big.png": append(bytes.Clone(pngHead), make([]byte, MaxImageBytes)...),
		"x.svg": []byte("no svg"), "empty.png": {},
	} {
		l.mu.Lock()
		l.fake = &fakeImage{name, sent}
		l.mu.Unlock()
		if err := d.m.take(context.Background(), d.boss.ID, from, "a_1"); !errors.Is(err, ErrImageGone) {
			t.Errorf("%s: %v", name, err)
		}
	}
	l.mu.Lock()
	l.fake = &fakeImage{"../../evil.svg", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")}
	l.mu.Unlock()
	if err := d.m.take(context.Background(), d.boss.ID, from, "a_1"); err != nil {
		t.Fatal(err)
	}
	if rec, err := d.opt.Store.Attachment(context.Background(), copyID(d.boss.ID, "a_1")); err != nil || rec.Name != "evil.svg" || rec.MIME != "image/svg+xml" {
		t.Errorf("%+v %v", rec, err)
	}
}

// What a conversation beside the boss had not been told yet goes to the boss, with its images.
func TestImagesFollowAReportThatMoves(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	child := b.child(t)
	id := b.shows(t, child.ID, b.app)
	chat, err := b.m.StartBossChat(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.m.opt.Store.SetOwed(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	from := protocol.MessageFrom{TaskID: child.ID, Title: child.Title, Kind: protocol.MessageDone}
	if ok, err := b.m.opt.Store.Report(ctx, from.TaskID, false, store.Copy{ParentID: chat.ID, From: from, Text: show(protocol.AttachmentURLPrefix + id)}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	n := len(b.told(t, b.boss.ID))
	if _, err := b.m.SetArchived(ctx, chat.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if got := imageIn(t, b.waitTold(t, b.boss.ID, n+1)[n].Text); got != copyID(b.boss.ID, id) || b.seen(b.boss.ID, got) != nil {
		t.Errorf("the boss is told of %s", got)
	}
}

func TestClippedShowing(t *testing.T) {
	a, z := show(protocol.AttachmentURLPrefix+"a_1"), show(protocol.AttachmentURLPrefix+"a_2")
	long := strings.Repeat("长", 500)
	for name, c := range map[string]struct {
		in          string
		has, hasNot []string
	}{
		"short":             {"好 " + a, []string{a}, []string{"省略"}},
		"no images":         {long, []string{"省略"}, []string{"还有这些图"}},
		"shown at the top":  {a + long, []string{a, "省略"}, []string{"还有这些图"}},
		"left out":          {long + z, []string{"还有这些图", z}, nil},
		"one of each":       {a + long + z, []string{"还有这些图：\n" + z}, nil},
		"cut in the middle": {strings.Repeat("长", 290) + a + long, []string{"还有这些图", a}, nil},
	} {
		got := clippedShowing(c.in, 300)
		for _, s := range c.has {
			if !strings.Contains(got, s) {
				t.Errorf("%s: no %q in %q", name, s, got)
			}
		}
		for _, s := range c.hasNot {
			if strings.Contains(got, s) {
				t.Errorf("%s: %q in %q", name, s, got)
			}
		}
		// The device it goes to cuts it at the same length.
		if again := clipped(got, 300); strings.Contains(got, "还有这些图") && again != got {
			t.Errorf("%s: %d is too long", name, len([]rune(got)))
		}
	}
}

func TestAFailingDatabaseIsNotAMissingImage(t *testing.T) {
	b := newBossed(t)
	b.opt.Store.Close()
	if err := b.seen(b.boss.ID, "a_1"); err == nil || errors.Is(err, ErrAttachmentNotFound) || errors.Is(err, ErrImageGone) || errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
}
