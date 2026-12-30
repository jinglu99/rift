package memory

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

var sharedWork = CategoryScope("work")

// remember has a boss on a device keep something about its category.
func (l *lan) remember(name, title string) {
	l.t.Helper()
	if _, _, err := l.devs[name].Agent(context.Background(), Reach{Category: sharedWork}, protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: protocol.MemoryScopeCategory,
		Title: title, Summary: "一句话", Body: "正文 " + title}, Writer{}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lan) knows(name string) string {
	l.t.Helper()
	all, err := l.devs[name].Store.List(context.Background(), work, false)
	if err != nil {
		l.t.Fatal(err)
	}
	var out []string
	for _, m := range all {
		out = append(out, m.Title)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestDevicesOfACategoryShareWhatIsKnownOfIt(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	allowed := map[string]bool{"a": true, "b": true}
	for _, s := range l.devs {
		s.Categories = func() []string { return []string{"work"} }
		s.Stand = only(func(scope, device string) bool { return scope != sharedWork || allowed[device] })
	}
	// Both have some of their own before they meet: nobody is asked.
	l.remember("a", "甲")
	l.remember("b", "乙")
	l.settle()
	for _, n := range []string{"a", "b"} {
		if got := l.knows(n); got != "乙 甲" && got != "甲 乙" {
			t.Errorf("%s knows %q", n, got)
		}
	}
	if got := l.knows("c"); got != "" || l.heard("c", "正文") {
		t.Errorf("one that may not do it knows %q", got)
	}
	// A device that was off comes in later.
	l.online("c", false)
	allowed["c"] = true
	l.settle()
	l.online("c", true)
	l.settle()
	if got := l.knows("c"); len(strings.Fields(got)) != 2 {
		t.Errorf("once it may, c knows %q", got)
	}
	// No longer one of them, it hears nothing new.
	delete(allowed, "c")
	l.remember("a", "丙")
	l.settle()
	if got := l.knows("c"); strings.Contains(got, "丙") || l.heard("c", "正文 丙") {
		t.Errorf("it still hears: %q", got)
	}
	if got := l.knows("b"); !strings.Contains(got, "丙") {
		t.Errorf("b knows %q", got)
	}
	var e *Error
	if _, err := l.devs["a"].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: sharedWork, DeviceIDs: []string{"a", "c"}}); !errors.As(err, &e) {
		t.Errorf("picked by hand: %v", err)
	}
	if v, err := l.devs["a"].Scope(context.Background(), work); err != nil || v.Shareable {
		t.Errorf("%+v %v", v, err)
	}
}
