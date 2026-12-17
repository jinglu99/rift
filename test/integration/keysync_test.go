package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// keyHeldBy is the key r's riftd keeps for a provider, read from its key file; "" when it keeps none.
func keyHeldBy(r *riftd, id string) string {
	b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "provider-secrets.json"))
	if err != nil {
		return ""
	}
	var f struct {
		Keys map[string]struct {
			Key string `json:"key"`
		} `json:"keys"`
	}
	if json.Unmarshal(b, &f) != nil {
		return ""
	}
	return f.Keys[id].Key
}

// TestProviderKeysTravelOnTheirOwn: desk (A) types a key and box (B) and rack (C), computers of the same account, receive
// it by themselves. A device that was away gets it when it is back, a new key replaces the old one, clearing it removes
// it everywhere, and rift-server's files and logs and the riftds' logs never hold it (decision 0108).
func TestProviderKeysTravelOnTheirOwn(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base, serverData, serverLog := startRelayOnlyServerDir(t)
	logs := map[string]*lockedBuffer{}
	start := func(name string) *riftd {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		logs[name] = &lockedBuffer{}
		r.stderr = logs[name]
		r.start()
		return r
	}
	a, bd, c := start("desk"), start("box"), start("rack")
	for _, r := range []*riftd{a, bd, c} {
		login(t, r, base)
	}
	var aInfo, bInfo, cInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	bd.do("GET", "/v1/info", nil, &bInfo)
	c.do("GET", "/v1/info", nil, &cInfo)
	online := func(r *riftd, ids ...string) bool {
		var list []protocol.Device
		r.do("GET", "/v1/devices", nil, &list)
		for _, id := range ids {
			if d, ok := device(list, id); !ok || !d.Online {
				return false
			}
		}
		return true
	}
	eventually(t, "everyone sees everyone", func() bool {
		return online(bd, aInfo.DeviceID, cInfo.DeviceID) && online(c, aInfo.DeviceID) && online(a, bInfo.DeviceID, cInfo.DeviceID)
	})

	const first, second = "sk-first-one", "sk-second-one"
	up, seen := startFakeAnthropic(t, second, "claude-sonnet-fake")
	var view protocol.ProviderView
	if code := a.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "智谱",
		BaseURL: up, Models: []protocol.ModelInfo{{ID: "claude-sonnet-fake"}}, APIKey: first}, &view); code != 200 {
		t.Fatalf("create provider = %d", code)
	}
	id := view.Provider.ID
	eventually(t, "B and C hold the key A typed", func() bool { return keyHeldBy(bd, id) == first && keyHeldBy(c, id) == first })
	for _, r := range []*riftd{bd, c} {
		var v protocol.ProvidersView
		r.do("GET", "/v1/providers", nil, &v)
		if len(v.Providers) != 1 || !v.Providers[0].HasKey || v.Providers[0].Self.Mode != protocol.RouteVia || v.Providers[0].Self.Explicit {
			t.Fatalf("receiving the key changed how %s reaches the provider: %+v", r.extra[1], v)
		}
	}

	// C is away when A types a new key: B gets it at once, C when it is back.
	c.kill()
	var cur protocol.ProvidersView
	a.do("GET", "/v1/providers", nil, &cur)
	edit := protocol.SaveProviderRequest{Kind: cur.Providers[0].Provider.Kind, Name: cur.Providers[0].Provider.Name, BaseURL: up,
		Models: cur.Providers[0].Provider.Models, APIKey: second, Revision: cur.Providers[0].Provider.Revision}
	if code := a.do("PUT", "/v1/providers/"+id, edit, &view); code != 200 || view.Provider.KeyRevision != 2 {
		t.Fatalf("edit key = %d %+v", code, view.Provider)
	}
	eventually(t, "B holds the new key", func() bool { return keyHeldBy(bd, id) == second })
	if k := keyHeldBy(c, id); k != first {
		t.Fatalf("a stopped device's key file changed: %q", k)
	}
	c.start()
	eventually(t, "A sees C back", func() bool { return online(a, cInfo.DeviceID) })
	eventually(t, "C holds the new key once it is back", func() bool { return keyHeldBy(c, id) == second })

	// B chooses to reach the provider itself; with A gone its task still runs, on the key B received.
	if code := bd.do("PUT", "/v1/providers/"+id+"/route", protocol.ProviderDeviceRoute{DeviceID: bInfo.DeviceID, Mode: protocol.RouteDirect}, nil); code != 200 {
		t.Fatalf("B goes direct = %d", code)
	}
	a.kill()
	proj := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	ask := func(msgID string) string {
		var task protocol.Task
		if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
			Prompt: "[[apimessage]]", ClientMsgID: msgID, ProviderID: id, Model: "claude-sonnet-fake"}, &task); code/100 != 2 {
			t.Fatalf("create task = %d", code)
		}
		bd.wait(task.ID, protocol.TaskIdle)
		return lastText(bd.events(task.ID))
	}
	if got := ask("ks1"); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("B's model request with A gone = %q", got)
	}
	if got, _ := os.ReadFile(seen); strings.TrimSpace(string(got)) != second {
		t.Fatalf("keys the provider saw = %q, want the key B received", got)
	}

	// C clears the key: B loses it at its next read and keeps the route it chose; A loses it when it is back.
	bd.do("GET", "/v1/providers", nil, &cur)
	p := cur.Providers[0].Provider
	clear := protocol.SaveProviderRequest{Kind: p.Kind, Name: p.Name, BaseURL: p.BaseURL, Models: p.Models, ClearKey: true, Revision: p.Revision}
	if code := c.do("PUT", "/v1/providers/"+id, clear, &view); code != 200 || !view.Provider.KeyCleared {
		t.Fatalf("clear key = %d %+v", code, view.Provider)
	}
	eventually(t, "B and C no longer hold the key", func() bool { return keyHeldBy(bd, id) == "" && keyHeldBy(c, id) == "" })
	bd.do("GET", "/v1/providers", nil, &cur)
	if st := cur.Providers[0].Self; st.Mode != protocol.RouteDirect || !st.Explicit || st.Ready || st.Reason == "" {
		t.Fatalf("B after the clear = %+v", st)
	}
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "ks2", ProviderID: id, Model: "claude-sonnet-fake"}, nil); code/100 == 2 {
		t.Fatalf("a task started with the key cleared: %d", code)
	}
	a.start()
	eventually(t, "A no longer holds the key it typed", func() bool { return keyHeldBy(a, id) == "" })

	// The key only ever went from device to device.
	if where := holdsAny(serverData, first, second); where != "" {
		t.Fatalf("rift-server's files hold a key: %s", where)
	}
	for name, buf := range logs {
		if s := buf.String(); strings.Contains(s, first) || strings.Contains(s, second) {
			t.Fatalf("%s's log holds a key:\n%s", name, s)
		}
	}
	if s := serverLog.String(); strings.Contains(s, first) || strings.Contains(s, second) {
		t.Fatalf("rift-server's log holds a key:\n%s", s)
	}
}

// holdsAny lists the files under root whose content has any of the given texts.
func holdsAny(root string, texts ...string) string {
	var found []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, t := range texts {
			if bytes.Contains(b, []byte(t)) {
				found = append(found, path)
			}
		}
		return nil
	})
	return strings.Join(found, " ")
}
