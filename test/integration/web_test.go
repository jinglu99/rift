package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

// browser is a web app session: a cookie jar plus the headers a same-origin page sends.
type browser struct {
	t    *testing.T
	base string
	c    *http.Client
}

func newBrowser(t *testing.T, base string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, base: base, c: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

func (b *browser) do(method, path string, body, out any) int {
	b.t.Helper()
	var rd io.Reader
	if body != nil {
		buf, _ := json.Marshal(body)
		rd = bytes.NewReader(buf)
	}
	req, _ := http.NewRequest(method, b.base+"/web/api"+path, rd)
	if method != http.MethodGet {
		req.Header.Set("Origin", b.base)
		req.Header.Set("X-Rift-Web", "1")
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode < 300 {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			b.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func (b *browser) login(login, password string) {
	b.t.Helper()
	var st protocol.LocalAccount
	if code := b.do("POST", "/v1/login", protocol.LocalLoginRequest{Login: login, Password: password}, &st); code != 200 || !st.LoggedIn {
		b.t.Fatalf("web login %s = %d %+v", login, code, st)
	}
}

func (b *browser) events(path string) (*bufio.Reader, context.CancelFunc) {
	b.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", b.base+"/web/api"+path, nil)
	c := &http.Client{Jar: b.c.Jar}
	resp, err := c.Do(req)
	if err != nil || resp.StatusCode != 200 {
		cancel()
		b.t.Fatalf("events %s: %v %v", path, err, resp)
	}
	return bufio.NewReader(resp.Body), func() { cancel(); resp.Body.Close() }
}

func (b *browser) online(id string) bool {
	var list []protocol.Device
	b.do("GET", "/v1/devices", nil, &list)
	d, ok := device(list, id)
	return ok && d.Online
}

func TestWebGateway(t *testing.T) {
	base := startRelayOnlyServer(t)
	bin := buildRiftd(t, "rifttest")
	box := prepareRiftd(t, bin, []string{"--name", "box", "--trust-refresh=10m"})
	box.start()
	login(t, box, base)
	var boxInfo protocol.Info
	box.do("GET", "/v1/info", nil, &boxInfo)
	proj := filepath.Join(box.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := box.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir = %d", code)
	}

	web := newBrowser(t, base)
	if code := web.do("GET", "/v1/devices", nil, nil); code != 401 {
		t.Fatalf("devices before login = %d", code)
	}
	web.login(adminLogin, adminPassword)
	// The page asks once right after login, then only every 15 seconds; that first answer must already be complete.
	if !web.online(boxInfo.DeviceID) {
		t.Fatal("box is not online in the first device list after login")
	}
	var mine []protocol.AccountDevice
	web.do("GET", "/v1/account/server/devices", nil, &mine)
	if len(mine) != 1 {
		t.Fatalf("my devices = %+v, the browser must not be one (decision 0076)", mine)
	}

	via := "/v1/devices/" + boxInfo.DeviceID
	var projects []protocol.Project
	if code := web.do("GET", via+"/v1/projects", nil, &projects); code != 200 || len(projects) != 1 {
		t.Fatalf("projects via web = %d %+v", code, projects)
	}

	stream, stop := web.events(via + "/v1/events")
	defer stop()
	var task protocol.Task
	if code := web.do("POST", via+"/v1/tasks", protocol.CreateTaskRequest{
		Workdir: proj, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[bash go test ./...]]", ClientMsgID: "w1",
	}, &task); code != 200 {
		t.Fatalf("create task via web = %d", code)
	}
	box.wait(task.ID, protocol.TaskWaiting)
	var evs []protocol.Event
	web.do("GET", via+"/v1/tasks/"+task.ID+"/events", nil, &evs)
	rid := lastOf(evs, protocol.EventPermissionRequest).RequestID
	if code := web.do("POST", via+"/v1/tasks/"+task.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("approve via web = %d", code)
	}
	waitLine(t, stream, `"type":"permission_resolved"`)
	box.wait(task.ID, protocol.TaskIdle)

	t.Run("terminal over the gateway", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		u := "ws" + strings.TrimPrefix(base, "http") + "/web/api" + via + "/v1/tasks/" + task.ID + "/terminal?cols=80&rows=24"
		hc := &http.Client{Jar: web.c.Jar}
		if _, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPClient: hc}); err == nil {
			t.Fatal("terminal without Origin was accepted")
		}
		c, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{
			HTTPClient: hc,
			HTTPHeader: http.Header{"Origin": {base}},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		if err := c.Write(ctx, websocket.MessageBinary, []byte("echo N=$((40+2))\n")); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		for !strings.Contains(out.String(), "N=42") {
			typ, data, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("read: %v; got %q", err, out.String())
			}
			if typ == websocket.MessageBinary {
				out.Write(data)
			}
		}
	})

	t.Run("a shared user reaches only the shared folder, until revoked", func(t *testing.T) {
		var inv protocol.InviteResponse
		if code := web.do("POST", "/v1/account/server/admin/invites", protocol.CreateInviteRequest{DisplayName: "Amy"}, &inv); code != 200 {
			t.Fatalf("invite via web = %d", code)
		}
		if code := newBrowser(t, base).do("POST", "/v1/login", protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "amy", Password: "amy's password"}, nil); code != 400 {
			t.Fatalf("invite link on the web = %d, want 400", code)
		}
		laptop := prepareRiftd(t, bin, []string{"--name", "laptop"})
		laptop.start()
		if code := laptop.do("POST", "/v1/login", protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "amy", Password: "amy's password"}, nil); code != 200 {
			t.Fatalf("amy registers = %d", code)
		}
		var users []protocol.UserSummary
		web.do("GET", "/v1/account/server/users", nil, &users)
		j := slices.IndexFunc(users, func(u protocol.UserSummary) bool { return u.Login == "amy" })
		shareDir := filepath.Join(box.home(), "Rift", "amy")
		if err := os.MkdirAll(shareDir, 0o700); err != nil {
			t.Fatal(err)
		}
		shares := "/v1/account/server/devices/" + boxInfo.DeviceID + "/shares"
		if code := web.do("PUT", shares, protocol.PutShareRequest{UserID: users[j].UserID}, nil); code != 200 {
			t.Fatalf("share via web = %d", code)
		}

		amy := newBrowser(t, base)
		amy.login("amy", "amy's password")
		eventually(t, "amy sees box on the web", func() bool { return amy.online(boxInfo.DeviceID) })
		create := func(dir, id string) (int, protocol.Task) {
			var tk protocol.Task
			code := amy.do("POST", via+"/v1/tasks", protocol.CreateTaskRequest{
				Workdir: dir, Agent: protocol.AgentClaudeCode,
				PermissionMode: protocol.PermissionAsk, Prompt: "[[slow]]", ClientMsgID: id,
			}, &tk)
			return code, tk
		}
		if code, _ := create(proj, "a0"); code != 400 && code != 403 {
			t.Fatalf("amy outside her share = %d, want a refusal", code)
		}
		if code := amy.do("GET", via+"/v1/tasks/"+task.ID+"/events", nil, nil); code != 404 && code != 403 {
			t.Fatalf("amy reads the owner's task = %d", code)
		}
		code, amys := create(shareDir, "a1")
		if code != 200 {
			t.Fatalf("amy in her share = %d", code)
		}
		if code := web.do("DELETE", shares+"?user_id="+users[j].UserID, nil, nil); code != 200 {
			t.Fatalf("revoke = %d", code)
		}
		box.wait(amys.ID, protocol.TaskInterrupted)
		eventually(t, "amy loses the box after revoke", func() bool {
			return amy.do("GET", via+"/v1/tasks/"+amys.ID+"/events", nil, nil) != 200
		})
	})

	if code := web.do("POST", "/v1/logout", nil, nil); code != 200 {
		t.Fatalf("logout = %d", code)
	}
	if code := web.do("GET", via+"/v1/projects", nil, nil); code != 401 {
		t.Fatalf("after logout = %d, want 401", code)
	}
}

// TestWebReadsWhatTheServerKeepsAboutProviders: with every device of the account away, the web can still show what
// rift-server keeps about the providers, which is names, addresses and models and never a key; nothing can be changed
// there until a device is back (decision 0110).
func TestWebReadsWhatTheServerKeepsAboutProviders(t *testing.T) {
	base := startRelayOnlyServer(t)
	box := prepareRiftd(t, buildRiftd(t, "rifttest"), []string{"--name", "box"})
	box.start()
	login(t, box, base)
	const key = "sk-stays-on-box"
	var view protocol.ProviderView
	if code := box.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://a.example.com",
		Models: []protocol.ModelInfo{{ID: "m1"}}, APIKey: key}, &view); code != 200 {
		t.Fatalf("box adds a provider: %d", code)
	}
	box.kill()

	web := newBrowser(t, base)
	web.login(adminLogin, adminPassword)
	var kept protocol.ProvidersResponse
	if code := web.do("GET", "/v1/account/server/providers", nil, &kept); code != 200 || len(kept.Providers) != 1 ||
		kept.Providers[0].ID != view.Provider.ID || kept.Providers[0].Name != "网关" || len(kept.Providers[0].Models) != 1 {
		t.Fatalf("what the web reads from the server = %d %+v", code, kept)
	}
	shown, _ := json.Marshal(kept)
	if strings.Contains(string(shown), key) {
		t.Fatalf("the server's answer names the key: %s", shown)
	}
	// Only that read goes straight to the server; a change waits for a device to do it.
	for _, c := range []struct{ method, path string }{
		{"PUT", "/v1/account/server/providers/" + view.Provider.ID},
		{"DELETE", "/v1/account/server/providers/" + view.Provider.ID + "?revision=1"},
		{"POST", "/v1/account/server/providers"},
	} {
		if code := web.do(c.method, c.path, protocol.ProviderConfig{ID: view.Provider.ID, Kind: protocol.ProviderAnthropic, Name: "偷换"}, nil); code != 404 {
			t.Fatalf("web %s %s = %d, want 404", c.method, c.path, code)
		}
	}
}
