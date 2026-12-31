package tasks

import (
	"cmp"
	"context"
	"errors"
	"log"
	"regexp"
	"slices"
	"strings"

	"rift/internal/policy"
	"rift/internal/protocol"
	"rift/internal/store"
)

// Most of what a boss is woken for asks nothing of the user, and what it then says goes into one line that neither counts
// nor notifies (decision 0290). Which turns those are goes by what happened in them. Whatever cannot be told is for the
// user to see: one message too many is better than one they never hear of.

// wakeTurn is what is known of a turn of a boss, from when the last one ended.
type wakeTurn struct {
	// woken is that something other than the user had it begin; users that they said something in it, or that a command
	// they had asked for came to its end.
	woken, users bool
	// word is what it has for them, alone that there is something although nobody can say what.
	word  protocol.TurnWord
	alone bool
	// results are what it was told of work it gave away, things what those that went wrong did on the board.
	results []protocol.MessageFrom
	things  map[string]string
	// words are what the user had said that led to each of the results.
	words map[string][]protocol.AskedWords
	said  []string
	// acted is that it gave work away or wrote to a task, broke that a command of its own in the background failed.
	acted, broke bool
}

// Of several things a turn has for the user, the first here is what they are told it is.
var wordRank = []protocol.TurnWord{protocol.WordStuck, protocol.WordFailed, protocol.WordDecide, protocol.WordReady, protocol.WordAsked, protocol.WordRead}

func (h *wakeTurn) has(w protocol.TurnWord) {
	if h.word == "" || slices.Index(wordRank, w) < slices.Index(wordRank, h.word) {
		h.word = w
	}
}

var (
	// sparesThem is taken out of a text before wantsThem looks at it.
	sparesThem = regexp.MustCompile(`(不|没|无)(需要?|用|必|要)(你|您)`)
	// wantsThem is in what asks the user for something without a question, or tells them that they can use something.
	wantsThem = regexp.MustCompile(`可以(试|看|用|测|验收)(了|一下|看)|能(试|看|用|测)了|试试|试一[下试]|(需要|请|要|得|等|让|麻烦|劳烦)(你|您)|(你|您)(来|去|先|再|自己|有空)|` +
		`解决不了|修不好|搞不定|做不(了|下去)|(没法|无法|不能)(继续|往下|再做|派|合)|卡住|` +
		`(?i:\byou (can|could|should|need|may|have to|must)\b|\bready (for you|to (try|test|use))\b|\bplease\b|\blet me know\b|\bneeds? you\b|\byour (decision|approval|call|input|help)\b)`)
	// leftToThem is in a result that leaves something for the user to settle, whatever the boss makes of it.
	leftToThem = regexp.MustCompile(`(要|等|请|由|需要|让|得|问)(用户|你|您)(来|先|自己|亲自)?(定|选|挑|拍板|决定|批准|点头|同意|确认|回答)`)
	itsTurn    = regexp.MustCompile(`^「.*」排到了，已经开始$`)
)

// leavesToThem is whether what tasks wrote to their boss leaves something for the user to settle. To the boss they say you,
// which is as good: what it does not pass on, the user would never hear of.
func leavesToThem(text string) bool {
	text = sparesThem.ReplaceAllString(nothingToSay.ReplaceAllString(noWords.ReplaceAllString(text, " "), " "), " ")
	return leftToThem.MatchString(text) || wantsWord.MatchString(text)
}

// hear keeps what ev, just written down in t's conversation, says of whether its turn has something for the user. Caller
// holds t.mu.
func (m *Manager) hear(ctx context.Context, t *task, ev protocol.Event) {
	if !t.kin.bossy() || ev.ParentToolUseID != "" {
		return
	}
	h := &t.wakeTurn
	// What comes up between two turns stands in the conversation by itself.
	during := active(t)
	switch ev.Type {
	case protocol.EventUserMessage:
		// What the turn before did not get to is taken up in this one.
		h.alone = h.alone || t.t.Status == protocol.TaskError || t.t.Status == protocol.TaskInterrupted
		if byUser(ev.From) {
			h.users = true
			return
		}
		h.woken = true
		h.alone = h.alone || leavesToThem(ev.Text)
		for _, a := range ev.Asked {
			if len(a.Words) > 0 {
				if h.words == nil {
					h.words = map[string][]protocol.AskedWords{}
				}
				h.words[a.TaskID] = a.Words
			}
		}
		for _, f := range ev.From {
			if !isResult(f) && f.Kind != protocol.MessageGone {
				h.alone = true
				continue
			}
			h.results = append(h.results, f)
			if f.Kind == protocol.MessageDone || f.DeviceID != "" {
				continue
			}
			if x, err := m.opt.Store.TodoOf(ctx, f.TaskID); err == nil {
				if h.things == nil {
					h.things = map[string]string{}
				}
				h.things[f.TaskID] = x.ID
			}
		}
	case protocol.EventAssistantText:
		h.said = append(h.said, ev.Text)
	case protocol.EventToolCall:
		h.alone = h.alone || ev.Tool == policy.SendImage
		if s := t.steps[ev.ToolUseID]; s != nil {
			s.users = h.users
		}
	case protocol.EventTaskFinished:
		s := t.steps[ev.ToolUseID]
		if s != nil && !s.background {
			return
		}
		h.woken = h.woken || !during
		h.users = h.users || s == nil || s.users
		h.broke = h.broke || ev.StepStatus == protocol.StepFailed
		h.alone = h.alone || !during && t.t.Status != protocol.TaskIdle
	case protocol.EventPermissionRequest:
		h.alone = h.alone || !ev.Auto
	case protocol.EventAnswer, protocol.EventSettled:
		h.alone = h.alone || during
	case protocol.EventNotice:
		h.alone = h.alone || during && !itsTurn.MatchString(ev.Text)
	}
}

// wordOf is how the turn of t that ev ends reaches the user; empty is like any other. Caller holds t.mu.
func (m *Manager) wordOf(ctx context.Context, t *task, ev protocol.Event) protocol.TurnWord {
	h := t.wakeTurn
	t.wakeTurn = wakeTurn{}
	c, ok := m.bossOf(t.kin)
	if !ok || ev.IsError || ev.Cut || h.users || !h.woken {
		return ""
	}
	m.leftOpen(ctx, t.t.ID, &h)
	text := strings.Join(h.said, "\n\n")
	if h.word == "" && asksThem(text) {
		h.word = protocol.WordDecide
	}
	switch {
	case h.word != "":
		return h.word
	// It does not go on by itself after that, which they would not hear of.
	case h.alone, h.broke && !h.acted, t.wakes >= maxWakes, c.Ways.Style == protocol.StyleClose:
		return ""
	case shownImage.MatchString(text), wantsThem.MatchString(sparesThem.ReplaceAllString(noWords.ReplaceAllString(text, " "), " ")):
		return ""
	}
	return protocol.WordProgress
}

// leftOpen adds to h what its results leave for the user: work that went wrong and that nobody goes on with, and what the
// board has them look at. It takes no lock of a task.
func (m *Manager) leftOpen(ctx context.Context, conv string, h *wakeTurn) {
	last := map[string]protocol.MessageFrom{}
	for _, f := range h.results {
		last[f.TaskID] = f
	}
	for id, f := range last {
		if f.Kind == protocol.MessageDone && (f.Waits || f.More) || m.goesOnWith(ctx, id) {
			continue
		}
		switch f.Kind {
		case protocol.MessageDone:
			m.boardAsks(ctx, conv, h, f)
		case protocol.MessageFailed, protocol.MessageCut:
			if !m.takenUp(ctx, h.things[id], id) {
				h.has(protocol.WordFailed)
			}
		default:
			h.alone = h.alone || !m.takenUp(ctx, h.things[id], id)
		}
	}
}

// goesOnWith is whether a task given away is at work again.
func (m *Manager) goesOnWith(ctx context.Context, id string) bool {
	if a, away, err := m.opt.Store.AwayTask(ctx, id); err != nil || away {
		return err == nil && a.Busy
	}
	t, err := m.opt.Store.Task(ctx, id)
	return err == nil && (t.Status == protocol.TaskRunning || t.Status == protocol.TaskWaiting)
}

// takenUp is whether what task was, on the board, is by now another task's, or waits in line for one.
func (m *Manager) takenUp(ctx context.Context, thing, was string) bool {
	if thing == "" {
		return false
	}
	x, err := m.opt.Store.Todo(ctx, thing)
	if err != nil {
		return false
	}
	return x.State == protocol.TodoDoing && x.TaskID != was && m.goesOnWith(ctx, x.TaskID) || x.State == protocol.TodoNext && x.Queue != nil && !x.Queue.Off && !waitsForYes(x)
}

// boardAsks adds what the board has the user do about a result that the conversation conv was told of.
func (m *Manager) boardAsks(ctx context.Context, conv string, h *wakeTurn, f protocol.MessageFrom) {
	if f.DeviceID != "" {
		switch f.Next {
		case protocol.NextBoss:
		case protocol.NextUser:
			h.has(protocol.WordRead)
		case protocol.NextLook:
			m.offBoard(ctx, conv, h, f)
		default:
			h.alone = true
		}
		return
	}
	if c, err := m.opt.Store.Card(ctx, f.TaskID); err != nil || c.Blocked != "" || m.lostHalfway(ctx, f.TaskID) {
		h.alone = true
		return
	}
	x, err := m.opt.Store.TodoOf(ctx, f.TaskID)
	switch {
	case errors.Is(err, store.ErrNoTodo):
		switch only, known := m.isOnly(f.TaskID); {
		case !known:
			h.alone = true
		case only:
			m.offBoard(ctx, conv, h, f)
		}
	case err != nil:
		h.alone = true
	case waitsForYes(x), x.State == protocol.TodoDoing && x.ReplaceAsk != nil:
		h.has(protocol.WordDecide)
	case x.State != protocol.TodoDoing:
	case x.Ready == lookAndSay:
		h.has(protocol.WordRead)
	case x.Ready != "":
		h.has(protocol.WordReady)
	default:
		// Rift may be about to have them look at it.
		only, known := m.isOnly(f.TaskID)
		h.alone = h.alone || !known || only
	}
}

// wentWithIt is what a step in the background ends with when the process of its agent does.
const wentWithIt = "Claude Code 已退出，后台任务随之结束"

// lostHalfway is whether something task, at rest, had left in the background went with the process, as when riftd is
// restarted: it counts as done, but its agent will not be woken by the end of that. True also when nobody can tell.
func (m *Manager) lostHalfway(ctx context.Context, task string) bool {
	evs, err := m.opt.Store.BackgroundTurns(ctx, task)
	if err != nil {
		return true
	}
	runs := map[string]bool{}
	lost := false
	for _, ev := range evs {
		switch ev.Type {
		case protocol.EventTaskStarted:
			runs[cmp.Or(ev.AgentTaskID, ev.ToolUseID)] = true
		case protocol.EventTaskFinished:
			// Once its agent goes on it hears of what an earlier process left behind, by the agent's own id of that.
			delete(runs, cmp.Or(ev.AgentTaskID, ev.ToolUseID))
			lost = lost || ev.Text == wentWithIt
		case protocol.EventTurnDone:
			lost = false
		}
	}
	return lost || len(runs) > 0
}

// nextTurn is who has something to do about what task, here and at rest, was given by another device. Caller holds no
// task's lock.
func (m *Manager) nextTurn(ctx context.Context, task string) protocol.NextTurn {
	if c, err := m.opt.Store.Card(ctx, task); err != nil || c.Blocked != "" || m.lostHalfway(ctx, task) {
		return ""
	}
	x, err := m.opt.Store.TodoOf(ctx, task)
	switch {
	case errors.Is(err, store.ErrNoTodo):
		switch only, err := m.onlyRead(ctx, task); {
		case err != nil:
			return ""
		case only:
			return protocol.NextLook
		}
		return protocol.NextBoss
	case err != nil:
		return ""
	case waitsForYes(x), x.State == protocol.TodoDoing && (x.Ready != "" || x.ReplaceAsk != nil):
		return protocol.NextUser
	case x.State != protocol.TodoDoing:
		return protocol.NextBoss
	}
	// It may have yet to say so on the board.
	switch only, err := m.onlyRead(ctx, task); {
	case err != nil:
		return ""
	case only:
		return protocol.NextUser
	}
	return protocol.NextBoss
}

// offBoard adds what came of something that is not on the board and changed no code, such as looking something up or a
// check: the user is to read it when they had asked for it, and their boss alone when it had that done by itself.
func (m *Manager) offBoard(ctx context.Context, conv string, h *wakeTurn, f protocol.MessageFrom) {
	if len(h.words[f.TaskID]) > 0 {
		h.has(protocol.WordRead)
		return
	}
	noted, err := m.askedNoted(ctx, conv, f)
	h.alone = h.alone || err != nil || !noted
}

// isOnly is whether a task of a boss changed no code, when that is known.
func (m *Manager) isOnly(task string) (only, known bool) {
	m.boardMu.Lock()
	defer m.boardMu.Unlock()
	only, known = m.board.only[task]
	return only, known
}

func (m *Manager) setOnly(task string, only bool) {
	m.boardMu.Lock()
	defer m.boardMu.Unlock()
	m.board.only[task] = only
}

func (m *Manager) forgetOnly(task string) {
	m.boardMu.Lock()
	defer m.boardMu.Unlock()
	delete(m.board.only, task)
}

// handsOn is what the user had said that led to what a boss gives away in a turn they said nothing in: it goes on with what
// they had asked to know. Work that only follows from a change, as a merge or a check, is its own idea.
func (m *Manager) handsOn(h wakeTurn) []protocol.AskedWords {
	for _, f := range slices.Backward(h.results) {
		words := h.words[f.TaskID]
		if len(words) == 0 {
			continue
		}
		only, known := m.isOnly(f.TaskID)
		if f.DeviceID != "" {
			only, known = f.Next != protocol.NextBoss, f.Next != ""
		}
		if only || !known {
			return words
		}
	}
	return nil
}

// didForUser keeps what t's agent has just done with one of its tools that the user is to hear of; out and err are what
// it was told of that.
func (m *Manager) didForUser(ctx context.Context, t *task, req protocol.AgentHubRequest, out string, err error) {
	var h wakeTurn
	switch req.Action {
	case protocol.HubStart, protocol.HubMessage, protocol.HubTodoAdd, protocol.HubTodoChange:
	default:
		return
	}
	set := func(s *string) bool { return s != nil && strings.TrimSpace(*s) != "" }
	if err != nil {
		h.alone = strings.Contains(err.Error(), "批准")
	} else if req.Action == protocol.HubStart || req.Action == protocol.HubMessage {
		switch {
		case strings.Contains(out, "等用户批准"):
			h.has(protocol.WordDecide)
		case req.Action == protocol.HubStart:
			h.acted = true
		case !onlyTakesBack(req):
			// One that broke down or was stopped takes nothing up before the user has it go on.
			h.acted = m.goesOnWith(ctx, req.TaskID)
			h.alone = !h.acted
		}
	} else if ch := req.Todo; ch != nil {
		switch {
		case set(ch.Major), strings.Contains(out, "等用户批准"), strings.Contains(out, "用户再批准"), strings.Contains(out, "要用户同意"):
			h.has(protocol.WordDecide)
		case set(ch.Decide):
			h.has(protocol.WordDecide)
		}
		if set(ch.Ready) {
			h.has(protocol.WordReady)
		}
		if ch.Decide != nil && !set(ch.Decide) || strings.HasPrefix(out, "已放到“等你”") {
			h.has(protocol.WordRead)
		}
	}
	if t.lock() != nil {
		return
	}
	defer t.mu.Unlock()
	if h.word != "" {
		t.wakeTurn.has(h.word)
	}
	t.wakeTurn.alone = t.wakeTurn.alone || h.alone
	t.wakeTurn.acted = t.wakeTurn.acted || h.acted
}

var toldWhy = map[protocol.TurnWord]string{
	protocol.WordDecide: "标明“要你定”。先说结论，再写成一个能直接回答的问题：选了会怎样、能不能反悔",
	protocol.WordStuck:  "标明“出了问题，我解决不了”。先说卡在哪、试过什么，再说要他做什么",
	protocol.WordAsked:  "标明是他说过要告诉他的。先说结论，再说要他做什么",
}

// hubTell notes why the turn of t is for the user to hear of.
func (m *Manager) hubTell(t *task, why protocol.TurnWord) (string, error) {
	text := toldWhy[why]
	if text == "" {
		return "", &UserError{"请在 why 里写是哪一种：decide 要用户定，stuck 出了问题你解决不了，asked 用户说过要告诉他"}
	}
	if t.lock() != nil {
		return "", ErrAgentToken
	}
	defer t.mu.Unlock()
	t.wakeTurn.has(why)
	return "记下了。这一轮你写的话单独发给用户，" + text + "。现在把话写出来。", nil
}

// setPassing keeps, for all to see, whether the last turn of a boss had nothing for the user.
func (m *Manager) setPassing(task string, is bool) {
	m.passMu.Lock()
	defer m.passMu.Unlock()
	if is {
		m.passes[task] = true
	} else {
		delete(m.passes, task)
	}
}

func (m *Manager) isPassing(task string) bool {
	m.passMu.Lock()
	defer m.passMu.Unlock()
	return m.passes[task]
}

// recallPassing finds that out again for a boss riftd knew before it was restarted.
func (m *Manager) recallPassing(ctx context.Context, t protocol.Task) {
	if !t.Role.Bossy() {
		return
	}
	word, err := m.opt.Store.LastWord(ctx, t.ID)
	if err != nil {
		log.Printf("task %s: %v", t.ID, err)
	}
	m.setPassing(t.ID, word == protocol.WordProgress)
}

// quieted says on t whether what it has come to is no reason to disturb the user, and whether only this is why.
func (m *Manager) quieted(t *protocol.Task) {
	t.Hushed = m.hushed(*t)
	t.Passing = !t.Hushed && t.Status == protocol.TaskIdle && t.Role.Bossy() && m.isPassing(t.ID)
	t.Hushed = cmp.Or(t.Hushed, t.Passing)
}
