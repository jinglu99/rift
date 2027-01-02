package tasks

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// crew are agents that do nothing until told and keep their own account of who is at work in which folder: what riftd
// makes of it is not asked.
type crew struct {
	stubAdapter
	mu sync.Mutex
	// at are those at work, by folder, each with whether it is its turn or only a command left behind.
	at    map[string]map[*hand]bool
	hands []*hand
	// looks are the sessions of tasks that only look.
	looks map[string]bool
	wrong []string
	began int
}

func (c *crew) Kind() protocol.AgentKind { return protocol.AgentClaudeCode }

func (c *crew) Start(_ context.Context, spec agent.SessionSpec) (agent.Session, error) {
	h := &hand{stubSession: stubSession{events: make(chan protocol.Event, 1024), done: make(chan struct{})}, c: c, dir: realOrClean(spec.Workdir), id: spec.SessionID}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hands = append(c.hands, h)
	return h, nil
}

// does notes that h is at work in its folder, or no more. Caller holds c.mu.
func (c *crew) does(h *hand, turn, behind bool) {
	h.turn, h.behind = turn, behind
	if strings.Contains(h.dir, "/bosses/") {
		// The conversations of a boss share a folder in which nothing is done.
		return
	}
	if !turn && !behind {
		delete(c.at[h.dir], h)
		return
	}
	if c.at[h.dir] == nil {
		c.at[h.dir] = map[*hand]bool{}
	}
	c.at[h.dir][h] = true
	n := 0
	for o := range c.at[h.dir] {
		if !c.looks[o.id] {
			n++
		}
	}
	if n > 1 {
		c.wrong = append(c.wrong, fmt.Sprintf("%d at work in %s", n, h.dir))
	}
}

// hand is one agent process.
type hand struct {
	stubSession
	c            *crew
	dir, id      string
	turn, behind bool
	asked, over  bool
}

func (h *hand) say(evs ...protocol.Event) {
	if !h.over {
		for _, ev := range evs {
			h.events <- ev
		}
	}
}

func (h *hand) Send(_ context.Context, in agent.UserInput) error {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	if h.over {
		return agent.ErrClosed
	}
	if !h.turn {
		h.c.began++
	}
	h.c.does(h, true, h.behind)
	h.say(protocol.Event{Type: protocol.EventAssistantText, Text: "at it"})
	return nil
}

func (h *hand) Respond(context.Context, string, protocol.Decision, string, map[string]any) error {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	h.asked = false
	return nil
}

func (h *hand) Interrupt(context.Context) error {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	if h.turn {
		h.c.does(h, false, h.behind)
		h.say(protocol.Event{Type: protocol.EventTurnDone, AgentMsgID: "m_" + randHex(4)})
	}
	return nil
}

func (h *hand) Close() error {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	if !h.over {
		h.c.does(h, false, false)
		h.over = true
		close(h.events)
		close(h.done)
	}
	return nil
}

// moves has one that is at work do something by itself: end its turn, ask the user, leave a command behind or see one end.
func (c *crew) moves(r *rand.Rand) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var at []*hand
	for _, h := range c.hands {
		if !h.over && (h.turn || h.behind) {
			at = append(at, h)
		}
	}
	if len(at) == 0 {
		return
	}
	h := at[r.IntN(len(at))]
	done := protocol.Event{Type: protocol.EventTurnDone, AgentMsgID: "m_" + randHex(4)}
	switch n := r.IntN(10); {
	case h.turn && h.asked:
	case h.turn && n < 2:
		h.asked = true
		h.say(protocol.Event{Type: protocol.EventPermissionRequest, RequestID: "p_" + randHex(4), Tool: "Bash", Input: map[string]any{"command": "touch a"}})
	case h.turn && n < 4 && !h.behind:
		c.does(h, false, true)
		h.say(protocol.Event{Type: protocol.EventToolCall, ToolUseID: "b1", Tool: "Bash", Input: map[string]any{"command": "sleep 9"}},
			protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "b1", AgentTaskID: "bt1", Background: true}, done)
	case h.turn && n < 5:
		h.say(protocol.Event{Type: protocol.EventError, Text: "坏了"}, protocol.Event{Type: protocol.EventTurnDone, IsError: true})
		c.does(h, false, h.behind)
	case h.turn:
		// To the folder it is over before riftd hears of it.
		c.does(h, false, h.behind)
		h.say(done)
	case h.behind && n < 5:
		// Claude Code goes on when what it left behind is done.
		c.does(h, true, false)
		h.say(protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "b1", AgentTaskID: "bt1", StepStatus: protocol.StepCompleted}, protocol.Event{Type: protocol.EventAssistantText, Text: "it is done"})
	case h.behind:
		c.does(h, false, false)
		h.say(protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "b1", AgentTaskID: "bt1", StepStatus: protocol.StepCompleted})
	}
}

// ends has all that are at work come to their end.
func (c *crew) ends() (any bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.hands {
		if h.over || !h.turn && !h.behind || h.asked {
			continue
		}
		any = true
		if h.behind {
			h.say(protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "b1", AgentTaskID: "bt1", StepStatus: protocol.StepCompleted})
		}
		turn := h.turn
		c.does(h, false, false)
		if turn {
			h.say(protocol.Event{Type: protocol.EventTurnDone, AgentMsgID: "m_" + randHex(4)})
		}
	}
	return any
}

func (c *crew) broke() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.wrong)
}

// Whatever the user, the boss, the agents and restarts do in whatever order, no two are at work in one folder, and in the
// end nobody is left waiting for one that is free.
func TestNoTwoChangeOnePlaceWhateverHappens(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 2027))
			c := &crew{at: map[string]map[*hand]bool{}, looks: map[string]bool{}}
			w := newWorkingWith(t, c)
			ctx := context.Background()
			a := w.make(t, "一", append(putIn(protocol.WorkCopy, "app", "api"), putIn(protocol.WorkDirect, "photos")...)...)
			b := w.make(t, "二", append(putIn(protocol.WorkCopy, "app"), putIn(protocol.WorkDirect, "photos")...)...)
			var ids []string
			pick := func() string {
				if len(ids) == 0 {
					return ""
				}
				return ids[r.IntN(len(ids))]
			}
			boss := func() {
				// What it is told of results must not pile up.
				w.lockBoss(t, func(x *task) { x.wakes = maxWakes })
			}
			step := func() string {
				id := pick()
				switch n := r.IntN(100); {
				case len(ids) < 3 || n < 8 && len(ids) < 14:
					x, place := a, []string{"app", "api", "photos"}[r.IntN(3)]
					if r.IntN(2) == 0 {
						x, place = b, []string{"app", "photos"}[r.IntN(2)]
					}
					out, err := w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStartInWork, OffBoard: r.IntN(2) == 0, Title: fmt.Sprint("件", len(ids), seed), Text: "做", Work: &protocol.WorkAsk{ID: x.ID, Change: place}})
					if err != nil {
						t.Fatal(err)
					}
					if got := handed.FindStringSubmatch(out); got != nil {
						ids = append(ids, got[1])
					}
					return "give"
				case n < 11:
					msgN++
					x, err := w.m.Create(ctx, protocol.CreateTaskRequest{Workdir: w.photos, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "自己开的", ClientMsgID: fmt.Sprint("c", msgN)})
					if err != nil {
						t.Fatal(err)
					}
					ids = append(ids, x.ID)
					return "create"
				case n < 15:
					evs, _ := w.st.Events(ctx, id, 0, 0)
					done := slices.DeleteFunc(find(evs, protocol.EventTurnDone), func(ev protocol.Event) bool { return ev.AgentMsgID == "" })
					if len(done) == 0 {
						return "no fork"
					}
					msgN++
					if x, err := w.m.Fork(ctx, Creator{}, id, protocol.ForkTaskRequest{AtSeq: done[r.IntN(len(done))].Seq, ClientMsgID: fmt.Sprint("f", msgN)}); err == nil {
						ids = append(ids, x.ID)
					}
					return "fork"
				case n < 30:
					msgN++
					mode := []protocol.SendMode{"", protocol.SendQueue}[r.IntN(2)]
					_, _ = w.m.Send(ctx, id, protocol.SendMessageRequest{Text: "还有", ClientMsgID: fmt.Sprint("m", msgN), Mode: mode})
					return "send"
				case n < 36:
					_, _ = w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: "补一句", Withdraw: true})
					return "message"
				case n < 42:
					_ = w.m.Interrupt(ctx, id)
					return "stop"
				case n < 45:
					_, _ = w.call(w.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: id})
					return "the boss stops"
				case n < 52:
					if x, err := w.m.Task(ctx, id); err == nil && x.CutOff != nil {
						_, _ = w.m.Continue(ctx, id, x.CutOff.ID)
					}
					return "go on"
				case n < 59:
					_, _ = w.m.LetOthers(ctx, id)
					return "let others"
				case n < 66:
					_ = w.m.ResumeQueue(ctx, id)
					return "resume"
				case n < 74:
					evs, _ := w.st.Events(ctx, id, 0, 0)
					if open := openRequests(evs); len(open) > 0 {
						_, _ = w.m.Respond(ctx, id, open[0], protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow})
					}
					return "allow"
				case n < 76:
					_, _ = w.m.SetArchived(ctx, id, true, false)
					return "archive"
				case n < 78:
					if _, err := w.m.Delete(ctx, id, DeleteOptions{Worktree: true}); err == nil {
						ids = slices.DeleteFunc(ids, func(x string) bool { return x == id })
					}
					return "delete"
				case n < 81:
					if evs, _ := w.st.Events(ctx, id, 0, 0); len(find(evs, protocol.EventUserMessage)) > 0 {
						_, _ = w.m.Rewind(ctx, Creator{}, id, protocol.RewindRequest{AtSeq: find(evs, protocol.EventUserMessage)[0].Seq, Conversation: true})
					}
					return "rewind"
				case n < 83:
					w.again(t)
					boss()
					return "restart"
				}
				c.moves(r)
				return "the agent"
			}
			boss()
			var did []string
			for range 160 {
				did = append(did, step())
				if r.IntN(3) == 0 {
					time.Sleep(time.Duration(r.IntN(4)) * time.Millisecond)
				}
				c.settle(w)
				if wrong := c.broke(); len(wrong) > 0 {
					t.Fatalf("%v\nafter %s", wrong, strings.Join(did, ", "))
				}
			}
			// Everyone comes to an end and lets the others go: whoever waited has had its turn then.
			for range 400 {
				for _, id := range ids {
					evs, _ := w.st.Events(ctx, id, 0, 0)
					if open := openRequests(evs); len(open) > 0 {
						_, _ = w.m.Respond(ctx, id, open[0], protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow})
					}
					if x, err := w.m.Task(ctx, id); err == nil && x.Holds != nil && x.Holds.Halfway {
						_, _ = w.m.LetOthers(ctx, id)
					}
				}
				if !c.ends() && len(w.opt.Works.Waiting()) == 0 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if wrong := c.broke(); len(wrong) > 0 {
				t.Fatalf("%v\nafter %s", wrong, strings.Join(did, ", "))
			}
			if left := w.opt.Works.Waiting(); len(left) > 0 {
				for _, id := range left {
					x, _ := w.m.Task(ctx, id)
					t.Errorf("%s still waits: %s %+v", id, x.Status, x.WaitsFor)
				}
				t.Fatalf("after %s", strings.Join(did, ", "))
			}
			for _, id := range ids {
				x, err := w.m.Task(ctx, id)
				if err != nil || x.Archived || x.Status != protocol.TaskIdle {
					continue
				}
				w.lockTask(t, id, func(x *task) {
					if q, err := w.st.Queue(ctx, id); err == nil && len(q) > 0 && !x.paused && x.t.Status == protocol.TaskIdle {
						t.Errorf("%s is free and has %d messages that nobody sends", id, len(q))
					}
					if evs, err := w.st.Events(ctx, id, 0, 0); err == nil && !x.paused && len(find(evs, protocol.EventUserMessage)) == 0 && len(find(evs, protocol.EventForked)) == 0 {
						t.Errorf("%s was made and never began", id)
					}
				})
			}
			if c.began < 20 {
				t.Errorf("only %d turns began: this looked at nothing", c.began)
			}
		})
	}
}

// settle lets the boss, who is no part of this, come to its rest.
func (c *crew) settle(w *working) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.hands {
		if h.turn && !h.over && strings.Contains(h.dir, "/bosses/") {
			c.does(h, false, false)
			h.say(protocol.Event{Type: protocol.EventTurnDone, AgentMsgID: "m_" + randHex(4)})
		}
	}
}

func newWorkingWith(t *testing.T, c *crew) *working {
	t.Helper()
	stop := make(chan struct{})
	done := make(chan struct{})
	t.Cleanup(func() { close(stop); <-done })
	go func() {
		// The boss is no part of this: its turns end by themselves.
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				c.settle(nil)
			}
		}
	}()
	return newWorking(t, 8, func(o *Options) { o.Adapters = []agent.Adapter{c} })
}
