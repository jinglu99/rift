package hub

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/tasks"
)

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answers(code int, body string) trip {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func TestPeersAreOwnComputers(t *testing.T) {
	dev := func(id, kind string, mine bool) protocol.Device {
		return protocol.Device{Kind: kind, Mine: mine, Info: protocol.Info{DeviceID: id}}
	}
	self := "a"
	p := &Peers{Self: func() string { return self }, Devices: func() []protocol.Device {
		return []protocol.Device{dev("a", protocol.KindComputer, true), dev("b", protocol.KindServer, true), dev("phone", protocol.KindPhone, true), dev("friend", protocol.KindComputer, false), dev("", protocol.KindComputer, true)}
	}}
	if got := p.List(); len(got) != 1 || got[0].Info.DeviceID != "b" {
		t.Errorf("%+v", got)
	}
	listed := false
	p.Listed = func() bool { return listed }
	if !p.Unlisted() {
		t.Error("the devices of an account that was not reached yet pass for all there are")
	}
	if listed = true; p.Unlisted() {
		t.Error("not known though they were read")
	}
	self, listed = "", false
	if got := p.List(); len(got) != 0 || p.Unlisted() {
		t.Errorf("logged out: %+v", got)
	}
}

func TestANoIsToldFromNoAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		rt   http.RoundTripper
		said string
	}{
		"a no":          {answers(400, `{"error":"没有这个项目"}`), "没有这个项目"},
		"broken":        {answers(500, `{"error":"内部错误"}`), ""},
		"not json":      {answers(404, `404 page not found`), ""},
		"off":           {trip(func(*http.Request) (*http.Response, error) { return nil, errors.New("off") }), ""},
		"not an answer": {answers(200, `<html>`), ""},
	} {
		p := &Peers{Dial: func() http.RoundTripper { return c.rt }}
		_, err := p.Call(context.Background(), "b", protocol.HubCall{})
		var no *tasks.UserError
		if err == nil || errors.As(err, &no) != (c.said != "") || no != nil && no.Msg != c.said {
			t.Errorf("%s: %v", name, err)
		}
	}
	p := &Peers{Dial: func() http.RoundTripper { return nil }}
	if err := p.Report(context.Background(), "b", protocol.HubReport{}); err == nil {
		t.Error("sent without a connection")
	}
	var went string
	p.Dial = func() http.RoundTripper {
		return trip(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			went = r.URL.String() + " " + string(b)
			return answers(200, `{"text":"好"}`)(r)
		})
	}
	if ans, err := p.Call(context.Background(), "b", protocol.HubCall{ID: "1"}); err != nil || ans.Text != "好" || !strings.HasPrefix(went, "https://b:") || !strings.Contains(went, `/v1/hub/calls {"id":"1"`) {
		t.Errorf("%+v %v %s", ans, err, went)
	}
}

func TestToolsOfADevice(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	t.Setenv("PATH", bin)
	// rg and jq are in PATH here, tmux only where installers put it: each is looked for like the rest.
	for _, f := range []string{filepath.Join(bin, "docker"), filepath.Join(home, ".local", "bin", "uv"), filepath.Join(bin, "my-secret-tool"),
		filepath.Join(bin, "rg"), filepath.Join(bin, "jq"), filepath.Join(home, ".local", "bin", "tmux")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// Not one that can be run.
	if err := os.WriteFile(filepath.Join(home, ".local", "bin", "helm"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cc, agy := protocol.AgentClaudeCode, protocol.AgentAntigravity
	host := map[protocol.AgentKind]bool{}
	tl := &Tools{Dirs: []string{filepath.Join(home, ".local", "bin")}, Host: func(k protocol.AgentKind) bool { return host[k] },
		Own: func() []protocol.OwnTool { return []protocol.OwnTool{{Name: "公司内网", Note: "在公司"}} },
		Library: func(context.Context) ([]protocol.Extension, error) {
			return []protocol.Extension{{ID: "x_1", Kind: protocol.ExtensionMCP, Name: "docs", Status: protocol.ExtensionOK, EnabledAgents: []protocol.AgentKind{cc}, MCP: &protocol.MCPSummary{Command: "SECRET"}},
				{ID: "x_2", Kind: protocol.ExtensionSkill, Name: "off", Status: protocol.ExtensionOK}, {ID: "x_3", Kind: protocol.ExtensionSkill, Name: "broken", Status: protocol.ExtensionMissing}}, nil
		},
		Scan: func(context.Context) ([]protocol.FoundExtension, error) {
			return []protocol.FoundExtension{{Agent: cc, Kind: protocol.ExtensionSkill, Name: "mine", Status: protocol.ExtensionOK}, {Agent: agy, Kind: protocol.ExtensionSkill, Name: "agys", Status: protocol.ExtensionOK},
				{Agent: cc, Kind: protocol.ExtensionMCP, Name: "docs", Status: protocol.ExtensionOK}, {Kind: protocol.ExtensionSkill, Name: "shared", Status: protocol.ExtensionOK}}, nil
		}}
	names := func() []string {
		var out []string
		for _, x := range tl.List(context.Background()).Tools {
			if x.Kind != protocol.ToolSystem {
				s := string(x.Kind) + ":" + x.Name
				if x.Off {
					s += "(off)"
				}
				out = append(out, s)
			}
		}
		slices.Sort(out)
		return out
	}
	has := func(want ...string) {
		t.Helper()
		got := names()
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Errorf("no %s in %v", w, got)
			}
		}
		for _, no := range []string{"command:my-secret-tool", "command:helm", "skill:broken"} {
			if slices.Contains(got, no) {
				t.Errorf("%s in %v", no, got)
			}
		}
	}
	has("mcp:docs", "skill:off(off)", "command:docker", "command:uv", "command:rg", "command:jq", "command:tmux", "other:公司内网")
	if slices.Contains(names(), "skill:mine") {
		t.Error("what the agent installed itself counts though tasks do not load it")
	}
	host[cc] = true
	has("skill:mine", "skill:shared")
	if got := names(); slices.Contains(got, "skill:agys") || strings.Count(strings.Join(got, " "), "mcp:docs") != 1 {
		t.Errorf("%v", got)
	}
}

func TestCommandsAreLookedForWhereInstallersPutThem(t *testing.T) {
	d := (&Tools{Home: "/home/me"}).dirs()
	if !slices.Contains(d, "/usr/local/bin") || !slices.Contains(d, "/home/me/.local/bin") {
		t.Errorf("%v", d)
	}
}

func TestImageOfAnotherDevice(t *testing.T) {
	asked := ""
	reply := func(code int, disposition, body string) trip {
		return func(r *http.Request) (*http.Response, error) {
			asked = r.Method + " " + r.URL.String()
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Disposition": {disposition}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
	}
	get := func(rt http.RoundTripper) (string, []byte, error) {
		return (&Peers{Dial: func() http.RoundTripper { return rt }}).Image(context.Background(), "b", "t_1", "../x")
	}
	name, data, err := get(reply(200, "inline; filename*=utf-8''%E5%9B%BE.png", "image"))
	if err != nil || name != "图.png" || string(data) != "image" {
		t.Errorf("%q %q %v", name, data, err)
	}
	if !strings.HasPrefix(asked, "GET https://b:") || !strings.HasSuffix(asked, "/v1/tasks/t_1/attachments/..%2Fx?own=1") {
		t.Errorf("asked %s", asked)
	}
	// Also what a Rift without images answers.
	if _, _, err := get(reply(404, "", "404 page not found")); !errors.Is(err, tasks.ErrImageGone) {
		t.Errorf("not there: %v", err)
	}
	for what, rt := range map[string]http.RoundTripper{
		"refused": reply(403, "", ""), "off": trip(func(*http.Request) (*http.Response, error) { return nil, errors.New("off") }), "not connected": nil,
	} {
		if _, _, err := get(rt); err == nil || errors.Is(err, tasks.ErrImageGone) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, data, err := get(reply(200, "", strings.Repeat("x", int(tasks.MaxImageBytes)+9))); err != nil || int64(len(data)) != tasks.MaxImageBytes+1 {
		t.Errorf("read %d: %v", len(data), err)
	}
}
