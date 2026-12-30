package tasks

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"rift/internal/boss"
	"rift/internal/protocol"
)

// What holds up the line of a boss by itself (decision 0270): an account with nothing left, or work that breaks down as
// soon as it begins. Otherwise one thing after the other would be spoiled while nobody looks. riftd says so itself: the
// boss is likely to have the same account.

const (
	// quickFail is how soon after it began something has to break down to count, and failsInRow how many of that end it.
	quickFail  = 3 * time.Minute
	failsInRow = 2
)

var (
	// The words of Claude Code up to 2.1.348 and agy up to 1.6.6 for that, as their programs have them; Claude Code up to 2.0 put the time
	// behind a bar. What a provider's server says is anyone's guess, so it is left to failsInRow.
	spentWords = map[protocol.AgentKind]*regexp.Regexp{
		protocol.AgentClaudeCode:  regexp.MustCompile(`(?i)you['’]ve hit your (?:[\w'’-]+ ){0,4}limit\b|you['’]ve reached your (?:session|weekly|fable|opus|sonnet|haiku) limit\b|you['’]re out of (?:extra usage|usage credits)|your org(?:anization)? is out of usage|usage limit reached|credit balance is too low`),
		protocol.AgentAntigravity: regexp.MustCompile(`(?i)you['’]ve reached your quota limit|exhausted your quota|(?:individual|third-party) quota reached|quota exhausted|AI credits balance is too low|out of prepaid AI credits|prepaid balance is insufficient`),
	}
	resetsAt   = regexp.MustCompile(`(?i)\bresets?(?: at| in)? ([^\n.·∙]{1,60})`)
	resetsUnix = regexp.MustCompile(`\|(\d{10})\b`)
	resetClock = regexp.MustCompile(`(?i)^(\d{1,2})(?::(\d{2}))? ?(am|pm)(?: ?\(([\w/+-]+)\))?$`)
)

// spent is the agent whose account has nothing left, as text says; kind narrows that to one, empty when it is not known
// whose words they are.
func spent(kind protocol.AgentKind, text string, now time.Time) (protocol.QueueStop, bool) {
	for agent, words := range spentWords {
		if kind != "" && kind != agent || !words.MatchString(text) {
			continue
		}
		s := protocol.QueueStop{Why: protocol.StopSpent, Agent: agent}
		if got := resetsUnix.FindStringSubmatch(text); got != nil {
			n, _ := strconv.ParseInt(got[1], 10, 64)
			s.Until = time.Unix(n, 0).UTC().Format(time.RFC3339)
		} else if got := resetsAt.FindStringSubmatch(text); got != nil {
			s.Resets = strings.TrimSpace(got[1])
			s.Until = clockAfter(now, s.Resets)
		}
		return s, true
	}
	return protocol.QueueStop{}, false
}

// clockAfter is the next time it is what said reads, such as 3pm (Asia/Shanghai); empty when it reads otherwise.
func clockAfter(now time.Time, said string) string {
	got := resetClock.FindStringSubmatch(said)
	if got == nil {
		return ""
	}
	zone := now.Location()
	if got[4] != "" {
		var err error
		if zone, err = time.LoadLocation(got[4]); err != nil {
			return ""
		}
	}
	h, _ := strconv.Atoi(got[1])
	min, _ := strconv.Atoi(got[2])
	if h < 1 || h > 12 || min > 59 {
		return ""
	}
	h %= 12
	if strings.EqualFold(got[3], "pm") {
		h += 12
	}
	n := now.In(zone)
	at := time.Date(n.Year(), n.Month(), n.Day(), h, min, 0, 0, zone)
	if !at.After(n) {
		at = time.Date(n.Year(), n.Month(), n.Day()+1, h, min, 0, 0, zone)
	}
	return at.UTC().Format(time.RFC3339)
}

// stopText says why the line stands still.
func stopText(s protocol.QueueStop) string {
	switch s.Why {
	case protocol.StopUser:
		return "用户让排队先停着"
	case protocol.StopSpent:
		name := "Claude"
		if s.Agent == protocol.AgentAntigravity {
			name = "Antigravity"
		}
		text := "排队先停下了：" + name + " 的额度用完了"
		if s.Resets != "" {
			// In its own words: this device may be in another time zone than the user.
			text += "，它说的恢复时间是 " + s.Resets
		} else if at, err := time.Parse(time.RFC3339, s.Until); err == nil {
			text += "，大约 " + at.Local().Format("1 月 2 日 15:04 MST") + " 恢复"
		}
		return text
	}
	var names []string
	for _, t := range s.Tasks {
		names = append(names, "「"+t.Title+"」")
	}
	return "排队先停下了：连着 " + strconv.Itoa(len(s.Tasks)) + " 件一开始就出错，" + strings.Join(names, "、")
}

// cameToRest looks at how t's turn ended, before anyone can see that its place is free: the next one would be begun
// otherwise. Caller holds t.mu.
func (m *Manager) cameToRest(ctx context.Context, t *task) {
	if m.opt.Bosses == nil || m.closing.Load() {
		return
	}
	category := ""
	switch giver, given := m.givenBy(t.kin); {
	case t.kin.bossy():
		category = t.kin.category
	case given && giver.Bossy():
		category = m.categoryOf(t.kin)
	default:
		return
	}
	kind := t.t.Agent
	if t.t.ProviderID != "" {
		// What the server of a provider says is not known.
		kind = "none"
	}
	m.ended(ctx, category, kind, t.t.ID, m.boardTitle(ctx, t.t), t.t.Status, t.t.LastError)
}

// endedAway is cameToRest for work on another device that conv gave away, as far as the report of it tells.
func (m *Manager) endedAway(ctx context.Context, conv string, r protocol.HubReport) {
	k, ok := m.kinship(conv)
	if !ok || !k.bossy() || m.opt.Bosses == nil {
		return
	}
	if a, known, err := m.opt.Store.AwayTask(ctx, r.From.TaskID); err != nil || known && !a.Busy {
		return
	}
	status, why := protocol.TaskIdle, ""
	switch r.From.Kind {
	case protocol.MessageFailed:
		status = protocol.TaskError
		why, _, _ = strings.Cut(strings.TrimPrefix(r.Text, "原因："), "\n\n")
	case protocol.MessageStopped, protocol.MessageCut, protocol.MessageGone:
		status = protocol.TaskInterrupted
	}
	m.ended(ctx, k.category, "", r.From.TaskID, r.From.Title, status, why)
}

// ended stops the line of a category when the way a task ended says that the next ones would fare no better.
func (m *Manager) ended(ctx context.Context, category string, kind protocol.AgentKind, task, title string, status protocol.TaskStatus, why string) {
	if c, ok := m.opt.Bosses.Get(category); !ok {
		return
	} else if _, _, here := m.bossHere(c); !here {
		return
	}
	stop, broke := protocol.QueueStop{}, false
	if status == protocol.TaskError {
		stop, broke = spent(kind, why, m.now())
	}
	m.lineMu.Lock()
	at, ours := m.begun[task]
	delete(m.begun, task)
	switch {
	case broke, !ours, status == protocol.TaskInterrupted:
		// An account with nothing left is a reason of its own; the user or a restart is none.
	case status == protocol.TaskError && m.now().Sub(at) < quickFail:
		m.fails[category] = append(m.fails[category], protocol.HandTask{TaskID: task, Title: title})
		if fails := m.fails[category]; len(fails) >= failsInRow {
			stop, broke = protocol.QueueStop{Why: protocol.StopFailing, Tasks: fails}, true
			delete(m.fails, category)
		}
	default:
		delete(m.fails, category)
	}
	m.lineMu.Unlock()
	if broke {
		m.stopLine(ctx, category, stop)
	}
}

// stopLine holds up what waits, and says so in the boss's own conversation. With nothing waiting there is nothing to spare:
// a stop kept then would hold up what is given away long after.
func (m *Manager) stopLine(ctx context.Context, category string, stop protocol.QueueStop) {
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		log.Printf("stop what waits for %s: %v", category, err)
		return
	}
	n := len(inLineFor(todos, category))
	if n == 0 {
		return
	}
	stop.At = m.now().UTC().Format(time.RFC3339)
	if news, err := m.opt.Bosses.StopQueue(category, stop); err != nil || !news {
		if err != nil {
			log.Printf("stop what waits for %s: %v", category, err)
		}
		return
	}
	m.broadcast(Notice{Todos: true})
	line := fmt.Sprintf("%s。%d 件还排着，要求都在；在做的不受影响。处理好以后点“接着开始”，或者跟我说“接着排”", stopText(stop), n)
	_, id := m.theBoss(category, "")
	// The boss may be the one whose turn has just ended: its lock is held then.
	m.pumps.Go(func() {
		o, err := m.lock(id)
		if err != nil {
			return
		}
		defer o.mu.Unlock()
		o.heard = append(o.heard, line)
		if err := m.emit(context.Background(), o, protocol.Event{Type: protocol.EventNotice, Text: line}); err != nil {
			log.Printf("task %s: note that its line stands still: %v", id, err)
		}
		snap := o.t
		m.broadcast(Notice{Task: &snap})
	})
}

// lineStop is what t, a boss, has to tell the user of its line: that it stopped by itself, once they may be disturbed. It
// takes no lock of a task.
func (m *Manager) lineStop(t protocol.Task) *protocol.QueueStop {
	if t.Role != protocol.RoleBoss || t.Archived || m.opt.Bosses == nil || m.quietHours(t) {
		return nil
	}
	c, ok := m.opt.Bosses.Get(t.CategoryID)
	if id, _, here := m.bossHere(c); !ok || !here || id != t.ID {
		return nil
	}
	return ownStop(m.opt.Bosses.Stops(c.ID))
}

// ownStop is the first of stops that is not the user's word.
func ownStop(stops []protocol.QueueStop) *protocol.QueueStop {
	for _, s := range stops {
		if s.Why != protocol.StopUser {
			return &s
		}
	}
	return nil
}

// afterQuiet has clients told of the lines that stopped in the quiet hours of their boss once those are over.
func (m *Manager) afterQuiet() {
	for _, c := range m.opt.Bosses.List() {
		quiet := boss.Quiet(c.Ways, m.now()) && ownStop(m.opt.Bosses.Stops(c.ID)) != nil
		m.lineMu.Lock()
		was := m.untold[c.ID]
		m.untold[c.ID] = quiet
		m.lineMu.Unlock()
		if !was || quiet {
			continue
		}
		if id, _, here := m.bossHere(c); here {
			if t, err := m.Task(m.cloneCtx, id); err == nil {
				m.broadcast(Notice{Task: &t})
			}
		}
	}
}

// SetQueue is the user's word on whether what waits for the boss of a category begins by itself.
func (m *Manager) SetQueue(ctx context.Context, category string, on bool) (protocol.BossHands, error) {
	var none protocol.BossHands
	if m.opt.Bosses == nil {
		return none, errNoBosses
	}
	if err := m.opt.Bosses.SetQueue(category, on); err != nil {
		return none, err
	}
	if on {
		m.lineMu.Lock()
		delete(m.fails, category)
		m.lineMu.Unlock()
		m.lineAgain()
	}
	m.broadcast(Notice{Todos: true})
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return none, err
	}
	all, err := m.bossHands(ctx, todos)
	for _, h := range all {
		if h.CategoryID == category {
			return h, err
		}
	}
	return protocol.BossHands{CategoryID: category, Busy: []protocol.HandTask{}, Stops: m.opt.Bosses.Stops(category)}, err
}
