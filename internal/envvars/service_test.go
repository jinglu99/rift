package envvars

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

const secret = "acme-secret-value"

type refusal struct {
	status int
	msg    string
}

func (e *refusal) Error() string       { return e.msg }
func (e *refusal) HTTPStatus() int     { return e.status }
func (e *refusal) UserMessage() string { return e.msg }

var errCut = errors.New("connection cut")

// fakeServer keeps what rift-server would. dropAnswer applies the next write and loses its answer, lose drops the write too.
type fakeServer struct {
	mu               sync.Mutex
	vars             map[string]protocol.EnvVarMeta
	dropAnswer, lose bool
	down             bool
	seen             bytes.Buffer
}

type backend struct {
	*fakeServer
	device string
}

func (b backend) EnvVars(context.Context) (protocol.EnvVarsResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.down {
		return protocol.EnvVarsResponse{}, errCut
	}
	var out protocol.EnvVarsResponse
	for _, id := range slices.Sorted(maps.Keys(b.vars)) {
		v := b.vars[id]
		v.Held, v.DeviceIDs = maps.Clone(v.Held), slices.Clone(v.DeviceIDs)
		out.Vars = append(out.Vars, v)
	}
	return out, nil
}

func (b backend) PutEnvVar(_ context.Context, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_ = json.NewEncoder(&b.seen).Encode(v)
	if b.down {
		return v, errCut
	}
	if b.lose {
		b.lose = false
		return v, errCut
	}
	cur, ok := b.vars[v.ID]
	if v.Revision > 0 && !ok {
		return v, &refusal{404, "找不到这个环境变量"}
	}
	if cur.Revision != v.Revision {
		return v, &refusal{409, "刚在另一台设备上改过"}
	}
	for id, o := range b.vars {
		if id != v.ID && strings.EqualFold(o.Name, v.Name) {
			return v, &refusal{409, "已经有这个名字了"}
		}
	}
	v.Revision++
	v.Held = cur.Held
	b.vars[v.ID] = v
	if b.dropAnswer {
		b.dropAnswer = false
		return v, errCut
	}
	return v, nil
}

func (b backend) DeleteEnvVar(_ context.Context, id string, rev int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.vars[id].Revision != rev {
		return &refusal{409, "刚在另一台设备上改过"}
	}
	delete(b.vars, id)
	return nil
}

func (b backend) ReplaceEnvVar(ctx context.Context, id string, rev int64, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	b.mu.Lock()
	old := b.vars[id]
	if b.down || old.Revision != rev {
		b.mu.Unlock()
		if b.down {
			return v, errCut
		}
		return v, &refusal{409, "刚在另一台设备上改过"}
	}
	delete(b.vars, id)
	b.mu.Unlock()
	out, err := b.PutEnvVar(ctx, v)
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.vars[v.ID]; !ok {
		b.vars[id] = old
	}
	return out, err
}

func (b backend) PutEnvVarHeld(_ context.Context, h protocol.EnvVarHeld) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, v := range b.vars {
		v.Held = maps.Clone(v.Held)
		if v.Held == nil {
			v.Held = map[string]int64{}
		}
		delete(v.Held, b.device)
		if rev, ok := h.Held[id]; ok {
			v.Held[b.device] = rev
		}
		b.vars[id] = v
	}
	return nil
}

// world is one account: its server and devices, each reachable by the others while online.
type world struct {
	t      *testing.T
	server *fakeServer
	dev    map[string]*Service
	online map[string]bool
	keys   map[string]string
	kind   map[string]string
	// pushed lists "from>to" for every push sent, several at once; answer overrides what a device replies.
	pushing sync.Mutex
	pushed  []string
	answer  map[string]int
}

func newWorld(t *testing.T, ids ...string) *world {
	w := &world{t: t, server: &fakeServer{vars: map[string]protocol.EnvVarMeta{}}, dev: map[string]*Service{}, online: map[string]bool{},
		keys: map[string]string{}, kind: map[string]string{}, answer: map[string]int{}}
	for _, id := range ids {
		w.add(id, protocol.KindComputer)
		w.dev[id] = &Service{Store: NewStore(filepath.Join(t.TempDir(), "env-vars.json")), RetryEvery: time.Nanosecond,
			Account: func() (Backend, string, bool) { return backend{w.server, id}, id, true },
			SelfKey: func() string { return w.keys[id] },
			Devices: func() []protocol.Device { return w.list(id) },
			DeviceKey: func(other string) (string, error) {
				if k := w.keys[other]; k != "" {
					return k, nil
				}
				return "", errors.New("unknown device")
			},
			Dial: func() http.RoundTripper { return w.wire(id) },
		}
	}
	return w
}

func (w *world) add(id, kind string) { w.online[id], w.keys[id], w.kind[id] = true, "key-"+id, kind }

func (w *world) list(self string) []protocol.Device {
	var out []protocol.Device
	for _, id := range slices.Sorted(maps.Keys(w.online)) {
		if id != self {
			out = append(out, protocol.Device{Info: protocol.Info{DeviceID: id, Name: "name-" + id}, Online: w.online[id], Mine: true, Kind: w.kind[id]})
		}
	}
	return out
}

type wire func(*http.Request) (*http.Response, error)

func (f wire) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (w *world) wire(from string) http.RoundTripper {
	return wire(func(r *http.Request) (*http.Response, error) {
		to := r.URL.Hostname()
		if !w.online[to] || !w.online[from] {
			return nil, errCut
		}
		w.pushing.Lock()
		w.pushed = append(w.pushed, from+">"+to)
		w.pushing.Unlock()
		status := http.StatusNoContent
		if w.answer[to] != 0 {
			status = w.answer[to]
		} else {
			var p protocol.EnvVarPush
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil || path.Base(r.URL.Path) != p.ID {
				w.t.Errorf("push %s: %v", r.URL.Path, err)
			}
			var e *Error
			if err := w.dev[to].Receive(r.Context(), from, w.keys[from], p); errors.As(err, &e) {
				status = e.Status
			} else if err != nil {
				status = 500
			}
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
}

// settle lets every online device look at the server and its peers a few times.
func (w *world) settle() {
	for range 3 {
		for _, id := range slices.Sorted(maps.Keys(w.dev)) {
			if w.online[id] {
				w.dev[id].Sync(context.Background())
			}
		}
	}
}

func (w *world) value(id, name string) string {
	w.t.Helper()
	v, _, _, err := w.dev[id].Values([]string{name})
	if err != nil {
		w.t.Fatal(err)
	}
	return v[name]
}

func (w *world) create(on string, devices ...string) protocol.EnvVarView {
	w.t.Helper()
	if _, err := w.dev[on].Create(context.Background(), protocol.SaveEnvVarRequest{Name: "TOKEN", Note: "查数用", Value: secret, DeviceIDs: devices}); err != nil {
		w.t.Fatal(err)
	}
	w.settle()
	return w.view(on)
}

func (w *world) view(on string) protocol.EnvVarView {
	w.t.Helper()
	l, err := w.dev[on].List(context.Background())
	if err != nil || len(l.Vars) != 1 {
		w.t.Fatalf("%s lists %+v, %v", on, l, err)
	}
	return l.Vars[0]
}

func (w *world) edit(on string, change func(*protocol.SaveEnvVarRequest)) error {
	w.t.Helper()
	v := w.view(on).Var
	req := protocol.SaveEnvVarRequest{Name: v.Name, Note: v.Note, DeviceIDs: w.view(on).Picked, Revision: v.Revision}
	change(&req)
	_, err := w.dev[on].Update(context.Background(), v.ID, req)
	return err
}

func state(v protocol.EnvVarView, device string) protocol.EnvVarState {
	for _, d := range v.Devices {
		if d.DeviceID == device {
			return d.State
		}
	}
	return ""
}

func wantErr(t *testing.T, err error, status int, words string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Status != status || !strings.Contains(e.Msg, words) {
		t.Fatalf("err = %v, want %d with %q", err, status, words)
	}
}

func TestCreateDefaultsToSelf(t *testing.T) {
	w := newWorld(t, "a", "b")
	v := w.create("a")
	if !slices.Equal(v.Var.DeviceIDs, []string{"a"}) || !v.HasValue || state(v, "a") != protocol.EnvVarReady {
		t.Fatalf("created = %+v", v)
	}
	if w.value("a", "TOKEN") != secret || w.value("b", "TOKEN") != "" || len(w.pushed) != 0 {
		t.Fatalf("the value went somewhere: %v", w.pushed)
	}
	if strings.Contains(w.server.seen.String(), secret) {
		t.Error("the server saw the value")
	}
}

func TestCreateRefused(t *testing.T) {
	w := newWorld(t, "a")
	w.add("phone", protocol.KindPhone)
	create := func(change func(*protocol.SaveEnvVarRequest)) error {
		req := protocol.SaveEnvVarRequest{Name: "TOKEN", Value: secret}
		change(&req)
		_, err := w.dev["a"].Create(context.Background(), req)
		return err
	}
	wantErr(t, create(func(r *protocol.SaveEnvVarRequest) { r.Name = "PATH" }), 400, "PATH")
	wantErr(t, create(func(r *protocol.SaveEnvVarRequest) { r.Value = " \n" }), 400, "值")
	wantErr(t, create(func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs = []string{"a", "phone"} }), 400, "设备")
	wantErr(t, create(func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs = []string{"a", "stranger"} }), 400, "设备")
	if all, _ := w.dev["a"].Store.All(); len(all) != 0 {
		t.Errorf("a refused variable left %d records", len(all))
	}
	w.create("a")
	wantErr(t, create(func(*protocol.SaveEnvVarRequest) {}), 409, "名字")
	if w.value("a", "TOKEN") != secret {
		t.Error("the first one's value went with the refused second")
	}
}

func TestPickedDeviceReceivesTheValue(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	v := w.create("a", "a", "b")
	if w.value("b", "TOKEN") != secret || w.value("c", "TOKEN") != "" {
		t.Fatal("the value is not on exactly the picked devices")
	}
	if state(v, "a") != protocol.EnvVarReady || state(v, "b") != protocol.EnvVarReady || len(v.Devices) != 2 {
		t.Errorf("states = %+v", v.Devices)
	}
	if cv := w.view("c"); cv.HasValue || state(cv, "b") != protocol.EnvVarReady {
		t.Errorf("the third device sees %+v", cv)
	}
	// Settled, nothing more is sent.
	n := len(w.pushed)
	w.settle()
	if len(w.pushed) != n {
		t.Errorf("pushed again: %v", w.pushed[n:])
	}
	// The one that received it can carry a new value back, and keeps the value when only the note changes.
	if err := w.edit("b", func(r *protocol.SaveEnvVarRequest) { r.Value = "second-value" }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Note = "新说明" }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.value("a", "TOKEN") != "second-value" || w.value("b", "TOKEN") != "second-value" || w.view("b").Var.Note != "新说明" {
		t.Error("the edits did not reach both")
	}
}

func TestUnpickedDeviceDropsTheValue(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a", "a", "b")
	w.online["b"] = false
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs = []string{"a"} }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if s := state(w.view("a"), "b"); s != protocol.EnvVarRemoving {
		t.Errorf("while away it shows as %q", s)
	}
	w.online["b"] = true
	w.settle()
	if w.value("b", "TOKEN") != "" {
		t.Error("the value stayed")
	}
	if s := state(w.view("a"), "b"); s != "" {
		t.Errorf("once gone it shows as %q", s)
	}
}

func TestRemoveSelf(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a", "a", "b")
	leave := func() error {
		return w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs, r.Value = []string{"b"}, "last-value" })
	}
	w.online["b"] = false
	wantErr(t, leave(), 409, "在线")
	w.online["b"] = true
	// b cannot take it for now: a keeps it, though tasks here no longer get it.
	w.answer["b"] = 500
	if err := leave(); err != nil {
		t.Fatal(err)
	}
	w.dev["a"].Sync(context.Background())
	all, _ := w.dev["a"].Store.All()
	if len(all) != 1 || w.value("a", "TOKEN") != "" {
		t.Fatalf("while leaving: %d records, value %q", len(all), w.value("a", "TOKEN"))
	}
	delete(w.answer, "b")
	w.settle()
	if all, _ = w.dev["a"].Store.All(); len(all) != 0 || w.value("b", "TOKEN") != "last-value" {
		t.Fatalf("after leaving: %d records here, %q there", len(all), w.value("b", "TOKEN"))
	}
}

func TestUpdateNeedsCurrentRevision(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	w.create("a", "a", "b")
	wantErr(t, w.edit("c", func(*protocol.SaveEnvVarRequest) {}), 409, "重新填写")
	// b was cut off from a while a changed it: b knows the new revision but not the new value.
	w.answer["b"] = 500
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Value = "second-value" }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	wantErr(t, w.edit("b", func(r *protocol.SaveEnvVarRequest) { r.Note = "x" }), 409, "最新内容")
	if w.value("b", "TOKEN") != secret {
		t.Error("the older value should serve until the new one arrives")
	}
	wantErr(t, w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Revision = 1 }), 409, "刚在另一台设备上改过")
}

func TestConflictRestores(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a", "a", "b")
	a := w.dev["a"]
	v := w.view("a").Var
	// Someone else's write lands between a's read and its write.
	real := a.Account
	a.Account = func() (Backend, string, bool) { return racing{backend{w.server, "a"}}, "a", true }
	_, err := a.Update(context.Background(), v.ID, protocol.SaveEnvVarRequest{Name: "TOKEN", Value: "mine", DeviceIDs: []string{"a"}, Revision: v.Revision})
	a.Account = real
	wantErr(t, err, 409, "刚在另一台设备上改过，收到最新内容后请重试")
	all, _ := a.Store.All()
	if r := all[v.ID]; r.Value != secret || len(r.Devices) != 2 || r.Pending || r.Prev != nil {
		t.Fatalf("after the conflict a keeps %+v", r)
	}
}

type racing struct{ backend }

func (r racing) PutEnvVar(ctx context.Context, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	other := v
	other.WriteID = "w_other"
	_, _ = r.backend.PutEnvVar(ctx, other)
	return r.backend.PutEnvVar(ctx, v)
}

func TestLostAnswerKeepsTheNewValue(t *testing.T) {
	for name, tc := range map[string]struct {
		cut  func(*fakeServer)
		want string
	}{
		"it went through": {func(s *fakeServer) { s.dropAnswer = true }, "second-value"},
		"it did not":      {func(s *fakeServer) { s.lose = true }, secret},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, "a", "b")
			w.create("a", "a", "b")
			tc.cut(w.server)
			wantErr(t, w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Value = "second-value" }), 502, "服务端")
			w.settle()
			if a, b := w.value("a", "TOKEN"), w.value("b", "TOKEN"); a != tc.want || b != tc.want {
				t.Errorf("a has %q, b has %q, want %q", a, b, tc.want)
			}
			all, _ := w.dev["a"].Store.All()
			for _, r := range all {
				if r.Pending || r.Prev != nil {
					t.Errorf("still unsettled: %+v", r)
				}
			}
		})
	}
	t.Run("a new one that did not go through", func(t *testing.T) {
		w := newWorld(t, "a")
		w.server.lose = true
		_, err := w.dev["a"].Create(context.Background(), protocol.SaveEnvVarRequest{Name: "TOKEN", Value: secret})
		wantErr(t, err, 502, "服务端")
		w.settle()
		if all, _ := w.dev["a"].Store.All(); len(all) != 0 {
			t.Errorf("it stayed: %+v", all)
		}
	})
}

func TestServerCannotAddADevice(t *testing.T) {
	w := newWorld(t, "a", "evil")
	v := w.create("a")
	m := w.server.vars[v.Var.ID]
	m.DeviceIDs = append(m.DeviceIDs, "evil")
	w.server.vars[v.Var.ID] = m
	w.settle()
	m.Revision++
	w.server.vars[v.Var.ID] = m
	w.settle()
	if len(w.pushed) != 0 || w.value("evil", "TOKEN") != "" {
		t.Fatalf("the value left on the server's word: %v", w.pushed)
	}
}

func TestPushChecksKey(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.online["b"] = false
	w.create("a", "a", "b")
	w.online["b"], w.keys["b"] = true, "another machine's key"
	w.settle()
	if len(w.pushed) != 0 {
		t.Fatal("the value went to a device whose key is not the one picked")
	}
}

func TestReceive(t *testing.T) {
	picked := []protocol.EnvVarDevice{{DeviceID: "a", KeyHash: "key-a"}, {DeviceID: "b", KeyHash: "key-b"}}
	push := func(change func(*protocol.EnvVarPush)) protocol.EnvVarPush {
		p := protocol.EnvVarPush{ID: "ev_1", Name: "TOKEN", Value: "new-value", Devices: picked, Revision: 3, WriteID: "w_3"}
		change(&p)
		return p
	}
	for name, tc := range map[string]struct {
		from, key string
		push      protocol.EnvVarPush
		have      bool
		status    int
		want      string
	}{
		"new here":            {"a", "key-a", push(func(*protocol.EnvVarPush) {}), false, 0, "new-value"},
		"newer":               {"a", "key-a", push(func(*protocol.EnvVarPush) {}), true, 0, "new-value"},
		"not newer":           {"a", "key-a", push(func(p *protocol.EnvVarPush) { p.Revision = 2 }), true, 0, "had-value"},
		"not for this device": {"a", "key-a", push(func(p *protocol.EnvVarPush) { p.Devices = picked[:1] }), false, 403, ""},
		"another key for this": {"a", "key-a", push(func(p *protocol.EnvVarPush) {
			p.Devices = []protocol.EnvVarDevice{picked[0], {DeviceID: "b", KeyHash: "x"}}
		}), false, 403, ""},
		"from one not picked": {"c", "key-c", push(func(*protocol.EnvVarPush) {}), true, 403, "had-value"},
		"from a stand-in":     {"a", "key-c", push(func(*protocol.EnvVarPush) {}), true, 403, "had-value"},
		"stand-in, new here":  {"a", "key-c", push(func(*protocol.EnvVarPush) {}), false, 403, ""},
		"no value":            {"a", "key-a", push(func(p *protocol.EnvVarPush) { p.Value = "" }), false, 400, ""},
		"a reserved name":     {"a", "key-a", push(func(p *protocol.EnvVarPush) { p.Name = "LD_PRELOAD" }), false, 400, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, "a", "b", "c")
			b := w.dev["b"]
			if tc.have {
				if err := b.Store.Put(Record{ID: "ev_1", Name: "TOKEN", Value: "had-value", Devices: picked, Revision: 2, WriteID: "w_2"}); err != nil {
					t.Fatal(err)
				}
			}
			err := b.Receive(context.Background(), tc.from, tc.key, tc.push)
			if tc.status != 0 {
				wantErr(t, err, tc.status, "")
			} else if err != nil {
				t.Fatal(err)
			}
			if got := w.value("b", "TOKEN"); got != tc.want {
				t.Errorf("value = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDeleteAndReplaceFromADeviceWithoutTheValue(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	w.create("a", "a", "b")
	v := w.view("c").Var
	req := protocol.SaveEnvVarRequest{Name: "TOKEN", Value: "typed-again", Revision: v.Revision}
	bad := req
	bad.Value = ""
	_, err := w.dev["c"].Replace(context.Background(), v.ID, bad)
	wantErr(t, err, 400, "值")
	if len(w.server.vars) != 1 {
		t.Fatal("a refused replacement deleted the old one")
	}
	if _, err := w.dev["c"].Replace(context.Background(), v.ID, req); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.value("a", "TOKEN") != "" || w.value("b", "TOKEN") != "" || w.value("c", "TOKEN") != "typed-again" {
		t.Fatal("the old value stayed or the new one is missing")
	}
	n := w.view("a").Var
	if err := w.dev["a"].Delete(context.Background(), n.ID, n.Revision); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.value("c", "TOKEN") != "" {
		t.Error("the value outlived its variable")
	}
}

func TestServerAwayChangesNothing(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a", "a", "b")
	w.server.down = true
	w.settle()
	if w.value("a", "TOKEN") != secret || w.value("b", "TOKEN") != secret {
		t.Fatal("a value went while the server was away")
	}
	l, err := w.dev["a"].List(context.Background())
	if err != nil || l.Synced || len(l.Vars) != 1 {
		t.Errorf("list while away = %+v, %v", l, err)
	}
	_, err = w.dev["a"].Create(context.Background(), protocol.SaveEnvVarRequest{Name: "OTHER", Value: secret})
	wantErr(t, err, 502, "服务端")
}

func TestStatesShown(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.answer["b"] = 404
	v := w.create("a", "a", "b")
	if state(v, "b") != protocol.EnvVarWaiting || !v.Devices[1].NeedsUpdate {
		t.Errorf("a device with an old Rift shows as %+v", v.Devices)
	}
	delete(w.answer, "b")
	w.settle()
	if v = w.view("a"); state(v, "b") != protocol.EnvVarReady || v.Devices[1].NeedsUpdate {
		t.Errorf("after updating it shows as %+v", v.Devices)
	}
	// It leaves the account: nobody shows it any more.
	delete(w.online, "b")
	delete(w.dev, "b")
	if v = w.view("a"); state(v, "b") != "" {
		t.Errorf("a device that left still shows: %+v", v.Devices)
	}
}

func TestRefsAndSoleValues(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a")
	refs, err := w.dev["b"].Refs(context.Background())
	if err != nil || len(refs) != 1 || refs[0].HasValue || !slices.Equal(refs[0].Devices, []string{"name-a"}) || refs[0].Note != "查数用" {
		t.Errorf("b tells its agents %+v, %v", refs, err)
	}
	if refs, _ = w.dev["a"].Refs(context.Background()); !refs[0].HasValue {
		t.Errorf("a tells its agents %+v", refs)
	}
	if n, err := w.dev["a"].SoleValues(context.Background()); n != 1 || err != nil {
		t.Errorf("only here: %d, %v", n, err)
	}
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs = []string{"a", "b"} }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if n, _ := w.dev["a"].SoleValues(context.Background()); n != 0 {
		t.Errorf("once b has it, only here: %d", n)
	}
	_, _, missing, _ := w.dev["a"].Values([]string{"TOKEN", "NOPE"})
	if !slices.Equal(missing, []string{"NOPE"}) {
		t.Errorf("missing = %v", missing)
	}
	if err := w.dev["a"].Forget(); err != nil || w.value("a", "TOKEN") != "" {
		t.Errorf("after logout the value is %q, %v", w.value("a", "TOKEN"), err)
	}
}

func TestLoggedOut(t *testing.T) {
	s := &Service{Store: NewStore(filepath.Join(t.TempDir(), "env-vars.json")), Account: func() (Backend, string, bool) { return nil, "", false }}
	_, err := s.List(context.Background())
	wantErr(t, err, 409, "登录")
	_, err = s.Create(context.Background(), protocol.SaveEnvVarRequest{Name: "TOKEN", Value: secret})
	wantErr(t, err, 409, "登录")
	s.Sync(context.Background())
	if refs, err := s.Refs(context.Background()); err != nil || len(refs) != 0 {
		t.Errorf("refs = %v, %v", refs, err)
	}
}

func TestSyncKeepsValuesOutOfLogs(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(io.Discard)
	w := newWorld(t, "a", "b")
	w.answer["b"] = 500
	w.create("a", "a", "b")
	w.keys["b"] = "another key"
	w.settle()
	if logged.Len() == 0 || strings.Contains(logged.String(), secret) || strings.Contains(logged.String(), "TOKEN") {
		t.Errorf("log = %q", logged.String())
	}
}

func TestConcurrentUse(t *testing.T) {
	w := newWorld(t, "a")
	id := w.create("a").Var.ID
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 20 {
				w.dev["a"].Sync(context.Background())
			}
		})
	}
	for i := range 20 {
		if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Value = "value-number-" + string(rune('a'+i)) }); err != nil {
			t.Fatalf("edit %d: %v", i, err)
		}
	}
	wg.Wait()
	all, _ := w.dev["a"].Store.All()
	if r := all[id]; r.Value != "value-number-t" || r.Pending {
		t.Errorf("ended with %+v", r)
	}
}

// midWrite looks at the server from the same device while its write is on the way.
type midWrite struct {
	backend
	look func()
}

func (m midWrite) PutEnvVar(ctx context.Context, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	m.look()
	return m.backend.PutEnvVar(ctx, v)
}

func TestSyncLeavesAWriteOnItsWayAlone(t *testing.T) {
	w := newWorld(t, "a")
	id := w.create("a").Var.ID
	a, real := w.dev["a"], w.dev["a"].Account
	during := ""
	a.Account = func() (Backend, string, bool) {
		return midWrite{backend{w.server, "a"}, func() {
			a.Account = real
			a.Sync(context.Background())
			all, _ := a.Store.All()
			during = all[id].Value
		}}, "a", true
	}
	_, err := a.Update(context.Background(), id, protocol.SaveEnvVarRequest{Name: "TOKEN", Value: "second-value", DeviceIDs: []string{"a"}, Revision: 1})
	if err != nil || during != "second-value" || w.value("a", "TOKEN") != "second-value" {
		t.Errorf("err = %v, during the write %q, after it %q", err, during, w.value("a", "TOKEN"))
	}
}

func TestSaveFromAnAgent(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	ctx := context.Background()
	if err := w.dev["a"].Save(ctx, "TOKEN", "推代码", secret+"\n"); err != nil {
		t.Fatal(err)
	}
	v := w.view("a")
	if w.value("a", "TOKEN") != secret || !slices.Equal(v.Var.DeviceIDs, []string{"a"}) || v.Var.Note != "推代码" {
		t.Fatalf("saved %+v", v)
	}
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs = []string{"a", "b"} }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	// A new value keeps the note and the devices the user picked.
	if err := w.dev["a"].Save(ctx, "TOKEN", "", "second-value"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if v = w.view("a"); w.value("b", "TOKEN") != "second-value" || v.Var.Note != "推代码" || len(v.Var.DeviceIDs) != 2 {
		t.Errorf("replaced: b has %q, %+v", w.value("b", "TOKEN"), v.Var)
	}
	wantErr(t, w.dev["c"].Save(ctx, "TOKEN", "", "third-value"), 409, "name-a")
	wantErr(t, w.dev["a"].Save(ctx, "PATH", "", "x"), 400, "PATH")
	wantErr(t, w.dev["a"].Save(ctx, "NEW", "", " \n"), 400, "值")
}

// A device that had the value and lost it, as after logging out and in again, gets it without waiting out the retry.
func TestLostValueIsSentAgainAtOnce(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.dev["a"].RetryEvery = time.Hour
	w.create("a", "a", "b")
	if err := w.dev["b"].Forget(); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.value("b", "TOKEN") != secret {
		t.Error("b did not get it back")
	}
}

// poison is a server that slips a device of its own into the account and into the list it shows.
func (w *world) poison(id string) {
	w.add("evil", protocol.KindComputer)
	m := w.server.vars[id]
	m.DeviceIDs = append(slices.Clone(m.DeviceIDs), "evil")
	w.server.vars[id] = m
}

func TestServerListIsNeverWhereAnEditStarts(t *testing.T) {
	w := newWorld(t, "a", "evil")
	id := w.create("a").Var.ID
	w.poison(id)
	if v := w.view("a"); !slices.Equal(v.Picked, []string{"a"}) {
		t.Errorf("the form would tick %v", v.Picked)
	}
	wantErr(t, w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Note = "x" }), 409, "不一致")
	wantErr(t, w.dev["a"].Save(context.Background(), "TOKEN", "", "second-value"), 409, "不一致")
	w.settle()
	if len(w.pushed) != 0 || w.value("evil", "TOKEN") != "" {
		t.Fatalf("a value left for a device nobody ticked: %v", w.pushed)
	}
}

func TestServerCannotSwapNames(t *testing.T) {
	w := newWorld(t, "a", "b")
	ctx := context.Background()
	id := w.create("a").Var.ID
	if _, err := w.dev["a"].Create(ctx, protocol.SaveEnvVarRequest{Name: "SHARED", Value: "shared-value", DeviceIDs: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	w.settle()
	for k, m := range w.server.vars {
		if k == id {
			m.Name = "SHARED"
		} else {
			m.Name = "TOKEN"
		}
		w.server.vars[k] = m
	}
	if err := w.dev["a"].Save(ctx, "TOKEN", "", "for-a-alone"); err == nil {
		t.Error("saved on the server's word of which is which")
	}
	w.settle()
	if v := w.value("b", "SHARED"); v != "shared-value" {
		t.Errorf("b now has %q", v)
	}
}

func TestForgedFirstArrivalGetsNoNewValue(t *testing.T) {
	w := newWorld(t, "a", "evil")
	ctx := context.Background()
	forged := protocol.EnvVarPush{ID: "ev_f", Name: "TOKEN", Value: "bait-value", Revision: 1, WriteID: "w_f",
		Devices: []protocol.EnvVarDevice{{DeviceID: "a", KeyHash: "key-a"}, {DeviceID: "evil", KeyHash: "key-evil"}}}
	w.server.vars["ev_f"] = protocol.EnvVarMeta{ID: "ev_f", Name: "TOKEN", DeviceIDs: []string{"a", "evil"}, Revision: 1, WriteID: "w_f"}
	if err := w.dev["a"].Receive(ctx, "evil", "key-evil", forged); err != nil {
		t.Fatal(err)
	}
	if v := w.view("a"); !v.Unconfirmed {
		t.Error("nobody is told that the list came from elsewhere")
	}
	wantErr(t, w.dev["a"].Save(ctx, "TOKEN", "", "the-real-one"), 409, "确认")
	w.settle()
	// Its own bait may come back to it; nothing else.
	if v := w.value("evil", "TOKEN"); v != "" && v != "bait-value" {
		t.Fatalf("evil has %q", v)
	}
	// Edited in settings, where the devices are on show, the list is the user's own.
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs, r.Value = []string{"a"}, "the-real-one" }); err != nil {
		t.Fatal(err)
	}
	if v := w.view("a"); v.Unconfirmed {
		t.Error("still unconfirmed after the user's edit")
	}
	if err := w.dev["a"].Save(ctx, "TOKEN", "", "another-one"); err != nil {
		t.Error(err)
	}
	w.settle()
	if v := w.value("evil", "TOKEN"); v == "the-real-one" || v == "another-one" {
		t.Errorf("evil has %q", v)
	}
}

func TestSaveMindsTheCaseOfAName(t *testing.T) {
	w := newWorld(t, "a")
	w.create("a")
	wantErr(t, w.dev["a"].Save(context.Background(), "token", "", "other-value"), 409, "TOKEN")
	if w.value("a", "TOKEN") != secret {
		t.Error("the value was replaced")
	}
}

func TestOldCopyIsNoBackup(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a", "a", "b")
	w.online["b"] = false
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Value = "newest-value" }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if n, _ := w.dev["a"].SoleValues(context.Background()); n != 1 {
		t.Errorf("only here: %d, though b has the old value", n)
	}
	// The newest value is lost with a; b can take a new one instead of waiting for ever.
	if err := w.dev["a"].Forget(); err != nil {
		t.Fatal(err)
	}
	w.online["a"], w.online["b"] = false, true
	v := w.view("b")
	if !v.Behind || !v.HasValue {
		t.Errorf("b shows %+v", v)
	}
	if _, err := w.dev["b"].Replace(context.Background(), v.Var.ID, protocol.SaveEnvVarRequest{Name: "TOKEN", Value: "typed-again", Revision: v.Var.Revision}); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.value("b", "TOKEN") != "typed-again" || w.view("b").Behind {
		t.Errorf("b has %q", w.value("b", "TOKEN"))
	}
}

func TestReturningDeviceTakesItFromANewOne(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	w.create("a", "a", "b")
	w.online["b"] = false
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs = []string{"a", "b", "c"} }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.DeviceIDs, r.Value = []string{"b", "c"}, "newest-value" }); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.online["b"], w.online["a"] = true, false
	w.settle()
	if w.value("b", "TOKEN") != "newest-value" {
		t.Errorf("b has %q", w.value("b", "TOKEN"))
	}
}

func TestReplaceIsAllOrNothing(t *testing.T) {
	w := newWorld(t, "a", "c")
	ctx := context.Background()
	id := w.create("a").Var.ID
	if _, err := w.dev["a"].Create(ctx, protocol.SaveEnvVarRequest{Name: "TAKEN", Value: "other-value"}); err != nil {
		t.Fatal(err)
	}
	rev := w.server.vars[id].Revision
	_, err := w.dev["c"].Replace(ctx, id, protocol.SaveEnvVarRequest{Name: "TAKEN", Value: "typed-again", Revision: rev})
	wantErr(t, err, 409, "名字")
	w.settle()
	if len(w.server.vars) != 2 || w.value("a", "TOKEN") != secret {
		t.Error("a refused replacement took the old value with it")
	}
	w.server.dropAnswer = true
	_, err = w.dev["c"].Replace(ctx, id, protocol.SaveEnvVarRequest{Name: "TOKEN", Value: "typed-again", Revision: rev})
	wantErr(t, err, 502, "服务端")
	w.settle()
	if w.value("c", "TOKEN") != "typed-again" {
		t.Error("the new value was lost with the answer")
	}
}

func TestDevicesThatLeftDropOutOfAnEdit(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a", "a", "b")
	delete(w.online, "b")
	delete(w.dev, "b")
	if err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Note = "x" }); err != nil {
		t.Fatal(err)
	}
	if v := w.view("a"); !slices.Equal(v.Picked, []string{"a"}) {
		t.Errorf("still picked: %v", v.Picked)
	}
}

func TestKnownAsksNobody(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.create("a", "a", "b")
	w.server.down = true
	fresh := w.dev["a"]
	restarted := &Service{Store: fresh.Store, Account: fresh.Account, Devices: fresh.Devices, SelfKey: fresh.SelfKey, DeviceKey: fresh.DeviceKey}
	for name, get := range map[string]func() ([]protocol.EnvVarRef, error){
		"known": func() ([]protocol.EnvVarRef, error) { return restarted.Known(), nil },
		"refs":  func() ([]protocol.EnvVarRef, error) { return restarted.Refs(context.Background()) },
	} {
		if refs, err := get(); err != nil || len(refs) != 1 || refs[0].Name != "TOKEN" || !refs[0].HasValue || !slices.Equal(refs[0].SendsTo, []string{"name-b"}) {
			t.Errorf("%s, just started and offline = %+v, %v", name, refs, err)
		}
	}
	if l, err := restarted.List(context.Background()); err != nil || l.Synced || len(l.Vars) != 1 || !l.Vars[0].HasValue {
		t.Errorf("list, just started and offline = %+v, %v", l, err)
	}
}

func TestAllValuesCoversWhatIsOnItsWayOut(t *testing.T) {
	s := &Service{Store: NewStore(filepath.Join(t.TempDir(), "env-vars.json"))}
	for _, r := range []Record{
		{ID: "1", Name: "A", Value: "new-value", Prev: &Record{Name: "A", Value: "old-value"}},
		{ID: "2", Name: "B", Value: "leaving-value", Leaving: true},
	} {
		if err := s.Store.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.AllValues()
	want := map[string]string{"new-value": "A", "old-value": "A", "leaving-value": "B"}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}
