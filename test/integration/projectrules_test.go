package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// addGroup makes a project group with two repositories and AGENTS.md at its top.
func (r *riftd) addGroup(rules string) string {
	r.t.Helper()
	home, err := filepath.EvalSymlinks(r.home())
	if err != nil {
		r.t.Fatal(err)
	}
	dir := filepath.Join(home, "team")
	for _, n := range []string{"api", "web"} {
		if err := os.MkdirAll(filepath.Join(dir, n, ".git"), 0o700); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(rules), 0o600); err != nil {
		r.t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: dir}, nil); code != 200 {
		r.t.Fatalf("add group: %d", code)
	}
	return dir
}

func rulesAt(dir string) string { return "/v1/project-rules?path=" + url.QueryEscape(dir) }

// An agent gets at the rules through riftd neither with a command, whatever its task may do, nor with its task's token.
func TestAgentsDoNotWriteTheRulesThroughRiftd(t *testing.T) {
	r := newRiftd(t)
	dir := r.addGroup("用户写的")
	var info protocol.Info
	if code := r.do("GET", "/v1/info", nil, &info); code != 200 || !info.EditsRules {
		t.Fatalf("info: %d %v", code, info.EditsRules)
	}
	body, _ := json.Marshal(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "任务写的", Clear: true})
	task := r.runs(dir, r.curl("GET", rulesAt(dir), "")+"; "+r.curl("PUT", "/v1/project-rules", string(body)))
	r.wait(task.ID, protocol.TaskIdle)
	out := lastOf(r.events(task.ID), protocol.EventToolResult).Text
	if strings.Count(out, "HTTP 403") != 2 || strings.Contains(out, "用户写的") {
		t.Fatalf("the command got %q", out)
	}

	conf, err := os.ReadFile(filepath.Join(r.home(), ".rift", "agent-tools", task.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(string(conf), `"RIFT_AGENT_TOKEN":"`)
	token, _, _ = strings.Cut(token, `"`)
	for _, c := range []struct{ method, path string }{{"GET", rulesAt(dir)}, {"PUT", "/v1/project-rules"}} {
		req, err := http.NewRequest(c.method, "http://riftd"+c.path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := r.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden || strings.Contains(string(b), "用户写的") {
			t.Errorf("%s with the task's token = %d %s", c.method, resp.StatusCode, b)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "AGENTS.md")); err != nil || string(b) != "用户写的" {
		t.Fatalf("AGENTS.md = %q %v", b, err)
	}
}
