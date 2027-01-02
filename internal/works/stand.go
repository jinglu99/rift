package works

import (
	"cmp"
	"slices"

	"rift/internal/protocol"
)

// Part is how one task of a work stands on the board, or what is to become one. shared/works.ts has the same, and both go
// by shared/examples/works/stands.json.
type Part struct {
	TaskID string `json:"task_id,omitempty"`
	TodoID string `json:"todo_id,omitempty"`
	// Column is what the board shows it in, Todo.Shows where that is known.
	Column  protocol.TodoColumn `json:"column"`
	Wait    protocol.TodoWait   `json:"wait,omitempty"`
	Ready   string              `json:"ready,omitempty"`
	Dropped bool                `json:"dropped,omitempty"`
}

// waitRank is what the user is told first of several things that wait for them.
var waitRank = []protocol.TodoWait{protocol.WaitAsk, protocol.WaitStopped, protocol.WaitMajor, protocol.WaitRemind}

// Stand is where a work stands as a whole: what one of its tasks needs of the user comes first, and that they can try it
// only once all of them are through. ended is that they said it is right, which goes for what there was by then: whatever
// is given away later counts anew, on the board or not.
func Stand(ended bool, parts []Part) protocol.WorkStand {
	var s protocol.WorkStand
	var see, try []Part
	// over are those the board says are over, aside those that were never on it and are through: nobody called them right.
	over, aside := 0, 0
	for _, p := range parts {
		switch {
		case p.Dropped || p.Column == protocol.ColumnLater:
		case p.Column == protocol.ColumnYou && p.Wait != protocol.WaitTest:
			see = append(see, p)
		case p.Column == protocol.ColumnYou:
			s.Done++
			try = append(try, p)
		case p.Column == protocol.ColumnFinished:
			s.Done++
		case p.Column == protocol.ColumnDone:
			s.Done++
			if p.TodoID == "" {
				aside++
			} else {
				over++
			}
		case p.Column == protocol.ColumnNext:
			s.Waiting++
		default:
			s.Doing++
		}
	}
	name := func(of []Part) {
		for _, p := range of {
			if p.TaskID != "" {
				s.TaskIDs = append(s.TaskIDs, p.TaskID)
			}
			if p.TodoID != "" {
				s.TodoIDs = append(s.TodoIDs, p.TodoID)
			}
		}
	}
	rank := func(w protocol.TodoWait) int {
		if i := slices.Index(waitRank, w); i >= 0 {
			return i
		}
		return len(waitRank)
	}
	switch {
	case len(see) > 0:
		first := slices.MinFunc(see, func(a, b Part) int { return cmp.Compare(rank(a.Wait), rank(b.Wait)) })
		s.Column, s.Wait = protocol.WorkYou, first.Wait
		name(see)
	case s.Doing+s.Waiting > 0:
		s.Column = protocol.WorkNow
	case over+aside == s.Done && (ended || over > 0):
		s.Column = protocol.WorkEnded
	case s.Done == 0:
		s.Column = protocol.WorkEmpty
	case len(try) > 0:
		s.Column, s.Wait, s.Ready = protocol.WorkYou, protocol.WaitTest, try[0].Ready
		name(try)
	default:
		s.Column = protocol.WorkChecking
	}
	return s
}
