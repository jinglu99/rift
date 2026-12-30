package memory

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// together is devices that share what is known of a category by themselves: nobody picks them, nobody is asked.
func together(t *testing.T, names ...string) *lan {
	t.Helper()
	l := newLan(t, names...)
	for _, s := range l.devs {
		s.Categories = func() []string { return []string{"work"} }
	}
	return l
}

func (l *lan) tell(name string, req protocol.AgentMemoryRequest) string {
	l.t.Helper()
	req.Action, req.Scope, req.Summary = protocol.MemorySave, protocol.MemoryScopeCategory, "一句话"
	if req.ID != "" {
		m, err := l.devs[name].Store.Get(context.Background(), req.ID)
		if err != nil {
			l.t.Fatal(err)
		}
		req.Version = version(m)
	}
	_, note, err := l.devs[name].Agent(context.Background(), Reach{Category: sharedWork}, req, Writer{})
	if err != nil {
		l.t.Fatalf("%s: %v", name, err)
	}
	return note.ID
}

// all is every memory a device has of the category: title, text and who wrote it.
func (l *lan) all(name string) string {
	l.t.Helper()
	ms, err := l.devs[name].Store.List(context.Background(), sharedWork, false)
	if err != nil {
		l.t.Fatal(err)
	}
	var out []string
	for _, m := range ms {
		out = append(out, fmt.Sprintf("%s=%s@%s", m.Title, m.Body, m.By))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (l *lan) everywhere(when, want string) {
	l.t.Helper()
	for n, s := range l.devs {
		if got := l.all(n); got != want {
			l.t.Errorf("%s: %s has %q, want %q", when, n, got, want)
		}
		if v, err := s.Scope(context.Background(), sharedWork); err != nil || v.Conflicts != 0 {
			l.t.Errorf("%s: %s has %d conflicts, %v", when, n, v.Conflicts, err)
		}
	}
}

func TestWhatWasNotedApartIsAllKept(t *testing.T) {
	l := together(t, "a", "b", "c")
	// The same twice, and two that say the opposite: which of them holds is not for a device to decide.
	l.tell("a", protocol.AgentMemoryRequest{Title: "发布", Body: "周五可以"})
	l.tell("b", protocol.AgentMemoryRequest{Title: "发布", Body: "周五不行"})
	l.tell("b", protocol.AgentMemoryRequest{Title: "端口", Body: "8080"})
	l.tell("c", protocol.AgentMemoryRequest{Title: "端口", Body: "8080"})
	l.settle()
	l.everywhere("after they met", "发布=周五不行@b 发布=周五可以@a 端口=8080@b 端口=8080@c")
}

func TestClocksDoNotSayWhatIsNewer(t *testing.T) {
	l := together(t, "a", "b", "c")
	year := func(n int) func() time.Time {
		return func() time.Time { return time.Date(n, 1, 1, 0, 0, 0, 0, time.UTC) }
	}
	l.devs["a"].Store.now, l.devs["b"].Store.now = year(2036), year(2016)
	kept := l.tell("a", protocol.AgentMemoryRequest{Title: "甲", Body: "旧"})
	gone := l.tell("a", protocol.AgentMemoryRequest{Title: "乙", Body: "旧"})
	l.settle()
	l.online("c", false)
	l.tell("b", protocol.AgentMemoryRequest{ID: kept, Title: "甲", Body: "新"})
	if _, _, err := l.devs["b"].Agent(context.Background(), Reach{Category: sharedWork}, protocol.AgentMemoryRequest{Action: protocol.MemoryDelete, ID: gone}, Writer{}); err != nil {
		t.Fatal(err)
	}
	l.settle()
	// It was away all the while and still has both as they were.
	l.online("c", true)
	l.settle()
	l.everywhere("changed by the one whose clock is behind", "甲=新@b")
}

func TestDevicesNeverThereTogether(t *testing.T) {
	l := together(t, "a", "b", "c")
	l.online("c", false)
	l.tell("a", protocol.AgentMemoryRequest{Title: "甲", Body: "一"})
	l.settle()
	l.online("a", false)
	l.online("c", true)
	l.tell("c", protocol.AgentMemoryRequest{Title: "乙", Body: "二"})
	l.settle()
	l.online("c", false)
	l.online("a", true)
	l.settle()
	l.everywhere("by way of b", "乙=二@c 甲=一@a")
}
