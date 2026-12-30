package projectmarks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"rift/internal/protocol"
)

const web = "repo:github.com/me/web#"

// open is the store of a device whose clock is off by skew.
func open(t *testing.T, self string, skew time.Duration) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "project-marks.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.Self = func() string { return self }
	s.now = func() time.Time { return time.Now().Add(skew) }
	return s
}

func say(t *testing.T, s *Store, field, text string) {
	t.Helper()
	if err := s.Say(web, field, text); err != nil {
		t.Fatal(err)
	}
}

func meet(t *testing.T, a, b *Store) {
	t.Helper()
	both, err := b.Merge(a.marks(), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Merge(both, false); err != nil {
		t.Fatal(err)
	}
	if written(a.marks()) != written(b.marks()) {
		t.Fatalf("they still differ after they met:\n%s\n%s", written(a.marks()), written(b.marks()))
	}
}

func text(t *testing.T, s *Store, field string) string {
	t.Helper()
	got, ok := s.Of(web, field).Plain(field, "")
	if !ok {
		t.Fatalf("nothing said of %s", field)
	}
	return got
}

func TestALaterChangeCountsWhateverTheClocksSay(t *testing.T) {
	for _, skew := range []time.Duration{0, 365 * 24 * time.Hour, -365 * 24 * time.Hour} {
		a, b := open(t, "a", skew), open(t, "b", 0)
		say(t, a, protocol.MarkMuted, "1")
		meet(t, a, b)
		say(t, b, protocol.MarkMuted, "0")
		meet(t, a, b)
		if text(t, a, protocol.MarkMuted) != "0" || text(t, b, protocol.MarkMuted) != "0" {
			t.Errorf("clock off by %s: the older word is back", skew)
		}
	}
}

func TestADeviceThatWasAwayBringsNothingOldBack(t *testing.T) {
	a, b, away := open(t, "a", 0), open(t, "b", 0), open(t, "away", 100*time.Hour)
	// It changed its mind many times before it went.
	for _, x := range []string{"1", "0", "1", "0", "1"} {
		say(t, away, protocol.MarkMuted, x)
	}
	meet(t, away, a)
	say(t, a, protocol.MarkMuted, "0")
	meet(t, a, b)
	meet(t, b, away)
	for name, s := range map[string]*Store{"a": a, "b": b, "away": away} {
		if text(t, s, protocol.MarkMuted) != "0" {
			t.Errorf("%s goes by what was said before", name)
		}
	}
}

func TestChangesMadeApartEndTheSameEverywhere(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	fields := map[string][]string{protocol.MarkMuted: {"0", "1"}, protocol.MarkName: {"", "前端", "web"}, protocol.MarkBoss: {"", "work", "personal"}, "also:work": {"0", "1"}}
	for range 200 {
		all := []*Store{open(t, "a", time.Hour), open(t, "b", 0), open(t, "c", -time.Hour)}
		for range 12 {
			s := all[r.Intn(3)]
			if r.Intn(2) == 0 {
				meet(t, s, all[r.Intn(3)])
				continue
			}
			for f, texts := range fields {
				s.mu.Lock()
				_, err := s.say(web, f, texts[r.Intn(len(texts))], r.Intn(3) == 0)
				s.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, o := range r.Perm(3) {
			meet(t, all[o], all[(o+1)%3])
		}
		meet(t, all[0], all[1])
		meet(t, all[1], all[2])
		meet(t, all[2], all[0])
		meet(t, all[0], all[1])
		if a, b, c := written(all[0].marks()), written(all[1].marks()), written(all[2].marks()); a != b || b != c {
			t.Fatalf("they do not agree:\n%s\n%s\n%s", a, b, c)
		}
	}
}

func TestSaidApartTheBossSeesLess(t *testing.T) {
	// By its clock a is the later one.
	a, b := open(t, "a", time.Hour), open(t, "b", 0)
	say(t, a, "also:work", "1")
	say(t, b, "also:work", "0")
	meet(t, a, b)
	if text(t, a, "also:work") != "0" {
		t.Error("a boss got to a project it was taken from at the same time")
	}
}

func TestSaidApartTheLaterNameCounts(t *testing.T) {
	a, b, c := open(t, "a", time.Hour), open(t, "b", 0), open(t, "c", 0)
	say(t, a, protocol.MarkName, "前端")
	say(t, b, protocol.MarkName, "网页")
	meet(t, b, c)
	meet(t, a, b)
	meet(t, b, c)
	for _, s := range []*Store{a, b, c} {
		if got := text(t, s, protocol.MarkName); got != "前端" {
			t.Errorf("goes by %q", got)
		}
	}
	say(t, c, protocol.MarkName, "网页")
	meet(t, c, a)
	if got := text(t, a, protocol.MarkName); got != "网页" {
		t.Errorf("the user's last word gave way to %q", got)
	}
}

func TestWhatADeviceHadCountsForLessThanAnyWordSince(t *testing.T) {
	a, b, c := open(t, "a", 0), open(t, "b", 0), open(t, "c", 0)
	take := func(s *Store, name string) map[string]bool {
		t.Helper()
		has := map[string]string{protocol.MarkName: name}
		fresh, err := s.Take("/w/web", web, has)
		if err == nil {
			err = s.Done("/w/web", web, has, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		return fresh
	}
	if !take(a, "前端")[protocol.MarkName] {
		t.Error("looked at for the first time, it is not said to be")
	}
	take(b, "网页")
	meet(t, a, b)
	if got, ok := a.Of(web, protocol.MarkName).Plain(protocol.MarkName, "前端"); !ok || got != "前端" {
		t.Errorf("a lost its own name: %q", got)
	}
	if got, ok := b.Of(web, protocol.MarkName).Plain(protocol.MarkName, "网页"); !ok || got != "网页" {
		t.Errorf("b lost its own name: %q", got)
	}
	if _, ok := b.Of(web, protocol.MarkName).Plain(protocol.MarkName, ""); ok {
		t.Error("one without a name of its own took either")
	}
	if len(a.View()) != 0 {
		t.Errorf("clients are told of a name not all have: %+v", a.View())
	}
	// The user names it on one of them.
	if take(b, "官网")[protocol.MarkName] {
		t.Error("changed here, it is said to be looked at for the first time")
	}
	meet(t, a, b)
	// c had a name of its own as well and comes later.
	take(c, "旧名字")
	meet(t, b, c)
	for _, s := range []*Store{a, b, c} {
		if text(t, s, protocol.MarkName) != "官网" {
			t.Errorf("goes by %q", text(t, s, protocol.MarkName))
		}
	}
}

func TestNumbersBegunAgainAreNotTakenForOldOnes(t *testing.T) {
	a, b := open(t, "a", 0), open(t, "b", 0)
	say(t, a, protocol.MarkMuted, "1")
	was, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	say(t, a, protocol.MarkMuted, "0")
	say(t, a, protocol.MarkMuted, "1")
	meet(t, a, b)
	// The file of before is put back, as from a backup, and the user goes on from there.
	if err := os.WriteFile(a.path, was, 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := Open(a.path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := again.Say(web, protocol.MarkMuted, "0"); err != nil {
		t.Fatal(err)
	}
	meet(t, again, b)
	if text(t, b, protocol.MarkMuted) != "0" {
		t.Error("what the user said last is lost")
	}
	// Logged out and in again it begins with nothing, and is heard all the same.
	if err := again.Forget(); err != nil {
		t.Fatal(err)
	}
	meet(t, again, b)
	if err := again.Say(web, protocol.MarkMuted, "1"); err != nil {
		t.Fatal(err)
	}
	meet(t, again, b)
	if text(t, b, protocol.MarkMuted) != "1" {
		t.Error("after a new login it is not heard")
	}
}

func TestFoldersGetTheNameOfTheirDeviceWithTheLogin(t *testing.T) {
	s := open(t, "", 0)
	if err := s.Say(DirKey("", "/w/notes"), protocol.MarkMuted, "1"); err != nil {
		t.Fatal(err)
	}
	if on, said := s.Muted(DirKey("", "/w/notes")); !on || !said {
		t.Fatal("not kept while logged out")
	}
	s.Self = func() string { return "a" }
	if err := s.Say(web, protocol.MarkMuted, "1"); err != nil {
		t.Fatal(err)
	}
	if on, said := s.Muted(DirKey("a", "/w/notes")); !on || !said {
		t.Error("lost with the login")
	}
	again, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if on, _ := again.Muted(web); !on || len(again.View()) != 2 {
		t.Errorf("after opening it again: %+v", again.View())
	}
}

func TestNonsenseIsNotTakenIn(t *testing.T) {
	s := open(t, "a", 0)
	good := protocol.ProjectMark{Project: web, Field: protocol.MarkName, Seen: map[string]int64{"x": 5}, Said: []protocol.MarkSaid{{By: "x", N: 5, Text: "前端"}}}
	bad := func(change func(*protocol.ProjectMark)) protocol.ProjectMark {
		m := good
		m.Seen, m.Said = map[string]int64{"x": 5}, slices.Clone(good.Said)
		m.Project = "repo:x/y#"
		change(&m)
		return m
	}
	in := []protocol.ProjectMark{good,
		bad(func(m *protocol.ProjectMark) { m.Project = "web" }),
		bad(func(m *protocol.ProjectMark) { m.Project = "repo:a\nb#" }),
		bad(func(m *protocol.ProjectMark) { m.Field = "init_script" }),
		bad(func(m *protocol.ProjectMark) { m.Field = protocol.MarkAlso + "x" }),
		bad(func(m *protocol.ProjectMark) { m.Field = protocol.MarkBoss }),
		bad(func(m *protocol.ProjectMark) { m.Said[0].N = 6 }),
		bad(func(m *protocol.ProjectMark) { m.Seen["x"] = 1 << 60 }),
		bad(func(m *protocol.ProjectMark) { m.Said = nil }),
		bad(func(m *protocol.ProjectMark) { m.Said[0].Text = "两\n行" }),
	}
	got, err := s.Merge(in, false)
	if err != nil || len(got) != 1 {
		t.Errorf("took in %s %v", written(got), err)
	}
	if err := s.Say(web, "init_script", "rm -rf /"); err == nil {
		t.Error("said something of what is no such setting")
	}
}

func TestAPhoneNeitherHearsNorTellsWhoseAProjectIs(t *testing.T) {
	s := open(t, "a", 0)
	say(t, s, protocol.MarkBoss, "work")
	say(t, s, protocol.MarkName, "前端")
	phone := open(t, "phone", 0)
	say(t, phone, protocol.MarkMuted, "1")
	say(t, phone, "also:personal", "1")
	y := &Syncer{Store: s}
	out, err := y.Receive(protocol.ProjectSync{Marks: phone.marks(), Where: []string{"/w"}}, true)
	if err != nil || len(out.Marks) != 2 || out.Found != nil {
		t.Errorf("the phone got %s %v", written(out), err)
	}
	if len(s.Of(web, "also:personal").Texts) != 0 {
		t.Error("the phone said whose a project is")
	}
	if on, _ := s.Muted(web); !on {
		t.Error("the phone was not heard")
	}
}

// wire answers for other devices.
type wire map[string]func(protocol.ProjectSync) (int, protocol.ProjectSync)

func (w wire) RoundTrip(r *http.Request) (*http.Response, error) {
	f := w[r.URL.Hostname()]
	if f == nil {
		return nil, errors.New("offline")
	}
	var req protocol.ProjectSync
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, err
	}
	code, v := f(req)
	b, _ := json.Marshal(v)
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
}

func TestSyncTellsOwnComputersOnly(t *testing.T) {
	a, b := open(t, "a", 0), open(t, "b", 0)
	asked := map[string]int{}
	other := &Syncer{Store: b, Answer: func(paths []string) map[string]string { return map[string]string{paths[0]: web, "/unasked": "x"} }}
	answer := func(id string, y *Syncer) func(protocol.ProjectSync) (int, protocol.ProjectSync) {
		return func(req protocol.ProjectSync) (int, protocol.ProjectSync) {
			asked[id]++
			if y == nil {
				return 404, protocol.ProjectSync{}
			}
			v, _ := y.Receive(req, false)
			return 200, v
		}
	}
	w := wire{"b": answer("b", other), "old": answer("old", nil), "phone": answer("phone", nil), "friend": answer("friend", nil), "off": answer("off", nil)}
	dev := func(id, kind string, mine, online bool) protocol.Device {
		return protocol.Device{Kind: kind, Mine: mine, Online: online, Info: protocol.Info{DeviceID: id}}
	}
	where := []string{"/w/copy"}
	y := &Syncer{Store: a, Self: func() string { return "a" }, Dial: func() http.RoundTripper { return w },
		Asks: func(d string) []string {
			if d == "b" {
				return where
			}
			return nil
		},
		Devices: func() []protocol.Device {
			return []protocol.Device{dev("a", protocol.KindComputer, true, true), dev("friend", protocol.KindComputer, false, true), dev("phone", protocol.KindPhone, true, true),
				dev("off", protocol.KindComputer, true, false), dev("old", protocol.KindComputer, true, true), dev("b", protocol.KindServer, true, true)}
		}}
	say(t, a, protocol.MarkMuted, "1")
	say(t, b, protocol.MarkName, "前端")
	y.Sync(context.Background())
	if on, _ := b.Muted(web); !on || text(t, a, protocol.MarkName) != "前端" {
		t.Error("a and b do not know of each other's")
	}
	if got, ok := a.Found("b", "/w/copy"); !ok || got != web {
		t.Errorf("what it asked for: %q %v", got, ok)
	}
	if asked["phone"]+asked["friend"]+asked["off"] != 0 || asked["old"] == 0 {
		t.Fatalf("asked %v", asked)
	}
	n := asked["b"]
	y.Sync(context.Background())
	if asked["b"] != n {
		t.Error("asked again with nothing new")
	}
	if err := y.Meet(context.Background(), "b"); err != nil || asked["b"] != n+1 {
		t.Errorf("told of a change there it did not ask: %v", err)
	}
	if err := y.Meet(context.Background(), "friend"); err != nil || asked["friend"] != 0 {
		t.Error("it asked someone else's device")
	}
	say(t, a, protocol.MarkMuted, "0")
	y.Sync(context.Background())
	if on, _ := b.Muted(web); on {
		t.Error("the later change did not arrive")
	}
}
