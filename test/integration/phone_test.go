//go:build rifttest

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/mobilenode"
	"rift/internal/protocol"
	"rift/internal/tailnet"
	"rift/internal/tailnet/fake"
)

type answer struct {
	code int
	resp protocol.PermissionDecisionResponse
	err  error
}

func post(c *http.Client, url, authz string, body any) answer {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	resp, err := c.Do(req)
	if err != nil {
		return answer{err: err}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	a := answer{code: resp.StatusCode}
	a.err = json.Unmarshal(raw, &a.resp)
	return a
}

// A phone and the desktop itself answer the same permission request at once; exactly one wins and
// the other learns what was decided.
func TestPhoneAndDesktopApproveOnce(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })

	desk := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk"})
	desk.start()
	login(t, desk, base)
	var info protocol.Info
	desk.do("GET", "/v1/info", nil, &info)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	data := t.TempDir()
	phone, err := mobilenode.Start(ctx, mobilenode.Options{
		DataDir: data, Name: "phone", Platform: "android/arm64",
		NewNetwork: func(dir string) tailnet.Network { return fake.New(tn, dir) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { phone.Close() })
	if a := post(http.DefaultClient, phone.URL()+"/v1/login", "Local "+phone.Secret(),
		protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin, Password: adminPassword}); a.code != 200 {
		t.Fatalf("phone login = %d", a.code)
	}
	local := "Local " + phone.Secret()
	via := phone.URL() + "/v1/devices/" + info.DeviceID

	eventually(t, "phone sees desk online", func() bool {
		req, _ := http.NewRequest(http.MethodGet, phone.URL()+"/v1/devices", nil)
		req.Header.Set("Authorization", local)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var list []protocol.Device
		_ = json.NewDecoder(resp.Body).Decode(&list)
		d, ok := device(list, info.DeviceID)
		return ok && d.Online
	})

	workdir := filepath.Join(desk.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := desk.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := desk.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[bash go test ./...]]", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create task: %d", code)
	}
	desk.wait(task.ID, protocol.TaskWaiting)
	var evs []protocol.Event
	desk.do("GET", "/v1/tasks/"+task.ID+"/events", nil, &evs)
	rid := lastOf(evs, protocol.EventPermissionRequest).RequestID
	path := "/v1/tasks/" + task.ID + "/permissions/" + rid

	fromPhone := make(chan answer, 1)
	fromDesk := make(chan answer, 1)
	go func() {
		fromPhone <- post(http.DefaultClient, via+path, local, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow})
	}()
	go func() {
		fromDesk <- post(desk.client, "http://riftd"+path, "", protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny})
	}()
	p, d := <-fromPhone, <-fromDesk
	if p.err != nil || d.err != nil {
		t.Fatalf("phone %+v, desk %+v", p, d)
	}
	won, lost := p, d
	if d.code == http.StatusOK {
		won, lost = d, p
	}
	if won.code != http.StatusOK || lost.code != http.StatusConflict {
		t.Fatalf("phone answered %d, desk answered %d; want one 200 and one 409", p.code, d.code)
	}
	if lost.resp.Decision != won.resp.Decision {
		t.Fatalf("the late answer was told %q, but %q won", lost.resp.Decision, won.resp.Decision)
	}

	desk.wait(task.ID, protocol.TaskIdle)
	desk.do("GET", "/v1/tasks/"+task.ID+"/events", nil, &evs)
	n := 0
	for _, e := range evs {
		if e.Type == protocol.EventPermissionResolved && e.RequestID == rid {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d permission_resolved events for one request, want 1", n)
	}
}

// The phone opens a page of a computer on its own loopback, and hears of it in time to go on running (decision 0167).
func TestPhoneOpensAPage(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })
	desk := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk"})
	desk.start()
	login(t, desk, base)
	var info protocol.Info
	desk.do("GET", "/v1/info", nil, &info)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	phone, err := mobilenode.Start(ctx, mobilenode.Options{
		DataDir: t.TempDir(), Name: "phone", Platform: "android/arm64",
		NewNetwork: func(dir string) tailnet.Network { return fake.New(tn, dir) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { phone.Close() })
	said := make(chan string, 8)
	phone.WatchPorts(func(text string) { said <- text })
	if first := <-said; first != "" {
		t.Fatalf("open before anything was = %q", first)
	}
	local := "Local " + phone.Secret()
	if a := post(http.DefaultClient, phone.URL()+"/v1/login", local,
		protocol.LocalLoginRequest{ServerURL: base, Login: adminLogin, Password: adminPassword}); a.code != 200 {
		t.Fatalf("phone login = %d", a.code)
	}

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "hello") }))
	defer page.Close()
	port := page.Listener.Addr().(*net.TCPAddr).Port
	open := func(authz string) (int, protocol.PortMap) {
		raw, _ := json.Marshal(protocol.OpenPortRequest{DeviceID: info.DeviceID, Port: port})
		req, _ := http.NewRequest(http.MethodPost, phone.URL()+"/v1/port-maps", bytes.NewReader(raw))
		req.Header.Set("Authorization", authz)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, protocol.PortMap{}
		}
		defer resp.Body.Close()
		var pm protocol.PortMap
		_ = json.NewDecoder(resp.Body).Decode(&pm)
		return resp.StatusCode, pm
	}
	if code, _ := open("Local wrong"); code != http.StatusUnauthorized {
		t.Fatalf("another app opened a port: %d", code)
	}
	var pm protocol.PortMap
	eventually(t, "the phone opens desk's page", func() bool {
		var code int
		code, pm = open(local)
		return code == 200
	})
	if want, got := fmt.Sprintf("desk · %d", port), <-said; got != want {
		t.Fatalf("said %q, want %q", got, want)
	}
	resp, err := http.Get(fmt.Sprintf("http://localhost:%d/", pm.LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "hello" {
		t.Fatalf("page = %q", body)
	}
	phone.ClosePorts()
	if got := <-said; got != "" {
		t.Fatalf("after closing said %q", got)
	}
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", pm.LocalPort), time.Second); err == nil {
		c.Close()
		t.Fatal("the port is still open")
	}
}
