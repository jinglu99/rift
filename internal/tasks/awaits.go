package tasks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"rift/internal/protocol"
)

const (
	// These are how todoText1 marks what boardThings reads.
	userDropped = "用户说不做了"
	majorFor    = "重大，因为"
)

// boardThing is something major on the board of another device, as far as its text tells.
type boardThing struct {
	id, title string
	// waits means that the user has yet to agree to it; otherwise they put it aside or turned it down.
	waits bool
}

var boardLine = regexp.MustCompile(`^- (todo_[0-9a-f]+)「(.*?)」(?:；(.*))?$`)

// boardThings finds in what a device answers about its board the major things nobody may begin. All releases since 0.1.6
// write it alike, so that one from before is looked at as well.
func boardThings(text string) (out []boardThing) {
	later := false
	var at boardThing
	open := false
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\n")
		if name, ok := strings.CutPrefix(l, "## "); ok {
			later = name == "暂时不做"
			continue
		}
		if m := boardLine.FindStringSubmatch(l); m != nil {
			at, open = boardThing{id: m[1], title: m[2]}, later
			for _, note := range strings.Split(m[3], "；") {
				switch note, _, _ = strings.Cut(note, "，"); note {
				case waitWords[protocol.WaitMajor]:
					at.waits = true
					out = append(out, at)
					open = false
				case userDropped, waitWords[protocol.WaitRemind]:
					open = !at.waits
				}
			}
			continue
		}
		if open && strings.HasPrefix(l, "  "+majorFor+"：") {
			out = append(out, at)
			open = false
		}
	}
	return out
}

// about is whether work that is given away is what title says, as far as words tell: those it is called by, or else those
// it begins with.
func about(title string, req protocol.AgentHubRequest) bool {
	begins := strings.TrimSpace(req.Text)
	if i := strings.IndexAny(begins, "\n。！？!?；;"); i >= 0 {
		begins = begins[:i]
	}
	for _, s := range []string{req.Title, begins} {
		if strings.TrimSpace(s) != "" && (alike(title, s) || covers(title, s)) {
			return true
		}
	}
	return false
}

// covers is whether the shorter of two titles is nearly all in the other one, which adds little.
func covers(a, b string) bool {
	x, y := pairs(a), pairs(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 4 || len(y) > 3*len(x) {
		return false
	}
	both := 0
	for p := range x {
		if y[p] {
			both++
		}
	}
	return float64(both) >= 0.75*float64(len(x))
}

// begins is whether req is work for something major that waits for the user, by its id or its words.
func begins(id, title string, req protocol.AgentHubRequest) bool {
	return strings.Contains(req.Title+"\n"+req.Text, id) || about(title, req)
}

const notTheSame = "确实是另一件事的，先跟用户说清楚。"

// notAround refuses work that is on the board as something major the user has not agreed to: leaving out its id must not
// lead around them.
func (m *Manager) notAround(ctx context.Context, me kin, req protocol.AgentHubRequest) error {
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	dropped, err := m.Dropped(ctx)
	if err != nil {
		return err
	}
	for _, t := range append(open, dropped...) {
		if t.Major == "" || t.Approved || !m.looksAfter(m.categoryOf(me), t.Project) && !m.ofBoss(t, m.categoryOf(me)) {
			continue
		}
		switch t.State {
		case protocol.TodoNext:
			if begins(t.ID, t.Title, req) {
				return &UserError{fmt.Sprintf("任务板上的 %s「%s」就是这件事，还在等用户批准。带上 todo_id 再派，你写的要求会留到用户批准。%s", t.ID, t.Title, notTheSame)}
			}
		case protocol.TodoLater, protocol.TodoDropped:
			if about(t.Title, req) {
				return &UserError{fmt.Sprintf("用户没有同意做「%s」：%s。用户想做时会自己在任务板上拿出来", t.Title, orElse(t.Note, "没写原因"))}
			}
		}
	}
	return nil
}

// notAroundElsewhere is that for the boards of the other devices, wherever the work is to go. Those that cannot be asked
// hold nothing up: unchecked says to the boss which they are.
func (m *Manager) notAroundElsewhere(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (unchecked string, err error) {
	if m.opt.Peers == nil {
		return "", nil
	}
	category := m.categoryOf(me)
	open, closed := m.reachable(category)
	all := m.askAll(ctx, open, protocol.HubCall{Caller: m.callerOf(from, me, category, ""), Request: protocol.AgentHubRequest{Action: protocol.HubTodos}})
	for _, r := range all {
		if r.err != nil {
			continue
		}
		on := "「" + r.from.Info.Name + "」"
		for _, x := range boardThings(r.Text) {
			switch {
			case x.waits && begins(x.id, x.title, req):
				return "", &UserError{fmt.Sprintf("%s的任务板上，%s「%s」就是这件事，还在等用户批准，没有派出。带上 todo_id 再派，你写的要求会留到用户批准。%s", on, x.id, x.title, notTheSame)}
			case !x.waits && about(x.title, req):
				return "", &UserError{fmt.Sprintf("%s的任务板上记着，「%s」用户没有同意，或者先放下了，没有派出。用户想做时会自己在任务板上拿出来", on, x.title)}
			}
		}
	}
	var left []string
	for _, s := range unseen(all, closed) {
		// Where this boss may not work there is nothing of its own to look at.
		if !strings.HasSuffix(s, m.notFor(category)) {
			left = append(left, s)
		}
	}
	if len(left) == 0 {
		return "", nil
	}
	return "\n没能核对别的设备的任务板上有没有同一件事在等用户批准：" + strings.Join(left, "；") + "。你知道有的话，先让它停下，问过用户再做。", nil
}

// unseen is closed and what to say of the devices that did not answer what they were asked.
func unseen(all []reply, closed []string) (out []string) {
	for _, r := range all {
		var no *UserError
		switch {
		case r.err == nil:
		case errors.As(r.err, &no):
			out = append(out, "「"+r.from.Info.Name+"」"+no.Msg)
		default:
			out = append(out, "「"+r.from.Info.Name+"」没有回应")
		}
	}
	return append(out, closed...)
}
