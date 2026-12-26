package boss

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func set(t *testing.T, s *Store, id string, ch protocol.CategoryChange) protocol.Category {
	t.Helper()
	c, err := s.Update(id, ch)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRepoAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"code.example.com/team/":                    "code.example.com/team",
		"https://Code.Example.com/Team/app.git":     "code.example.com/team/app",
		"git@code.example.com:team/app.git":         "code.example.com/team/app",
		"ssh://git@code.example.com:29418/team/app": "code.example.com/team/app",
		"code.example.com":                          "code.example.com",
	} {
		if got, err := repoPrefix(in); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"team", "../x", "code.example.com/a b", "https://me:secret@code.example.com/x", "code.example.com/*"} {
		if got, err := repoPrefix(in); err == nil {
			t.Errorf("%s was taken as %q", in, got)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("the error tells the password: %v", err)
		}
	}
}

func TestLongestAddressCounts(t *testing.T) {
	s := open(t)
	set(t, s, "work", protocol.CategoryChange{Repos: &[]string{"code.example.com"}})
	set(t, s, "personal", protocol.CategoryChange{Repos: &[]string{"code.example.com/me"}})
	for repo, want := range map[string]string{
		"code.example.com/team/app": "work", "code.example.com/me/app": "personal", "code.example.com/me": "personal",
		"code.example.com/meeting": "work", "github.com/x/y": "", "": "",
	} {
		if got := s.OfRepo(repo); got != want {
			t.Errorf("%s is %q, want %q", repo, got, want)
		}
	}
}

func TestBadRules(t *testing.T) {
	s := open(t)
	for _, ch := range []protocol.CategoryChange{
		{Repos: &[]string{"nope"}}, {Extensions: &[]string{"docs"}}, {Extensions: &[]string{"mcp:"}}, {Devices: &[]string{strings.Repeat("d", 300)}},
	} {
		var bad *ValidationError
		if _, err := s.Update("work", ch); !errors.As(err, &bad) {
			t.Errorf("%+v: %v", ch, err)
		}
	}
}

func TestLaterChangeCounts(t *testing.T) {
	a, b := open(t), open(t)
	set(t, a, "work", protocol.CategoryChange{Devices: &[]string{"d1"}})
	set(t, b, "work", protocol.CategoryChange{Devices: &[]string{"d1"}})
	set(t, b, "work", protocol.CategoryChange{Devices: &[]string{"d1", "d2"}})
	meet(t, a, b)
	for _, s := range []*Store{a, b} {
		if c, _ := s.Get("work"); !slices.Equal(c.Devices, []string{"d1", "d2"}) || c.Clash {
			t.Fatalf("%+v", c)
		}
	}
	// The projects and the ways of the boss are each device's own.
	set(t, a, "work", protocol.CategoryChange{Projects: &[]string{"/x"}})
	meet(t, a, b)
	if c, _ := b.Get("work"); len(c.Projects) != 0 {
		t.Fatalf("projects were passed on: %+v", c)
	}
}

func meet(t *testing.T, a, b *Store) {
	t.Helper()
	was, err := b.Merge(protocol.CategorySync{Rules: a.rules()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Merge(was); err != nil {
		t.Fatal(err)
	}
}

func TestStricterWinsAClashEverywhere(t *testing.T) {
	for _, order := range [][3]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}} {
		all := []*Store{open(t), open(t), open(t)}
		set(t, all[0], "work", protocol.CategoryChange{Devices: &[]string{"d1", "d2"}})
		set(t, all[1], "work", protocol.CategoryChange{Devices: &[]string{"d3"}})
		set(t, all[2], "work", protocol.CategoryChange{Name: ptr("公司")})
		for range 2 {
			meet(t, all[order[0]], all[order[1]])
			meet(t, all[order[1]], all[order[2]])
			meet(t, all[order[2]], all[order[0]])
		}
		for i, s := range all {
			if c, _ := s.Get("work"); !slices.Equal(c.Devices, []string{"d3"}) || !c.Clash || c.Name != "工作" {
				t.Fatalf("%v: device %d has %+v", order, i, c)
			}
		}
		set(t, all[0], "work", protocol.CategoryChange{Settled: true})
		meet(t, all[0], all[1])
		if c, _ := all[1].Get("work"); c.Clash || !slices.Equal(c.Devices, []string{"d3"}) {
			t.Fatalf("still asks: %+v", c)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestUndoIsAChangeToo(t *testing.T) {
	a, b := open(t), open(t)
	set(t, a, "work", protocol.CategoryChange{Devices: &[]string{"d1"}})
	set(t, a, "work", protocol.CategoryChange{Devices: &[]string{}})
	meet(t, a, b)
	if _, err := a.Undo("work"); err != nil {
		t.Fatal(err)
	}
	meet(t, a, b)
	for _, s := range []*Store{a, b} {
		if c, _ := s.Get("work"); !slices.Equal(c.Devices, []string{"d1"}) {
			t.Fatalf("%+v", c)
		}
	}
}

func TestMergeRefusesNonsense(t *testing.T) {
	s := open(t)
	good := protocol.CategoryRule{ID: "c_0123456789ab", N: 1, Name: "客户"}
	bad := []protocol.CategoryRule{
		{ID: "../x", N: 1, Name: "x"}, {ID: "work", N: 0, Name: "x"}, {ID: "work", N: 1 << 60, Name: "x"}, {ID: "work", N: 1, Name: ""},
		{ID: "work", N: 1, Name: "x", Repos: []string{"nope"}}, {ID: "work", N: 1, Name: "x", Extensions: []string{"nope"}},
	}
	if _, err := s.Merge(protocol.CategorySync{Rules: append(bad, good)}); err != nil {
		t.Fatal(err)
	}
	l := s.List()
	if len(l) != 3 || l[0].Name != "工作" || l[2].Name != "客户" || l[2].Ways.Name != "客户总管" {
		t.Fatalf("%+v", l)
	}
}

// wire answers for other devices.
type wire map[string]func(protocol.CategorySync) (int, protocol.CategorySync)

func (w wire) RoundTrip(r *http.Request) (*http.Response, error) {
	f := w[r.URL.Hostname()]
	if f == nil {
		return nil, errors.New("offline")
	}
	var req protocol.CategorySync
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, err
	}
	code, v := f(req)
	b, _ := json.Marshal(v)
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
}

func TestSyncTellsOwnComputersOnly(t *testing.T) {
	a, b := open(t), open(t)
	asked := map[string]int{}
	answer := func(id string, s *Store) func(protocol.CategorySync) (int, protocol.CategorySync) {
		return func(req protocol.CategorySync) (int, protocol.CategorySync) {
			asked[id]++
			if s == nil {
				return 404, protocol.CategorySync{}
			}
			v, _ := s.Merge(req)
			return 200, v
		}
	}
	w := wire{"b": answer("b", b), "old": answer("old", nil), "phone": answer("phone", nil), "friend": answer("friend", nil), "off": answer("off", nil)}
	dev := func(id string, kind string, mine, online bool) protocol.Device {
		return protocol.Device{Kind: kind, Mine: mine, Online: online, Info: protocol.Info{DeviceID: id}}
	}
	y := &Syncer{Store: a, Self: func() string { return "a" }, Dial: func() http.RoundTripper { return w }, Devices: func() []protocol.Device {
		return []protocol.Device{dev("a", protocol.KindComputer, true, true), dev("b", protocol.KindServer, true, true), dev("old", protocol.KindComputer, true, true),
			dev("phone", protocol.KindPhone, true, true), dev("friend", protocol.KindComputer, false, true), dev("off", protocol.KindComputer, true, false)}
	}}
	set(t, a, "work", protocol.CategoryChange{Devices: &[]string{"b"}})
	set(t, b, "personal", protocol.CategoryChange{Repos: &[]string{"github.com/me"}})
	y.Sync(context.Background())
	if c, _ := b.Get("work"); !slices.Equal(c.Devices, []string{"b"}) {
		t.Fatalf("b was not told: %+v", c)
	}
	if c, _ := a.Get("personal"); !slices.Equal(c.Repos, []string{"github.com/me"}) {
		t.Fatalf("a did not hear: %+v", c)
	}
	if asked["phone"]+asked["friend"]+asked["off"] != 0 || asked["old"] == 0 {
		t.Fatalf("asked %v", asked)
	}
	n := asked["b"]
	y.Sync(context.Background())
	if asked["b"] != n {
		t.Fatal("asked again with nothing new")
	}
	set(t, a, "work", protocol.CategoryChange{Devices: &[]string{}})
	y.Sync(context.Background())
	if c, _ := b.Get("work"); len(c.Devices) != 0 {
		t.Fatalf("the later change did not arrive: %+v", c)
	}
}

func TestForget(t *testing.T) {
	s := open(t)
	set(t, s, "work", protocol.CategoryChange{Devices: &[]string{"d1"}})
	if err := s.Forget(); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Get("work"); len(c.Devices) != 0 || len(s.rules()) != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestOthersHearOfRulesOnly(t *testing.T) {
	s := open(t)
	told := make(chan struct{}, 9)
	s.Nudge = func() { told <- struct{}{} }
	set(t, s, "work", protocol.CategoryChange{Projects: &[]string{"/x"}})
	set(t, s, "work", protocol.CategoryChange{Repos: &[]string{}})
	select {
	case <-told:
		t.Fatal("told of what is this device's own")
	case <-time.After(50 * time.Millisecond):
	}
	hears := func(what string) {
		t.Helper()
		select {
		case <-told:
		case <-time.After(5 * time.Second):
			t.Errorf("not told of %s", what)
		}
	}
	set(t, s, "work", protocol.CategoryChange{Repos: &[]string{"code.example.com"}})
	hears("a change")
	if _, err := s.Undo("work"); err != nil {
		t.Fatal(err)
	}
	hears("an undo")
	if _, err := s.Merge(protocol.CategorySync{Rules: []protocol.CategoryRule{{ID: "personal", N: 7, Name: "私事"}}}); err != nil {
		t.Fatal(err)
	}
	hears("news from another device")
}

func TestAutoStartIsTheDevicesOwn(t *testing.T) {
	s, other := open(t), open(t)
	if c, _ := s.Get("work"); c.Auto.On || c.Auto.PerDay != usualPerDay {
		t.Fatalf("at first %+v", c.Auto)
	}
	for _, n := range []int{0, maxPerDay + 1} {
		if _, err := s.Update("work", protocol.CategoryChange{Auto: &protocol.AutoStart{On: true, PerDay: n}}); err == nil {
			t.Errorf("took %d a day", n)
		}
	}
	set(t, s, "work", protocol.CategoryChange{Auto: &protocol.AutoStart{On: true, PerDay: 3, Today: 99}, Devices: &[]string{"d1"}})
	today := time.Now().Format(time.DateOnly)
	for range 2 {
		if err := s.Begin("work", today); err != nil {
			t.Fatal(err)
		}
	}
	again, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := again.Get("work"); c.Auto != (protocol.AutoStart{On: true, PerDay: 3, Today: 2}) || again.Begun("work", "2020-01-01") != 0 {
		t.Errorf("kept %+v", c.Auto)
	}
	meet(t, s, other)
	if c, _ := other.Get("work"); c.Auto.On || len(c.Devices) != 1 {
		t.Errorf("another device begins things too: %+v", c)
	}
	if c, err := s.Undo("work"); err != nil || c.Auto.On {
		t.Errorf("undo: %+v %v", c.Auto, err)
	}
}
