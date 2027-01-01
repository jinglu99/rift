package tasks

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/store"
)

// refill puts things into the store as they would be there once riftd starts, and has the boss ready again.
func (b *bossed) refill(t *testing.T, fill func(st *store.Store)) {
	t.Helper()
	b.m.Close()
	fill(b.opt.Store)
	b.m = b.newManager(t)
	b.send(t, b.boss.ID, "在吗")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
}

func (b *bossed) put(t *testing.T, st *store.Store, x protocol.Task) {
	t.Helper()
	x.Workdir, x.Agent = orElse(x.Workdir, b.app), protocol.AgentClaudeCode
	x.PermissionMode = protocol.PermissionAuto
	if x.Status == "" {
		x.Status = protocol.TaskIdle
	}
	if _, err := st.CreateTask(context.Background(), x); err != nil {
		t.Fatal(err)
	}
}

func (b *bossed) stand(t *testing.T, st *store.Store, x protocol.Todo) {
	t.Helper()
	x.Project, x.AddedBy = orElse(x.Project, b.app), &protocol.MessageFrom{TaskID: b.boss.ID}
	if _, err := st.AddTodo(context.Background(), x); err != nil {
		t.Fatal(err)
	}
}

func (b *bossed) list(t *testing.T, req protocol.AgentHubRequest) string {
	t.Helper()
	req.Action = protocol.HubList
	return b.must(t, b.boss.ID, req)
}

func (b *bossed) board(t *testing.T, req protocol.AgentHubRequest) string {
	t.Helper()
	req.Action = protocol.HubTodos
	return b.must(t, b.boss.ID, req)
}

// between is what stands under a heading.
func between(text, head string) string {
	_, after, ok := strings.Cut(text, "## "+head)
	if !ok {
		return ""
	}
	before, _, _ := strings.Cut(after, "\n## ")
	return before
}

// openOnes are tasks older than all others that still need somebody, by why.
func (b *bossed) openOnes(t *testing.T, st *store.Store, of string) map[string]string {
	t.Helper()
	ctx := context.Background()
	id := func(s string) string { return "t_" + of + s }
	ones := map[string]string{id("error"): "出错了", id("stopped"): "停下了", id("shows"): "等用户看或测", id("choose"): "要用户定：用哪张图", id("unchecked"): "还没检查",
		id("queued"): "还有 1 条消息排着", id("stuck"): "卡在：没有账号", id("replaced"): "等用户同意由另一件取代"}
	b.put(t, st, protocol.Task{ID: id("error"), Title: "出错的一件", Status: protocol.TaskError, LastError: "没有额度"})
	b.put(t, st, protocol.Task{ID: id("stopped"), Title: "停下的一件", Status: protocol.TaskInterrupted})
	for _, x := range []struct {
		is string
		as protocol.Todo
	}{
		{"shows", protocol.Todo{Ready: "打开首页看看"}}, {"choose", protocol.Todo{Ready: "看三张图", Decide: ptr("用哪张图")}}, {"unchecked", protocol.Todo{Rested: true, Result: "写好了"}},
		{"replaced", protocol.Todo{ReplaceAsk: &protocol.TodoRef{ID: "todo_0a", Title: "另一件"}}},
	} {
		// What no boss gave away goes to the user as soon as it is done.
		b.put(t, st, protocol.Task{ID: id(x.is), Title: x.is + "的一件", ParentTaskID: b.boss.ID})
		x.as.ID, x.as.Title, x.as.State, x.as.TaskID = "todo_"+of+x.is, x.is+"的一件", protocol.TodoDoing, id(x.is)
		b.stand(t, st, x.as)
	}
	// It changed code, which somebody has to check.
	if _, err := st.AppendEvent(ctx, protocol.Event{TaskID: id("unchecked"), Type: protocol.EventToolCall, Tool: "Edit", Input: map[string]any{"file_path": filepath.Join(b.app, "main.go")}}); err != nil {
		t.Fatal(err)
	}
	b.put(t, st, protocol.Task{ID: id("queued"), Title: "有话排着的一件"})
	if _, err := st.Enqueue(ctx, id("queued"), "q_"+of, "还要改一处"); err != nil {
		t.Fatal(err)
	}
	b.put(t, st, protocol.Task{ID: id("stuck"), Title: "卡住的一件"})
	if _, err := st.SetCard(ctx, id("stuck"), protocol.TaskCard{Did: []string{"看过一遍"}, Blocked: "没有账号"}); err != nil {
		t.Fatal(err)
	}
	return ones
}

func (b *bossed) oldOnes(t *testing.T, st *store.Store, of string, n int) {
	t.Helper()
	for i := range n {
		id := fmt.Sprintf("t_%sold%02d", of, i)
		b.put(t, st, protocol.Task{ID: id, Title: fmt.Sprintf("做完的第 %02d 件", i)})
		if _, err := st.SetCard(context.Background(), id, protocol.TaskCard{Did: []string{"先做了这个", "又做了那个"}, Doing: "收尾"}); err != nil {
			t.Fatal(err)
		}
	}
}

// Whatever still needs somebody is listed, however old it is; of the rest only the last, and how many more there are.
func TestTheListLeavesOutOnlyWhatIsOver(t *testing.T) {
	b := newBossed(t)
	// What is in line would begin by itself.
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Queue: ptr(false)}}); err != nil {
		t.Fatal(err)
	}
	var ones map[string]string
	b.refill(t, func(st *store.Store) {
		ones = b.openOnes(t, st, "")
		// Ended on the board, it needs nobody.
		b.put(t, st, protocol.Task{ID: "t_ended", Title: "停下又收走的", Status: protocol.TaskInterrupted})
		b.stand(t, st, protocol.Todo{ID: "todo_0e", Title: "停下又收走的", State: protocol.TodoDone, TaskID: "t_ended", DoneAt: time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)})
		b.oldOnes(t, st, "", 30)
		b.stand(t, st, protocol.Todo{ID: "todo_0f", Title: "排着队的一件", State: protocol.TodoNext, Queue: &protocol.TodoQueue{At: 1, Start: protocol.KeptStart{Caller: protocol.HubCaller{TaskID: b.boss.ID, CategoryID: "work", Mode: protocol.PermissionAuto}}}})
	})
	text := b.list(t, protocol.AgentHubRequest{})
	open := between(text, "还没了结的")
	for id, why := range ones {
		if !strings.Contains(open, id+"「") {
			t.Errorf("%s is not listed as open:\n%s", id, text)
		} else if _, after, _ := strings.Cut(open, id+"「"); !strings.Contains(strings.SplitN(after, "\n- ", 2)[0], why) {
			t.Errorf("%s does not say %q", id, why)
		}
	}
	has(t, "the list", text, fmt.Sprintf("还没了结的（%d 件）", len(ones)), "更早的还有 26 件没列出（这一轮做完了 25、停下了 1）", allWord, "1 件在排队，没有开始：「排着队的一件」", notOrders)
	if n := strings.Count(between(text, "最近做完的"), "\n- "); n != recentDone {
		t.Errorf("%d that are over", n)
	}
	has(t, "the last of them", text, "t_old29", "又做了那个", "在做：收尾")
	hasNot(t, "the last of them", text, "t_old24", "先做了这个", "t_ended")

	// A search has its limit as well, and says so.
	found := b.list(t, protocol.AgentHubRequest{Query: "的一件"})
	for id := range ones {
		has(t, "a search", found, id)
	}
	found = b.list(t, protocol.AgentHubRequest{Query: "做完的第"})
	if n := strings.Count(found, "它自己说"); n != recentFound {
		t.Errorf("a search tells of %d in full", n)
	}
	has(t, "a search", found, "t_old05「", "更早的还有 5 件没列出")
	has(t, "one", b.list(t, protocol.AgentHubRequest{Query: "第 03 件"}), "t_old03", "又做了那个")
	hasNot(t, "one", b.list(t, protocol.AgentHubRequest{Query: "第 03 件"}), "没列出", "排着队的一件")
	inProject := b.list(t, protocol.AgentHubRequest{Project: "app"})
	has(t, "a project", inProject, "更早的还有 26 件没列出", "t_stopped", "t_unchecked")

	// By the word that is said there, all of them, and only by name.
	all := b.list(t, protocol.AgentHubRequest{Query: allWord})
	for i := range 30 {
		has(t, "all", all, fmt.Sprintf("t_old%02d「", i))
	}
	has(t, "all", all, "t_ended", "t_stuck")
	hasNot(t, "all", all, "又做了那个", "没列出")
	has(t, "nothing", b.list(t, protocol.AgentHubRequest{Query: "没有这样的"}), "没有符合的任务")
}

// What was ended long ago does not settle what went wrong since.
func TestWhatWentWrongSinceItWasEndedIsListed(t *testing.T) {
	b := newBossed(t)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	cases := map[string]struct {
		status protocol.TaskStatus
		state  protocol.TodoState
		done   string
		open   bool
	}{
		"t_errsince": {protocol.TaskError, protocol.TodoDone, "2020-01-01T00:00:00Z", true}, "t_errbefore": {protocol.TaskError, protocol.TodoDone, at(time.Hour), false},
		"t_cutsince": {protocol.TaskInterrupted, protocol.TodoDone, "2020-01-01T00:00:00Z", true}, "t_cutbefore": {protocol.TaskInterrupted, protocol.TodoDone, at(time.Hour), false},
		"t_stucksince": {protocol.TaskIdle, protocol.TodoDropped, "2020-01-01T00:00:00Z", true}, "t_stuckbefore": {protocol.TaskIdle, protocol.TodoDropped, at(time.Hour), false},
		// To put it down is what stopped it, a moment later.
		"t_cutbythat": {protocol.TaskInterrupted, protocol.TodoDropped, at(-20 * time.Second), false}, "t_errafter": {protocol.TaskError, protocol.TodoDropped, at(-20 * time.Second), true},
		"t_unknown": {protocol.TaskError, protocol.TodoDone, "", true},
	}
	b.refill(t, func(st *store.Store) {
		n := 0
		for id, c := range cases {
			n++
			b.put(t, st, protocol.Task{ID: id, Title: "一件", Status: c.status})
			b.stand(t, st, protocol.Todo{ID: fmt.Sprintf("todo_%02x", n), Title: "一件", State: c.state, TaskID: id, DoneAt: c.done})
			if c.status == protocol.TaskIdle {
				if _, err := st.SetCard(context.Background(), id, protocol.TaskCard{Blocked: "没有账号"}); err != nil {
					t.Fatal(err)
				}
			}
		}
		b.oldOnes(t, st, "", recentDone)
	})
	open := between(b.list(t, protocol.AgentHubRequest{}), "还没了结的")
	for id, c := range cases {
		if got := strings.Contains(open, id+"「"); got != c.open {
			t.Errorf("%s is listed as open: %v", id, got)
		}
	}
}

// Taken up again, what a task did before is its own once more, though it has begun another: both are said.
func TestATaskWithTwoThingsSaysBoth(t *testing.T) {
	b := newBossed(t)
	b.refill(t, func(st *store.Store) {
		b.put(t, st, protocol.Task{ID: "t_two", Title: "两件的", ParentTaskID: b.boss.ID})
		b.stand(t, st, protocol.Todo{ID: "todo_0a", Title: "先做的图", State: protocol.TodoDone, TaskID: "t_two", DoneAt: "2020-01-01T00:00:00Z", Decide: ptr("用哪张图")})
		b.stand(t, st, protocol.Todo{ID: "todo_0b", Title: "后做的字", State: protocol.TodoDoing, TaskID: "t_two", Ready: "看看", Decide: ptr("用哪种字")})
	})
	if _, err := b.m.ChangeTodo(context.Background(), "todo_0a", protocol.TodoChange{State: ptr(protocol.TodoNext)}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.m.ChangeTodo(context.Background(), "todo_0a", protocol.TodoChange{Ready: ptr("看三张图")}); err != nil {
		t.Fatal(err)
	}
	has(t, "both", b.list(t, protocol.AgentHubRequest{}), "「先做的图」等用户看或测，要用户定：用哪张图", "「后做的字」等用户看或测，要用户定：用哪种字")
}

// More than are listed in full are there by name, and more than that are counted by how they are.
func TestManyOpenOnesAreCounted(t *testing.T) {
	b := newBossed(t)
	b.refill(t, func(st *store.Store) {
		for i := range openShown + namesFound + 5 {
			b.put(t, st, protocol.Task{ID: fmt.Sprintf("t_e%03d", i), Title: "出错的", Status: protocol.TaskError})
		}
	})
	text := b.list(t, protocol.AgentHubRequest{})
	if n := strings.Count(text, "- t_e"); n != openShown+namesFound {
		t.Errorf("%d listed", n)
	}
	has(t, "the list", text, "还没了结的还有 5 件没列出（出错了 5）")
	many := b.list(t, protocol.AgentHubRequest{Query: "出错"})
	if n := strings.Count(many, "- t_e"); n != openShown+2*namesFound && !strings.Contains(many, "没列出") && n != openShown+namesFound+5 {
		t.Errorf("%d found, and nothing said of the rest", n)
	}
}

func TestSearchCountsWhatItLeavesOut(t *testing.T) {
	b := newBossed(t)
	b.refill(t, func(st *store.Store) { b.oldOnes(t, st, "", recentFound+namesFound+7) })
	has(t, "a search", b.list(t, protocol.AgentHubRequest{Query: "做完"}), "更早的还有 7 件没列出", "更具体")
}

// The other devices: one of today, one with a Rift from before, one that is off.
func TestTheListOfOtherDevices(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	ones := map[string]map[string]string{}
	for _, n := range []string{"box", "rack"} {
		b := l.devs[n]
		b.m.Close()
		ones[n] = b.openOnes(t, b.opt.Store, n)
		b.oldOnes(t, b.opt.Store, n, 30)
		l.restart(n)
	}
	l.restart("desk")
	l.set(l.wordy, "rack", true)
	list := protocol.AgentHubRequest{Action: protocol.HubList}
	text := l.reads("desk", list)
	_, box, _ := strings.Cut(text, "# 「box」")
	box, rack, ok := strings.Cut(box, "# 「rack」")
	if !ok {
		t.Fatal(text)
	}
	for id, why := range ones["box"] {
		has(t, "box", box, id+"「", why)
	}
	has(t, "box", box, "更早的还有", "这一轮做完了")
	// An older one does not say what the board says of those that are done, so it is said that this is not known.
	for _, id := range []string{"t_rackerror", "t_rackstopped", "t_rackstuck"} {
		has(t, "rack", between(rack, "还没了结的"), id)
	}
	has(t, "rack", rack, "卡在：没有账号", "更早的还有", "「rack」上的 Rift 是旧版", "list_todos", notOrders)
	for n, s := range map[string]string{"box": box, "rack": rack} {
		hasNot(t, n, s, "old10")
		if c := strings.Count(s, "- t_"); c > len(ones[n])+recentDone+1 {
			t.Errorf("%s lists %d", n, c)
		}
	}
	list.Query = allWord
	all := l.reads("desk", list)
	for i := range 30 {
		has(t, "all", all, fmt.Sprintf("t_boxold%02d「", i), fmt.Sprintf("t_rackold%02d「", i))
	}
	list.Query = "第 07 件"
	has(t, "a search", l.reads("desk", list), "t_boxold07", "t_rackold07", "又做了那个")

	l.set(l.off, "box", true)
	l.set(l.mute, "rack", true)
	list.Query = ""
	has(t, "those that say nothing", l.reads("desk", list), "「box」离线，看不到", "没有回应，看不到")
}

// More than fifty on an older device: what it says it left out is passed on.
func TestWhatAnOlderDeviceLeftOutIsSaid(t *testing.T) {
	l := newLan(t, "desk", "box")
	b := l.devs["box"]
	b.m.Close()
	b.oldOnes(t, b.opt.Store, "box", hubListed+9)
	l.restart("box")
	l.restart("desk")
	l.set(l.wordy, "box", true)
	has(t, "box", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubList}), cutList)

	odd := "- t_1「甲」这一轮做完了；刚刚\n- t_2「乙」一种没听说过的样子；刚刚\n有一行别的\n\n" + notOrders
	has(t, "a line it does not know", listShortened(odd, "box", protocol.AgentHubRequest{}), "t_1", "t_2「乙」一种没听说过的样子", "有一行别的")
	more := "- t_1「甲」停下了；刚刚\n  它自己说（刚刚）：做过：一。在做：二\n第二行。卡在：等一个「账号」\n还要等\n\n" + notOrders
	has(t, "what it is stuck on", listShortened(more, "box", protocol.AgentHubRequest{}), "卡在：等一个「账号」\n还要等")
}

func TestWhatATaskIsStuckOnIsNeverCut(t *testing.T) {
	stuck := strings.Repeat("等", cardLine)
	line := "  它自己说（刚刚）：做过：" + strings.Repeat("做", cardLine) + "。在做：" + strings.Repeat("在", cardLine) + "。卡在：" + stuck + "\n"
	got := briefCard(line, cardShown)
	if !strings.Contains(got, "卡在："+stuck) || utf8.RuneCountInString(got) > cardLine+cardShown+30 || !strings.Contains(got, "后面省略") {
		t.Errorf("%d: %s", utf8.RuneCountInString(got), got)
	}
	if got := briefCard("  它自己说（刚刚）：卡在：没有账号\n", cardOver); got != "  它自己说（刚刚）：卡在：没有账号\n" {
		t.Errorf("%q", got)
	}
}

// fillBoard has something in every column, much of it long.
func (b *bossed) fillBoard(t *testing.T, st *store.Store, of string) {
	t.Helper()
	long := strings.Repeat("说得很细。", 100)
	add := func(name string, n int, x protocol.Todo) {
		for i := range n {
			x.ID, x.Title = fmt.Sprintf("todo_%s%s%02x", of, name, i), fmt.Sprintf("%s的 %02d", name, i)
			x.Text, x.Why, x.Note, x.Result = "说明"+long, "为什么"+long, "备注"+name, ""
			b.stand(t, st, x)
		}
	}
	add("aa", 2, protocol.Todo{State: protocol.TodoNext, Major: "收不回来"})
	add("bb", 8, protocol.Todo{State: protocol.TodoNext})
	add("cc", 12, protocol.Todo{State: protocol.TodoLater})
	add("dd", 1, protocol.Todo{State: protocol.TodoLater, Major: "要花钱"})
	add("ee", 25, protocol.Todo{State: protocol.TodoDone})
	add("ff", 1, protocol.Todo{State: protocol.TodoDropped})
}

func TestTheBoardSaysMuchOnlyOfWhatIsNotOver(t *testing.T) {
	b := newBossed(t)
	b.refill(t, func(st *store.Store) {
		b.openOnes(t, st, "")
		b.fillBoard(t, st, "")
	})
	text := b.board(t, protocol.AgentHubRequest{})
	waits, ends, next := between(text, nowWaits), between(text, nowEnds), between(text, nowNext)
	has(t, "what waits", waits, "todo_aa00", "todo_aa01", "重大，因为：收不回来", "等用户批准", "todo_shows", "要用户定：用哪张图", "todo_replaced")
	has(t, "what is not checked", ends, "todo_unchecked")
	for i := range 8 {
		has(t, "what comes next", next, fmt.Sprintf("todo_bb%02x", i))
	}
	has(t, "what comes next", next, "\n  说明：说明说得很细", "备注：备注bb")
	hasNot(t, "what comes next", text, "为什么说得")
	later, over := between(text, nowLater), between(text, nowOver)
	has(t, "what is put aside", later, "（13 件，只列名字", "todo_dd00「dd的 00」；项目 app；重大")
	for i := range 12 {
		has(t, "what is put aside", later, fmt.Sprintf("todo_cc%02x「", i))
	}
	has(t, "what is over", over, "（26 件，只列名字", "todo_ff00", userDropped, "还有 16 件没列出")
	hasNot(t, "names only", later+over, "说得很细", "备注")
	has(t, "how to read on", text, boardHint, allWord)

	// By its name all of it is there.
	one := b.board(t, protocol.AgentHubRequest{Query: "cc的 03"})
	has(t, "one of them", one, "todo_cc03", "说明：说明"+strings.Repeat("说得很细。", 100), "为什么：为什么", "备注：备注cc")
	many := b.board(t, protocol.AgentHubRequest{Query: "ee的"})
	if n := strings.Count(many, "说明："); n != recentFound {
		t.Errorf("%d in full", n)
	}
	if n := strings.Count(many, "- todo_ee"); n != 25 {
		t.Errorf("%d by name", n)
	}
	hasNot(t, "a search that names all", many, "没列出")
	all := b.board(t, protocol.AgentHubRequest{Query: allWord})
	for i := range 25 {
		has(t, "all", all, fmt.Sprintf("todo_ee%02x「", i))
	}
	hasNot(t, "all", all, "没列出")
}

func TestMoreThanIsCountedIsSaidToBeMore(t *testing.T) {
	b := newBossed(t)
	b.refill(t, func(st *store.Store) {
		for i := range doneCounted + 3 {
			b.stand(t, st, protocol.Todo{ID: fmt.Sprintf("todo_%03x", i), Title: "结束的", State: protocol.TodoDone})
		}
	})
	has(t, "the board", b.board(t, protocol.AgentHubRequest{}), fmt.Sprintf("（%d 件以上", doneCounted), "件以上没列出")
	has(t, "a search", b.board(t, protocol.AgentHubRequest{Query: "结束"}), "没列出")
	if got := column(nowOver, nil, true, protocol.AgentHubRequest{}, false); !strings.Contains(got, "没有都看过") {
		t.Errorf("%q", got)
	}
}

func TestTheBoardOfAnOlderDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	b := l.devs["box"]
	b.m.Close()
	b.openOnes(t, b.opt.Store, "b")
	b.fillBoard(t, b.opt.Store, "b")
	l.restart("box")
	l.restart("desk")
	ask := protocol.AgentHubRequest{Action: protocol.HubTodos}
	today := l.reads("desk", ask)
	l.set(l.wordy, "box", true)
	before := l.reads("desk", ask)
	for n, text := range map[string]string{"today": today, "before": before} {
		_, text, _ = strings.Cut(text, "# 「box」")
		has(t, n, between(text, nowWaits), "todo_baa00", "todo_baa01", "重大，因为：收不回来", "等用户批准", "todo_bshows", "要用户定：用哪张图", "todo_breplaced")
		has(t, n, between(text, nowEnds), "todo_bunchecked")
		has(t, n, between(text, nowNext), "todo_bbb00", "todo_bbb07", "备注bb")
		has(t, n, between(text, nowLater), "13 件，只列名字", "todo_bcc0b", "todo_bdd00")
		has(t, n, between(text, nowOver), "todo_bff00", userDropped)
		hasNot(t, n, between(text, nowLater)+between(text, nowOver), "说得很细")
		has(t, n, text, boardHint, notOrders)
		if c := utf8.RuneCountInString(text); c > 6000 {
			t.Errorf("%s: %d characters", n, c)
		}
	}
	has(t, "an older one has no more", before, "件以上")
	ask.Query = "cc的 03"
	has(t, "one of them", l.reads("desk", ask), "todo_bcc03", "说得很细", "为什么")

	// What the user put aside there is still not begun under another name: riftd itself reads it all.
	for _, wordy := range []bool{true, false} {
		l.set(l.wordy, "box", wordy)
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Project: "app", Text: "做", Title: "dd的 00"}); !isUserError(err) || !strings.Contains(err.Error(), "先放下了") {
			t.Errorf("wordy %v: %v", wordy, err)
		}
	}
	odd := "## 等用户\n- todo_ab「甲」；等用户批准\n  没见过的一行：" + strings.Repeat("长", 900) + "\n## 没见过的一栏\n- todo_ac「乙」\n  说明：" + strings.Repeat("细", 900)
	if got := boardShortened(odd, protocol.AgentHubRequest{}); !strings.Contains(got, strings.Repeat("长", 900)) || !strings.Contains(got, "没见过的一栏") || !strings.Contains(got, "todo_ac") {
		t.Errorf("a line it does not know is gone: %s", got)
	}
}

// longReport is what a task writes at the end: what matters stands between much that does not.
func longReport() string {
	return "首页改好了，两端一致，推到 feat/home。\n\n## 改了什么\n\n" + plainWork(60) + "\n## 没验的\n\n- 折叠屏\n\n要你定：按钮放左边还是右边？\n\n## 细节\n\n" + plainWork(60) + "\n最后一行在这。"
}

// The agent gets what matters of a long result; the conversation has all of it, and so does the agent when it asks.
func TestALongResultComesInShort(t *testing.T) {
	b := newBossed(t)
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Project: "app", Text: longReport()})
	got := b.waitTold(t, b.boss.ID, 1)[0]
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	child := got.From[0].TaskID
	has(t, "the conversation", got.Text, "第 30 处", "第 60 处", "要你定")
	// The fake agent repeats what it got.
	said := find(b.events(t, b.boss.ID), protocol.EventAssistantText)
	heard := said[len(said)-1].Text
	has(t, "the agent", heard, "首页改好了，两端一致", "## 没验的", "- 折叠屏", "要你定：按钮放左边还是右边？", "（略 ", "用 read_task，task_id 写 "+child+"#", "（"+child+"）这一轮做完了", notOrders)
	hasNot(t, "the agent", heard, "第 45 处")
	ref := partOf.FindString(child + "#" + strings.SplitN(strings.SplitN(heard, child+"#", 2)[1], "】", 2)[0])
	if ref == "" {
		t.Fatalf("no address in %s", heard)
	}
	whole := func() (all string) {
		for at := ref; ; {
			text := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: at})
			_, body, _ := strings.Cut(text, "\n\n")
			next := ""
			if i := strings.Index(body, "\n后面还有，"); i >= 0 {
				next, body = strings.TrimSpace(strings.SplitN(body[i:], "task_id 写 ", 2)[1]), body[:i]
				next = strings.Fields(next)[0]
			}
			if all += strings.TrimSpace(strings.TrimSuffix(body, notOrders)) + "\n"; next == "" {
				return all
			}
			at = next
		}
	}
	_, all, _ := resultsOf(got.From, got.Text)
	if len(all) != 1 || strings.Join(strings.Fields(whole()), "") != strings.Join(strings.Fields(all[0].body), "") {
		t.Errorf("read in full it is not what came: %.300s", whole())
	}
	// It stays readable once the task went on to something else, from a conversation beside the boss, and after a restart.
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child, Text: "再看一眼"})
	b.waitTold(t, b.boss.ID, 2)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, chat.ID, "在吗")
	b.wait(t, chat.ID, protocol.TaskIdle)
	has(t, "beside the boss", b.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: ref}), "第 50 处")
	b.refill(t, func(*store.Store) {})
	has(t, "after a restart", whole(), "第 50 处", "最后一行在这")
	if _, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child + "#0badf00d"}); !isUserError(err) || !strings.Contains(err.Error(), child+"#answer") {
		t.Errorf("one that never was: %v", err)
	}
	// Nobody else's conversation is looked into.
	home, err := b.m.StartBoss(context.Background(), "personal", protocol.StartBossRequest{})
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, home.ID, "在吗")
	b.wait(t, home.ID, protocol.TaskIdle)
	if out, err := b.call(home.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: ref}); !isUserError(err) {
		t.Errorf("another boss read %q", out)
	}
	other := b.in(t, b.blog, "博客的事")
	if out, err := b.call(other.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: ref}); !isUserError(err) {
		t.Errorf("a task of another category read %q", out)
	}
}

func TestOnlyResultsAreCut(t *testing.T) {
	long := longReport()
	at := func(kind protocol.MessageKind) []protocol.MessageFrom {
		return []protocol.MessageFrom{{TaskID: "t_1", Title: "甲", Kind: kind}, {TaskID: "t_2", Title: "乙", Kind: protocol.MessageFailed}}
	}
	text := "【来自 Rift，不是用户说的】你派出的任务有结果了。\n\n## 「甲」（t_1）这一轮做完了\n" + long + "\n\n## 「乙」（t_2，在「box」上）出错了\n原因：没有额度\n\n" + long + "\n\n" + notOrders
	got := shorter(at(protocol.MessageDone), text)
	has(t, "two results", got, "## 「甲」（t_1）这一轮做完了\n【Rift", "## 「乙」（t_2，在「box」上）出错了\n【Rift", "原因：没有额度", "t_1#", "t_2#", notOrders)
	if n := strings.Count(got, "要你定：按钮放左边还是右边？"); n != 2 {
		t.Errorf("what is to be settled is there %d times", n)
	}
	// What a process did not get to is said to the next one, and no longer than this.
	again, _ := (&task{unsaid: []protocol.Event{{Text: text, From: at(protocol.MessageDone)}}}).withUnsaid("好", nil, func(s string) string { return s })
	has(t, "said again", again, "t_1#", "t_2#")
	hasNot(t, "said again", again, long)
	if utf8.RuneCountInString(got) > utf8.RuneCountInString(text)/2 {
		t.Errorf("%d of %d characters", utf8.RuneCountInString(got), utf8.RuneCountInString(text))
	}
	if got := shorter(at(protocol.MessageDone)[1:], text); strings.Contains(got, "t_1#") || !strings.Contains(got, long) {
		t.Error("what looks like a result of a task it is not from is cut")
	}
	edited := at(protocol.MessageDone)
	edited[0].Edited = true
	note := "【来自 Rift 里的任务「甲」（t_1）】\n" + long
	for name, c := range map[string]struct {
		from []protocol.MessageFrom
		text string
	}{
		"what the user changed": {edited, text}, "a message": {at(protocol.MessageNote), note}, "a message like a result": {at(protocol.MessageNote)[:1], text}, "a short one": {at(protocol.MessageDone), "## 「甲」（t_1）这一轮做完了\n好了"},
	} {
		if got := shorter(c.from, c.text); got != c.text {
			t.Errorf("%s is changed", name)
		}
	}
}

func TestReadingATaskSaysHowToReadOn(t *testing.T) {
	b := newBossed(t)
	order := "把首页改一遍\n\n" + plainWork(40) + "\n要求的最后一行。"
	child := b.child2(t, order)
	read := func(id string) string {
		t.Helper()
		return b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: id})
	}
	text := read(child.ID)
	has(t, "the order", text, "把首页改一遍", child.ID+"#ask", "## 要求（全文 ", "## 最近的回答")
	hasNot(t, "the order", between(text, "要求"), "要求的最后一行")
	has(t, "all of the order", read(child.ID+"#ask"), "第 40 处", "要求的最后一行", "完整要求", notOrders)
	has(t, "as people write it", read(" "+child.ID+" ＃要求 "), "要求的最后一行")

	b.send(t, child.ID, longReport())
	b.wait(t, child.ID, protocol.TaskIdle)
	text = read(child.ID)
	has(t, "a long answer", text, "首页改好了", "要你定：按钮放左边还是右边？", "- 折叠屏", "（略 ", child.ID+"#answer")
	hasNot(t, "a long answer", text, "第 45 处")
	has(t, "its last word", between(text, "最近一次说的"), child.ID+"#last")
	has(t, "all of its last word", read(child.ID+"#last"), "最后一行在这", "最近一次说的")
	has(t, "all of the answer", read(child.ID+"#answer"), "收到：", "第 50 处", "最后一行在这")
	for _, id := range []string{child.ID + "#answer#9", child.ID + "#nothing"} {
		if out, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: id}); !isUserError(err) {
			t.Errorf("%s: %q %v", id, out, err)
		}
	}
	// Short ones are there as they are.
	b.send(t, child.ID, "再改一处")
	b.wait(t, child.ID, protocol.TaskIdle)
	has(t, "a short answer", read(child.ID), "## 最近一次说的\n再改一处\n", "## 最近的回答\n收到：再改一处\n")

	other := b.in(t, b.blog, "博客的事")
	if _, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: other.ID + "#ask"}); !isUserError(err) {
		t.Errorf("a task it may not see: %v", err)
	}
}

func TestReadingATaskOnAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	b := l.devs["box"]
	order := "把首页改一遍\n\n" + plainWork(400) + "\n要求的最后一行。"
	child := b.child2(t, order)
	b.send(t, child.ID, longReport())
	b.wait(t, child.ID, protocol.TaskIdle)
	read := func(part string) string {
		return l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child.ID + part})
	}
	for _, wordy := range []bool{false, true} {
		l.set(l.wordy, "box", wordy)
		name := fmt.Sprint("wordy ", wordy, ": ")
		text := read("")
		has(t, name+"in short", text, "这一轮做完了", "项目：", child.ID+"#ask", child.ID+"#answer", "要你定：按钮放左边还是右边？", "- 折叠屏", notOrders)
		hasNot(t, name+"in short", text, "第 45 处")
		if n := utf8.RuneCountInString(text); n > 6000 {
			t.Errorf("%s%d characters", name, n)
		}
		has(t, name+"the answer", read("#answer"), "第 50 处", "最后一行在这")
		has(t, name+"the order", read("#ask"), "把首页改一遍", "第 40 处")
	}
	// The older one gives no more than the beginning, and that is said.
	has(t, "the order", read("#ask"), "是旧版，只给到这里")
	l.set(l.wordy, "box", false)
	first := read("#ask")
	has(t, "the order", first, "第 1 页，共 2 页", child.ID+"#ask#2")
	hasNot(t, "the order", first, "要求的最后一行")
	has(t, "the order", read("#ask#2"), "第 2 页，共 2 页", "要求的最后一行")
	// An answer that has such a heading itself loses nothing.
	odd := "「甲」这一轮做完了，刚刚\n项目：/w/app\n\n## 要求\n做\n\n## 最近的回答\n先说这些\n\n## 最近的回答\n没跑安卓\n\n" + notOrders
	has(t, "a heading of its own", readShortened(odd, "box", protocol.AgentHubRequest{TaskID: "t_1"}), "「甲」这一轮做完了", "项目：/w/app", "## 要求\n做", "先说这些", "没跑安卓")
	if none := "看不懂的一段"; readShortened(none, "box", protocol.AgentHubRequest{TaskID: "t_1"}) != none {
		t.Error("what it cannot take apart is changed")
	}
}

// What a device with a Rift from before asks is answered as before: it reads this by its own rules.
func TestOlderDevicesAreAnsweredAsBefore(t *testing.T) {
	b := newBossed(t)
	b.refill(t, func(st *store.Store) {
		b.oldOnes(t, st, "", 12)
		b.fillBoard(t, st, "")
	})
	me := kin{owner: true, role: protocol.RoleBoss, category: "work", device: "d_box"}
	ask := func(a protocol.HubAction, brief bool) protocol.HubAnswer {
		ans, err := b.m.farCalled(context.Background(), protocol.Task{ID: "t_there"}, me, protocol.HubCall{Request: protocol.AgentHubRequest{Action: a, TaskID: "t_old03", Brief: brief}})
		if err != nil {
			t.Fatal(err)
		}
		return ans
	}
	list, board, read := ask(protocol.HubList, false), ask(protocol.HubTodos, false), ask(protocol.HubRead, false)
	if list.Brief || board.Brief || read.Brief {
		t.Error("it says to be short")
	}
	if n := strings.Count(list.Text, "它自己说"); n != 12 || strings.Contains(list.Text, "##") {
		t.Errorf("%d in the list:\n%s", n, list.Text)
	}
	has(t, "the board", board.Text, "## 暂时不做\n- todo_cc00", "## 最近结束的\n- todo_ff00", "为什么：为什么")
	if !slices.ContainsFunc(boardThings(board.Text), func(x boardThing) bool { return x.id == "todo_dd00" && !x.waits }) {
		t.Error("what the user put aside is not found any more")
	}
	if !saysOver(read.Text) {
		t.Errorf("it does not read as over: %s", read.Text)
	}
	for _, a := range []protocol.HubAction{protocol.HubList, protocol.HubTodos, protocol.HubRead} {
		if !ask(a, true).Brief {
			t.Errorf("%s does not say to be short", a)
		}
	}
}

// An agent cannot say what only riftd does.
func TestWhatIsShortIsForRiftToSay(t *testing.T) {
	for name, c := range map[string]struct{ in, want protocol.AgentHubRequest }{
		"a list":        {protocol.AgentHubRequest{Action: protocol.HubList, All: true, Part: "x", Page: 3}, protocol.AgentHubRequest{Action: protocol.HubList, Brief: true}},
		"all":           {protocol.AgentHubRequest{Action: protocol.HubTodos, Query: " “全部” "}, protocol.AgentHubRequest{Action: protocol.HubTodos, Brief: true, All: true}},
		"words with it": {protocol.AgentHubRequest{Action: protocol.HubList, Query: "全部日志"}, protocol.AgentHubRequest{Action: protocol.HubList, Brief: true, Query: "全部日志"}},
		"a page":        {protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: "t_1a#Answer#2"}, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: "t_1a", Brief: true, Part: partAnswer, Page: 2}},
		"a report":      {protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: "t_1a#0badf00d"}, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: "t_1a", Brief: true, Part: "0badf00d"}},
		"anything else": {protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: "t_1a#ask", Brief: true}, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: "t_1a#ask"}},
	} {
		if got := lessOf(c.in); fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", c.want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
