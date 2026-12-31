package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func (l line) places(r *http.Request, to string, body []byte) (*http.Response, error) {
	if !l.tells[to] {
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Header: http.Header{}}, nil
	}
	var req protocol.MemoryPlaces
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	ans, err := l.devs[to].ReceivePlaces(r.Context(), l.from, req)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(ans)
	l.mu.Lock()
	l.said = append(l.said, wire{to, l.from, string(b)})
	l.mu.Unlock()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
}

// town is devices that work out by themselves where a project's memories belong. Each goes by its own copy of whose the
// project is, as while one has not heard of a change.
type town struct {
	*lan
	has map[string]bool
	// whose is by device; limits are the devices each boss may use, none for all; a boss not in knows is one the device
	// has not heard of.
	whose  map[string]string
	limits map[string][]string
	knows  map[string]map[string]bool
}

func newTown(t *testing.T, names ...string) *town {
	t.Helper()
	w := &town{lan: newLan(t, names...), has: map[string]bool{}, whose: map[string]string{}, limits: map[string][]string{}, knows: map[string]map[string]bool{}}
	for n, s := range w.devs {
		w.has[n], w.tells[n] = true, true
		s.Kept = &Places{k: kept{Begun: true}}
		w.knows[n] = map[string]bool{"work": true, "home": true}
		s.Stand = func(scope string) protocol.MemoryStand {
			st := protocol.MemoryStand{Has: scope != projA || w.has[n], Sure: true}
			if b := w.whose[n]; scope == projA && b != "" {
				st.Sure = w.knows[n][b]
				st.Limit = protocol.MemoryLimit{Whose: []string{b}, Limited: len(w.limits[b]) > 0, Devices: w.limits[b]}
			}
			return st
		}
		s.Here = func() []string {
			if w.has[n] {
				return []string{projA}
			}
			return nil
		}
	}
	return w
}

func (w *town) give(boss string) {
	for n := range w.devs {
		w.whose[n] = boss
	}
}

func (w *town) wants(titles string, names ...string) {
	w.t.Helper()
	for _, n := range names {
		w.want(n, titles)
	}
}

func (w *town) why(on, of string) protocol.MemoryWhy {
	w.t.Helper()
	v, err := w.devs[on].Scope(context.Background(), projA)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, d := range append(slices.Clone(v.Devices), v.Elsewhere...) {
		if d.DeviceID == of {
			return d.Why
		}
	}
	return "missing"
}

// set is what the settings do for the devices of a project to be ids.
func (w *town) set(on string, ids ...string) error {
	req := protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: ids}
	sh, err := w.devs[on].Store.Share(context.Background(), projA)
	if err != nil {
		w.t.Fatal(err)
	}
	for id, m := range sh.members {
		if m.In && !slices.Contains(ids, id) {
			req.TakeOff = append(req.TakeOff, id)
		}
	}
	_, err = w.devs[on].SetDevices(context.Background(), req)
	return err
}

// Devices come in by themselves while the user looks at who has a project's memories: taking one off, or putting one in,
// must neither fail for that nor take off another.
func TestTakingOneOffWhileAnotherComesIn(t *testing.T) {
	w := newTown(t, "a", "b", "c")
	w.has["c"] = false
	w.at("a").save("project", "甲", "")
	w.settle()
	w.has["c"] = true
	come := func(from, to string) {
		w.mu.Lock()
		w.during = nil
		w.mu.Unlock()
		// In the middle of asking b, c turns out to have the project.
		w.devs["a"].tellPlaces(context.Background())
		w.devs["a"].followProjects(context.Background(), "a")
	}
	if _, err := w.devs["a"].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"a"}, TakeOff: []string{"b"}}); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.wants("甲", "a", "c")
	w.want("b", "")
	w.has["c"] = false
	w.settle()
	w.mu.Lock()
	w.during = come
	w.mu.Unlock()
	w.has["c"] = true
	if _, err := w.devs["a"].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"a", "b"}}); err != nil {
		t.Errorf("putting b back: %v", err)
	}
	w.at("a").save("project", "乙", "")
	w.settle()
	w.wants("乙 甲", "a", "b", "c")
}

func TestAProjectsMemoriesAreWhereItIs(t *testing.T) {
	w := newTown(t, "a", "b", "c")
	w.has["c"] = false
	// Each has some of its own from before: nobody is asked, and nothing is lost.
	w.at("a").save("project", "甲", "body-of-a")
	w.at("b").save("project", "乙", "body-of-b")
	w.settle()
	w.wants("乙 甲", "a", "b")
	w.want("c", "")
	if w.heard("c", "body-of") || w.heard("c", "甲") {
		t.Error("a device without the project was told of it")
	}
	if w.why("a", "c") != protocol.MemoryNoProject || w.why("a", "b") != "" {
		t.Errorf("shown as %q and %q", w.why("a", "c"), w.why("a", "b"))
	}
	w.has["c"] = true
	w.settle()
	w.wants("乙 甲", "c")
	w.at("c").save("project", "丙", "")
	w.settle()
	w.wants("丙 乙 甲", "a", "b", "c")
	// What applies to the user stays the user's to pick.
	w.at("a").save("user", "偏好", "")
	w.settle()
	if all, _ := w.devs["b"].Store.List(context.Background(), UserScope, false); len(all) != 0 {
		t.Error("what applies to the user went out by itself")
	}
}

func TestOnlyWhereTheBossMayWork(t *testing.T) {
	w := newTown(t, "a", "b", "c")
	w.limits["work"] = []string{"a", "b"}
	w.give("work")
	w.at("a").save("project", "甲", "body-of-a")
	w.at("c").save("project", "丙", "body-of-c")
	w.settle()
	w.wants("甲", "a", "b")
	w.want("c", "丙")
	if w.heard("c", "body-of-a") || w.heard("a", "body-of-c") || w.heard("b", "body-of-c") {
		t.Error("text went over the border")
	}
	if got := w.why("a", "c"); got != protocol.MemoryNotAllowed {
		t.Errorf("shown as %q", got)
	}
	var e *Error
	if err := w.set("a", "a", "b", "c"); !errors.As(err, &e) {
		t.Errorf("picked by hand: %v", err)
	}
}

// Whatever one of the two gets wrong, the other does not go along with it.
func TestBothHaveToSayTheSame(t *testing.T) {
	for name, wrong := range map[string]func(*town){
		"one has not heard whose it is":     func(w *town) { w.whose["b"] = "" },
		"one has not heard of the boss":     func(w *town) { w.knows["b"]["work"] = false },
		"neither has heard of the boss":     func(w *town) { w.knows["a"]["work"], w.knows["b"]["work"] = false, false },
		"one has it with another boss":      func(w *town) { w.whose["b"] = "home" },
		"one says it has the project alone": func(w *town) { w.has["b"] = false },
	} {
		for _, who := range []string{"a", "b"} {
			w := newTown(t, "a", "b")
			w.limits["work"] = []string{"a", "b"}
			w.give("work")
			wrong(w)
			if who == "b" && !w.has["b"] {
				continue
			}
			w.at(who).save("project", "甲", "body-of-it")
			w.settle()
			if w.heard("a", "body-of-it") || w.heard("b", "body-of-it") {
				t.Errorf("%s: %s gave it away", name, who)
			}
			w.knows["a"]["work"], w.knows["b"]["work"], w.has["b"] = true, true, true
			w.give("work")
			w.settle()
			w.wants("甲", "a", "b")
		}
	}
}

// A device asks for what it is not to have, as one with rules of its own would.
func TestAskingDoesNotHelp(t *testing.T) {
	w := newTown(t, "a", "b")
	w.limits["work"] = []string{"a"}
	w.give("work")
	w.at("a").save("project", "甲", "body-of-a")
	w.settle()
	// b is sure that everybody may have it, and that a said so.
	w.devs["b"].Stand = func(string) protocol.MemoryStand { return protocol.MemoryStand{Has: true, Sure: true} }
	b := w.devs["b"]
	b.mu.Lock()
	b.hear(context.Background(), projA, "a", &protocol.MemoryStand{Has: true, Sure: true})
	b.mu.Unlock()
	if err := w.set("b", "a", "b"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.heard("b", "body-of-a") {
		t.Error("it got what it asked for")
	}
	// Nor when it claims that the user picked it.
	req := protocol.MemorySync{Scope: projA, Group: "g_0", Compare: true, Stand: &protocol.MemoryStand{Has: true, Sure: true, Limit: protocol.MemoryLimit{Whose: []string{"work"}, Limited: true, Devices: []string{"a"}}},
		Members: []protocol.MemoryMember{{DeviceID: "a", KeyHash: "key-a", In: true, N: 9, Picked: true}, {DeviceID: "b", KeyHash: "key-b", In: true, N: 9, Picked: true}}}
	r, err := w.devs["a"].Receive(context.Background(), "b", "key-b", req)
	if err != nil || !r.Held || len(r.Memories)+len(r.Want)+len(r.Members) != 0 {
		t.Errorf("%+v %v", r, err)
	}

	// The same of one that waits since the project went to another boss.
	w.devs["b"].Stand = func(string) protocol.MemoryStand {
		return protocol.MemoryStand{Has: true, Sure: true, Limit: protocol.MemoryLimit{Whose: []string{"home"}}}
	}
	w.give("home")
	req.Stand.Limit = protocol.MemoryLimit{Whose: []string{"home"}}
	if r, err = w.devs["a"].Receive(context.Background(), "b", "key-b", req); err != nil || !r.Held || len(r.Memories)+len(r.Want)+len(r.Members) != 0 {
		t.Errorf("%+v %v", r, err)
	}
}

func TestADeviceTakenOffStaysOff(t *testing.T) {
	w := newTown(t, "a", "b", "c")
	w.online("c", false)
	w.at("a").save("project", "甲", "")
	w.settle()
	if err := w.set("a", "a"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.want("b", "")
	w.at("a").save("project", "乙", "")
	w.settle()
	w.want("b", "")
	// Nor does one bring it back that has not heard of it.
	w.online("a", false)
	w.online("c", true)
	w.at("c").save("project", "丙", "body-of-c")
	w.settle()
	w.want("b", "")
	if w.heard("b", "body-of-c") {
		t.Error("another device brought it back")
	}
	w.online("a", true)
	w.settle()
	w.wants("丙 乙 甲", "a", "c")
	w.want("b", "")
	if w.why("a", "b") != protocol.MemoryOff || w.why("c", "b") != protocol.MemoryOff || w.why("b", "b") != protocol.MemoryOff {
		t.Errorf("shown as %q, %q and %q", w.why("a", "b"), w.why("c", "b"), w.why("b", "b"))
	}
	// One that insists, as if it had not been told, is turned away by the device itself.
	req := protocol.MemorySync{Scope: projA, Group: "g_0", Compare: true, Stand: &protocol.MemoryStand{Has: true, Sure: true},
		Members: []protocol.MemoryMember{{DeviceID: "c", KeyHash: "key-c", In: true, N: 9}, {DeviceID: "b", KeyHash: "key-b", In: true, N: 9}}}
	if r, err := w.devs["b"].Receive(context.Background(), "c", "key-c", req); err != nil || !r.Gone {
		t.Errorf("%+v %v", r, err)
	}
	if err := w.set("a", "a", "b", "c"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.wants("丙 乙 甲", "a", "b", "c")
}

// late has what b says by itself get to a before the answer b wrote to a's question just before that.
type late struct {
	line
	next *bool
}

func (l late) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.line.RoundTrip(r)
	if err == nil && *l.next && r.URL.Path == "/v1/memory-places" {
		*l.next = false
		l.devs["b"].tellPlaces(context.Background())
	}
	return resp, err
}

// lateTown is a with 甲 and b with 乙; change has the user change something on a, whose question about it is answered late.
func lateTown(t *testing.T, begun bool) (w *town, change func(protocol.SetMemoryDevicesRequest)) {
	w = newTown(t, "a", "b")
	next := new(bool)
	for _, s := range w.devs {
		s.Kept = &Places{k: kept{Begun: begun}}
	}
	w.devs["a"].Dial = func() http.RoundTripper { return late{line{w.lan, "a"}, next} }
	w.at("a").save("project", "甲", "body-of-a")
	w.at("b").save("project", "乙", "body-of-b")
	w.settle()
	return w, func(req protocol.SetMemoryDevicesRequest) {
		t.Helper()
		req.Scope, req.DeviceIDs, *next = projA, []string{"a"}, true
		if _, err := w.devs["a"].SetDevices(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		// It may have been about to ask anyway.
		w.devs["a"].toldAt = nil
		w.devs["a"].tellPlaces(context.Background())
		if *next {
			t.Fatal("a did not ask b")
		}
	}
}

// The user leaves b out and takes it back before the memories are shared: that holds at once, however late b's answer is.
func TestTakenBackWhileTheAnswerIsLate(t *testing.T) {
	w, change := lateTown(t, false)
	change(protocol.SetMemoryDevicesRequest{LeaveOut: []string{"b"}})
	w.settle()
	if got := w.why("a", "b"); got != protocol.MemoryOff {
		t.Fatalf("left out it is shown as %q", got)
	}
	change(protocol.SetMemoryDevicesRequest{TakeBack: []string{"b"}})
	if got := w.why("a", "b"); got != protocol.MemoryPaused {
		t.Errorf("taken back it is shown as %q", got)
	}
	w.want("a", "甲")
	w.want("b", "乙")
	if w.heard("b", "body-of-a") || w.heard("a", "body-of-b") {
		t.Error("something went before the user had it begin")
	}
}

// Whatever is late, nothing goes to a device the user has just left out or taken off.
func TestLeftOutWhileTheAnswerIsLate(t *testing.T) {
	w, change := lateTown(t, false)
	change(protocol.SetMemoryDevicesRequest{LeaveOut: []string{"b"}})
	w.devs["a"].Begin(context.Background())
	w.settle()
	w.want("b", "乙")
	if w.heard("b", "body-of-a") {
		t.Error("it went to the one left out")
	}

	w, change = lateTown(t, true)
	w.wants("乙 甲", "a", "b")
	change(protocol.SetMemoryDevicesRequest{TakeOff: []string{"b"}})
	w.at("a").save("project", "丙", "body-from-after")
	w.settle()
	w.want("b", "")
	if w.heard("b", "body-from-after") {
		t.Error("it went to the one taken off")
	}
	if all, err := w.devs["a"].Store.List(context.Background(), projA, false); err != nil || len(all) != 3 {
		t.Errorf("a has %d: %v", len(all), err)
	}
}

func TestOneOnItsWayOutIsShownOnce(t *testing.T) {
	w := newTown(t, "a", "b")
	w.at("a").save("project", "甲", "")
	w.settle()
	w.online("b", false)
	if err := w.set("a", "a"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []protocol.MemoryDeviceState{protocol.MemoryDeviceRemoving, protocol.MemoryDeviceAbsent} {
		v, err := w.devs["a"].Scope(context.Background(), projA)
		all := append(slices.Clone(v.Devices), v.Elsewhere...)
		if err != nil || len(all) != 2 || all[1].DeviceID != "b" || all[1].State != want {
			t.Errorf("%+v %v, want b once as %s", all, err, want)
		}
		w.online("b", true)
		w.settle()
	}
}

// Taken off before devices worked it out by themselves, it is not put back by the update.
func TestWhatTheUserTookOffBeforeTheUpdate(t *testing.T) {
	w := newTown(t, "a", "b", "c")
	for n, s := range w.devs {
		w.tells[n], s.Stand = false, nil
	}
	w.at("a").save("project", "甲", "")
	w.share("a", "a", "b")
	w.settle()
	w.share("a", "a")
	w.settle()
	w.want("b", "")
	for n, s := range w.devs {
		w.tells[n] = true
		s.Stand = func(string) protocol.MemoryStand { return protocol.MemoryStand{Has: true, Sure: true} }
	}
	w.settle()
	w.wants("甲", "a", "c")
	w.want("b", "")
}

func TestOneThatNoLongerFits(t *testing.T) {
	for name, change := range map[string]func(*town){
		"the project left it": func(w *town) { w.has["b"] = false },
		"the boss may not use it": func(w *town) {
			w.limits["work"] = []string{"a", "c"}
			w.give("work")
		},
	} {
		w := newTown(t, "a", "b", "c")
		note := w.at("a").save("project", "甲", "")
		w.at("a").save("project", "乙", "")
		w.settle()
		w.wants("乙 甲", "b", "c")
		change(w)
		w.settle()
		w.at("a").save("project", "丙", "body-of-new")
		w.settle()
		w.wants("丙 乙 甲", "a", "c")
		// What it has stays, and is told of no more than what the user deletes.
		w.want("b", "乙 甲")
		if w.heard("b", "body-of-new") {
			t.Errorf("%s: it still gets the new", name)
		}
		w.at("c").forget(note)
		w.settle()
		w.wants("丙 乙", "a", "c")
		w.want("b", "乙")
		if why := w.why("a", "b"); why != protocol.MemoryNoProject && why != protocol.MemoryNotAllowed {
			t.Errorf("%s: shown as %q", name, why)
		}
		// Fitting again it catches up.
		w.has["b"], w.limits["work"] = true, []string{"a", "b", "c"}
		w.settle()
		w.wants("丙 乙", "b")
	}
}

func TestWhatOnlyADeviceWithoutTheProjectHas(t *testing.T) {
	w := newTown(t, "a", "b")
	w.has["b"] = false
	w.at("b").save("project", "乙", "from-the-boss")
	w.at("a").save("project", "甲", "body-of-a")
	w.settle()
	w.want("a", "乙 甲")
	w.want("b", "乙")
	if w.heard("b", "body-of-a") {
		t.Error("it got the rest in return")
	}
	// One that leaves does not count on it to keep anything.
	var e *Error
	if err := w.set("a", "b"); !errors.As(err, &e) {
		t.Errorf("left everything to one that takes nothing: %v", err)
	}
	w.want("a", "乙 甲")
}

func TestMoreDevicesByAnotherBossWaitForTheUser(t *testing.T) {
	w := newTown(t, "a", "b", "c", "d")
	w.limits["work"] = []string{"a", "b"}
	w.give("work")
	w.at("a").save("project", "甲", "body-of-a")
	w.online("d", false)
	w.settle()
	w.give("home")
	w.at("a").save("project", "乙", "also-waits")
	w.settle()
	w.wants("乙 甲", "a", "b")
	w.want("c", "")
	if w.heard("c", "body-of-a") || w.heard("c", "also-waits") || w.why("a", "c") != protocol.MemoryAsk {
		t.Errorf("it did not wait: %q", w.why("a", "c"))
	}
	// Asking on the one that waits is no way in.
	w.at("c").save("project", "丙", "")
	w.settle()
	if err := w.set("c", "a", "c"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.want("c", "丙")
	w.wants("乙 甲", "a", "b")
	if err := w.set("a", "a", "b", "c"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.wants("丙 乙 甲", "a", "b", "c")
	// That was said of c only, and one that got it since knows that too.
	w.online("d", true)
	w.settle()
	w.want("d", "")
	w.online("a", false)
	w.online("b", false)
	w.settle()
	w.want("d", "")
	w.online("a", true)
	if err := w.set("a", "a", "b", "c", "d"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.wants("丙 乙 甲", "d")
}

func TestMoreDevicesForTheSameBossJustGetThem(t *testing.T) {
	w := newTown(t, "a", "b")
	w.limits["work"] = []string{"a"}
	w.give("work")
	w.at("a").save("project", "甲", "")
	w.settle()
	w.want("b", "")
	w.limits["work"] = []string{"a", "b"}
	w.settle()
	w.want("b", "甲")
	// Fewer and then more again by way of another boss is a change of hands.
	w.limits["work"] = []string{"a"}
	w.at("a").save("project", "乙", "")
	w.settle()
	w.want("b", "甲")
	w.give("home")
	w.settle()
	w.want("b", "甲")
	w.give("work")
	w.limits["work"] = []string{"a", "b"}
	w.settle()
	w.want("b", "乙 甲")
}

func TestOneThatWasInWaitsToo(t *testing.T) {
	w := newTown(t, "a", "b")
	w.at("a").save("project", "甲", "")
	w.settle()
	w.want("b", "甲")
	w.limits["work"] = []string{"a"}
	w.give("work")
	w.settle()
	w.at("a").save("project", "乙", "")
	w.give("home")
	w.settle()
	w.want("b", "甲")
	if w.why("a", "b") != protocol.MemoryAsk {
		t.Errorf("shown as %q", w.why("a", "b"))
	}
	if err := w.set("a", "a", "b"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.want("b", "乙 甲")
	if w.why("a", "b") != "" {
		t.Errorf("then shown as %q", w.why("a", "b"))
	}
}

func TestAProjectWithNothingToHideDoesNotWait(t *testing.T) {
	w := newTown(t, "a", "b")
	w.limits["work"] = []string{"a"}
	w.give("work")
	w.settle()
	w.give("home")
	w.at("a").save("project", "甲", "")
	w.settle()
	w.want("b", "甲")
}

func TestBesideARiftFromBefore(t *testing.T) {
	w := newTown(t, "a", "b", "c")
	// b has not been updated, and the user had picked it for this project; c not.
	for _, n := range []string{"b", "c"} {
		w.tells[n], w.devs[n].Stand = false, nil
	}
	w.at("a").save("project", "甲", "")
	w.settle()
	w.want("b", "")
	w.want("c", "")
	if w.why("a", "b") != protocol.MemoryOld {
		t.Errorf("shown as %q", w.why("a", "b"))
	}
	var e *Error
	if err := w.set("a", "a", "b"); !errors.As(err, &e) {
		t.Errorf("picked a device that cannot say what it has: %v", err)
	}
	w.at("b").save("project", "乙", "body-of-b")
	w.mix("b", "b", "a")
	w.settle()
	w.wants("乙 甲", "a", "b")
	w.at("a").save("project", "丙", "")
	w.settle()
	w.want("b", "丙 乙 甲")
	w.want("c", "")
	// Updated, it goes by the same rules as the others.
	for _, n := range []string{"b", "c"} {
		w.tells[n] = true
		w.devs[n].Stand = func(string) protocol.MemoryStand { return protocol.MemoryStand{Has: n == "c", Sure: true} }
	}
	w.settle()
	w.at("a").save("project", "丁", "")
	w.settle()
	w.wants("丁 丙 乙 甲", "a", "c")
	w.want("b", "丙 乙 甲")
}

func TestAfterMergingThereIsRoom(t *testing.T) {
	w := newTown(t, "a", "b")
	for i := range manyPerScope - 50 {
		w.at("a").save("project", fmt.Sprintf("a%d", i), "")
		w.at("b").save("project", fmt.Sprintf("b%d", i), "")
	}
	w.settle()
	text, _ := w.at("a").do(protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: "project", Title: "再来一条"})
	if n := 2*(manyPerScope-50) + 1; !strings.Contains(text, fmt.Sprintf("%d 条", n)) {
		t.Errorf("not asked to tidy up: %s", text)
	}
	w.settle()
	if v, _ := w.devs["b"].Scope(context.Background(), projA); v.Count != 2*(manyPerScope-50)+1 {
		t.Errorf("b has %d", v.Count)
	}
}

// paused is a town whose user has not let the memories of projects be shared yet.
func paused(t *testing.T, names ...string) *town {
	w := newTown(t, names...)
	for _, s := range w.devs {
		s.Kept = nil
	}
	return w
}

func TestNothingBeginsBeforeTheUserSaysSo(t *testing.T) {
	w := paused(t, "a", "b", "c", "d")
	// a and b had been picked by hand before the update.
	for _, n := range []string{"a", "b"} {
		w.tells[n], w.devs[n].Kept = false, nil
	}
	stand := map[string]func(string) protocol.MemoryStand{"a": w.devs["a"].Stand, "b": w.devs["b"].Stand}
	w.devs["a"].Stand, w.devs["b"].Stand = nil, nil
	w.at("a").save("project", "甲", "body-of-a")
	w.share("a", "a", "b")
	w.settle()
	w.want("b", "甲")
	for n, s := range stand {
		w.tells[n], w.devs[n].Stand = true, s
	}
	w.at("c").save("project", "丙", "body-of-c")
	w.has["d"] = false
	w.settle()
	w.at("a").save("project", "乙", "more-of-a")
	w.at("b").save("project", "丁", "more-of-b")
	w.has["b"] = false
	w.settle()
	// Those two go on, also where the project is gone, and nothing else begins.
	w.wants("丁 乙 甲", "a", "b")
	w.want("c", "丙")
	for _, d := range []string{"c", "d"} {
		if w.heard(d, "of-a") || w.heard(d, "of-b") {
			t.Errorf("%s got something", d)
		}
	}
	if w.heard("a", "body-of-c") {
		t.Error("c gave something away")
	}
	// A device that gets the project, or a project that changes hands, waits as well.
	w.has["d"] = true
	w.give("home")
	w.settle()
	w.want("d", "")
	if got := w.why("a", "c"); got != protocol.MemoryPaused {
		t.Errorf("shown as %q", got)
	}
	var e *Error
	if err := w.set("a", "a", "b", "c"); !errors.As(err, &e) {
		t.Errorf("put in before that: %v", err)
	}

	p, err := w.devs["a"].Plan(context.Background())
	if err != nil || p.Begun || len(p.Projects) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	for i, want := range []protocol.MemoryPlanDevice{{DeviceID: "a", Count: 3, Picked: true}, {DeviceID: "b", Count: 3, Why: protocol.MemoryNoProject, Picked: true}, {DeviceID: "c", Count: 1}, {DeviceID: "d"}} {
		if got := p.Projects[0].Devices[i]; got != want {
			t.Errorf("planned %+v, want %+v", got, want)
		}
	}

	// Said on one, it goes for all; d hears of it once it is there, from one that heard of it itself.
	w.online("d", false)
	w.devs["c"].Begin(context.Background())
	w.settle()
	w.wants("丁 丙 乙 甲", "a", "c")
	w.want("b", "丁 乙 甲")
	w.want("d", "")
	w.online("c", false)
	w.online("d", true)
	w.settle()
	w.want("d", "丁 丙 乙 甲")
	if !w.devs["d"].Begun() {
		t.Error("d has not heard of it")
	}
}

// again is riftd started anew on a device: only what is on its disk is left.
func (w *town) again(name string) {
	w.t.Helper()
	s := w.devs[name]
	kept, err := OpenPlaces(s.Kept.path)
	if err != nil {
		w.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revs, s.met, s.told, s.asked, s.toldAt, s.Kept = nil, nil, nil, nil, nil, kept
}

// upgraded is a town where a and b share the project because the user picked them before the update, c and d were never
// picked, and e has not been updated. Nobody has said anything since.
func upgraded(t *testing.T) *town {
	t.Helper()
	w := newTown(t, "a", "b", "c", "d", "e")
	stand := map[string]func(string) protocol.MemoryStand{}
	for n, s := range w.devs {
		stand[n], s.Stand, w.tells[n] = s.Stand, nil, false
		s.Kept = &Places{path: filepath.Join(t.TempDir(), "memory-places.json")}
	}
	for n := range w.devs {
		w.at(n).save("project", n+"-early", "")
	}
	w.mix("a", "a", "b")
	w.settle()
	w.wants("a-early b-early", "a", "b")
	for _, n := range []string{"a", "b", "c", "d"} {
		w.devs[n].Stand, w.tells[n] = stand[n], true
	}
	return w
}

// strays are the memories that got to a device they were not to before the user said so: those of a and b go on between
// the two, everything else stays where it was written.
func (w *town) strays() (out []string) {
	for n := range w.devs {
		for _, title := range strings.Fields(w.titles(n)) {
			if by := title[:1]; by != n && (!strings.Contains("ab", by) || !strings.Contains("ab", n)) {
				out = append(out, title+" on "+n)
			}
		}
	}
	return out
}

func TestNothingGetsAroundTheWord(t *testing.T) {
	for name, try := range map[string]func(*town){
		"starting again": func(w *town) {
			for n := range w.devs {
				w.again(n)
			}
		},
		"going to another boss, and to one with fewer devices": func(w *town) {
			w.limits["work"] = []string{"a", "c"}
			for _, b := range []string{"home", "work", ""} {
				w.give(b)
				w.settle()
			}
		},
		"getting the project later": func(w *town) {
			for _, n := range []string{"c", "d"} {
				w.has[n] = false
				w.settle()
				w.has[n] = true
			}
		},
		"coming back after being off": func(w *town) {
			for _, n := range []string{"a", "c"} {
				w.online(n, false)
				w.settle()
				w.at(n).save("project", n+"-while-off", "")
				w.online(n, true)
			}
		},
		"being updated later than the others": func(w *town) {
			w.tells["e"], w.devs["e"].Stand = true, func(string) protocol.MemoryStand { return protocol.MemoryStand{Has: true, Sure: true} }
		},
		"losing what is noted": func(w *town) {
			for n, s := range w.devs {
				if err := os.WriteFile(s.Kept.path, []byte("{broken"), 0o600); err != nil {
					w.t.Fatal(err)
				}
				w.again(n)
			}
		},
		"asking for it on each device": func(w *town) {
			for _, n := range []string{"a", "b", "c", "d"} {
				if err := w.set(n, "a", "b", "c", "d"); err == nil {
					w.t.Errorf("%s put others in", n)
				}
			}
		},
		"a boss noting something where the project is not": func(w *town) {
			w.has["d"] = false
			w.at("d").save("project", "d-by-the-boss", "")
		},
	} {
		w := upgraded(t)
		w.settle()
		try(w)
		for _, n := range []string{"a", "b", "c", "d", "e"} {
			w.at(n).save("project", n+"-late", "")
		}
		w.settle()
		if s := w.strays(); len(s) > 0 {
			t.Errorf("%s: %v", name, s)
		}
		if w.why("a", "b") == protocol.MemoryAsk {
			// Another boss had left b out for a while: that waits as well.
			continue
		}
		if x := w.titles("a"); x != w.titles("b") || !strings.Contains(x, "b-late") {
			t.Errorf("%s: what was picked by hand did not go on: %q and %q", name, x, w.titles("b"))
		}
	}
}

// Whoever asks: a device that has not heard the word neither gives nor takes, however sure the other is.
func TestAskingBeforeTheWord(t *testing.T) {
	w := paused(t, "a", "b")
	w.at("a").save("project", "甲", "body-of-a")
	w.settle()
	from := protocol.Memory{ID: "m_0123456789abcdef01", Scope: projA, Title: "乙", Clock: protocol.MemoryClock{"b": 1}, N: 1, By: "b"}
	req := protocol.MemorySync{Scope: projA, Group: "g_0", Compare: true, Stand: &protocol.MemoryStand{Has: true, Sure: true}, Memories: []protocol.Memory{from},
		Members: []protocol.MemoryMember{{DeviceID: "a", KeyHash: "key-a", In: true, N: 9, Picked: true}, {DeviceID: "b", KeyHash: "key-b", In: true, N: 9}}}
	for range 2 {
		r, err := w.devs["a"].Receive(context.Background(), "b", "key-b", req)
		if err != nil || !r.Held || len(r.Memories)+len(r.Want)+len(r.Members) != 0 {
			t.Errorf("%+v %v", r, err)
		}
	}
	w.want("a", "甲")
}

// One had ticked the other before the update, which was still to be asked whether to mix what both had.
func TestAQuestionLeftOpenByTheUpdate(t *testing.T) {
	w := newTown(t, "a", "b")
	stand := map[string]func(string) protocol.MemoryStand{}
	for n, s := range w.devs {
		stand[n], s.Stand, w.tells[n], s.Kept = s.Stand, nil, false, nil
	}
	w.at("a").save("project", "甲", "body-of-a")
	w.at("b").save("project", "乙", "body-of-b")
	w.online("b", false)
	w.share("a", "a", "b")
	w.online("b", true)
	w.settle()
	for n, s := range w.devs {
		s.Stand, w.tells[n] = stand[n], true
	}
	w.settle()
	if w.heard("a", "body-of-b") || w.heard("b", "body-of-a") {
		t.Error("the update answered it")
	}
	w.devs["b"].Begin(context.Background())
	w.settle()
	w.wants("乙 甲", "a", "b")
}

// The same with everything happening in any order.
func TestNothingSlipsOutBeforeTheWord(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e"}
	for seed := range uint64(12) {
		r := rand.New(rand.NewPCG(seed, 23))
		w := upgraded(t)
		w.limits["work"] = []string{"a", "c"}
		for i := range 60 {
			n := names[r.IntN(5)]
			switch r.IntN(9) {
			case 0, 1:
				w.at(n).save("project", fmt.Sprintf("%s-%d", n, i), "")
			case 2:
				w.online(n, r.IntN(2) == 0)
			case 3:
				w.has[n] = r.IntN(2) == 0
			case 4:
				w.whose[n] = []string{"", "work", "home"}[r.IntN(3)]
			case 5:
				w.again(n)
			case 6:
				_ = w.set([]string{"a", "b", "c", "d"}[r.IntN(4)], "a", "b", "c", "d")
			default:
				w.devs[n].Sync(context.Background())
			}
			if s := w.strays(); len(s) > 0 {
				t.Fatalf("seed %d, step %d: %v", seed, i, s)
			}
		}
		for _, n := range names {
			w.online(n, true)
			w.has[n] = true
		}
		w.give("")
		w.settle()
		if s := w.strays(); len(s) > 0 {
			t.Fatalf("seed %d, in the end: %v", seed, s)
		}
		w.devs[names[r.IntN(4)]].Begin(context.Background())
		for _, n := range names[:4] {
			w.devs[n].Kept.k.Base = nil
		}
		for range 3 {
			w.settle()
		}
		for _, n := range names[1:4] {
			if w.titles(n) != w.titles("a") || !strings.Contains(w.titles("a"), "d-early") {
				t.Fatalf("seed %d: after the word %s has %q, a %q", seed, n, w.titles(n), w.titles("a"))
			}
		}
		if x := w.titles("e"); strings.Contains(x, "a-early") {
			t.Fatalf("seed %d: the one that was not updated got %q", seed, x)
		}
		// It stands, whatever is started again.
		for _, n := range names[:4] {
			w.again(n)
			if !w.devs[n].Begun() {
				t.Fatalf("seed %d: %s has forgotten it", seed, n)
			}
		}
	}
}

func TestLeftOutBeforehand(t *testing.T) {
	w := paused(t, "a", "b", "c")
	w.at("a").save("project", "甲", "body-of-a")
	w.at("b").save("project", "乙", "body-of-b")
	w.settle()
	leave := func(on string, req protocol.SetMemoryDevicesRequest) {
		t.Helper()
		req.Scope, req.DeviceIDs = projA, []string{on}
		if _, err := w.devs[on].SetDevices(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		w.settle()
	}
	leave("a", protocol.SetMemoryDevicesRequest{LeaveOut: []string{"b", "c"}})
	leave("a", protocol.SetMemoryDevicesRequest{TakeBack: []string{"c"}})
	if w.why("a", "b") != protocol.MemoryOff || w.why("c", "b") != protocol.MemoryOff || w.why("a", "c") != protocol.MemoryPaused {
		t.Errorf("shown as %q, %q and %q", w.why("a", "b"), w.why("c", "b"), w.why("a", "c"))
	}
	// The one that was told is off when it begins: the others know.
	w.online("a", false)
	w.devs["c"].Begin(context.Background())
	w.settle()
	w.online("a", true)
	w.settle()
	w.wants("甲", "a", "c")
	w.want("b", "乙")
	if w.heard("b", "body-of-a") || w.heard("a", "body-of-b") {
		t.Error("it was not left out")
	}
	if err := w.set("a", "a", "b", "c"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.wants("乙 甲", "a", "b", "c")
}

func TestPlacesAreKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory-places.json")
	p, err := OpenPlaces(path)
	if err != nil {
		t.Fatal(err)
	}
	l := protocol.MemoryLimit{Whose: []string{"work"}, Limited: true, Devices: []string{"a"}}
	p.base(projA, l)
	p.pick(projA, "b")
	p.pick(projA, "c")
	p.keepPicks(projA, func(id string) bool { return id == "b" })
	p.begin()
	p.leave(projA, []string{"d"}, true)
	again, err := OpenPlaces(path)
	if err != nil || !sameLimit(again.k.Base[projA], l) || !slices.Equal(again.k.Picked[projA], []string{"b"}) || !again.k.Begun || again.k.Out[projA]["d"] != 1 {
		t.Errorf("%+v %v", again, err)
	}
	if err := again.forget(); err != nil {
		t.Fatal(err)
	}
	if again, err = OpenPlaces(path); err != nil || again.k.Begun || len(again.k.Base)+len(again.k.Picked)+len(again.k.Out) != 0 {
		t.Errorf("not forgotten: %+v %v", again, err)
	}
}

// Whatever happens in whatever order, text never reaches a device it is not for at that moment, and none is lost.
func TestNothingGoesAstrayOrIsLost(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	for seed := range uint64(12) {
		r := rand.New(rand.NewPCG(seed, 11))
		w := newTown(t, names...)
		w.limits["work"] = []string{"a", "b"}
		all := map[string]bool{}
		for i := range 60 {
			n := names[r.IntN(4)]
			switch r.IntN(7) {
			case 0, 1:
				title := fmt.Sprintf("%s%d", n, i)
				w.at(n).save("project", title, "")
				all[title] = true
			case 2:
				w.online(n, r.IntN(2) == 0)
			case 3:
				w.has[n] = r.IntN(2) == 0
			case 4:
				w.whose[n] = []string{"", "work", "home"}[r.IntN(3)]
			case 5, 6:
				before := map[string]string{}
				for _, d := range names {
					before[d] = w.titles(d)
				}
				w.devs[n].Sync(context.Background())
				for _, d := range names {
					fits := w.has[d] && (w.whose[d] != "work" || d == "a" || d == "b")
					if w.titles(d) != before[d] && !fits {
						t.Fatalf("seed %d: %s took %q over %q", seed, d, w.titles(d), before[d])
					}
				}
			}
		}
		for _, n := range names {
			w.online(n, true)
			w.has[n] = true
		}
		w.give("")
		for _, n := range names {
			w.devs[n].Kept = &Places{k: kept{Begun: true}}
		}
		for range 3 {
			w.settle()
		}
		for _, n := range names {
			if got := strings.Fields(w.titles(n)); len(got) != len(all) {
				t.Fatalf("seed %d: %s has %d of %d", seed, n, len(got), len(all))
			}
		}
	}
}
