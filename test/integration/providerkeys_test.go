package integration

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// everything a command can learn of the variables around it: its own, and those and the arguments of the agent that
// started it. Encoded, so that a key hidden only by its looks would still be found.
const everything = "(env; ps eww -o command= -p $PPID) | base64 | tr -d '\\n'"

// TestAgentsCommandsNeverSeeAProvidersKey: whatever way a provider is set up and reached, a command the agent runs finds
// a token where the key would be, while the provider still gets the key (decisions 0137, 0220).
func TestAgentsCommandsNeverSeeAProvidersKey(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	if out, err := exec.Command("go", "build", "-o", filepath.Join(b.fakes, "agy"), "rift/test/fake-agents/fakeagy").CombinedOutput(); err != nil {
		t.Fatalf("build fakeagy: %v\n%s", err, out)
	}
	base := startRelayOnlyServer(t)
	start := func(name string) (r *riftd, proj string) {
		r = prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		r.start()
		return r, r.addProject()
	}
	desk, deskProj := start("desk")
	box, boxProj := start("box")
	alone, aloneProj := start("alone") // never signs in
	login(t, desk, base)
	login(t, box, base)

	// check runs a task on r with the provider and looks at what its commands and its model requests show.
	check := func(t *testing.T, r *riftd, proj, provider, model, key, seen, ask string) {
		t.Helper()
		n := 0
		run := func(prompt string) []protocol.Event {
			t.Helper()
			n++
			var task protocol.Task
			if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll,
				Prompt: prompt, ClientMsgID: fmt.Sprint(provider, n, time.Now().UnixNano()), ProviderID: provider, Model: model}, &task); code/100 != 2 {
				t.Fatalf("create task = %d", code)
			}
			r.wait(task.ID, protocol.TaskIdle)
			return r.events(task.ID)
		}
		out := lastOf(run("[[run "+everything+"]]"), protocol.EventToolResult).Text
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out))
		if err != nil {
			t.Fatalf("the command's output: %v: %q", err, out)
		}
		env := string(raw)
		// Both the command's own variables and the agent's have to be there, or the search below proves nothing.
		if strings.Count(env, "RIFT_PROVIDER_API_KEY=") < 2 || !strings.Contains(env, "--settings") {
			t.Fatalf("not everything was listed:\n%s", env)
		}
		if strings.Contains(env, key) {
			t.Fatalf("a command of the agent sees the provider's key:\n%s", env)
		}
		before, _ := os.ReadFile(seen)
		if got := lastText(run(ask)); !strings.Contains(got, "模型请求：200") {
			t.Fatalf("model request = %q", got)
		}
		after, _ := os.ReadFile(seen)
		if got := strings.TrimSpace(strings.TrimPrefix(string(after), string(before))); got != key {
			t.Fatalf("the provider got %q, want its key", got)
		}
	}

	const messages, responses = "[[apimessage]]", "[[apiresponses]]"
	for i, c := range []struct {
		name    string
		on      *riftd
		proj    string
		save    protocol.SaveProviderRequest
		flags   []string
		ask     string
		another bool
	}{
		{name: "both headers", on: desk, proj: deskProj, ask: messages},
		{name: "x-api-key only", on: desk, proj: deskProj, ask: messages, save: protocol.SaveProviderRequest{KeyHeader: protocol.KeyHeaderAPIKey}, flags: []string{"--one-credential"}},
		{name: "bearer only", on: desk, proj: deskProj, ask: messages, save: protocol.SaveProviderRequest{KeyHeader: protocol.KeyHeaderBearer}, flags: []string{"--one-credential"}},
		{name: "Responses", on: desk, proj: deskProj, ask: responses, save: protocol.SaveProviderRequest{Protocols: []protocol.ModelProtocol{protocol.ProtocolAnthropic, protocol.ProtocolResponses}}},
		{name: "local model", on: desk, proj: deskProj, ask: messages, save: protocol.SaveProviderRequest{Kind: protocol.ProviderLocal}},
		{name: "not signed in", on: alone, proj: aloneProj, ask: messages},
		// The key is sent to box, which then goes to the provider itself.
		{name: "direct on another device", on: desk, proj: deskProj, ask: messages, another: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			key := fmt.Sprintf("sk-fake-direct-%d-0123456789", i)
			up, seen := startFakeAnthropic(t, key, "fake-model", c.flags...)
			req := c.save
			if req.Kind == "" {
				req.Kind = protocol.ProviderAnthropic
			}
			if c.another {
				req.Sharing = protocol.SharingCustom
			}
			req.Name, req.BaseURL, req.APIKey, req.Models = c.name, up, key, []protocol.ModelInfo{{ID: "fake-model"}}
			var view protocol.ProviderView
			if code := c.on.do("POST", "/v1/providers", req, &view); code != 200 {
				t.Fatalf("create provider = %d", code)
			}
			id := view.Provider.ID
			check(t, c.on, c.proj, id, "fake-model", key, seen, c.ask)
			if !c.another {
				return
			}
			var info protocol.Info
			box.do("GET", "/v1/info", nil, &info)
			if code := desk.do("PUT", "/v1/providers/"+id+"/route", protocol.ProviderDeviceRoute{DeviceID: info.DeviceID, Mode: protocol.RouteDirect}, nil); code/100 != 2 {
				t.Fatalf("set box to go directly = %d", code)
			}
			eventually(t, "box has the key", func() bool { return keyHeldBy(box, id) == key })
			check(t, box, boxProj, id, "fake-model", key, seen, c.ask)
		})
	}

	// Antigravity uses its own login: nothing of any provider is in its environment.
	var task protocol.Task
	if code, body := desk.doRaw("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: deskProj, Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAll,
		Prompt: "[[environ]]", ClientMsgID: "agy1"}, &task); code/100 != 2 {
		t.Fatalf("create an Antigravity task = %d %s", code, body)
	}
	desk.wait(task.ID, protocol.TaskIdle)
	if env := lastText(desk.events(task.ID)); !strings.Contains(env, "HOME=") || strings.Contains(env, "sk-fake") || strings.Contains(env, "RIFT_PROVIDER") {
		t.Fatalf("Antigravity's environment = %q", env)
	}

	// Nor is a key in anything riftd keeps of the conversations: only the key files have it.
	for _, r := range []*riftd{desk, box, alone} {
		for _, f := range strings.Fields(holdsAny(filepath.Join(r.home(), ".rift"), "sk-fake-direct")) {
			if !strings.HasSuffix(f, "provider-secrets.json") {
				t.Errorf("%s holds a key", f)
			}
		}
	}
}
