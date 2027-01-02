package tasks

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
	reg "rift/internal/works"
)

// gated holds up the start of an agent in dir until it is told to go on.
type gated struct {
	agent.Adapter
	mu       sync.Mutex
	dir      string
	came, on chan struct{}
}

func (a *gated) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	a.mu.Lock()
	hold := a.dir != "" && spec.Workdir == a.dir
	a.mu.Unlock()
	if hold {
		close(a.came)
		<-a.on
	}
	return a.Adapter.Start(ctx, spec)
}

// mergedWork is a work of app and api whose first place is merged, with one task that changed it and one that only looks.
func mergedWork(t *testing.T, w *working) (x protocol.Work, one, eye protocol.Task) {
	t.Helper()
	x = w.make(t, "会员", putIn(protocol.WorkCopy, "app", "api")...)
	one, eye = w.into(t, x.ID, "app", "网页", "好"), w.into(t, x.ID, "", "看一眼", "好")
	w.wait(t, one.ID, protocol.TaskIdle)
	w.wait(t, eye.ID, protocol.TaskIdle)
	commitIn(t, x.Places[0].Dir, "yearly.txt")
	gitIn(t, w.app, "merge", "-q", "--ff-only", x.Places[0].Branch)
	return x, one, eye
}

// A riftd that was stopped in the middle of archiving goes on with it when it is back. Nobody begins in those folders before
// that is over, whichever way, and what they were told is kept.
func TestNobodyBeginsWhereArchivingGoesOn(t *testing.T) {
	w := newWorking(t, 8)
	ctx := context.Background()
	x, one, eye := mergedWork(t, w)
	w.m.Close()
	// Something large to delete, as when its dependencies are installed.
	for i := range 400 {
		dir := mkdir(t, filepath.Join(x.Places[0].Dir, "node_modules", "p"+randHex(4)))
		writeFile(t, filepath.Join(dir, "index.js"), strings.Repeat("x", i))
	}
	writeFile(t, filepath.Join(w.app, ".git", "info", "exclude"), "node_modules\n")
	openWorks(t, &w.opt)
	if _, err := w.opt.Works.Change(x.ID, 0, func(k *reg.Work) (bool, error) {
		k.Closing = &reg.Closing{Goes: []string{"p1", "p2"}, At: k.CreatedAt}
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
	w.m = w.newManager(t)
	for _, id := range []string{one.ID, eye.ID, x.Talk.TaskID} {
		if _, err := w.m.Send(ctx, id, protocol.SendMessageRequest{Text: goesOn, ClientMsgID: "late " + id}); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	eventuallyTrue(t, "it is archived", func() bool { return w.work(t, x.ID).ArchivedAt != "" })
	eventuallyTrue(t, "its tasks are as well", func() bool {
		return w.task(t, one.ID).Archived && w.task(t, eye.ID).Archived && w.task(t, x.Talk.TaskID).Archived
	})
	if !missing(x.Places[0].Dir) {
		t.Error("its folder is still there")
	}
	still(t, "one is at work where nothing is left", func() bool {
		return !slices.ContainsFunc([]string{one.ID, eye.ID, x.Talk.TaskID}, func(id string) bool { return active(&task{t: w.task(t, id)}) })
	})
	for _, id := range []string{one.ID, eye.ID, x.Talk.TaskID} {
		q, err := w.st.Queue(ctx, id)
		// Its conversation may have had a result waiting already.
		if err != nil || !slices.ContainsFunc(q, func(x protocol.QueuedMessage) bool { return x.Text == goesOn }) {
			t.Errorf("what %s was told: %+v %v", id, q, err)
		}
	}
}

// One that is only just starting is not at work yet as far as anyone can see.
func TestArchivingWaitsForWhoIsJustStarting(t *testing.T) {
	g := &gated{came: make(chan struct{}), on: make(chan struct{})}
	w := newWorking(t, 8, func(o *Options) {
		g.Adapter = o.Adapters[0]
		o.Adapters = []agent.Adapter{g}
	})
	ctx := context.Background()
	x, one, _ := mergedWork(t, w)
	w.again(t)
	g.mu.Lock()
	g.dir = one.Workdir
	g.mu.Unlock()
	sent := make(chan error, 1)
	go func() {
		_, err := w.m.Send(ctx, one.ID, protocol.SendMessageRequest{Text: goesOn, ClientMsgID: "just"})
		sent <- err
	}()
	<-g.came
	done := make(chan error, 1)
	go func() {
		_, err := w.m.ArchiveWork(ctx, x.ID, protocol.ArchiveWorkRequest{Version: w.opt.Works.All()[0].Version, Confirm: true})
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	close(g.on)
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || missing(x.Places[0].Dir) || w.work(t, x.ID).ArchivedAt != "" {
		t.Errorf("archived under who was starting: %v", err)
	}
	w.runs(t, one.ID)
}
