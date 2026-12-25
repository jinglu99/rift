package integration

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

// TestProxyForAnAgentsOwnAccount: the owner at desk (A) gives box (B) a proxy for Claude Code's own account. A task on B
// reaches its models through it, with neither the proxy nor its password in Claude Code's hands, other addresses go as
// the environment says, and the way ends when the setting goes back (decision 0202).
func TestProxyForAnAgentsOwnAccount(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.Host+" "+r.Header.Get("Proxy-Authorization"))
	}))
	defer upstream.Close()
	asked := func() string {
		mu.Lock()
		defer mu.Unlock()
		got := strings.Join(seen, "|")
		seen = nil
		return got
	}
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	start := func(name string) *riftd {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		r.start()
		login(t, r, base)
		return r
	}
	a, bd := start("desk"), start("box")
	var info protocol.Info
	bd.do("GET", "/v1/info", nil, &info)
	viaA := "/v1/devices/" + info.DeviceID
	eventually(t, "A sees B online", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, info.DeviceID)
		return ok && d.Online
	})
	// Claude Code prefers what the user's settings.json says to its environment; the user's choice in Rift goes first.
	if err := os.MkdirAll(filepath.Join(bd.home(), ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bd.home(), ".claude", "settings.json"), []byte(`{"env":{"HTTPS_PROXY":"http://127.0.0.1:1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	set := func(p protocol.ProxySetting) protocol.DeviceSettings {
		t.Helper()
		var got protocol.DeviceSettings
		if c := a.do("PUT", viaA+"/v1/device-settings", protocol.DeviceSettings{Proxies: map[string]protocol.ProxySetting{"agent:claude-code": p}}, &got); c != 200 {
			t.Fatalf("set = %d", c)
		}
		return got
	}
	got := set(protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: strings.Replace(upstream.URL, "http://", "http://me:s3cret@", 1)})
	if p := got.Proxies["agent:claude-code"]; !p.HasPassword || strings.Contains(p.URL, "s3cret") {
		t.Fatalf("read back %+v", p)
	}

	proj := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil)
	run := func(id, prompt string) string {
		t.Helper()
		var task protocol.Task
		if c := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
			Prompt: prompt, ClientMsgID: id}, &task); c/100 != 2 {
			t.Fatalf("create = %d", c)
		}
		bd.wait(task.ID, protocol.TaskIdle)
		text := ""
		for _, ev := range bd.events(task.ID) {
			text += ev.Text
		}
		return text
	}
	if out := run("p1", "[[connect api.anthropic.com:443]]"); !strings.Contains(out, "隧道：200") {
		t.Fatalf("models: %s", out)
	}
	if got := asked(); got != "api.anthropic.com:443 Basic bWU6czNjcmV0" {
		t.Fatalf("the proxy was asked %q", got)
	}
	// Not one of Claude Code's own addresses: by the settings.json, whose proxy is dead.
	if out := run("p2", "[[connect git.example:443]]"); !strings.Contains(out, "隧道：502") || asked() != "" {
		t.Fatalf("another address: %s", out)
	}
	// Signing in goes the same way, also past the settings.json.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws://riftd/v1/agents/claude-code/login?cols=100&rows=30", &websocket.DialOptions{HTTPClient: bd.client})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	out := ""
	for !strings.Contains(out, "Paste code here") {
		typ, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("login: %v; got %q", err, out)
		}
		if typ == websocket.MessageBinary {
			out += string(data)
		}
	}
	if got := asked(); !strings.Contains(out, "隧道：200") || got != "platform.claude.com:443 Basic bWU6czNjcmV0" {
		t.Fatalf("login printed %q, the proxy was asked %q", out, got)
	}
	c.CloseNow()
	var tried protocol.ProxyTestResult
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	dead.Close()
	if c := a.do("POST", viaA+"/v1/proxy-test", protocol.ProxyTestRequest{Source: "agent:claude-code",
		Proxy: protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: "http://" + dead.Addr().String()}}, &tried); c != 200 || tried.OK || tried.Message == "" {
		t.Fatalf("test from A = %d %+v", c, tried)
	}
	if got := set(protocol.ProxySetting{Mode: protocol.ProxyFollow}); len(got.Proxies) != 0 {
		t.Fatalf("back to the environment: %+v", got.Proxies)
	}
	if out := run("p3", "[[connect api.anthropic.com:443]]"); !strings.Contains(out, "连不上代理") || asked() != "" {
		t.Fatalf("after going back: %s", out)
	}
	for _, f := range []string{"rift.db", "riftd.log"} {
		if raw, err := os.ReadFile(filepath.Join(bd.home(), ".rift", f)); err == nil && strings.Contains(string(raw), "s3cret") {
			t.Errorf("%s holds the proxy's password", f)
		}
	}
}
