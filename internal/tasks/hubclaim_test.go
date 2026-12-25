package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (h *hubEnv) working(t *testing.T) protocol.Task {
	t.Helper()
	x := h.begin(t, protocol.PermissionAuto, "[[slow 20000]]", lineage{parent: h.boss.ID})
	h.wait(t, x.ID, protocol.TaskRunning)
	return x
}

func (h *hubEnv) claim(t *testing.T, id string) string {
	t.Helper()
	return h.must(t, id, protocol.AgentHubRequest{Action: protocol.HubClaim, Text: "合并登录和问候"})
}

// freed waits until id is told that the turn is free.
func (h *hubEnv) freed(t *testing.T, id string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if slices.ContainsFunc(h.told(t, id), func(ev protocol.Event) bool {
			return strings.Contains(ev.Text, "已经放开了：合并登录和问候")
		}) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("not told: %v", h.types(t, id))
		}
	}
}

func TestOnlyOneHasTheTurn(t *testing.T) {
	h := newHub(t)
	a, b := h.working(t), h.begin(t, protocol.PermissionAuto, "二", lineage{parent: h.boss.ID})
	h.waitTold(t, h.boss.ID, 1)
	b2 := h.working(t)
	if out := h.claim(t, a.ID); !strings.Contains(out, "占住了") {
		t.Fatal(out)
	}
	if out := h.claim(t, a.ID); !strings.Contains(out, "占住了") {
		t.Errorf("once more by the one that has it: %s", out)
	}
	if out := h.claim(t, b2.ID); !strings.Contains(out, "现在不行") || !strings.Contains(out, a.ID) || !strings.Contains(out, "合并登录和问候") {
		t.Errorf("a second one: %s", out)
	}
	if out := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList}); strings.Count(out, "正占着") != 1 {
		t.Errorf("the boss cannot see whose turn it is:\n%s", out)
	}
	if _, err := h.call(b2.ID, protocol.AgentHubRequest{Action: protocol.HubRelease}); !isUserError(err) {
		t.Errorf("one that waits ended the other's turn: %v", err)
	}
	// One whose own turn is over could never let go.
	if _, err := h.call(b.ID, protocol.AgentHubRequest{Action: protocol.HubClaim, Text: "合并"}); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a task at rest: %v", err)
	}
	h.must(t, a.ID, protocol.AgentHubRequest{Action: protocol.HubRelease})
	if out := h.claim(t, b2.ID); !strings.Contains(out, "占住了") {
		t.Errorf("after it was let go: %s", out)
	}
	if _, err := h.call(a.ID, protocol.AgentHubRequest{Action: protocol.HubClaim, Text: " "}); !isUserError(err) {
		t.Errorf("without saying what for: %v", err)
	}
	if _, err := h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubClaim, Text: "合并"}); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a boss does not do the work itself: %v", err)
	}
}

// However the one that has the turn comes to its end, those who wait hear of it.
func TestTurnEndsWithTheTask(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		prompt string
		end    func(h *hubEnv, id string) error
	}{
		"done":    {"[[slow 3000]]", func(*hubEnv, string) error { return nil }},
		"stopped": {"[[slow 20000]]", func(h *hubEnv, id string) error { return h.m.Interrupt(ctx, id) }},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHub(t)
			a := h.begin(t, protocol.PermissionAuto, c.prompt, lineage{parent: h.boss.ID})
			h.wait(t, a.ID, protocol.TaskRunning)
			h.claim(t, a.ID)
			b := h.begin(t, protocol.PermissionAuto, "[[slow 300]]", lineage{parent: h.boss.ID})
			h.wait(t, b.ID, protocol.TaskRunning)
			if out := h.claim(t, b.ID); !strings.Contains(out, "现在不行") {
				t.Fatal(out)
			}
			// It ends its own turn and waits to be woken.
			h.wait(t, b.ID, protocol.TaskIdle)
			if err := c.end(h, a.ID); err != nil {
				t.Fatal(err)
			}
			h.freed(t, b.ID)
		})
	}
}

// One whose background steps still run at rest keeps its turn, and may be deleted with it.
func TestDeletedOneLetsGo(t *testing.T) {
	h := newHub(t)
	a, b := h.begin(t, protocol.PermissionAuto, "一", lineage{parent: h.boss.ID}), h.working(t)
	h.waitTold(t, h.boss.ID, 1)
	h.m.claimMu.Lock()
	h.m.claims[h.m.projectOf(a.Workdir)] = &claim{holder: a.ID, title: a.Title, what: "合并登录和问候"}
	h.m.claimMu.Unlock()
	h.claim(t, b.ID)
	if _, err := h.m.Delete(context.Background(), a.ID, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if out := h.claim(t, b.ID); !strings.Contains(out, "占住了") {
		t.Error(out)
	}
}

func TestStoppedOneIsNotWokenForTheTurn(t *testing.T) {
	h := newHub(t)
	a, b := h.working(t), h.working(t)
	h.claim(t, a.ID)
	h.claim(t, b.ID)
	if err := h.m.Interrupt(context.Background(), b.ID); err != nil {
		t.Fatal(err)
	}
	h.wait(t, b.ID, protocol.TaskInterrupted)
	h.must(t, a.ID, protocol.AgentHubRequest{Action: protocol.HubRelease})
	time.Sleep(200 * time.Millisecond)
	if q, _ := h.st.Queue(context.Background(), b.ID); len(q) != 0 || len(h.told(t, b.ID)) != 0 {
		t.Errorf("the user stopped it, but it got %+v", q)
	}
	if n := len(h.told(t, a.ID)); n != 0 {
		t.Error("the one that let go was told of it")
	}
}
