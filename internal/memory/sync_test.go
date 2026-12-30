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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

// lan is one account's devices, by name, and everything they said to each other.
type lan struct {
	t    *testing.T
	devs map[string]*Service

	mu  sync.Mutex
	off map[string]bool
	// removed devices are no longer the account's.
	removed map[string]bool
	keys    map[string]string
	said    []wire
	// dead devices look online and do not answer; during runs in the middle of each message to another.
	dead   map[string]bool
	during func(from, to string)
	// after runs between an answer and its arrival.
	after func(from, to string)
	// tells are the devices with a Rift that says how it stands to a scope; none in tests of what the user picks.
	tells map[string]bool
}

type wire struct{ from, to, body string }

type line struct {
	*lan
	from string
}

func (l line) RoundTrip(r *http.Request) (*http.Response, error) {
	to := r.URL.Hostname()
	body, _ := io.ReadAll(r.Body)
	l.mu.Lock()
	down, during := l.off[to] || l.off[l.from] || l.dead[to], l.during
	key := l.keys[l.from]
	l.said = append(l.said, wire{l.from, to, string(body)})
	l.mu.Unlock()
	if down {
		return nil, errors.New("no route")
	}
	if during != nil {
		during(l.from, to)
	}
	if r.URL.Path == "/v1/memory-places" {
		return l.places(r, to, body)
	}
	if r.URL.Path != "/v1/memory-sync" || r.Method != http.MethodPost {
		return nil, errors.New("wrong address")
	}
	var req protocol.MemorySync
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	status, out := 200, any(nil)
	reply, err := l.devs[to].Receive(r.Context(), l.from, key, req)
	out = reply
	if err != nil {
		status, out = 500, protocol.ErrorResponse{Error: err.Error()}
		if e := (*Error)(nil); errors.As(err, &e) {
			status = e.Status
		}
	}
	b, _ := json.Marshal(out)
	if l.after != nil {
		l.after(l.from, to)
	}
	l.mu.Lock()
	l.said = append(l.said, wire{to, l.from, string(b)})
	l.mu.Unlock()
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
}

func newLan(t *testing.T, names ...string) *lan {
	t.Helper()
	l := &lan{t: t, devs: map[string]*Service{}, off: map[string]bool{}, removed: map[string]bool{}, keys: map[string]string{}, tells: map[string]bool{}}
	for _, n := range names {
		s := newService(t)
		s.Self = func() string { return n }
		s.SelfKey = func() string { return "key-" + n }
		s.RetryEvery = 1
		s.Dial = func() http.RoundTripper { return line{l, n} }
		s.DeviceKey = func(id string) (string, error) {
			l.mu.Lock()
			defer l.mu.Unlock()
			return l.keys[id], nil
		}
		s.Devices = func() []protocol.Device {
			l.mu.Lock()
			defer l.mu.Unlock()
			var out []protocol.Device
			for _, o := range names {
				if o != n && !l.removed[o] {
					out = append(out, protocol.Device{Mine: true, Kind: protocol.KindComputer, Online: !l.off[o] && !l.off[n], Info: protocol.Info{DeviceID: o, Name: o, SharesMemories: l.tells[o]}})
				}
			}
			return out
		}
		l.devs[n], l.keys[n] = s, "key-"+n
	}
	return l
}

func (l *lan) online(name string, on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.off[name] = !on
}

func (l *lan) settle() {
	for range 5 {
		for _, s := range l.devs {
			s.Sync(context.Background())
		}
	}
}

// only stands for the rules of bosses: device may have what is in scope where may says so.
func only(may func(scope, device string) bool) func(string) protocol.MemoryStand {
	return func(scope string) protocol.MemoryStand {
		st := protocol.MemoryStand{Has: true, Sure: true, Limit: protocol.MemoryLimit{Limited: true}}
		for _, d := range []string{"a", "b", "c", "d"} {
			if may(scope, d) {
				st.Limit.Devices = append(st.Limit.Devices, d)
			}
		}
		return st
	}
}

func (l *lan) at(name string) caller { return caller{l.t, l.devs[name], projA} }

func (l *lan) share(on string, ids ...string) protocol.SetMemoryDevicesResponse {
	l.t.Helper()
	return l.agree(on, protocol.SetMemoryDevicesResponse{}, ids...)
}

// agreedTo is what the user has seen when asked about unmerged.
func agreedTo(unmerged []protocol.MemoryDevice) (ids []string) {
	for _, d := range unmerged {
		ids = append(append(ids, d.DeviceID), d.Others...)
	}
	return ids
}

// agree is share once the user has said yes to what an earlier answer asked.
func (l *lan) agree(on string, asked protocol.SetMemoryDevicesResponse, ids ...string) protocol.SetMemoryDevicesResponse {
	l.t.Helper()
	resp, err := l.devs[on].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: ids, Agreed: agreedTo(asked.Unmerged)})
	if err != nil {
		l.t.Fatalf("share on %s with %v: %v", on, ids, err)
	}
	return resp
}

// mix picks devices and agrees to whatever that asks.
func (l *lan) mix(on string, ids ...string) protocol.SetMemoryDevicesResponse {
	l.t.Helper()
	resp := l.share(on, ids...)
	for _, id := range ids {
		if d := l.state(on, id); d.State == protocol.MemoryDeviceUnmerged {
			resp.Unmerged = append(resp.Unmerged, d)
		}
	}
	if len(resp.Unmerged) > 0 {
		resp = l.agree(on, resp, ids...)
	}
	return resp
}

// remove takes a device out of the account: nobody sees or reaches it any more.
func (l *lan) remove(name string, gone bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.removed[name], l.off[name] = gone, gone
}

// titles is what a device remembers of the project, sorted.
func (l *lan) titles(name string) string {
	l.t.Helper()
	all, err := l.devs[name].Store.List(context.Background(), projA, false)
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

func (l *lan) want(name, titles string) {
	l.t.Helper()
	if got := l.titles(name); got != titles {
		l.t.Errorf("%s remembers %q, want %q", name, got, titles)
	}
}

func (l *lan) state(on, of string) protocol.MemoryDevice {
	l.t.Helper()
	v, err := l.devs[on].Scope(context.Background(), projA)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, d := range v.Devices {
		if d.DeviceID == of {
			return d
		}
	}
	return protocol.MemoryDevice{}
}

// heard is whether text went to or from a device.
func (l *lan) heard(name, text string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.said, func(w wire) bool { return (w.to == name || w.from == name) && strings.Contains(w.body, text) })
}

func (c caller) edit(note *protocol.MemoryNote, title string) {
	c.t.Helper()
	m, err := c.s.Store.Get(context.Background(), note.ID)
	if err != nil {
		c.t.Fatal(err)
	}
	c.do(protocol.AgentMemoryRequest{Action: protocol.MemorySave, ID: note.ID, Version: version(m), Title: title, Body: title + "的正文"})
}

func (c caller) forget(note *protocol.MemoryNote) {
	c.t.Helper()
	c.do(protocol.AgentMemoryRequest{Action: protocol.MemoryDelete, ID: note.ID})
}

func TestStaysHereByDefault(t *testing.T) {
	l := newLan(t, "a", "b")
	l.at("a").save("project", "甲", "正文")
	l.at("a").save("user", "偏好", "正文")
	l.settle()
	if len(l.said) != 0 {
		t.Errorf("devices talked: %+v", l.said)
	}
	l.want("b", "")
}

func TestReachesThePickedDevices(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	note := l.at("a").save("project", "甲", "secret-body")
	l.at("a").save("user", "偏好", "user-body")
	l.share("a", "a", "b")
	l.settle()
	l.want("b", "甲")
	l.want("c", "")
	if l.heard("c", "") {
		t.Error("a device that was not picked was contacted")
	}
	if l.heard("b", "user-body") {
		t.Error("what applies to the user went along with a project")
	}
	if a, b := l.state("a", "b"), l.state("b", "a"); a.State != protocol.MemoryDeviceSynced || b.State != protocol.MemoryDeviceSynced {
		t.Errorf("states %+v, %+v", a, b)
	}
	l.at("b").edit(note, "乙改的")
	if s := l.state("b", "a").State; s != protocol.MemoryDeviceWaiting {
		t.Errorf("before the change went: %s", s)
	}
	l.settle()
	l.want("a", "乙改的")
	n := len(l.said)
	l.settle()
	if len(l.said) != n {
		t.Errorf("%d more messages with nothing new", len(l.said)-n)
	}
}

func TestBothSidesTalkAtOnce(t *testing.T) {
	ctx := context.Background()
	l := newLan(t, "a", "b")
	l.share("a", "a", "b")
	l.settle()
	for _, s := range l.devs {
		s.RetryEvery = time.Hour
	}
	l.at("a").save("project", "甲", "")
	crossed := false
	l.after = func(from, _ string) {
		if from == "b" && !crossed {
			crossed = true
			l.devs["a"].Sync(ctx)
		}
	}
	l.devs["b"].Sync(ctx)
	l.devs["b"].Sync(ctx)
	if s := l.state("b", "a").State; s != protocol.MemoryDeviceSynced {
		t.Errorf("b gave up: %s", s)
	}
	// A device that refused once is told of the next change without waiting; one that did not answer is.
	refuse := protocol.MemorySyncReply{Unmerged: true}
	l.devs["b"].met[meetingKey(projA, "a")] = meeting{at: time.Now(), apart: &refuse}
	l.at("b").save("project", "丙", "")
	l.devs["b"].Sync(ctx)
	l.want("a", "丙 甲")
	l.dead = map[string]bool{"a": true}
	l.at("b").save("project", "丁", "")
	l.devs["b"].Sync(ctx)
	n := len(l.said)
	l.at("b").save("project", "戊", "")
	l.devs["b"].Sync(ctx)
	if len(l.said) != n {
		t.Error("a device that does not answer is asked at every change")
	}
}

func TestADeviceThatCallsIsBack(t *testing.T) {
	ctx := context.Background()
	l := newLan(t, "a", "b")
	l.share("a", "a", "b")
	l.settle()
	for _, s := range l.devs {
		s.RetryEvery = time.Hour
	}
	// a restarts so fast that b never sees it offline, only that it does not answer.
	l.dead = map[string]bool{"a": true}
	l.at("b").save("project", "只在乙上", "")
	l.devs["b"].Sync(ctx)
	l.dead = nil
	l.share("a", "a")
	l.devs["a"].Sync(ctx)
	l.devs["b"].Sync(ctx)
	l.devs["b"].Sync(ctx)
	l.want("a", "只在乙上")
	l.want("b", "")
}

func TestAThirdDeviceCarriesOn(t *testing.T) {
	l := newLan(t, "a", "b", "c", "d")
	l.share("a", "a", "b", "c")
	l.settle()
	l.online("b", false)
	l.at("a").save("project", "甲", "")
	l.share("a", "a", "b", "c", "d")
	l.settle()
	l.online("a", false)
	l.online("b", true)
	l.settle()
	l.want("b", "甲")
	// b never met a since d was picked, yet it and d know each other now.
	l.online("c", false)
	l.at("b").save("project", "乙", "")
	l.settle()
	l.want("d", "乙 甲")
}

func TestBothSidesKeepAConflict(t *testing.T) {
	l := newLan(t, "a", "b")
	note := l.at("a").save("project", "起初", "")
	l.share("a", "a", "b")
	l.settle()
	l.online("b", false)
	l.at("a").edit(note, "甲改的")
	l.at("b").edit(note, "乙改的")
	l.online("b", true)
	l.settle()
	l.want("a", l.titles("b"))
	for _, d := range []string{"a", "b"} {
		m, _ := l.devs[d].Store.Get(context.Background(), note.ID)
		old, _ := l.devs[d].Store.Versions(context.Background(), note.ID)
		if !m.Conflict || !slices.ContainsFunc(old, func(v protocol.MemoryVersion) bool { return v.Conflict && v.Memory.Title != m.Title }) {
			t.Errorf("%s does not keep the other text: %+v, %+v", d, m, old)
		}
	}
}

func TestDeletedStaysDeleted(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	note := l.at("a").save("project", "要忘掉的", "")
	l.share("a", "a", "b", "c")
	l.settle()
	l.online("c", false)
	l.at("a").forget(note)
	l.settle()
	l.want("b", "")
	l.online("a", false)
	l.online("c", true)
	l.settle()
	l.want("c", "")
	l.online("a", true)
	l.settle()
	l.want("a", "")
	l.want("b", "")
}

func TestUntickedDeviceHandsOverFirst(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	note := l.at("a").save("project", "共有的", "")
	l.share("a", "a", "b", "c")
	l.settle()
	l.online("b", false)
	l.at("b").save("project", "只在乙上", "")
	l.at("b").edit(note, "乙改的")
	l.share("a", "a", "c")
	l.settle()
	if s := l.state("a", "b").State; s != protocol.MemoryDeviceRemoving {
		t.Errorf("while it is away: %s", s)
	}
	l.online("b", true)
	l.settle()
	l.want("a", "乙改的 只在乙上")
	l.want("c", "乙改的 只在乙上")
	l.want("b", "")
	if old, _ := l.devs["b"].Store.Versions(context.Background(), note.ID); len(old) != 0 {
		t.Errorf("old versions stay behind: %+v", old)
	}
	for _, d := range []string{"a", "c"} {
		if s := l.state(d, "b"); s.State != "" {
			t.Errorf("%s still shows it: %+v", d, s)
		}
	}
	// From here on they have nothing to do with each other.
	l.at("b").save("project", "乙后来的", "")
	l.at("a").save("project", "甲后来的", "after-removal")
	l.settle()
	l.want("a", "乙改的 只在乙上 甲后来的")
	l.want("b", "乙后来的")
	if l.heard("b", "after-removal") {
		t.Error("a device taken out still gets memories")
	}
}

func TestLeavingDeviceKeepsAllUntilItIsHandedOver(t *testing.T) {
	ctx := context.Background()
	l := newLan(t, "a", "b")
	l.share("a", "a", "b")
	l.settle()
	l.online("b", false)
	l.at("b").save("project", "只在乙上", "")
	l.share("a", "a")
	l.at("a").save("project", "移除之后的", "after-removal")
	l.online("b", true)
	l.devs["a"].Sync(ctx) // b hears that it is taken out,
	l.online("a", false)  // and then has nobody to hand over to.
	l.settle()
	l.want("b", "只在乙上")
	l.online("a", true)
	l.dead = map[string]bool{"a": true}
	l.settle()
	l.want("b", "只在乙上")
	l.dead = nil
	l.online("a", false)
	if s := l.state("b", "b").State; s != protocol.MemoryDeviceRemoving {
		t.Errorf("b shows itself as %s", s)
	}
	if _, err := l.devs["b"].SetDevices(ctx, protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"a", "b"}}); err == nil {
		t.Error("b picks devices while it is leaving")
	}
	// An agent on b saves something during the message that finds nothing left to hand over.
	saved := false
	l.during = func(from, _ string) {
		if from == "b" && !saved && strings.Contains(l.titles("a"), "只在乙上") {
			saved = true
			l.at("b").save("project", "最后一刻", "")
		}
	}
	l.online("a", true)
	l.settle()
	l.want("b", "")
	l.want("a", "只在乙上 最后一刻 移除之后的")
	if l.heard("b", "after-removal") {
		t.Error("b was given memories on its way out")
	}
}

func TestGoneDeviceCannotChangeAnything(t *testing.T) {
	ctx := context.Background()
	l := newLan(t, "a", "b")
	l.at("a").save("project", "甲", "")
	l.share("a", "a", "b")
	l.settle()
	old, _ := l.devs["b"].Store.Share(ctx, projA)
	l.share("a", "a")
	l.settle()
	l.want("b", "")
	// b comes back from a backup made before.
	if err := l.devs["b"].Store.PutShare(ctx, projA, old); err != nil {
		t.Fatal(err)
	}
	l.at("b").save("project", "备份里的", "")
	l.settle()
	l.want("a", "甲")
	// On it, somebody took a out.
	list := old.list()
	list[0].In, list[0].N, list[1].In = false, 9, false
	reply, err := l.devs["a"].Receive(ctx, "b", "key-b", protocol.MemorySync{Scope: projA, Group: old.group, Members: list, Compare: true})
	if sh, _ := l.devs["a"].Store.Share(ctx, projA); !sh.members["a"].In {
		t.Error("a device that is out took another one out")
	}
	if err != nil || len(reply.Memories) != 0 {
		t.Errorf("answered %+v, %v", reply, err)
	}
}

func TestTakenOutTwiceHandsOverTwice(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.share("a", "a", "b", "c")
	l.settle()
	l.share("a", "a", "c")
	l.settle()
	// c never hears of the second time b is in.
	l.online("c", false)
	l.mix("a", "a", "b", "c")
	l.settle()
	l.online("b", false)
	l.at("b").save("project", "第二次记的", "")
	l.share("a", "a", "c")
	l.online("b", true)
	l.devs["a"].Sync(context.Background())
	l.online("a", false)
	l.online("c", true)
	l.settle()
	l.want("c", "第二次记的")
	l.want("b", "")
}

func TestTakingEachOtherOutPartsThem(t *testing.T) {
	l := newLan(t, "a", "b")
	l.at("a").save("project", "共有的", "")
	l.share("a", "a", "b")
	l.settle()
	l.online("b", false)
	l.at("a").save("project", "甲", "")
	l.at("b").save("project", "乙", "")
	l.share("a", "a")
	l.share("b", "b")
	l.online("b", true)
	l.settle()
	l.want("a", "共有的 甲")
	l.want("b", "乙 共有的")
	if a, b := l.state("a", "b").State, l.state("b", "a").State; a != "" || b != "" {
		t.Errorf("they still wait for each other: %q, %q", a, b)
	}
}

func TestPickingADeviceBringsItsOthers(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.share("b", "b", "c")
	l.settle()
	l.at("a").save("project", "甲", "")
	resp := l.share("a", "a", "b")
	if len(resp.Unmerged) != 1 || resp.Unmerged[0].Count != 0 || !slices.Equal(resp.Unmerged[0].Others, []string{"c"}) {
		t.Errorf("the user is not told that c gets it too: %+v", resp.Unmerged)
	}
	l.settle()
	l.want("c", "")
}

func TestPickedAgain(t *testing.T) {
	for _, from := range []string{"a", "b"} {
		l := newLan(t, "a", "b")
		l.at("a").save("project", "甲", "")
		l.share("a", "a", "b")
		l.settle()
		l.share("a", "a")
		l.settle()
		l.want("b", "")
		l.at("b").save("project", "乙", "")
		l.mix(from, "a", "b")
		l.settle()
		l.want("a", "乙 甲")
		l.want("b", "乙 甲")
	}
}

func TestTakingThisDeviceOut(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.at("a").save("project", "甲", "")
	l.share("a", "a", "b", "c")
	l.settle()
	l.online("b", false)
	l.online("c", false)
	l.at("a").save("project", "还没送出的", "")
	req := protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"b", "c"}}
	var e *Error
	if _, err := l.devs["a"].SetDevices(context.Background(), req); !errors.As(err, &e) || e.Status != http.StatusConflict {
		t.Errorf("with nobody there: %v", err)
	}
	l.want("a", "甲 还没送出的")
	if _, err := l.devs["a"].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: projA}); !errors.As(err, &e) {
		t.Errorf("no device at all: %v", err)
	}
	l.online("b", true)
	l.share("a", "b", "c")
	l.want("a", "")
	l.want("b", "甲 还没送出的")
	l.online("c", true)
	l.settle()
	l.want("c", "甲 还没送出的")
	l.want("a", "")
}

func TestMixingNeedsConsent(t *testing.T) {
	ctx := context.Background()
	for _, away := range []bool{false, true} {
		l := newLan(t, "a", "b", "c")
		l.at("b").save("project", "乙", "body-of-b")
		l.share("b", "b", "c")
		l.settle()
		l.at("a").save("project", "甲", "body-of-a")
		l.online("b", !away)
		resp := l.share("a", "a", "b")
		if away {
			if len(resp.Unmerged) != 0 {
				t.Errorf("unmerged %+v of a device that is away", resp.Unmerged)
			}
			l.online("b", true)
			l.settle()
		} else {
			if len(resp.Unmerged) != 1 || resp.Unmerged[0].DeviceID != "b" || resp.Unmerged[0].Count != 1 || !slices.Equal(resp.Unmerged[0].Others, []string{"c"}) {
				t.Errorf("unmerged %+v", resp.Unmerged)
			}
			if sh, _ := l.devs["a"].Store.Share(ctx, projA); sh.shared() {
				t.Errorf("already shared: %+v", sh)
			}
		}
		l.settle()
		l.want("a", "甲")
		l.want("b", "乙")
		if l.heard("a", "body-of-b") || l.heard("b", "body-of-a") {
			t.Error("text went over before the user agreed")
		}
		if away {
			if d := l.state("a", "b"); d.State != protocol.MemoryDeviceUnmerged || d.Count != 1 || !slices.Equal(d.Others, []string{"c"}) {
				t.Errorf("state %+v", d)
			}
		}
		if resp := l.mix("a", "a", "b"); len(resp.Unmerged) != 0 {
			t.Errorf("still unmerged: %+v", resp.Unmerged)
		}
		l.settle()
		for _, d := range []string{"a", "b", "c"} {
			l.want(d, "乙 甲")
		}
	}
}

func TestStrangersAreRefused(t *testing.T) {
	ctx := context.Background()
	l := newLan(t, "a", "b", "c")
	note := l.at("a").save("project", "甲", "")
	l.share("a", "a", "b")
	l.settle()
	sh, _ := l.devs["a"].Store.Share(ctx, projA)
	in := func(id, key string) protocol.MemoryMember {
		return protocol.MemoryMember{DeviceID: id, KeyHash: key, In: true, N: 9}
	}
	m, _ := l.devs["a"].Store.Get(ctx, note.ID)
	m.Title = "冒充的"
	m = Stamp(m, "c")
	for name, tc := range map[string]struct {
		from, key string
		req       protocol.MemorySync
	}{
		"another group":                 {"c", "key-c", protocol.MemorySync{Group: "g_other", Members: []protocol.MemoryMember{in("c", "key-c"), in("a", "key-a")}}},
		"not on its own list":           {"c", "key-c", protocol.MemorySync{Group: sh.group, Members: []protocol.MemoryMember{in("a", "key-a")}}},
		"under another key":             {"b", "key-x", protocol.MemorySync{Group: sh.group, Members: []protocol.MemoryMember{in("b", "key-b"), in("a", "key-a")}}},
		"a new key on the list":         {"b", "key-x", protocol.MemorySync{Group: sh.group, Members: []protocol.MemoryMember{in("b", "key-x"), in("a", "key-a")}}},
		"this device under another key": {"b", "key-b", protocol.MemorySync{Group: sh.group, Members: []protocol.MemoryMember{in("b", "key-b"), in("a", "key-old")}}},
		"without a name":                {"", "", protocol.MemorySync{Group: sh.group, Members: []protocol.MemoryMember{in("a", "key-a")}}},
	} {
		tc.req.Scope, tc.req.Memories, tc.req.Compare = projA, []protocol.Memory{m}, true
		reply, err := l.devs["a"].Receive(ctx, tc.from, tc.key, tc.req)
		if len(reply.Memories) != 0 || len(reply.Want) != 0 || err == nil && !reply.Unmerged {
			t.Errorf("%s: %+v, %v", name, reply, err)
		}
	}
	l.want("a", "甲")
	if after, _ := l.devs["a"].Store.Share(ctx, projA); len(after.members) != 2 {
		t.Errorf("who shares it changed: %+v", after)
	}

	// The other way round: what answers for b now has another key.
	l.mu.Lock()
	l.keys["b"] = "key-new"
	l.said = nil
	l.mu.Unlock()
	l.at("a").save("project", "乙不该收到", "")
	l.settle()
	if l.heard("b", "") {
		t.Error("sent to a device whose key is not the one it was picked with")
	}
	if _, err := l.devs["a"].SetDevices(ctx, protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"a", "phone"}}); err == nil {
		t.Error("picked something that is not a computer of the account")
	}
	if _, err := l.devs["a"].Receive(ctx, "b", "key-b", protocol.MemorySync{Scope: FolderScope("/x"), Members: []protocol.MemoryMember{in("a", "key-a"), in("b", "key-b")}}); err == nil {
		t.Error("took a scope that belongs to one device")
	}
}

func TestAFolderStaysHere(t *testing.T) {
	l := newLan(t, "a", "b")
	_, err := l.devs["a"].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: FolderScope("/x"), DeviceIDs: []string{"a", "b"}})
	if e := (*Error)(nil); !errors.As(err, &e) {
		t.Errorf("shared a plain folder: %v", err)
	}
}

func TestOddMemoriesAreNotStored(t *testing.T) {
	ctx := context.Background()
	l := newLan(t, "a", "b")
	l.share("a", "a", "b")
	l.settle()
	mine := l.at("a").save("user", "我的偏好", "")
	good := Stamp(protocol.Memory{ID: "m_0123456789abcdef01", Scope: projA, Title: "好的"}, "b")
	sh, _ := l.devs["b"].Store.Share(ctx, projA)
	req := protocol.MemorySync{Scope: projA, Group: sh.group, Members: sh.list()}
	for name, change := range map[string]func(*protocol.Memory){
		"another scope":           func(m *protocol.Memory) { m.Scope = projB },
		"an id kept elsewhere":    func(m *protocol.Memory) { m.ID = mine.ID },
		"no id":                   func(m *protocol.Memory) { m.ID = "../x" },
		"no title":                func(m *protocol.Memory) { m.Title = "" },
		"too long":                func(m *protocol.Memory) { m.Body = strings.Repeat("字", maxBody+1) },
		"a clock that ends all":   func(m *protocol.Memory) { m.Clock = clock{"b": 1 << 62} },
		"a negative clock":        func(m *protocol.Memory) { m.Clock = clock{"b": 2, "c": -1} },
		"a count above its clock": func(m *protocol.Memory) { m.N = 1000 },
		"a deletion with text":    func(m *protocol.Memory) { m.Deleted = true },
	} {
		m := good
		change(&m)
		req.Memories = []protocol.Memory{m}
		_, _ = l.devs["a"].Receive(ctx, "b", "key-b", req)
		if got := l.titles("a"); got != "" {
			t.Errorf("%s: stored %q", name, got)
		}
	}
	req.Memories = []protocol.Memory{good}
	if _, err := l.devs["a"].Receive(ctx, "b", "key-b", req); err != nil || l.titles("a") != "好的" {
		t.Errorf("a good one: %v, %q", err, l.titles("a"))
	}
	if m, _ := l.devs["a"].Store.Get(ctx, mine.ID); m.Title != "我的偏好" {
		t.Errorf("the user's own changed: %+v", m)
	}
}

func TestManyLongMemoriesGoInParts(t *testing.T) {
	l := newLan(t, "a", "b")
	for i := range 120 {
		l.at("a").save("project", fmt.Sprintf("甲%d", i), strings.Repeat("长", maxBody))
	}
	l.at("b").save("project", "乙", "")
	l.mix("a", "a", "b")
	l.settle()
	if l.titles("a") != l.titles("b") || strings.Count(l.titles("b"), " ") != 120 {
		t.Errorf("a has %d, b has %d", strings.Count(l.titles("a"), " ")+1, strings.Count(l.titles("b"), " ")+1)
	}
	for _, w := range l.said {
		if len(w.body) > 2*maxBatch {
			t.Errorf("a message of %d bytes", len(w.body))
		}
	}
}

func TestMergeMembers(t *testing.T) {
	e := func(in bool, n int64) protocol.MemoryMember {
		return protocol.MemoryMember{DeviceID: "x", KeyHash: "k", In: in, N: n}
	}
	gone := e(false, 2)
	gone.Gone = true
	for name, c := range map[string]struct{ a, b, want protocol.MemoryMember }{
		"the later one holds":       {e(true, 3), e(false, 2), e(true, 3)},
		"at once, taking out wins":  {e(true, 2), e(false, 2), e(false, 2)},
		"gone is not forgotten":     {gone, e(false, 2), gone},
		"picked again after it was": {gone, e(true, 3), e(true, 3)},
	} {
		if x, y := newer(c.a, c.b), newer(c.b, c.a); x != c.want || y != c.want {
			t.Errorf("%s: %+v and %+v, want %+v", name, x, y, c.want)
		}
	}
}

func TestDevicesAgreeInTheEnd(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	for seed := range uint64(6) {
		r := rand.New(rand.NewPCG(seed, 7))
		l := newLan(t, names...)
		l.share("a", "a", "b", "c", "d")
		l.settle()
		var notes []*protocol.MemoryNote
		for i := range 40 {
			d := names[r.IntN(4)]
			switch r.IntN(6) {
			case 0, 1:
				notes = append(notes, l.at(d).save("project", fmt.Sprintf("%s%d", d, i), ""))
			case 2, 3:
				if len(notes) > 0 {
					n := notes[r.IntN(len(notes))]
					if m, err := l.devs[d].Store.Get(context.Background(), n.ID); err != nil || m.Deleted {
						break
					}
					if r.IntN(3) == 0 {
						l.at(d).forget(n)
					} else {
						l.at(d).edit(n, fmt.Sprintf("%s%d", d, i))
					}
				}
			case 4:
				l.online(d, r.IntN(2) == 0)
			case 5:
				l.devs[d].Sync(context.Background())
			}
		}
		for _, d := range names {
			l.online(d, true)
		}
		l.settle()
		for _, d := range names[1:] {
			if l.titles(d) != l.titles("a") {
				t.Fatalf("seed %d: a remembers %q, %s %q", seed, l.titles("a"), d, l.titles(d))
			}
		}
	}
}

func TestNothingIsLostWhilePickingAndRemoving(t *testing.T) {
	ctx := context.Background()
	names := []string{"a", "b", "c", "d"}
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 11))
		l := newLan(t, names...)
		var saved, did []string
		for i := range 40 {
			d := names[r.IntN(4)]
			switch r.IntN(6) {
			case 0, 1:
				title := fmt.Sprintf("%s%d", d, i)
				l.at(d).save("project", title, "")
				saved = append(saved, title)
			case 2, 3:
				var ids []string
				for _, o := range names {
					if r.IntN(2) == 0 {
						ids = append(ids, o)
					}
				}
				var agreed []string
				if r.IntN(3) > 0 {
					agreed = names
				}
				_, err := l.devs[d].SetDevices(ctx, protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: ids, Agreed: agreed})
				did = append(did, fmt.Sprint(d, " picks ", ids, " ", err))
			case 4:
				on := r.IntN(2) == 0
				l.online(d, on)
				did = append(did, fmt.Sprint(d, " online ", on))
			case 5:
				l.devs[d].Sync(ctx)
				did = append(did, d+" syncs")
			}
		}
		for _, d := range names {
			l.online(d, true)
		}
		l.settle()
		// Long after, devices look again at those that had told them nothing.
		for _, s := range l.devs {
			s.met = nil
		}
		l.settle()
		held := map[string]bool{}
		for _, d := range names {
			for _, title := range strings.Fields(l.titles(d)) {
				held[title] = true
			}
			sh, _ := l.devs[d].Store.Share(ctx, projA)
			if !sh.active(d) {
				continue
			}
			if !sh.members[d].In {
				t.Errorf("seed %d: %s never gets out: %+v", seed, d, sh)
			}
			for id, m := range sh.members {
				if !m.In || l.titles(id) == l.titles(d) {
					continue
				}
				if x, y := l.state(d, id).State, l.state(id, d).State; x != protocol.MemoryDeviceUnmerged && y != protocol.MemoryDeviceUnmerged {
					o, _ := l.devs[id].Store.Share(ctx, projA)
					t.Errorf("seed %d: %s (%s) and %s (%s) share, but remember %q and %q\n%+v\n%+v", seed, d, x, id, y, l.titles(d), l.titles(id), sh, o)
				}
			}
		}
		for _, title := range saved {
			if !held[title] {
				t.Errorf("seed %d: %s is gone", seed, title)
			}
		}
		if t.Failed() {
			for _, d := range names {
				sh, _ := l.devs[d].Store.Share(ctx, projA)
				did = append(did, fmt.Sprintf("%s has %q in %+v", d, l.titles(d), sh))
			}
			t.Fatal(strings.Join(did, "\n"))
		}
	}
}

// The user looked at what mixing would mean and took the device off again: nothing of either may have moved.
func TestDecliningAMergeLeavesBothAsTheyWere(t *testing.T) {
	for _, shared := range []bool{false, true} {
		l := newLan(t, "a", "b", "c")
		l.at("b").save("project", "乙", "body-of-b")
		if shared {
			l.share("b", "b", "c")
			l.settle()
		}
		l.at("a").save("project", "甲", "body-of-a")
		l.online("b", false)
		l.share("a", "a", "b")
		l.online("b", true)
		l.settle()
		l.share("a", "a")
		l.settle()
		l.want("a", "甲")
		l.want("b", "乙")
		if l.heard("a", "body-of-b") || l.heard("b", "body-of-a") {
			t.Errorf("shared %v: text went over", shared)
		}
		if s := l.state("a", "b").State; s != "" {
			t.Errorf("shared %v: b is still %s", shared, s)
		}
	}
	// The same for what a device has written since it left.
	l := newLan(t, "a", "b")
	l.share("a", "a", "b")
	l.settle()
	l.share("a", "a")
	l.settle()
	l.at("b").save("project", "乙后来的", "")
	l.online("b", false)
	l.share("a", "a", "b")
	l.share("a", "a")
	l.online("b", true)
	l.settle()
	l.want("a", "")
	l.want("b", "乙后来的")
}

func TestOthersCanBeTakenOffWhileOneWaits(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.at("b").save("project", "乙", "")
	l.online("b", false)
	l.share("a", "a", "b", "c")
	l.online("b", true)
	l.settle()
	if s := l.state("a", "b").State; s != protocol.MemoryDeviceUnmerged {
		t.Fatalf("b is %s", s)
	}
	if resp := l.share("a", "a", "b"); len(resp.Unmerged) != 0 || l.state("a", "c").State == protocol.MemoryDeviceSynced {
		t.Errorf("c could not be taken off: %+v", resp)
	}
}

// Between the question and the answer b began to share with c: the user has not agreed to that.
func TestAgreeingCoversOnlyWhatWasShown(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.at("a").save("project", "甲", "body-of-a")
	l.at("b").save("project", "乙", "")
	resp := l.share("a", "a", "b")
	l.share("b", "b", "c")
	l.settle()
	again := l.agree("a", resp, "a", "b")
	if len(again.Unmerged) != 1 || !slices.Equal(again.Unmerged[0].Others, []string{"c"}) {
		t.Errorf("not asked again: %+v", again)
	}
	l.settle()
	if l.heard("c", "body-of-a") {
		t.Error("c got it all the same")
	}

	// b is away when the user agrees, and has got company by the time it is back.
	l = newLan(t, "a", "b", "c")
	l.at("a").save("project", "甲", "body-of-a")
	l.at("b").save("project", "乙", "")
	resp = l.share("a", "a", "b")
	l.online("a", false)
	l.agree("a", resp, "a", "b")
	l.share("b", "b", "c")
	l.settle()
	l.online("a", true)
	l.settle()
	if l.heard("c", "body-of-a") {
		t.Error("c got it once b was back")
	}
	if s := l.state("a", "b"); s.State != protocol.MemoryDeviceUnmerged || !slices.Equal(s.Others, []string{"c"}) {
		t.Errorf("the user is not asked again: %+v", s)
	}
}

func TestDevicesThatLeftTheAccount(t *testing.T) {
	ctx := context.Background()
	l := newLan(t, "a", "b", "c")
	l.share("a", "a", "b", "c")
	l.settle()
	l.online("c", false)
	l.at("c").save("project", "只在丙上", "")
	l.share("a", "a", "b")
	l.online("c", true)
	l.devs["a"].Sync(ctx) // c hears that it is out,
	if _, err := l.devs["c"].SetDevices(ctx, protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"c"}}); err == nil {
		t.Error("c went back on it while a can take everything")
	}
	l.remove("a", true) // and then both that stay leave the account, or its list does not come through.
	l.remove("b", true)
	l.settle()
	l.want("c", "只在丙上")
	if v := l.state("c", "c"); v.State != protocol.MemoryDeviceRemoving {
		t.Errorf("c decided by itself: %+v", v)
	}
	// Its user can keep it here. That does not make a and b any the less each other's.
	l.share("c", "a", "b", "c") // as the settings ask: a and b are still ticked there
	l.want("c", "只在丙上")
	if v := l.state("c", "c"); v.State != protocol.MemoryDeviceSelf {
		t.Errorf("c is still %s", v.State)
	}
	l.remove("a", false)
	l.remove("b", false)
	l.settle()
	l.mix("c", "c", "b")
	l.settle()
	l.at("a").save("project", "甲后来的", "")
	l.settle()
	l.want("b", "只在丙上 甲后来的")
}

// Logging out takes a device off the list for a while; the user has not taken it off the project.
func TestADeviceNotInTheAccountStaysPicked(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.at("a").save("project", "甲", "")
	l.share("a", "a", "b")
	l.settle()
	l.remove("b", true)
	if s := l.state("a", "b").State; s != protocol.MemoryDeviceAbsent {
		t.Errorf("b is %q", s)
	}
	l.share("a", "a", "b", "c")
	l.settle()
	l.remove("b", false)
	l.settle()
	l.want("b", "甲")
	l.want("c", "甲")
	l.remove("b", true)
	l.share("a", "a", "c")
	if s := l.state("a", "b").State; s != "" {
		t.Errorf("taken off, b is still shown as %s", s)
	}
}

// What the user once agreed to is over when the device has left since.
func TestAgreementEndsWhenADeviceLeaves(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.at("b").save("project", "乙", "")
	l.at("a").save("project", "甲", "")
	l.mix("a", "a", "b", "c")
	l.settle()
	l.want("b", "乙 甲")
	l.share("c", "a", "c") // taken off on c, not where the user agreed
	l.settle()
	l.want("b", "")
	l.at("b").save("project", "乙私下记的", "private-body")
	l.online("b", false)
	l.share("c", "a", "b", "c")
	l.settle()
	l.online("b", true)
	l.settle()
	if l.heard("a", "private-body") || l.heard("c", "private-body") {
		t.Error("the old agreement let new memories out")
	}
	l.want("b", "乙私下记的")
}

func TestTwoDevicesToMixAreAskedOnceEach(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.at("b").save("project", "乙", "")
	l.at("c").save("project", "丙", "")
	l.online("b", false)
	l.share("a", "a", "b")
	l.online("b", true)
	l.settle()
	first := l.share("a", "a", "b", "c")
	if len(first.Unmerged) != 1 || first.Unmerged[0].DeviceID != "c" {
		t.Fatalf("asked %+v", first.Unmerged)
	}
	if again := l.agree("a", first, "a", "b", "c"); len(again.Unmerged) != 0 {
		t.Errorf("asked about another one now: %+v", again.Unmerged)
	}
	l.settle()
	l.want("a", "丙")
	l.want("b", "乙")
}

// A device the project's category is no longer for gets nothing more, also when it asks; taken off, it hands over what
// only it had.
func TestADeviceOutsideTheCategory(t *testing.T) {
	l := newLan(t, "a", "b", "c")
	l.at("a").save("project", "甲", "正文")
	l.share("a", "a", "b")
	l.settle()
	for _, s := range l.devs {
		s.Stand = only(func(scope, device string) bool { return scope != projA || device == "a" })
	}
	l.at("a").save("project", "乙", "after-the-rule")
	l.at("b").save("project", "丙", "only-on-b")
	l.settle()
	if l.heard("b", "after-the-rule") || l.heard("a", "only-on-b") {
		t.Error("something went over the border")
	}
	// Whatever the other device thinks of the rule.
	l.devs["b"].Stand = nil
	l.settle()
	if l.heard("b", "after-the-rule") {
		t.Error("it was given out for the asking")
	}
	if s := l.state("a", "b").State; s != protocol.MemoryDeviceOutside {
		t.Errorf("shown as %s", s)
	}
	if _, err := l.devs["a"].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"a", "b", "c"}}); err == nil {
		t.Error("another one outside could be picked")
	}
	if _, err := l.devs["a"].SetDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: projA, DeviceIDs: []string{"a"}, TakeOff: []string{"b"}}); err != nil {
		t.Fatal(err)
	}
	l.settle()
	l.want("a", "丙 乙 甲")
	l.want("b", "")
	if l.heard("b", "after-the-rule") {
		t.Error("it got something on its way out")
	}
}
