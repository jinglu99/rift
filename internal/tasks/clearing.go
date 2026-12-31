package tasks

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"rift/internal/protocol"
	"rift/internal/store"
)

// The user may have a boss clear the board without a word about any one thing. That takes away only what needs no word
// about it: what the board asked them to end because of another thing, and what was only there to be read. Whatever waits
// for them for another reason stays, and so does all that is in doubt (decision 0287).

var (
	// wholeBoard is what a boss may be told to clear; repeated and onlyWords narrow that down.
	wholeBoard = regexp.MustCompile(`任务板|看板|板子`)
	repeated   = regexp.MustCompile(`重复`)
	onlyWords  = regexp.MustCompile(`结论`)
	clearsIt   = regexp.MustCompile(`清|收|去掉|删|结束掉`)
	// clearFill are all other words such a sentence may have. With one more than these it says something else as well.
	clearFill = regexp.MustCompile(`任务板|看板|板子|重复|只有|结论|看过|清理|清除|删除|结束掉|去掉|收拾|干净|帮我|给我|替我|麻烦|辛苦|谢谢|一下|一清|一次|一遍|直接|现在|顺便|全部|所有|可以|事情|[那这][些几]|几?[件条个]|[清收删掉走起来了吧啊呀哈呗请你把将都全就也先再上下里面的事项]`)
	// justYes is a part that adds nothing, pointsAt speaks of those just told of, and wentAlready tells that it was done.
	justYes     = regexp.MustCompile(`^(好|嗯|行|可以|没问题|ok|OK|那)[的了吧]*$`)
	pointsAt    = regexp.MustCompile(`[那这][些几]`)
	wentAlready = regexp.MustCompile(`(掉|走|理|除|起来)了$`)
	bidden      = regexp.MustCompile(`把|将|帮|替|给我|请|麻烦`)
	// keeps holds something back.
	keeps = regexp.MustCompile(`留|除|别|不要|不收|不清|不动|不算|只|等我|以外|还要|还没|还在`)
	// othersStay does so with what was not asked for anyway.
	othersStay = regexp.MustCompile(`^(其他|其它|别的|其余|剩下)[的都就先几件]*(别动|别收|留着|不动|不用动|不用管|保留|放着)[吧了]*$`)
	// noMoreAsking is about being asked, not about what to keep.
	noMoreAsking = regexp.MustCompile(`(不想|不要|别|不用)再?(让|叫)?我?再?(逐|一|挨个|每|来|去)?.{0,4}(点|确认)了?|(不要|别|不用)再?来?(问|找|催)我了?`)
	asksToClear  = regexp.MustCompile(`清理|清掉|收走|收掉|收了|收起|一起收|去掉`)
	// offersToClear is a sentence that asks just that.
	offersToClear = regexp.MustCompile(`[^。！!？?\n]*(清理|清掉|收走|收掉|去掉)[^。！!？?\n]*[？?]`)
	yesDoIt       = regexp.MustCompile(`(?i)^(可以|好|行|嗯|要|ok|没问题|同意)[的了啊呀哦吧]*$`)
)

func boardWide(s string) bool { return wholeBoard.MatchString(s) && clearsIt.MatchString(s) }

// clears is what s tells the boss called by to take away, when that is all it says; empty when it says something else. plain
// is whether it says of itself what that is, and not only as an answer.
func (s spoken) clears(by string) (what protocol.Clearing, plain bool) {
	in, _ := s.covered(thingNamed{})
	if len(in) == 0 || quotedIn(strings.ReplaceAll(s.message, "\n", " "), s.words) || slices.ContainsFunc(in, func(c clause) bool { return c.asks }) {
		return "", false
	}
	all := ""
	for _, c := range in {
		if t := strings.ReplaceAll(strings.TrimSpace(c.text), " ", ""); t != by && !justYes.MatchString(t) {
			all += t
		}
	}
	if clearFill.ReplaceAllString(all, "") != "" || !clearsIt.MatchString(all) || wentAlready.MatchString(all) && !bidden.MatchString(all) {
		return "", false
	}
	switch board := wholeBoard.MatchString(all); {
	case repeated.MatchString(all) && onlyWords.MatchString(all):
		return protocol.ClearAll, true
	case repeated.MatchString(all):
		return protocol.ClearRepeats, true
	case onlyWords.MatchString(all):
		return protocol.ClearRead, true
	default:
		return protocol.ClearAll, board
	}
}

// agrees is whether s says yes to the boss, which right before named t among what it could take away: what is that s says so
// itself, or else it only answers that very question.
func (s spoken) agrees(t thingNamed, what protocol.Clearing) bool {
	if !namesIt(s.reply, t) {
		return false
	}
	if what != "" {
		return asksToClear.MatchString(s.reply)
	}
	asks := s.asksOf(t)
	return len(asks) == 1 && asksToClear.MatchString(asks[0].plain) && yesDoIt.MatchString(strings.Trim(s.message, "。.！!~ "))
}

// holdsBack is whether a text has something stay on the board, or speaks of t by itself. repeats is that the rest was not
// asked for.
func holdsBack(cs []clause, t thingNamed, others []thingNamed, repeats bool) bool {
	return slices.ContainsFunc(cs, func(c clause) bool {
		if c.asks || repeats && othersStay.MatchString(c.plain) {
			return false
		}
		this, _ := calls(c.text, t, others)
		rest := noMoreAsking.ReplaceAllString(noProblem.ReplaceAllString(c.plain, ""), "")
		return this || keeps.MatchString(rest) || turns.MatchString(rest) || refuses.MatchString(rest) || putsAside.MatchString(rest)
	})
}

// clearing finds said among what the user wrote to the boss when it is to have the board cleared of a thing: plain is that
// it says just that, and then it can mean nothing else. asked is what the board asks about doing instead, and gone what
// went with the same words.
func (m *Manager) clearing(ctx context.Context, about thingNamed, asked *protocol.TodoRef, said string, talk talks, gone []protocol.SettledNote) (w protocol.TodoWords, plain bool, err error) {
	at, _ := talk.saying(said, 0)
	err = notByThat(notSaid)
	for n, i := range at {
		x, s, no := m.spokenAt(ctx, said, talk, i)
		if no != nil {
			return w, plain, no
		}
		what, alone := s.clears(talk.of[0].Title)
		plain = plain || alone
		switch {
		case !alone && !s.agrees(about, what):
			no = notByThat("用户那句不是让你清理任务板")
		case alone && pointsAt.MatchString(s.words) && !namesIt(s.reply, about):
			no = notByThat("用户说的是你刚列出来的那几件，里面没有这件")
		default:
			if what == "" {
				what = protocol.ClearAll
			}
			x.Clears = what
			no = m.mayClear(ctx, about, asked, talk, gone, x, s, i)
		}
		if no == nil {
			return x, plain, nil
		}
		if n == 0 || alone {
			err = no
		}
	}
	return w, plain, err
}

func (m *Manager) mayClear(ctx context.Context, about thingNamed, asked *protocol.TodoRef, talk talks, gone []protocol.SettledNote, w protocol.TodoWords, s spoken, i int) error {
	repeats := w.Clears == protocol.ClearRepeats
	in, _ := s.covered(about)
	rest := slices.DeleteFunc(clausesOf(s.message), func(c clause) bool {
		return slices.ContainsFunc(in, func(x clause) bool { return x.from == c.from })
	})
	if holdsBack(rest, about, nil, repeats) {
		return notByThat("用户那句话里还有别的要求，看不出这件是不是也收")
	}
	for k := i + 1; k < len(talk.evs); k++ {
		ev := talk.evs[k]
		if talk.in[k] != talk.in[i] || ev.Type != protocol.EventUserMessage || !byUser(ev.From) || ev.Resumed {
			continue
		}
		text, _ := protocol.SplitMessage(ev.Text)
		if holdsBack(clausesOf(lettersByLine(text)), thingNamed{}, nil, repeats) {
			return notByThat("用户后来又说了别的，看不出这件还收不收")
		}
	}
	if talk.takesBack(i, about, nil) {
		return notByThat(saidMore)
	}
	if asked != nil {
		if repeats || w.Clears == protocol.ClearAll {
			return m.bothGone(asked, talk, gone)
		}
		return notByThat("用户只说收掉有结论的，这件是在问他能不能由「" + asked.Title + "」取代")
	}
	if repeats {
		return notByThat("用户只说收掉重复的，这件没有标成由另一件取代")
	}
	told, _ := lastTold(talk.evs, about)
	if told < 0 || told > i {
		return notByThat("它的结论还没有告诉过用户")
	}
	if _, err := m.heardBefore(ctx, about, talk, told, i, w.Wrote); err != nil {
		return err
	}
	if talk.stillAsks(about, told, i) {
		return notByThat("你说给用户听的话里，还有要他回答的")
	}
	return nil
}

// stillAsks is whether the boss asked something about a thing, which it heard of at told, that the user has yet to answer
// with the message at i.
func (k talks) stillAsks(about thingNamed, told, i int) bool {
	// Until the user writes there, what the boss says where the result came is about that.
	first := map[int]bool{k.in[told]: true}
	for j := told + 1; j < i; j++ {
		ev, c := k.evs[j], k.in[j]
		switch {
		case ev.Type == protocol.EventUserMessage && byUser(ev.From):
			first[c] = false
		case ev.Type == protocol.EventUserMessage && slices.ContainsFunc(resultsIn(ev.From), about.is):
			first[c] = true
		case ev.Type == protocol.EventAssistantText && (first[c] || namesIt(ev.Text, about)) && !k.wentOn(j, i) && asksThem(offersToClear.ReplaceAllString(ev.Text, "")):
			return true
		}
	}
	return false
}

// bothGone is an error when what is to be done instead of a thing is not done either: two may each have been said to
// replace the other, on different devices. gone is what went with the same words.
func (m *Manager) bothGone(by *protocol.TodoRef, talk talks, gone []protocol.SettledNote) error {
	went := func(n protocol.SettledNote) bool { return n.ID == by.ID && n.State == protocol.TodoDropped }
	if slices.ContainsFunc(gone, went) || slices.ContainsFunc(talk.evs, func(ev protocol.Event) bool { return ev.Settled != nil && went(*ev.Settled) }) {
		return notByThat("接着做的「" + by.Title + "」也不做了，两件不能都收掉")
	}
	return nil
}

// clearHere takes away something this device keeps, as the user had the board of the boss from cleared, and returns what it
// is called. What it says of the thing is looked up here, whatever the boss makes of it.
func (m *Manager) clearHere(ctx context.Context, from protocol.Task, was protocol.Todo, words protocol.TodoWords) (string, error) {
	title := m.calledHere(ctx, was)
	wrote, asked := orElse(words.Wrote, words.TS), was.ReplaceAsk
	stays := func(why string) (string, error) { return "", notByThat(why) }
	switch {
	case was.State == protocol.TodoDone || was.State == protocol.TodoDropped:
		return "", &UserError{"这件事已经结束了"}
	case was.Kept:
		return stays("这件事用户拿回来过，只有他自己能结束")
	case was.Major != "":
		return stays("这件事是重大的，要用户自己在任务板上点")
	case was.Moving != nil || was.Begin != nil || pending(was) || lined(was):
		return stays("它正在开始，或者在排队")
	case asked == nil && words.Clears == protocol.ClearRepeats, asked != nil && words.Clears == protocol.ClearRead:
		return stays("用户说的不是这一种")
	case was.Decide != nil && *was.Decide != "":
		return stays("还等用户定：" + *was.Decide)
	case was.Ready != "" && was.Ready != lookAndSay:
		return stays("要用户试过、说可以了才能收")
	case was.State == protocol.TodoDoing && !was.Rested:
		return stays("它还没做完")
	}
	if asked != nil {
		if !later1(wrote, orElse(asked.At, was.UpdatedAt)) {
			return stays("用户说这句以后，才问他能不能由「" + asked.Title + "」取代")
		}
		by, err := m.opt.Store.Todo(ctx, asked.ID)
		switch {
		case errors.Is(err, store.ErrNoTodo) && asked.DeviceID == "", err == nil && by.State == protocol.TodoDropped:
			return stays("接着做的「" + asked.Title + "」也不做了，两件不能都收掉")
		case err != nil && !errors.Is(err, store.ErrNoTodo):
			return "", err
		}
	} else {
		switch {
		case was.State != protocol.TodoDoing:
			return stays("它还没有人做，不是只有结论的")
		case was.Ready == "":
			return stays("它还没到用户能看的时候")
		case was.Decide == nil && was.Unsaid:
			return stays("你还没用 decide 写明有没有要用户定的")
		case !later1(wrote, was.UpdatedAt):
			return stays("用户说这句以后它又变过")
		}
	}
	take := func(t *protocol.Todo) error {
		w := kept(words)
		t.Settled = &protocol.TodoSettled{By: protocol.SettledBySwept, Boss: from.Title, Words: &w, Ready: t.Ready, Note: t.Note}
		t.Ready = ""
		if asked == nil {
			t.State = protocol.TodoDone
			return nil
		}
		if t.State == protocol.TodoLater {
			t.Settled.State = t.State
		}
		t.State, t.ReplacedBy, t.ReplaceAsk, t.Ask, t.Queue = protocol.TodoDropped, asked, nil, nil, nil
		return nil
	}
	if was.TaskID != "" {
		task, _, why, err := m.atPeace(ctx, was)
		if err != nil {
			return "", err
		}
		if why == "" && !later1(wrote, task.ActiveAt) {
			why = "用户说这句以后，它又接着做过"
		}
		if why != "" {
			return stays(why)
		}
		if only, err := m.onlyRead(ctx, was.TaskID); err != nil {
			return "", err
		} else if !only {
			return stays("它改了代码，或者看不出有没有改，要用户试过、说可以了")
		}
		t, err := m.lock(was.TaskID)
		if err != nil {
			return "", err
		}
		defer t.mu.Unlock()
		if t.t.Status != protocol.TaskIdle || t.t.LastSeq != task.LastSeq {
			return stays("它又接着做了")
		}
	}
	now, err := m.opt.Store.ChangeTodo(ctx, was.ID, was.Version, take)
	if err != nil {
		return "", todoErr(err)
	}
	m.boardChanged(now)
	return title, nil
}
