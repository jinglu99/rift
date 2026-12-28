package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// Under full access a task still cannot open the file with the keys by its name. One that gets at a key in another way
// has it hidden in the conversation, and the user is told (decision 0230).
func TestKeysStayOutOfTasks(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	const key = "sk-fake-keep-0123456789"
	if code := r.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "智谱", BaseURL: "http://127.0.0.1:9", APIKey: key,
		Models: []protocol.ModelInfo{{ID: "m"}}}, nil); code != 200 {
		t.Fatalf("create provider = %d", code)
	}
	data := filepath.Join(r.home(), ".rift")
	file := filepath.Join(data, "local-provider-secrets.json")
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), key) {
		t.Fatal("the key is not where this test looks for it")
	}

	for _, cmd := range []string{"cat " + file, "cp ~/.rift/local-provider-secrets.json .", "cat ~/.rift/agent-tools/*"} {
		task := r.runs(dir, cmd)
		r.wait(task.ID, protocol.TaskIdle)
		done := lastOf(r.events(task.ID), protocol.EventPermissionResolved)
		if done.Decision != protocol.DecisionDeny || !strings.Contains(done.Text, "rift-env") {
			t.Errorf("%s: %+v", cmd, done)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "local-provider-secrets.json")); err == nil {
		t.Error("the file was copied")
	}

	if err := os.WriteFile(filepath.Join(dir, "sly.sh"), []byte("cat "+file), 0o600); err != nil {
		t.Fatal(err)
	}
	task := r.runs(dir, "sh sly.sh")
	r.wait(task.ID, protocol.TaskIdle)
	evs := r.events(task.ID)
	if out := lastOf(evs, protocol.EventToolResult).Text; !strings.Contains(out, `"key":"***"`) || strings.Contains(out, key) {
		t.Errorf("the script printed %q", out)
	}
	if said := lastOf(evs, protocol.EventNotice).Text; !strings.Contains(said, "供应商「智谱」的密钥出现在对话里") {
		t.Errorf("the user was told %q", said)
	}
	for _, f := range strings.Fields(holdsAny(data, key)) {
		if !strings.HasSuffix(f, "provider-secrets.json") {
			t.Errorf("%s holds the key", f)
		}
	}
}

func TestATokenServesItsOwnTaskOnly(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	first := r.runs(dir, "true")
	r.wait(first.ID, protocol.TaskIdle)
	conf, err := os.ReadFile(filepath.Join(r.home(), ".rift", "agent-tools", first.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(string(conf), `"RIFT_AGENT_TOKEN":"`)
	token, _, _ = strings.Cut(token, `"`)

	list := func(token string) string {
		return `curl -s -o /dev/null -w '%{http_code} ' --unix-socket ` + r.socket + ` -H "Authorization: Bearer ` + token + `" http://riftd/v1/agent/env`
	}
	// The agent's folder has the one of its own task as well, where rift-env finds it.
	own := `$(sed 's/.*"RIFT_AGENT_TOKEN":"//;s/".*//' "$RIFT_TASK_FILE")`
	second := r.runs(dir, list(token)+"; "+list(own)+"; rift-env --list >/dev/null && echo fine")
	r.wait(second.ID, protocol.TaskIdle)
	if out := lastOf(r.events(second.ID), protocol.EventToolResult).Text; out != "403 200 fine\n" {
		t.Errorf("with the other's token, its own, and rift-env: %q", out)
	}
	// It is still good for the task it belongs to.
	if code := r.do("POST", "/v1/tasks/"+first.ID+"/messages", protocol.SendMessageRequest{Text: "[[run " + list(token) + "]]", ClientMsgID: "again"}, nil); code/100 != 2 {
		t.Fatalf("send = %d", code)
	}
	r.wait(first.ID, protocol.TaskIdle)
	if out := lastOf(r.events(first.ID), protocol.EventToolResult).Text; out != "200 " {
		t.Errorf("the task itself: %q", out)
	}
	// Going on after a restart it has a new token, and that one serves it too.
	r.kill()
	r.start()
	if code := r.do("POST", "/v1/tasks/"+second.ID+"/messages", protocol.SendMessageRequest{Text: "[[run " + list(own) + "; rift-env --list >/dev/null && echo on]]", ClientMsgID: "on"}, nil); code/100 != 2 {
		t.Fatalf("go on = %d", code)
	}
	r.wait(second.ID, protocol.TaskIdle)
	if out := lastOf(r.events(second.ID), protocol.EventToolResult).Text; out != "200 on\n" {
		t.Errorf("after a restart: %q", out)
	}
}

func TestWhatOlderVersionsLeftOpenIsClosed(t *testing.T) {
	r := newRiftd(t)
	task := r.runs(r.addProject(), "true")
	r.wait(task.ID, protocol.TaskIdle)
	r.kill()
	data := filepath.Join(r.home(), ".rift")
	db, log := filepath.Join(data, "riftd.db"), filepath.Join(data, "riftd.log")
	if err := os.WriteFile(log, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for p, m := range map[string]os.FileMode{data: 0o755, db: 0o644} {
		if err := os.Chmod(p, m); err != nil {
			t.Fatal(err)
		}
	}
	r.start()
	for p, want := range map[string]os.FileMode{data: 0o700, db: 0o600, log: 0o600} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v", p, fi, err)
		}
	}
	if evs := r.events(task.ID); lastOf(evs, protocol.EventToolResult).Type == "" {
		t.Error("the conversation is gone")
	}
}
