package integration

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"rift/internal/protocol"
)

// envHeldBy is the value r's riftd keeps for the variable called name, read from its file; "" when it keeps none.
func envHeldBy(r *riftd, name string) string {
	b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "env-vars.json"))
	if err != nil {
		return ""
	}
	var f struct {
		Vars map[string]struct{ Name, Value string } `json:"vars"`
	}
	if json.Unmarshal(b, &f) != nil {
		return ""
	}
	for _, v := range f.Vars {
		if v.Name == name {
			return v.Value
		}
	}
	return ""
}

// envAccount is three computers of one account that see each other, and what their server keeps and logs.
type envAccount struct {
	t          *testing.T
	desk       *riftd
	box        *riftd
	rack       *riftd
	id         map[*riftd]string
	serverData string
	serverLog  *lockedBuffer
	logs       []*lockedBuffer
}

func newEnvAccount(t *testing.T) *envAccount {
	b := buildRiftd(t, "rifttest")
	base, data, log := startRelayOnlyServerDir(t)
	a := &envAccount{t: t, id: map[*riftd]string{}, serverData: data, serverLog: log}
	start := func(name string) *riftd {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		buf := &lockedBuffer{}
		a.logs = append(a.logs, buf)
		r.stderr = buf
		r.start()
		login(t, r, base)
		var info protocol.Info
		r.do("GET", "/v1/info", nil, &info)
		a.id[r] = info.DeviceID
		return r
	}
	a.desk, a.box, a.rack = start("desk"), start("box"), start("rack")
	for _, r := range []*riftd{a.desk, a.box, a.rack} {
		for _, o := range []*riftd{a.desk, a.box, a.rack} {
			if r != o {
				a.sees(r, o)
			}
		}
	}
	return a
}

func (a *envAccount) sees(r, o *riftd) {
	a.t.Helper()
	eventually(a.t, "a device sees another", func() bool {
		var list []protocol.Device
		r.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, a.id[o])
		return ok && d.Online
	})
}

func (a *envAccount) list(r *riftd) []protocol.EnvVarView {
	a.t.Helper()
	var l protocol.EnvVarsView
	if code := r.do("GET", "/v1/env-vars", nil, &l); code != 200 {
		a.t.Fatalf("list = %d", code)
	}
	return l.Vars
}

func (a *envAccount) pick(on *riftd, devices ...*riftd) {
	a.t.Helper()
	v := a.list(on)[0].Var
	req := protocol.SaveEnvVarRequest{Name: v.Name, Note: v.Note, Revision: v.Revision}
	for _, d := range devices {
		req.DeviceIDs = append(req.DeviceIDs, a.id[d])
	}
	if code, body := on.doRaw("PUT", "/v1/env-vars/"+v.ID, req, nil); code != 200 {
		a.t.Fatalf("pick devices = %d %s", code, body)
	}
}

// TestEnvVarsFollowTheirDevices: a value is on the devices the user picked and on no others, whatever order they come and
// go in, and never in rift-server's files or anyone's log (decision 0160).
func TestEnvVarsFollowTheirDevices(t *testing.T) {
	a := newEnvAccount(t)
	const first, second = "acme-first-value", "acme-second-value"
	var made protocol.EnvVarView
	if code, body := a.desk.doRaw("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "ACME_APP_KEY", Note: "查数用", Value: first}, &made); code != 200 || strings.Contains(body, first) {
		t.Fatalf("create = %d %s", code, body)
	}
	if !slices.Equal(made.Var.DeviceIDs, []string{a.id[a.desk]}) {
		t.Fatalf("a new variable starts on %v", made.Var.DeviceIDs)
	}
	time.Sleep(time.Second)
	if envHeldBy(a.box, "ACME_APP_KEY") != "" || envHeldBy(a.rack, "ACME_APP_KEY") != "" {
		t.Fatal("the value left the only device picked")
	}
	if vs := a.list(a.box); len(vs) != 1 || vs[0].HasValue {
		t.Fatalf("box sees %+v", vs)
	}

	a.pick(a.desk, a.desk, a.box)
	eventually(t, "box holds the value", func() bool { return envHeldBy(a.box, "ACME_APP_KEY") == first })
	eventually(t, "desk shows box as ready", func() bool {
		ds := a.list(a.desk)[0].Devices
		return len(ds) == 2 && ds[0].State == protocol.EnvVarReady && ds[1].State == protocol.EnvVarReady
	})

	// rack is picked and dropped again while it is off: it never gets the value.
	a.rack.kill()
	a.pick(a.desk, a.desk, a.box, a.rack)
	a.pick(a.desk, a.desk, a.box)
	a.rack.start()
	a.sees(a.desk, a.rack)
	time.Sleep(time.Second)
	if envHeldBy(a.rack, "ACME_APP_KEY") != "" {
		t.Fatal("rack received a value it is no longer picked for")
	}

	// box types a new value; desk receives it, then takes itself off once box has everything.
	v := a.list(a.box)[0].Var
	if code, body := a.box.doRaw("PUT", "/v1/env-vars/"+v.ID, protocol.SaveEnvVarRequest{Name: v.Name, Note: v.Note, Value: second, DeviceIDs: v.DeviceIDs, Revision: v.Revision}, nil); code != 200 {
		t.Fatalf("box edits = %d %s", code, body)
	}
	eventually(t, "desk holds the new value", func() bool { return envHeldBy(a.desk, "ACME_APP_KEY") == second })
	a.pick(a.desk, a.box)
	eventually(t, "desk dropped it", func() bool { return envHeldBy(a.desk, "ACME_APP_KEY") == "" })
	if envHeldBy(a.box, "ACME_APP_KEY") != second {
		t.Fatal("box lost the last copy")
	}

	// Logging out drops it.
	if code := a.box.do("POST", "/v1/logout", nil, nil); code/100 != 2 {
		t.Fatalf("logout = %d", code)
	}
	eventually(t, "box dropped it on logout", func() bool { return envHeldBy(a.box, "ACME_APP_KEY") == "" })

	if where := holdsAny(a.serverData, first, second); where != "" {
		t.Errorf("rift-server's files hold a value: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if s := l.String(); strings.Contains(s, first) || strings.Contains(s, second) {
			t.Errorf("a log holds a value:\n%s", s)
		}
	}
}

// TestServerCannotSendAValueElsewhere: a server that adds a device to a variable's list gets nothing sent there.
func TestServerCannotSendAValueElsewhere(t *testing.T) {
	a := newEnvAccount(t)
	if code := a.desk.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "TOKEN", Value: "stay-on-desk"}, nil); code != 200 {
		t.Fatalf("create = %d", code)
	}
	files, _ := filepath.Glob(filepath.Join(a.serverData, "*.db"))
	if len(files) != 1 {
		t.Fatalf("server databases = %v", files)
	}
	db, err := sql.Open("sqlite", "file:"+files[0]+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ids, _ := json.Marshal([]string{a.id[a.desk], a.id[a.rack]})
	for _, bump := range []int{0, 1} {
		res, err := db.Exec(`UPDATE account_env_vars SET device_ids_json = ?, revision = revision + ?`, string(ids), bump)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("changed %d rows", n)
		}
		time.Sleep(1500 * time.Millisecond)
		if got := envHeldBy(a.rack, "TOKEN"); got != "" {
			t.Fatalf("rack holds %q on the server's word (revision +%d)", got, bump)
		}
		// Rack turning the value down is no comfort: a machine the server made up would not. Every try that does not end in
		// rack's file ends in desk's log.
		if l := a.logs[0].String(); strings.Contains(l, "did not reach "+a.id[a.rack]) {
			t.Fatalf("desk sent rack the value on the server's word (revision +%d):\n%s", bump, l)
		}
	}
	if envHeldBy(a.desk, "TOKEN") != "stay-on-desk" {
		t.Error("desk lost its value")
	}
}
