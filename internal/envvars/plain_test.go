package envvars

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

const host = "db.test.example.com"

func plainReq(name, value string) protocol.SaveEnvVarRequest {
	return protocol.SaveEnvVarRequest{Name: name, Note: "测试库", Kind: protocol.EnvVarPlain, Value: value}
}

func (w *world) createPlain(on string) protocol.EnvVarView {
	w.t.Helper()
	if _, err := w.dev[on].Create(context.Background(), plainReq("DB_HOST", host)); err != nil {
		w.t.Fatal(err)
	}
	w.settle()
	return w.view(on)
}

func TestPlainGoesToEveryComputer(t *testing.T) {
	w := newWorld(t, "a", "b", "c", "d")
	w.kind["b"] = protocol.KindServer
	w.add("phone", protocol.KindPhone)
	w.online["c"] = false
	// d has not signed in yet.
	late := w.dev["d"]
	delete(w.dev, "d")
	delete(w.online, "d")

	v := w.createPlain("a")
	if v.Value != host || !v.HasValue || v.Var.Kind != protocol.EnvVarPlain || len(v.Picked) != 0 || v.Unconfirmed {
		t.Fatalf("created = %+v", v)
	}
	if state(v, "a") != protocol.EnvVarReady || state(v, "b") != protocol.EnvVarReady || state(v, "c") != protocol.EnvVarWaiting || state(v, "phone") != "" {
		t.Fatalf("states = %+v", v.Devices)
	}
	if got := w.view("b"); got.Value != host || got.Unconfirmed {
		t.Fatalf("b shows %+v", got)
	}
	if slices.Contains(w.pushed, "a>phone") || slices.Contains(w.pushed, "b>phone") {
		t.Fatalf("a phone was sent it: %v", w.pushed)
	}
	if strings.Contains(w.server.seen.String(), host) {
		t.Error("the server saw the value")
	}

	w.online["c"] = true
	w.dev["d"], w.online["d"] = late, true
	w.settle()
	if w.value("c", "DB_HOST") != host || w.value("d", "DB_HOST") != host {
		t.Fatal("a device that came later did not get it")
	}
	if v = w.view("b"); slices.ContainsFunc(v.Devices, func(d protocol.EnvVarDeviceState) bool { return d.State != protocol.EnvVarReady }) || len(v.Devices) != 4 {
		t.Fatalf("states at the end = %+v", v.Devices)
	}
}

func TestPlainIsEditedAnywhere(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	w.createPlain("a")
	v := w.view("b").Var
	req := plainReq("DB_HOST", "db2.example.com")
	req.Revision = v.Revision
	if _, err := w.dev["b"].Update(context.Background(), v.ID, req); err != nil {
		t.Fatal(err)
	}
	// One that has not been sent the new value keeps the old meanwhile.
	w.online["b"] = false
	w.dev["c"].Sync(context.Background())
	if got := w.view("c"); got.Value != host || !got.Behind {
		t.Fatalf("while waiting c shows %+v", got)
	}
	w.online["b"] = true
	// The other one looks at what it had before the new value reached it.
	_, err := w.dev["a"].Update(context.Background(), v.ID, req)
	wantErr(t, err, 409, "")
	w.settle()
	for _, id := range []string{"a", "b", "c"} {
		if got := w.value(id, "DB_HOST"); got != "db2.example.com" {
			t.Errorf("%s has %q", id, got)
		}
	}
	v = w.view("c").Var
	if err := w.dev["c"].Delete(context.Background(), v.ID, v.Revision); err != nil {
		t.Fatal(err)
	}
	w.settle()
	for _, id := range []string{"a", "b", "c"} {
		if w.value(id, "DB_HOST") != "" {
			t.Errorf("%s kept a deleted variable", id)
		}
	}
}

func TestOldRiftGetsNoPlain(t *testing.T) {
	w := newWorld(t, "a", "b")
	// An older riftd refuses a body with a field it does not know.
	w.answer["b"] = 400
	v := w.createPlain("a")
	if state(v, "b") != protocol.EnvVarWaiting || !v.Devices[1].NeedsUpdate {
		t.Fatalf("shown as %+v", v.Devices)
	}
	// It takes secrets all the same.
	delete(w.answer, "b")
	w.online["a"] = false
	if _, err := w.dev["b"].Create(context.Background(), protocol.SaveEnvVarRequest{Name: "TOKEN", Value: secret, DeviceIDs: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	w.online["a"] = true
	w.answer["a"] = 400
	w.dev["b"].Sync(context.Background())
	l, err := w.dev["b"].List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range l.Vars {
		for _, d := range v.Devices {
			if v.Var.Name == "TOKEN" && d.NeedsUpdate {
				t.Errorf("a refused secret shows as %+v", d)
			}
		}
	}
}

func TestReceivePlain(t *testing.T) {
	picked := []protocol.EnvVarDevice{{DeviceID: "a", KeyHash: "key-a"}, {DeviceID: "b", KeyHash: "key-b"}}
	had := func(kind protocol.EnvVarKind, devices []protocol.EnvVarDevice) *Record {
		return &Record{ID: "ev_1", Name: "DB_HOST", Kind: kind, Value: "had-value", Devices: devices, Revision: 2, WriteID: "w_2"}
	}
	plain := protocol.EnvVarPush{ID: "ev_1", Name: "DB_HOST", Kind: protocol.EnvVarPlain, Value: "new-value", Revision: 3, WriteID: "w_3"}
	with := func(change func(*protocol.EnvVarPush)) protocol.EnvVarPush {
		p := plain
		change(&p)
		return p
	}
	for name, tc := range map[string]struct {
		have   *Record
		push   protocol.EnvVarPush
		status int
		want   string
	}{
		"new here":     {nil, plain, 0, "new-value"},
		"newer":        {had(protocol.EnvVarPlain, nil), plain, 0, "new-value"},
		"not newer":    {had(protocol.EnvVarPlain, nil), with(func(p *protocol.EnvVarPush) { p.Revision = 2 }), 0, "had-value"},
		"for a secret": {had("", picked), plain, 403, "had-value"},
		"a secret for a plain": {had(protocol.EnvVarPlain, nil), with(func(p *protocol.EnvVarPush) {
			p.Kind, p.Devices = "", picked
		}), 403, "had-value"},
		"an odd kind":      {nil, with(func(p *protocol.EnvVarPush) { p.Kind = "odd" }), 400, ""},
		"with devices":     {nil, with(func(p *protocol.EnvVarPush) { p.Devices = picked }), 400, ""},
		"a proxy":          {nil, with(func(p *protocol.EnvVarPush) { p.Name = "HTTPS_PROXY" }), 400, ""},
		"too long a value": {nil, with(func(p *protocol.EnvVarPush) { p.Value = strings.Repeat("x", MaxPlainBytes+1) }), 400, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, "a", "b")
			if tc.have != nil {
				if err := w.dev["b"].Store.Put(*tc.have); err != nil {
					t.Fatal(err)
				}
			}
			w.server.vars[tc.push.ID] = protocol.EnvVarMeta{ID: tc.push.ID, Name: tc.push.Name, Kind: tc.push.Kind, Revision: tc.push.Revision, WriteID: tc.push.WriteID}
			err := w.dev["b"].Receive(context.Background(), "a", "key-a", tc.push)
			if tc.status != 0 {
				wantErr(t, err, tc.status, "")
			} else if err != nil {
				t.Fatal(err)
			}
			if got := w.value("b", tc.push.Name); got != tc.want {
				t.Errorf("value = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPlainRefused(t *testing.T) {
	w := newWorld(t, "a")
	for name, req := range map[string]protocol.SaveEnvVarRequest{
		"no value":   plainReq("DB_HOST", " "),
		"a proxy":    plainReq("HTTP_PROXY", "http://127.0.0.1:1"),
		"too long":   plainReq("DB_HOST", strings.Repeat("x", MaxPlainBytes+1)),
		"other kind": {Name: "DB_HOST", Kind: "odd", Value: host},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := w.dev["a"].Create(context.Background(), req)
			wantErr(t, err, 400, "")
		})
	}
	if len(w.server.vars) != 0 {
		t.Errorf("the server has %+v", w.server.vars)
	}
}

func TestSecretBecomesPlainOnlyWithANewValue(t *testing.T) {
	w := newWorld(t, "a", "b")
	v := w.create("a").Var
	ctx := context.Background()
	req := protocol.SaveEnvVarRequest{Name: "TOKEN", Kind: protocol.EnvVarPlain, Revision: v.Revision, DeviceIDs: []string{"a"}, PlainOK: true}
	_, err := w.dev["a"].Update(ctx, v.ID, req)
	wantErr(t, err, 400, "类型")
	_, err = w.dev["a"].Replace(ctx, v.ID, req)
	wantErr(t, err, 400, "值")
	w.settle()
	if got := w.view("a"); got.Value != "" || got.Var.Kind != "" || w.value("a", "TOKEN") != secret || w.value("b", "TOKEN") != "" {
		t.Fatalf("after the refusals: %+v", got)
	}
	req.Value = "typed-again"
	if _, err := w.dev["a"].Replace(ctx, v.ID, req); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if got := w.view("b"); got.Value != "typed-again" {
		t.Fatalf("b shows %+v", got)
	}
}

func TestPlainBecomesSecretWithTheValueItHas(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	v := w.createPlain("a").Var
	ctx := context.Background()
	req := protocol.SaveEnvVarRequest{Name: "DB_HOST", Revision: v.Revision, DeviceIDs: []string{"a", "b"}}
	_, err := w.dev["a"].Update(ctx, v.ID, req)
	wantErr(t, err, 400, "类型")
	if _, err := w.dev["a"].Replace(ctx, v.ID, req); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if got := w.view("a"); got.Value != "" || got.Var.Kind != "" || !got.HasValue {
		t.Fatalf("shown as %+v", got)
	}
	if w.value("a", "DB_HOST") != host || w.value("b", "DB_HOST") != host || w.value("c", "DB_HOST") != "" {
		t.Error("the value is not where it was picked to be")
	}
}

func TestOutdatedPlainIsNotReused(t *testing.T) {
	w := newWorld(t, "a", "b")
	v := w.createPlain("a").Var
	w.online["b"] = false
	req := plainReq("DB_HOST", "db2.example.com")
	req.Revision = v.Revision
	if _, err := w.dev["a"].Update(context.Background(), v.ID, req); err != nil {
		t.Fatal(err)
	}
	_, err := w.dev["b"].Replace(context.Background(), v.ID, protocol.SaveEnvVarRequest{Name: "DB_HOST", Revision: v.Revision + 1})
	wantErr(t, err, 400, "值")
}

func TestServerCannotTurnASecretPlain(t *testing.T) {
	w := newWorld(t, "a", "b")
	id := w.create("a").Var.ID
	w.server.mu.Lock()
	v := w.server.vars[id]
	v.Kind, v.DeviceIDs = protocol.EnvVarPlain, []string{}
	w.server.vars[id] = v
	w.server.mu.Unlock()
	w.settle()
	if len(w.pushed) != 0 || w.value("b", "TOKEN") != "" {
		t.Fatalf("it travelled: %v", w.pushed)
	}
	got := w.view("a")
	if got.Value != "" || got.Var.Kind != "" {
		t.Errorf("shown as %+v", got)
	}
	refs, _ := w.dev["a"].Refs(context.Background())
	if refs[0].Value != "" || refs[0].Kind != "" {
		t.Errorf("agents are told %+v", refs)
	}
	if p, _ := w.dev["a"].Plain(); len(p) != 0 {
		t.Errorf("agents start with %v", p)
	}
	v.DeviceIDs = []string{"a"}
	w.server.mu.Lock()
	w.server.vars[id] = v
	w.server.mu.Unlock()
	err := w.edit("a", func(r *protocol.SaveEnvVarRequest) { r.Note = "x" })
	wantErr(t, err, 409, "不一致")
}

func TestLooksSecretIsAskedAbout(t *testing.T) {
	w := newWorld(t, "a")
	a, ctx := w.dev["a"], context.Background()
	var asked []string
	a.Secret = func(text string, known map[string]string) string {
		asked = append(asked, text)
		for v := range known {
			if strings.Contains(text, v) {
				return "known"
			}
		}
		if strings.Contains(text, "hunter2") {
			return "looks like one"
		}
		return ""
	}
	req := plainReq("DB_LOGIN", "hunter2hunter2")
	if _, err := a.Create(ctx, req); !errors.Is(err, ErrLooksSecret) {
		t.Fatalf("err = %v", err)
	}
	if len(w.server.vars) != 0 || asked[0] != "DB_LOGIN=hunter2hunter2" {
		t.Fatalf("saved %+v, asked about %q", w.server.vars, asked)
	}
	req.PlainOK = true
	v, err := a.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	// Its note alone may change without another question, its value may not.
	req.PlainOK, req.Note, req.Revision = false, "别的说明", v.Var.Revision
	if v, err = a.Update(ctx, v.Var.ID, req); err != nil {
		t.Fatal(err)
	}
	req.Value, req.Revision = "hunter2hunter3", v.Var.Revision
	if _, err = a.Update(ctx, v.Var.ID, req); !errors.Is(err, ErrLooksSecret) {
		t.Fatalf("a new value: %v", err)
	}
	// A secret is not asked about, and its value is one to be asked about elsewhere.
	n := len(asked)
	s, err := a.Create(ctx, protocol.SaveEnvVarRequest{Name: "REGION", Value: "ap-southeast-1"})
	if err != nil || len(asked) != n {
		t.Fatalf("a secret was asked about: %v", err)
	}
	if _, err = a.Create(ctx, plainReq("OTHER", "ap-southeast-1")); !errors.Is(err, ErrLooksSecret) {
		t.Fatalf("the value of a secret: %v", err)
	}
	// Making it plain is what the user is doing here, though.
	turn := plainReq("REGION", "ap-southeast-1")
	turn.Revision = s.Var.Revision
	if _, err = a.Replace(ctx, s.Var.ID, turn); err != nil {
		t.Fatal(err)
	}
}

func TestAgentsAreToldPlainValues(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.createPlain("a")
	ctx := context.Background()
	refs, err := w.dev["b"].Refs(ctx)
	if err != nil || len(refs) != 1 || refs[0].Kind != protocol.EnvVarPlain || refs[0].Value != host || !refs[0].HasValue {
		t.Fatalf("refs = %+v, %v", refs, err)
	}
	if _, err := w.dev["a"].Create(ctx, protocol.SaveEnvVarRequest{Name: "TOKEN", Value: secret}); err != nil {
		t.Fatal(err)
	}
	if p, err := w.dev["a"].Plain(); err != nil || !maps.Equal(p, map[string]string{"DB_HOST": host}) {
		t.Errorf("plain = %v, %v", p, err)
	}
	vals, plain, missing, err := w.dev["a"].Values([]string{"TOKEN", "DB_HOST", "NOPE"})
	if err != nil || vals["TOKEN"] != secret || vals["DB_HOST"] != host || !slices.Equal(plain, []string{"DB_HOST"}) || !slices.Equal(missing, []string{"NOPE"}) {
		t.Errorf("values = %v, %v, %v, %v", vals, plain, missing, err)
	}
	// A plain value may be written down elsewhere.
	if all, _ := w.dev["a"].AllValues(); !maps.Equal(all, map[string]string{secret: "TOKEN"}) {
		t.Errorf("all = %v", all)
	}
	err = w.dev["a"].Save(ctx, "DB_HOST", "", "a-credential")
	wantErr(t, err, 409, "普通变量")
	w.settle()
	if w.value("b", "DB_HOST") != host {
		t.Error("an agent's credential went to every device")
	}
}

func TestAReservedPlainNameNeverReachesAnAgent(t *testing.T) {
	s := &Service{Store: NewStore(filepath.Join(t.TempDir(), "env-vars.json"))}
	for _, name := range []string{"ANTHROPIC_BASE_URL", "HTTPS_PROXY", "OK"} {
		if err := s.Store.Put(Record{ID: name, Name: name, Kind: protocol.EnvVarPlain, Value: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := s.Plain(); err != nil || !maps.Equal(p, map[string]string{"OK": "x"}) {
		t.Errorf("plain = %v, %v", p, err)
	}
}

func TestWhileBecomingSecretItIsNoLongerPlain(t *testing.T) {
	s := &Service{Store: NewStore(filepath.Join(t.TempDir(), "env-vars.json"))}
	for _, r := range []Record{
		{ID: "1", Name: "X", Kind: protocol.EnvVarPlain, Value: "old"},
		{ID: "2", Name: "X", Value: "new", Pending: true},
	} {
		if err := s.Store.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	if p, _ := s.Plain(); len(p) != 0 {
		t.Errorf("plain = %v", p)
	}
}

type oldServer struct{ backend }

func (oldServer) PutEnvVar(_ context.Context, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	return v, &refusal{400, "请求里有不能保存的内容"}
}

func TestOldServerKeepsNoPlain(t *testing.T) {
	w := newWorld(t, "a")
	w.dev["a"].Account = func() (Backend, string, bool) { return oldServer{backend{w.server, "a"}}, "a", true }
	_, err := w.dev["a"].Create(context.Background(), plainReq("DB_HOST", host))
	wantErr(t, err, 502, "升级服务端")
	if w.value("a", "DB_HOST") != "" {
		t.Error("it was kept here all the same")
	}
}

func TestADeviceThatComesBackIsNotKeptWaiting(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.dev["a"].RetryEvery = time.Hour
	// b is just gone, which a does not know yet.
	w.answer["b"] = 500
	w.createPlain("a")
	delete(w.answer, "b")
	w.settle()
	if w.value("b", "DB_HOST") != "" {
		t.Fatal("it was sent again without waiting")
	}
	w.online["b"] = false
	w.settle()
	w.online["b"] = true
	w.settle()
	if w.value("b", "DB_HOST") != host {
		t.Error("b is back and still waits")
	}
}

func TestNamesOfCredentialsAreAskedAbout(t *testing.T) {
	w := newWorld(t, "a")
	for name, asks := range map[string]bool{
		"SECRET_KEY": true, "SIGNING_KEY": true, "TOKEN_PROD": true, "PASSWORD_DB": true, "DB_PASSWORD": true, "DBPASSWORD": true, "MYSQL_PWD": true,
		"DB_PASS": true, "APIKEY": true, "api_key": true, "AWS_CREDENTIALS": true,
		"DB_HOST": false, "REGION": false, "KEYBOARD": false, "MONKEY": false, "BYPASS_CACHE": false, "TOKEN_URL": false, "TOKEN_LIMIT": false, "SECRET_NAME": false,
		"SSH_KEY_PATH": false, "PUBLIC_KEY": false,
	} {
		_, err := w.dev["a"].Create(context.Background(), plainReq(name, "some words"))
		if errors.Is(err, ErrLooksSecret) != asks {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUpdatedDeviceIsNoLongerCalledOld(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	w.answer["c"] = 400
	w.createPlain("a")
	delete(w.answer, "c")
	// c is up to date now, and b is the one that gets through to it.
	w.dev["b"].Sync(context.Background())
	w.dev["c"].Sync(context.Background())
	w.dev["a"].Sync(context.Background())
	w.online["c"] = false
	v := w.view("b").Var
	req := plainReq("DB_HOST", "db2.example.com")
	req.Revision = v.Revision
	if _, err := w.dev["b"].Update(context.Background(), v.ID, req); err != nil {
		t.Fatal(err)
	}
	w.settle()
	for _, d := range w.view("a").Devices {
		if d.NeedsUpdate {
			t.Errorf("a still calls it old: %+v", d)
		}
	}
}

func TestPlainThatTheServerDoesNotKnowIsRefused(t *testing.T) {
	w := newWorld(t, "a", "b")
	v := w.createPlain("a").Var
	for name, p := range map[string]protocol.EnvVarPush{
		"far ahead": {ID: v.ID, Name: "DB_HOST", Kind: protocol.EnvVarPlain, Value: "evil", Revision: 1 << 60, WriteID: "w_x"},
		"made up":   {ID: "ev_x", Name: "OTHER", Kind: protocol.EnvVarPlain, Value: "evil", Revision: 1, WriteID: "w_x"},
	} {
		wantErr(t, w.dev["b"].Receive(context.Background(), "a", "key-a", p), 409, "")
		if w.value("b", "DB_HOST") != host || w.value("b", "OTHER") != "" {
			t.Errorf("%s: it was taken", name)
		}
	}
	w.server.down = true
	p := protocol.EnvVarPush{ID: v.ID, Name: "DB_HOST", Kind: protocol.EnvVarPlain, Value: "evil", Revision: 2, WriteID: "w_x"}
	wantErr(t, w.dev["b"].Receive(context.Background(), "a", "key-a", p), 409, "")
}

func TestAgentsAreToldOfAnOldPlainValue(t *testing.T) {
	w := newWorld(t, "a", "b")
	v := w.createPlain("a").Var
	w.online["b"] = false
	req := plainReq("DB_HOST", "db2.example.com")
	req.Revision = v.Revision
	if _, err := w.dev["a"].Update(context.Background(), v.ID, req); err != nil {
		t.Fatal(err)
	}
	refs, err := w.dev["b"].Refs(context.Background())
	if err != nil || !refs[0].Behind || refs[0].Value != host {
		t.Errorf("refs = %+v, %v", refs, err)
	}
	if refs, _ = w.dev["a"].Refs(context.Background()); refs[0].Behind {
		t.Errorf("the latest is called old: %+v", refs)
	}
}

func TestRetriesSpreadOut(t *testing.T) {
	for _, tc := range []struct {
		last  push
		every time.Duration
		want  time.Duration
	}{
		{push{took: true}, time.Minute, 5 * time.Second},
		{push{fails: 1}, time.Minute, 5 * time.Second},
		{push{fails: 2}, time.Minute, 10 * time.Second},
		{push{fails: 4}, time.Minute, 40 * time.Second},
		{push{fails: 5}, time.Minute, time.Minute},
		{push{fails: 500}, time.Minute, time.Minute},
		{push{fails: 1}, time.Millisecond, time.Millisecond},
	} {
		if got := tc.last.wait(tc.every); got != tc.want {
			t.Errorf("%+v within %v waits %v, want %v", tc.last, tc.every, got, tc.want)
		}
	}
	w := newWorld(t, "a", "b")
	w.answer["b"] = 500
	w.createPlain("a")
	for _, p := range w.dev["a"].lastPush {
		if p.fails < 2 {
			t.Errorf("failures are not counted: %+v", p)
		}
	}
}

func TestFailedDeliveryIsTriedAgainByItself(t *testing.T) {
	w := newWorld(t, "a", "b")
	a := w.dev["a"]
	a.RetryEvery = time.Minute
	type later struct {
		in  time.Duration
		run func()
	}
	var asked []later
	a.Later = func(d time.Duration, run func()) { asked = append(asked, later{d, run}) }
	w.answer["b"] = 500
	if _, err := a.Create(context.Background(), plainReq("DB_HOST", host)); err != nil {
		t.Fatal(err)
	}
	a.Sync(context.Background())
	a.Sync(context.Background())
	if len(asked) != 1 || asked[0].in <= 0 || asked[0].in > 5*time.Second {
		t.Fatalf("asked for %+v", asked)
	}
	// Once run, it asks for the next while it still fails.
	asked[0].run()
	if len(asked) != 2 {
		t.Fatalf("after another failure %d were asked for", len(asked))
	}
	delete(w.answer, "b")
	clear(a.lastPush)
	asked[1].run()
	if w.value("b", "DB_HOST") != host || len(asked) != 2 {
		t.Errorf("b has %q, %d were asked for", w.value("b", "DB_HOST"), len(asked))
	}
}

func TestADeviceThatHangsHoldsNobodyUp(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	a := w.dev["a"]
	hang, done := make(chan struct{}), make(chan struct{})
	usual := a.Dial
	a.Dial = func() http.RoundTripper {
		return wire(func(r *http.Request) (*http.Response, error) {
			if r.URL.Hostname() == "b" {
				<-hang
				return nil, errCut
			}
			return usual().RoundTrip(r)
		})
	}
	if _, err := a.Create(context.Background(), plainReq("DB_HOST", host)); err != nil {
		t.Fatal(err)
	}
	go func() { a.Sync(context.Background()); close(done) }()
	defer func() { close(hang); <-done }()
	for deadline := time.Now().Add(5 * time.Second); w.value("c", "DB_HOST") != host; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("c waits for b")
		}
	}
}
