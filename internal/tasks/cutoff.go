package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	// settling is how long after waking what an agent says may still be from before.
	settling = 10 * time.Second
	// blamed is how long after waking a lost connection is put down to the sleep; later it may be anything.
	blamed = 30 * time.Minute
	// lookEvery is how often to look whether the computer slept.
	lookEvery = 5 * time.Second

	offline  = "还连不上网络"
	noModel  = "还是连不上模型服务"
	askGone  = "Rift 重启时它在等你处理，那次请求已经失效。发条消息，它就接着做"
	resumed  = "接着做上次没做完的"
	wasCut   = "被打断了"
	openStep = 5
	stepLen  = 300
)

// answered is in what agy says of an error its model service answered with, unlike one that was never reached.
var answered = regexp.MustCompile(`\(code \d{3}\)`)

var errCutOffID = &UserError{"缺少 cut_off_id"}

// trouble is what went wrong in the current turn of a task.
type trouble struct {
	// alive is when the model last said something, or the turn began, on the clock that stands still during sleep.
	alive time.Duration
	// retried is set once the last request to the model failed; gotStatus is the HTTP status it got then, 0 for none.
	retried   bool
	gotStatus int
	broke     protocol.Broke
	// opening is what the reply that is coming in pieces began with, up to its first word.
	opening string
	// routeLost is set when the process was ended because its model requests can no longer go the way they started.
	routeLost bool
	// lostAsk is set when the process went while the user was asked something.
	lostAsk bool
}

// watchSleep looks at the clock often enough to know when the computer woke.
func (m *Manager) watchSleep() {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-m.stopClean:
			return
		case <-tick.C:
			m.naps.Look()
		}
	}
}

// begins forgets the trouble of the turn before. Caller holds t.mu.
func (m *Manager) begins(t *task) {
	t.turnErr, t.again, t.trouble, t.overdue = "", nil, trouble{}, false
	t.alive, _, _ = m.naps.Look()
}

// watch keeps an eye on how the turn goes. Caller holds t.mu.
func (m *Manager) watch(t *task, ev protocol.Event) {
	switch ev.Type {
	case protocol.EventAPIRetry:
		t.retried, t.gotStatus = true, ev.HTTPStatus
	case protocol.EventError:
		t.broke = ev.Broke
	case protocol.EventPermissionResolved:
		t.lostAsk = t.lostAsk || ev.Reason == protocol.ResolvedByExpiry
	case protocol.EventAssistantText, protocol.EventTextDelta, protocol.EventThinking, protocol.EventThinkingDelta, protocol.EventToolCall:
		text := strings.TrimSpace(ev.Text)
		if ev.Type != protocol.EventTextDelta {
			t.opening = ""
		} else {
			if t.opening == "" {
				t.opening = text
			}
			if text = t.opening; text == "" {
				return
			}
		}
		// agy passes on errors of its model service as something it says.
		if strings.HasPrefix(text, "⚠") {
			return
		}
		up, nap, slept := m.naps.Look()
		t.retried, t.gotStatus, t.again = false, 0, nil
		if !slept || t.alive >= nap.Woke || up-nap.Woke >= settling {
			t.alive = up
		}
	}
}

// cutBy is what cut off the turn that has just failed or lost its process; nil when it was the user, when it waited for
// them, or when it went wrong in a way that has nothing to do with this computer having been away. What was told to stop
// and has got nothing new to do is not cut off either: that would have it brought up to go on. Caller holds t.mu.
func (m *Manager) cutBy(t *task) *protocol.CutOff {
	if t.t.Status != protocol.TaskRunning || t.lostAsk || t.stop != nil || t.interrupting && !t.routeLost {
		return nil
	}
	if m.closing.Load() {
		return &protocol.CutOff{Cause: protocol.CutRestart, Break: m.left}
	}
	silent := t.retried && t.gotStatus == 0
	// The requests of a provider's task go through an entry on this device, which answers for one that is out of reach.
	noWay := t.broke == protocol.BrokeLink || t.routeLost ||
		t.retried && t.t.ProviderID != "" && (t.gotStatus == http.StatusBadGateway || t.gotStatus == http.StatusServiceUnavailable || t.gotStatus == http.StatusGatewayTimeout)
	if up, nap, slept := m.naps.Look(); slept && nap.Woke > t.alive {
		c := &protocol.CutOff{Break: nap.Began.UTC().Format(time.RFC3339Nano)}
		switch {
		case silent && t.t.AgentDeviceID == "" && up-nap.Woke < blamed:
			c.Cause = protocol.CutSleep
			return c
		case silent, noWay, t.broke == protocol.BrokeExit, t.t.Agent != protocol.AgentClaudeCode:
			return c
		}
	}
	// It could not even begin to go on.
	if t.again != nil && (silent || noWay) {
		return &protocol.CutOff{Cause: t.again.Cause, Break: t.again.Break, Failed: offline}
	}
	// agy does not tell of its retries, only of the error in the end.
	if t.again != nil && t.t.Agent == protocol.AgentAntigravity && strings.HasPrefix(t.turnErr, "⚠") && !answered.MatchString(t.turnErr) {
		return &protocol.CutOff{Cause: t.again.Cause, Break: t.again.Break, Failed: noModel}
	}
	return nil
}

func cutText(cause protocol.CutCause) string {
	switch cause {
	case protocol.CutSleep:
		return "电脑睡眠时断开了，这一轮没做完"
	case protocol.CutRestart:
		return "Rift 或电脑重启了，这一轮没做完"
	}
	return "这一轮没做完就断开了"
}

// cutOff ends t's turn as cut off by c. Caller holds t.mu.
func (m *Manager) cutOff(ctx context.Context, t *task, c *protocol.CutOff) error {
	free := !t.paused
	err := m.pauseQueue(ctx, t)
	c.ID, c.At, c.HeldQueue = "cut_"+randHex(8), time.Now().UTC().Format(time.RFC3339Nano), c.HeldQueue || free && t.paused
	if m.willHearOn(ctx, t, c) {
		c.Later, t.hearing, t.dismissed = true, true, false
	}
	return errors.Join(err, m.setState(ctx, t, protocol.TaskInterrupted, cutText(c.Cause), c))
}

// setCut changes what is known of t being cut off, nil for nothing any more. Caller holds t.mu.
func (m *Manager) setCut(ctx context.Context, t *task, c *protocol.CutOff) error {
	saved, err := m.opt.Store.SetCutOff(ctx, t.t.ID, c)
	if err != nil {
		return err
	}
	m.stored(t, saved)
	m.fillSoon()
	return nil
}

// Continue has a task that was cut off go on where it was. id names what the user saw: when it is another one or none by
// now, somebody has had it go on already and the task is returned as it is.
func (m *Manager) Continue(ctx context.Context, task, id string) (protocol.Task, error) {
	t, err := m.lockCut(task, id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	c := t.t.CutOff
	if c == nil || c.ID != id || c.Going {
		return t.t, nil
	}
	t.wakes, t.retries = 0, 0
	// After waiting in vain it is tried all the same: a model on this computer needs no network.
	if c.Failed == "" && !m.online() && !m.closing.Load() {
		next := *c
		next.Later, next.Going = false, true
		if err := m.setCut(ctx, t, &next); err != nil {
			return protocol.Task{}, err
		}
		m.pumps.Go(func() { m.goOnOnline(task, id) })
		return t.t, nil
	}
	err = m.goOn(ctx, t)
	return t.t, err
}

// ContinueLater has the user not be reminded of a task that was cut off; it can still go on.
func (m *Manager) ContinueLater(ctx context.Context, task, id string) (protocol.Task, error) {
	t, err := m.lockCut(task, id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	c := t.t.CutOff
	if c == nil || c.ID != id || c.Later && !c.Going {
		return t.t, nil
	}
	next := *c
	next.Later, next.Going = true, false
	err = m.setCut(ctx, t, &next)
	return t.t, err
}

func (m *Manager) lockCut(task, id string) (*task, error) {
	if id == "" {
		return nil, errCutOffID
	}
	t, err := m.lock(task)
	if err != nil {
		return nil, err
	}
	if chatArchived(t) {
		t.mu.Unlock()
		return nil, ErrChatArchived
	}
	return t, nil
}

func (m *Manager) online() bool { return m.opt.Online == nil || m.opt.Online() }

// goOnOnline has a task go on once there is a network, or says that there is none.
func (m *Manager) goOnOnline(task, id string) {
	late := time.NewTimer(m.opt.OnlineWait)
	defer late.Stop()
	tick := time.NewTicker(min(time.Second, m.opt.OnlineWait/10))
	defer tick.Stop()
	up := false
	for waiting := true; waiting && !up; {
		select {
		case <-m.stopClean:
			return
		case <-late.C:
			waiting = false
		case <-tick.C:
			up = m.online()
		}
	}
	t, err := m.lock(task)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	c := t.t.CutOff
	// The user wrote something instead, or does not want it now.
	if c == nil || c.ID != id || !c.Going {
		return
	}
	ctx := context.Background()
	if up && !t.t.Archived {
		err = m.goOn(ctx, t)
	} else {
		next := *c
		next.Going, next.Failed = false, offline
		err = m.setCut(ctx, t, &next)
	}
	if err != nil {
		log.Printf("task %s: go on: %v", task, err)
	}
}

// goOn has t's agent go on in its own conversation, with what it was allowed before. When that cannot even begin, t stays
// cut off and says why. Caller holds t.mu.
func (m *Manager) goOn(ctx context.Context, t *task) error {
	c := *t.t.CutOff
	err := m.pickUp(ctx, t, c)
	if err == nil || t.t.CutOff == nil {
		return err
	}
	c.Going, c.Failed = false, notStarted(t, err)
	return m.setCut(ctx, t, &c)
}

// pickUp fails with t still cut off by c when its agent was not told to go on. Caller holds t.mu.
func (m *Manager) pickUp(ctx context.Context, t *task, c protocol.CutOff) error {
	if err := m.restoreInit(ctx, t); err != nil {
		return err
	}
	defer m.notBegunIn(t)
	if err := m.occupy(ctx, t); err != nil {
		return m.notNow(t, err)
	}
	if t.firstPending {
		if t.paused && c.HeldQueue {
			t.paused = false
			if err := m.emitQueue(ctx, t); err != nil {
				return err
			}
		}
		return m.beginFirst(ctx, t)
	}
	evs, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
	if err != nil {
		return err
	}
	last, open := lastTurn(evs)
	// Checked for a process that is still up, too: the rule may have changed since it started.
	if err := m.stays(t); err != nil {
		return err
	}
	if err := m.rouse(ctx, t); err != nil {
		return err
	}
	// It is still about what it was about, also for what only the user's own words allow.
	t.byOthers = !byUser(last.From)
	if byUser(last.From) {
		t.said, t.sent = last.Text, last.Attachments
	}
	t.askedAgain(last)
	if err := m.hand(ctx, t, protocol.Event{Type: protocol.EventUserMessage, Text: resumed, Resumed: true}, "【来自 Rift】用户点了“继续”，请接着做原来那件事。\n\n"+m.cutContext(c.Cause, open)); err != nil {
		if back := m.setState(ctx, t, protocol.TaskInterrupted, cutText(c.Cause), &c); back != nil {
			return errors.Join(err, back)
		}
		return &UserError{"没能交给 Agent：" + err.Error()}
	}
	t.again = &c
	if id := t.t.ID; t.kin.parent != "" {
		m.pumps.Go(func() { m.unheard(id) })
	}
	if t.paused && c.HeldQueue {
		t.paused = false
		return m.emitQueue(ctx, t)
	}
	return nil
}

// notNow is what the user reads when they have t go on while its folder is another task's: nothing begins by itself later, as
// nothing of theirs is queued. Caller holds t.mu.
func (m *Manager) notNow(t *task, err error) error {
	var held *heldError
	if !errors.As(err, &held) {
		return err
	}
	m.waitsOnlyWithWords(t)
	if held.wait.TaskID == "" {
		return &UserError{"现在不能继续：" + held.Error()}
	}
	if held.wait.Halfway {
		return &UserError{"现在不能继续：" + held.Error()}
	}
	return &UserError{fmt.Sprintf("现在不能继续：「%s」正在改 %s。等它停下再点", held.wait.Title, held.wait.Place)}
}

// lastTurn is the message the last turn was about, and the steps nothing came back from in it.
func lastTurn(evs []protocol.Event) (msg protocol.Event, open []protocol.Event) {
	evs = visibleEvents(evs)
	from := 0
	for i, ev := range slices.Backward(evs) {
		if ev.Type != protocol.EventUserMessage || ev.ParentToolUseID != "" {
			continue
		}
		if from == 0 {
			from = i
		}
		// What came before it was cut off once already is still what it is about.
		if !ev.Resumed {
			msg = ev
			break
		}
	}
	done := map[string]bool{}
	for _, ev := range evs[from:] {
		if ev.Type == protocol.EventToolResult {
			done[ev.ToolUseID] = true
		}
	}
	for _, ev := range evs[from:] {
		if ev.Type == protocol.EventToolCall && !done[ev.ToolUseID] {
			open = append(open, ev)
		}
	}
	return msg, open
}

// cutContext is what the agent is told of the turn that was cut off, whatever it is to do now: a step that was under way
// may have had its effect.
func (m *Manager) cutContext(cause protocol.CutCause, open []protocol.Event) string {
	var b strings.Builder
	why := map[protocol.CutCause]string{protocol.CutSleep: "电脑睡眠，连接断开了", protocol.CutRestart: "Rift 或电脑重启了"}[cause]
	fmt.Fprintf(&b, "【来自 Rift】上一轮没有做完就被打断了（原因：%s），不是用户停下的。\n\n", orElse(why, "不清楚"))
	b.WriteString("接着做之前先核对：\n")
	b.WriteString("- 打断时正在进行的步骤可能已经执行了一部分，甚至已经做完，只是结果没有传回来。先用只查看的办法弄清现在做到哪了：文件、git 状态、还在运行的进程、外部系统里的结果。\n")
	b.WriteString("- 已经做完的不要重做。提交、推送、发布、部署、发消息、付款、删除这类有后果的操作，确认没有做过再做；确认不了就先问用户。\n")
	b.WriteString("- 权限和之前一样，需要批准的照常请用户批准。\n")
	if m.opt.AgentTools != nil {
		b.WriteString("- 之前用 claim_shared 占着的已经放开，还需要就重新占。\n")
	}
	if len(open) > 0 {
		b.WriteString("\n打断时还没有结果的步骤：\n")
	}
	for i, ev := range open {
		if i == openStep {
			fmt.Fprintf(&b, "- 还有 %d 个\n", len(open)-i)
			break
		}
		in, _ := json.Marshal(ev.Input)
		fmt.Fprintf(&b, "- %s %s\n", ev.Tool, clipped(string(in), stepLen))
	}
	return b.String()
}

// queuePaused is whether the queue was paused when evs ended.
func queuePaused(evs []protocol.Event) bool {
	for _, ev := range slices.Backward(evs) {
		if ev.Type == protocol.EventQueue {
			return ev.QueuePaused
		}
	}
	return false
}

// owesCut lets those who wait for what t is at know that it was cut off, once. The report it owes stays owed. Caller holds
// t.mu.
func (m *Manager) owesCut(ctx context.Context, t *task) error {
	if t.kin.parent == "" || t.t.CutOff.Noted {
		return nil
	}
	owes, err := m.opt.Store.Owes(ctx, t.t.ID)
	if err != nil || !owes {
		return err
	}
	from := protocol.MessageFrom{TaskID: t.t.ID, Title: m.boardTitle(ctx, t.t), Kind: protocol.MessageCut}
	to, err := m.hearers(ctx, t, true)
	if err != nil {
		return err
	}
	copies := copiesFor(to, cutReport(t.t.CutOff), from, "")
	for _, c := range copies {
		if c.DeviceID == "" {
			continue
		}
		if err := m.opt.Store.PassOn(ctx, c.ID, c.DeviceID, c.ParentID, c.From, ""); err != nil {
			return err
		}
	}
	for _, c := range m.sendAll(copies) {
		m.pumps.Go(func() { m.noteCut(context.Background(), c.ParentID, c.From) })
	}
	c := *t.t.CutOff
	c.Noted = true
	return m.setCut(ctx, t, &c)
}

// cutReport is the id of the word another device gets of c.
func cutReport(c *protocol.CutOff) string { return "c_" + c.ID }

// stillCut is whether what o tells of a task here is so now: it may have waited long, and the task gone on meanwhile.
func (m *Manager) stillCut(ctx context.Context, o store.Outgoing) bool {
	t, err := m.Task(ctx, o.From.TaskID)
	return err == nil && t.CutOff != nil && strings.HasPrefix(o.ID, cutReport(t.CutOff))
}

// noteCut leaves one line in the conversation of id on work it gave away, and has its agent know of it when it is next
// spoken to. It is not woken: there is nothing for it to do.
func (m *Manager) noteCut(ctx context.Context, id string, from protocol.MessageFrom) {
	t, err := m.lock(id)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	t.heard = append(t.heard, fmt.Sprintf("你派出的「%s」（%s）%s，没有做完，等用户决定要不要继续。不要另派一份；用户点了继续，它做完会照常告诉你", from.Title, from.TaskID, wasCut))
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: fmt.Sprintf("「%s」被打断了，等你决定要不要继续", from.Title), From: []protocol.MessageFrom{from}}); err != nil {
		log.Printf("task %s: note that %s was cut off: %v", id, from.TaskID, err)
	}
}

// unheard forgets what those who wait for what id is at have not been told yet of its being cut off.
func (m *Manager) unheard(id string) {
	c, err := m.lock(id)
	if err != nil {
		return
	}
	to, err := m.hearers(context.Background(), c, true)
	c.mu.Unlock()
	if err != nil {
		log.Printf("task %s: %v", id, err)
	}
	for _, h := range to {
		if h.device != "" {
			continue
		}
		t, err := m.lock(h.task)
		if err != nil {
			continue
		}
		t.heard = slices.DeleteFunc(t.heard, func(s string) bool { return strings.Contains(s, "（"+id+"）"+wasCut) })
		t.mu.Unlock()
	}
}
