package integration

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// TestProviderTaskRelaysThroughTheHomeDevice: box's (B) Claude Code runs on box and sends its model requests through
// desk (A), which holds the key. B never gets it, and the process it starts for the task only ever sees a token for it
// (decisions 0107, 0200).
func TestProviderTaskRelaysThroughTheHomeDevice(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	a := prepareRiftd(t, b, []string{"--name", "desk", "--trust-refresh=200ms"})
	a.start()
	login(t, a, base)
	bd := prepareRiftd(t, b, []string{"--name", "box", "--trust-refresh=200ms"})
	bd.start()
	login(t, bd, base)
	var aInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	seesA := func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	}
	eventually(t, "B sees A online", seesA)

	up, seen := startFakeAnthropic(t, "sk-home-secret", "claude-sonnet-fake")
	var view protocol.ProviderView
	if code := a.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "智谱",
		BaseURL: up, Models: []protocol.ModelInfo{{ID: "claude-sonnet-fake"}}, APIKey: "sk-home-secret", Sharing: protocol.SharingRelay}, &view); code != 200 {
		t.Fatalf("create provider = %d", code)
	}
	id := view.Provider.ID

	proj := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	// A gateway key in A's own Claude Code settings must not replace the provider's key.
	if err := os.MkdirAll(filepath.Join(a.home(), ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.home(), ".claude", "settings.json"), []byte(`{"env":{"ANTHROPIC_API_KEY":"sk-user-gw"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := func(prompt, msgID string) (protocol.Task, string) {
		t.Helper()
		var task protocol.Task
		if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
			Prompt: prompt, ClientMsgID: msgID, ProviderID: id, Model: "claude-sonnet-fake"}, &task); code/100 != 2 {
			t.Fatalf("create task %q = %d", prompt, code)
		}
		if task.AgentDeviceID != "" || !strings.HasPrefix(task.Workdir, bd.home()) {
			t.Fatalf("task = %+v", task)
		}
		bd.wait(task.ID, protocol.TaskIdle)
		return task, lastText(bd.events(task.ID))
	}

	// B's Claude Code runs on B, in the project, pointed at a loopback entry with a token for the key.
	_, env := ask("[[env]]", "pv1")
	if !strings.Contains(env, "ANTHROPIC_BASE_URL=http://127.0.0.1:") || !relayToken.MatchString(env) {
		t.Fatalf("agent env on B = %q", env)
	}
	if strings.Contains(env, "sk-home-secret") || strings.Contains(env, "sk-user-gw") {
		t.Fatalf("a key reached B's Claude Code: %q", env)
	}
	if _, cwd := ask("[[pwd]]", "pv1b"); cwd != "cwd: "+proj && cwd != "cwd: "+realOf(proj) {
		t.Fatalf("Claude Code's cwd on B = %q, want %q", cwd, proj)
	}
	// A model request from B's Claude Code arrives at the provider carrying A's key, never B's token.
	if _, got := ask("[[apimessage]]", "pv2"); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("relayed model request on B = %q", got)
	}
	arrived, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(arrived)), "\n")
	if len(lines) != 1 || lines[0] != "sk-home-secret" {
		t.Fatalf("keys the provider saw = %q", lines)
	}
	if k := keyHeldBy(bd, id); k != "" {
		t.Fatalf("B was handed the key of a provider it only goes through A for: %q", k)
	}

	// With the forwarding device gone the task fails, and says what to do about it.
	a.kill()
	if _, got := ask("[[apimessage]]", "pv3"); !strings.Contains(got, "转发设备 desk 不在线") {
		t.Fatalf("model request without the forwarding device = %q", got)
	}

	// Deleting the provider on A takes the choice away from B.
	a.start()
	eventually(t, "B sees A online again", seesA)
	if code := a.do("DELETE", fmt.Sprintf("/v1/providers/%s?revision=%d", id, view.Provider.Revision), nil, nil); code/100 != 2 {
		t.Fatalf("delete provider = %d", code)
	}
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "pv4", ProviderID: id}, nil); code/100 == 2 {
		t.Fatalf("task with a deleted provider = %d", code)
	}
}

// A running task moves to another provider's model without a restart: its Claude Code keeps the one address and token it
// started with, and each provider sees its own key (decision 0137).
func TestTaskSwitchesProviderWhileItRuns(t *testing.T) {
	base := startRelayOnlyServer(t)
	r := prepareRiftd(t, buildRiftd(t, "rifttest"), []string{"--name", "desk", "--trust-refresh=200ms"})
	r.start()
	login(t, r, base)
	add := func(name, key, model string) (id, seen string) {
		t.Helper()
		up, seen := startFakeAnthropic(t, key, model)
		var view protocol.ProviderView
		if code := r.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: name, BaseURL: up,
			Models: []protocol.ModelInfo{{ID: model}}, APIKey: key}, &view); code != 200 {
			t.Fatalf("create provider %s = %d", name, code)
		}
		return view.Provider.ID, seen
	}
	glm, glmSeen := add("智谱", "sk-glm", "glm-5")
	ds, dsSeen := add("DeepSeek", "sk-ds", "deepseek-4")
	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}

	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[env]]", ClientMsgID: "sw1", ProviderID: glm, Model: "glm-5"}, &task); code/100 != 2 {
		t.Fatalf("create task = %d", code)
	}
	n := 1
	ask := func(prompt string) string {
		t.Helper()
		n++
		if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: prompt, ClientMsgID: fmt.Sprint("sw", n)}, nil); code != 202 {
			t.Fatalf("send %q = %d", prompt, code)
		}
		r.wait(task.ID, protocol.TaskIdle)
		return lastText(r.events(task.ID))
	}
	r.wait(task.ID, protocol.TaskIdle)
	env := lastText(r.events(task.ID))
	if !strings.Contains(env, "ANTHROPIC_BASE_URL=http://127.0.0.1:") || !relayToken.MatchString(env) || strings.Contains(env, "sk-") {
		t.Fatalf("agent env = %q", env)
	}
	if got := ask("[[apimessage]]"); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("on glm = %q", got)
	}

	if code := r.do("PUT", "/v1/tasks/"+task.ID+"/provider", protocol.SetTaskProviderRequest{ProviderID: ds, Model: "deepseek-4"}, &task); code != 200 || task.ProviderID != ds || task.Model != "deepseek-4" {
		t.Fatalf("switch = %d %+v", code, task)
	}
	if got := ask("[[apimessage]]"); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("on deepseek = %q", got)
	}
	if again := ask("[[env]]"); again != env {
		t.Fatalf("the agent was started again: %q, was %q", again, env)
	}
	for file, want := range map[string]string{glmSeen: "sk-glm", dsSeen: "sk-ds"} {
		if b, err := os.ReadFile(file); err != nil || strings.TrimSpace(string(b)) != want {
			t.Fatalf("keys seen = %q %v, want one %s", b, err, want)
		}
	}

	var e protocol.ErrorResponse
	if code := r.do("PUT", "/v1/tasks/"+task.ID+"/provider", protocol.SetTaskProviderRequest{ProviderID: glm, Model: "bad-model"}, &e); code/100 == 2 {
		t.Fatalf("a model the agent refuses = %d", code)
	}
	if got := ask("[[apimessage]]"); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("after a refused switch = %q", got)
	}
}

// realOf is path with its symlinks resolved (/var and /private/var on macOS).
func realOf(path string) string {
	real, _ := filepath.EvalSymlinks(path)
	return real
}

// relayToken is what stands in for the key in a relayed task's environment: 32 random bytes in hex.
var relayToken = regexp.MustCompile(`ANTHROPIC_API_KEY=[0-9a-f]{64} `)

// TestAddProjectOnAnotherDevice: box (B) browses desk's (A) folders through its device proxy and adds one as a project there.
func TestAddProjectOnAnotherDevice(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	a := prepareRiftd(t, b, []string{"--name", "desk"})
	a.start()
	login(t, a, base)
	bd := prepareRiftd(t, b, []string{"--name", "box"})
	bd.start()
	login(t, bd, base)
	var aInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	eventually(t, "B sees A online", func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	})
	proj := filepath.Join(a.home(), "site")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(proj)
	via := "/v1/devices/" + aInfo.DeviceID

	var list protocol.FolderList
	if code := bd.do("GET", via+"/v1/folders?path="+url.QueryEscape(a.home()), nil, &list); code != 200 || !slices.ContainsFunc(list.Dirs, func(f protocol.Folder) bool { return f.Path == real }) {
		t.Fatalf("A's folders through B = %d %+v", code, list)
	}
	if code := bd.do("POST", via+"/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add A's project through B = %d", code)
	}
	var dirs []string
	a.do("GET", "/v1/workdirs", nil, &dirs)
	if !slices.Contains(dirs, real) {
		t.Fatalf("A's workdirs = %v", dirs)
	}
	// Removing goes the same way, now that nothing runs in the project (decision 0111).
	if code := bd.do("DELETE", via+"/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("remove A's project through B = %d", code)
	}
	a.do("GET", "/v1/workdirs", nil, &dirs)
	if slices.Contains(dirs, real) {
		t.Fatalf("A's workdirs still hold the removed project: %v", dirs)
	}
}

// TestProvidersEditedFromAnotherDevice: box (B) renames desk's (A) provider, says how A reaches it, asks it for its
// models and tests it with the key A keeps. A request from B that carries a key is refused and changes nothing on A,
// an address typed since cannot be probed from B, and deleting from B takes the provider off A as well (decision 0110).
func TestProvidersEditedFromAnotherDevice(t *testing.T) {
	const key = "sk-kept-on-desk"
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	start := func(name string) *riftd {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		r.start()
		return r
	}
	a, bd := start("desk"), start("box")
	for _, r := range []*riftd{a, bd} {
		login(t, r, base)
	}
	var aInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	eventually(t, "B sees A online", func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	})
	up, _ := startFakeAnthropic(t, key, "claude-sonnet-fake")
	models := []protocol.ModelInfo{{ID: "claude-sonnet-fake"}}
	var view protocol.ProviderView
	if code := a.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "智谱", BaseURL: up, Models: models, APIKey: key,
		Sharing: protocol.SharingCustom}, &view); code != 200 {
		t.Fatalf("A adds a provider: %d", code)
	}
	id := view.Provider.ID
	viaB := "/v1/devices/" + aInfo.DeviceID
	// A's own view: what is saved, and the key it keeps.
	asSeen := func() protocol.ProviderView {
		t.Helper()
		var cur protocol.ProvidersView
		a.do("GET", "/v1/providers", nil, &cur)
		for _, p := range cur.Providers {
			if p.Provider.ID == id {
				return p
			}
		}
		t.Fatalf("A no longer lists %s: %+v", id, cur)
		return protocol.ProviderView{}
	}

	// B renames it; A shows the new name and goes on holding the same key.
	var saved protocol.ProviderView
	rename := protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "智谱新地址", BaseURL: up, Models: models, Revision: view.Provider.Revision}
	if code := bd.do("PUT", viaB+"/v1/providers/"+id, rename, &saved); code != 200 || saved.Provider.Name != "智谱新地址" {
		t.Fatalf("B renames A's provider = %d %+v", code, saved)
	}
	if p := asSeen(); p.Provider.Name != "智谱新地址" || !p.HasKey || keyHeldBy(a, id) != key {
		t.Fatalf("A after the rename from B = %+v key=%q", p, keyHeldBy(a, id))
	}

	// B chooses how A reaches it.
	route := protocol.ProviderDeviceRoute{DeviceID: aInfo.DeviceID, Mode: protocol.RouteDirect}
	if code := bd.do("PUT", viaB+"/v1/providers/"+id+"/route", route, &saved); code != 200 || !saved.Self.Explicit || saved.Self.Mode != protocol.RouteDirect {
		t.Fatalf("B sets A's route = %d %+v", code, saved)
	}

	// B asks it for its models and tests it, with the key A keeps.
	var list protocol.ProviderModelsResponse
	probe := protocol.ProbeProviderRequest{ProviderID: id, Kind: protocol.ProviderAnthropic, BaseURL: up}
	if code := bd.do("POST", viaB+"/v1/providers/models", probe, &list); code != 200 || len(list.Models) != 1 || list.Models[0].ID != "claude-sonnet-fake" {
		t.Fatalf("B lists the models of A's provider = %d %+v", code, list)
	}
	probe.Model = "claude-sonnet-fake"
	var res protocol.ProviderTestResult
	if code := bd.do("POST", viaB+"/v1/providers/test", probe, &res); code != 200 || !res.OK || res.LatencyMS <= 0 {
		t.Fatalf("B tests A's provider = %d %+v", code, res)
	}

	// A request from B that carries a key, or names nothing saved, or types another address, is refused and changes nothing.
	var e protocol.ErrorResponse
	withKey := rename
	withKey.Name, withKey.APIKey = "偷换", "sk-from-box"
	if code := bd.do("PUT", viaB+"/v1/providers/"+id, withKey, &e); code != 400 || e.Error != "密钥只能在设备上填写" {
		t.Fatalf("B saves a key on A = %d %+v", code, e)
	}
	if code := bd.do("POST", viaB+"/v1/providers/models", protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: up, Model: "m"}, &e); code != 400 ||
		!strings.Contains(e.Error, "密钥") {
		t.Fatalf("B probes nothing saved = %d %+v", code, e)
	}
	probe.BaseURL = up + "/elsewhere"
	if code := bd.do("POST", viaB+"/v1/providers/test", probe, &e); code != 400 || !strings.Contains(e.Error, "改了服务地址") {
		t.Fatalf("B tests another address with A's key = %d %+v", code, e)
	}
	if p := asSeen(); p.Provider.Name != "智谱新地址" || p.Provider.KeyRevision != view.Provider.KeyRevision || keyHeldBy(a, id) != key {
		t.Fatalf("a refused request changed something on A = %+v key=%q", p, keyHeldBy(a, id))
	}

	// Deleting from B takes it off A, key included.
	if code := bd.do("DELETE", viaB+"/v1/providers/"+id+"?revision="+strconv.FormatInt(asSeen().Provider.Revision, 10), nil, nil); code != 200 {
		t.Fatalf("B deletes A's provider = %d", code)
	}
	var cur protocol.ProvidersView
	a.do("GET", "/v1/providers", nil, &cur)
	if len(cur.Providers) != 0 || keyHeldBy(a, id) != "" {
		t.Fatalf("A still has the provider B deleted: %+v key=%q", cur, keyHeldBy(a, id))
	}
}

// TestProviderSetUpOnAnotherDevice: desk (A) sets up a provider on box (B) with a key typed on A. B lists its models and
// tests it before anything is saved and becomes its home; the provider is B's alone until A opens it up, which lets A go
// through B without ever getting the key back (decisions 0199, 0200).
func TestProviderSetUpOnAnotherDevice(t *testing.T) {
	const key = "sk-typed-on-desk"
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	start := func(name string) (*riftd, protocol.Info) {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		r.start()
		login(t, r, base)
		var info protocol.Info
		r.do("GET", "/v1/info", nil, &info)
		return r, info
	}
	a, aInfo := start("desk")
	bd, bInfo := start("box")
	sees := func(r *riftd, id string) func() bool {
		return func() bool {
			var list []protocol.Device
			r.do("GET", "/v1/devices", nil, &list)
			d, ok := device(list, id)
			return ok && d.Online
		}
	}
	eventually(t, "A sees B online", sees(a, bInfo.DeviceID))
	eventually(t, "B sees A online", sees(bd, aInfo.DeviceID))
	up, seen := startFakeAnthropic(t, key, "claude-sonnet-fake")
	onB := "/v1/devices/" + bInfo.DeviceID

	probe := protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: up, APIKey: key}
	var list protocol.ProviderModelsResponse
	if code := a.do("POST", onB+"/v1/providers/models", probe, &list); code != 200 || len(list.Models) != 1 {
		t.Fatalf("B lists models with the typed key = %d %+v", code, list)
	}
	probe.Model = "claude-sonnet-fake"
	var res protocol.ProviderTestResult
	if code := a.do("POST", onB+"/v1/providers/test", probe, &res); code != 200 || !res.OK {
		t.Fatalf("B tests with the typed key = %d %+v", code, res)
	}
	if got, err := os.ReadFile(seen); err != nil || !strings.Contains(string(got), key) {
		t.Fatalf("keys the provider saw = %q %v", got, err)
	}

	var made protocol.ProviderView
	if code := a.do("POST", onB+"/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "box-gateway", BaseURL: up,
		Models: []protocol.ModelInfo{{ID: "claude-sonnet-fake"}}, APIKey: key}, &made); code != 200 || made.Provider.HomeDeviceID != bInfo.DeviceID {
		t.Fatalf("A adds a provider on B = %d %+v", code, made)
	}
	id := made.Provider.ID
	if keyHeldBy(bd, id) != key {
		t.Fatal("B does not hold the key it was sent")
	}
	var mine protocol.ProvidersView
	a.do("GET", "/v1/providers", nil, &mine)
	if len(mine.Providers) != 1 || mine.Providers[0].Provider.Sharing != protocol.SharingPrivate || mine.Providers[0].Self.Mode != protocol.RouteOff || mine.Providers[0].Self.Ready {
		t.Fatalf("B's private provider as A sees it = %+v", mine)
	}
	open := protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "box-gateway", BaseURL: up, Models: made.Provider.Models,
		Sharing: protocol.SharingShared, Revision: made.Provider.Revision}
	var e protocol.ErrorResponse
	if code := a.do("PUT", "/v1/providers/"+id, open, &e); code != 400 || !strings.Contains(e.Error, "不能选「共享」") {
		t.Fatalf("sharing B's own address = %d %+v", code, e)
	}
	open.Sharing = protocol.SharingRelay
	if code := a.do("PUT", "/v1/providers/"+id, open, &e); code != 200 {
		t.Fatalf("A opens B's provider up = %d %+v", code, e)
	}
	a.do("GET", "/v1/providers", nil, &mine)
	if len(mine.Providers) != 1 || mine.Providers[0].Self.Mode != protocol.RouteVia || mine.Providers[0].Self.ViaDeviceID != bInfo.DeviceID || !mine.Providers[0].Self.Ready {
		t.Fatalf("the provider as A sees it = %+v", mine)
	}
	saved := protocol.ProbeProviderRequest{ProviderID: id, Kind: protocol.ProviderAnthropic, BaseURL: up, Model: "claude-sonnet-fake"}
	if code := a.do("POST", onB+"/v1/providers/test", saved, &res); code != 200 || !res.OK {
		t.Fatalf("A tests it on B = %d %+v", code, res)
	}

	proj := filepath.Join(a.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := a.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := a.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[apimessage]]", ClientMsgID: "rs1", ProviderID: id, Model: "claude-sonnet-fake"}, &task); code/100 != 2 {
		t.Fatalf("create task on A = %d", code)
	}
	a.wait(task.ID, protocol.TaskIdle)
	if got := lastText(a.events(task.ID)); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("A's model request through B = %q", got)
	}
	if k := keyHeldBy(a, id); k != "" {
		t.Fatalf("the key came back to A: %q", k)
	}

	bd.kill()
	eventually(t, "A sees B gone", func() bool { return !sees(a, bInfo.DeviceID)() })
	if code := a.do("POST", onB+"/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "x", BaseURL: up,
		Models: []protocol.ModelInfo{{ID: "m"}}, APIKey: key}, &e); code != 502 || e.Error != "这台设备现在离线" {
		t.Fatalf("adding on an offline device = %d %+v", code, e)
	}
	a.do("GET", "/v1/providers", nil, &mine)
	if len(mine.Providers) != 1 {
		t.Fatalf("a failed add left something behind: %+v", mine)
	}
}

// TestResponsesRequestsGoThrough: a provider marked for OpenAI's Responses API answers a streamed request on its home, desk
// (A), and through it from box (B), both times with the key A holds. One not marked, as every provider from before, takes
// none (decision 0212). No agent here speaks it yet, so the fake Claude Code stands in for Codex.
func TestResponsesRequestsGoThrough(t *testing.T) {
	const key = "sk-responses"
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	start := func(name string) (*riftd, protocol.Info) {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		r.start()
		login(t, r, base)
		var info protocol.Info
		r.do("GET", "/v1/info", nil, &info)
		return r, info
	}
	a, aInfo := start("desk")
	bd, _ := start("box")
	eventually(t, "B sees A online", func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	})
	up, seen := startFakeAnthropic(t, key, "gpt-fake")
	add := func(name string, protocols ...protocol.ModelProtocol) string {
		t.Helper()
		var view protocol.ProviderView
		if code := a.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: name, BaseURL: up,
			Models: []protocol.ModelInfo{{ID: "gpt-fake"}}, APIKey: key, Sharing: protocol.SharingRelay, Protocols: protocols}, &view); code != 200 {
			t.Fatalf("create %s = %d", name, code)
		}
		return view.Provider.ID
	}
	both, plain := add("都支持", protocol.ProtocolAnthropic, protocol.ProtocolResponses), add("只有 Messages")
	n := 0
	create := func(r *riftd, provider string, task any) int {
		n++
		return r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: filepath.Join(r.home(), "proj"), Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: "[[apiresponses]]", ClientMsgID: fmt.Sprint("rp", n), ProviderID: provider, Model: "gpt-fake"}, task)
	}
	ask := func(r *riftd, provider string) string {
		t.Helper()
		var task protocol.Task
		if code := create(r, provider, &task); code/100 != 2 {
			t.Fatalf("create task = %d", code)
		}
		r.wait(task.ID, protocol.TaskIdle)
		return lastText(r.events(task.ID))
	}
	for name, r := range map[string]*riftd{"desk": a, "box": bd} {
		proj := filepath.Join(r.home(), "proj")
		if err := os.Mkdir(proj, 0o700); err != nil {
			t.Fatal(err)
		}
		if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
			t.Fatalf("add workdir: %d", code)
		}
		if got := ask(r, both); !strings.Contains(got, "模型请求：200") || !strings.Contains(got, "response.output_text.delta") || !strings.Contains(got, "response.completed") {
			t.Fatalf("a Responses request on %s = %q", name, got)
		}
		if got := ask(r, plain); !strings.Contains(got, "模型请求：400") || !strings.Contains(got, "没有标明支持 OpenAI Responses") {
			t.Fatalf("one to a provider not marked for it, on %s = %q", name, got)
		}
	}
	if got, err := os.ReadFile(seen); err != nil || strings.TrimSpace(string(got)) != key+"\n"+key {
		t.Fatalf("keys the provider saw = %q %v, want A's twice", got, err)
	}

	// A test asks the protocol it names.
	probe := protocol.ProbeProviderRequest{ProviderID: both, Kind: protocol.ProviderAnthropic, BaseURL: up, Model: "gpt-fake", Protocol: protocol.ProtocolResponses}
	var res protocol.ProviderTestResult
	if code := a.do("POST", "/v1/providers/test", probe, &res); code != 200 || !res.OK {
		t.Fatalf("test over Responses = %d %+v", code, res)
	}

	// Claude Code cannot use a provider without Messages.
	var e protocol.ErrorResponse
	if code := create(a, add("只有 Responses", protocol.ProtocolResponses), &e); code/100 == 2 || !strings.Contains(e.Error, "不支持 Claude Code") {
		t.Fatalf("a Claude Code task on it = %d %+v", code, e)
	}
}
