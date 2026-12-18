package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rift/internal/protocol"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func skillDir(t *testing.T, root, name, desc string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	writeFile(t, filepath.Join(dir, "SKILL.md"), "---\nname: "+name+"\ndescription: "+desc+"\n---\n正文\n")
	writeFile(t, filepath.Join(dir, "references", "guide.md"), "参考")
	return dir
}

func foundSkill(path, name string) protocol.FoundExtension {
	return protocol.FoundExtension{ID: "claude-code:skill:" + path, Agent: protocol.AgentClaudeCode, Kind: protocol.ExtensionSkill,
		Name: name, Description: "说明", Path: path, Status: protocol.ExtensionOK}
}

func foundMCP(path, server string) protocol.FoundExtension {
	return protocol.FoundExtension{ID: "claude-code:mcp:" + path + "#" + server, Agent: protocol.AgentClaudeCode, Kind: protocol.ExtensionMCP,
		Name: server, Path: path, Status: protocol.ExtensionOK}
}

func byName(t *testing.T, items []protocol.Extension, name string) protocol.Extension {
	t.Helper()
	for _, e := range items {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no %q in %+v", name, items)
	return protocol.Extension{}
}

func TestImportLinkedSkill(t *testing.T) {
	ctx := context.Background()
	src := skillDir(t, t.TempDir(), "feishu", "飞书文档")
	lib := Open(filepath.Join(t.TempDir(), "extensions"))

	got, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundSkill(src, "feishu")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Origin != protocol.OriginLink || !got[0].Enabled || got[0].Status != protocol.ExtensionOK {
		t.Fatalf("imported %+v", got)
	}
	if got[0].Source == nil || got[0].Source.Path != src || got[0].Description != "飞书文档" {
		t.Fatalf("source %+v", got[0])
	}
	// The library holds a link, so the source's later edits show through.
	writeFile(t, filepath.Join(src, "references", "guide.md"), "改过的参考")
	b, err := os.ReadFile(filepath.Join(lib.dir, "skills", "feishu", "references", "guide.md"))
	if err != nil || string(b) != "改过的参考" {
		t.Fatalf("linked file = %q, %v", b, err)
	}
	list, err := lib.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID != got[0].ID {
		t.Fatalf("list %+v, %v", list, err)
	}
}

func TestStatusFollowsSource(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	gone := skillDir(t, root, "gone", "会被删")
	broken := skillDir(t, root, "broken", "会被改坏")
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	if _, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundSkill(gone, "gone"), foundSkill(broken, "broken")}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(broken, "SKILL.md"), "没有 frontmatter")

	list, err := lib.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if e := byName(t, list, "gone"); e.Status != protocol.ExtensionMissing || e.StatusText == "" {
		t.Errorf("gone: %+v", e)
	}
	if e := byName(t, list, "broken"); e.Status != protocol.ExtensionInvalid || e.StatusText == "" {
		t.Errorf("broken: %+v", e)
	}
}

func TestImportRefusesTakenName(t *testing.T) {
	ctx := context.Background()
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	a := skillDir(t, t.TempDir(), "same", "一")
	b := skillDir(t, t.TempDir(), "same", "二")
	if _, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundSkill(a, "same")}); err != nil {
		t.Fatal(err)
	}
	_, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundSkill(b, "same")})
	var taken *NameTakenError
	if !errors.As(err, &taken) || taken.Name != "same" {
		t.Fatalf("err = %v", err)
	}
	// Nothing from a refused import is kept.
	list, _ := lib.List(ctx)
	if len(list) != 1 || list[0].Source.Path != a {
		t.Fatalf("list %+v", list)
	}
}

func TestImportRefusesUnusableFound(t *testing.T) {
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	bad := foundSkill(t.TempDir(), "bad")
	bad.Status = protocol.ExtensionInvalid
	if _, err := lib.ImportFound(context.Background(), []protocol.FoundExtension{bad}); err == nil {
		t.Fatal("imported an entry the scan could not read")
	}
}

func TestSetEnabledAndRemoveKeepSource(t *testing.T) {
	ctx := context.Background()
	src := skillDir(t, t.TempDir(), "meego", "工作项")
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	got, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundSkill(src, "meego")})
	if err != nil {
		t.Fatal(err)
	}
	id := got[0].ID
	e, err := lib.SetEnabled(ctx, id, nil)
	if err != nil || e.Enabled {
		t.Fatalf("set enabled: %+v, %v", e, err)
	}
	list, _ := lib.List(ctx)
	if list[0].Enabled {
		t.Fatal("disabled state not kept")
	}
	if err := lib.Remove(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "SKILL.md")); err != nil {
		t.Fatalf("source touched by remove: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(lib.dir, "skills", "meego")); !os.IsNotExist(err) {
		t.Fatalf("link left behind: %v", err)
	}
	if list, _ := lib.List(ctx); len(list) != 0 {
		t.Fatalf("list after remove %+v", list)
	}
	if err := lib.Remove(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second remove: %v", err)
	}
	if _, err := lib.SetEnabled(ctx, "x_none", []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("set unknown: %v", err)
	}
}

func TestLinkedMCPReadsSource(t *testing.T) {
	ctx := context.Background()
	cfg := filepath.Join(t.TempDir(), ".claude.json")
	writeFile(t, cfg, `{"mcpServers":{"context7":{"command":"npx","args":["-y","@upstash/context7-mcp"],"env":{"API_KEY":"secret-value"}}}}`)
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	got, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundMCP(cfg, "context7")})
	if err != nil {
		t.Fatal(err)
	}
	e := got[0]
	if e.Kind != protocol.ExtensionMCP || e.Status != protocol.ExtensionOK || e.MCP == nil {
		t.Fatalf("imported %+v", e)
	}
	if e.MCP.Type != "stdio" || e.MCP.Command != "npx" || len(e.MCP.EnvKeys) != 1 || e.MCP.EnvKeys[0] != "API_KEY" {
		t.Fatalf("summary %+v", e.MCP)
	}
	// The server is removed from its file: the entry shows that instead of failing tasks.
	writeFile(t, cfg, `{"mcpServers":{}}`)
	list, _ := lib.List(ctx)
	if list[0].Status != protocol.ExtensionMissing {
		t.Fatalf("after removal from source: %+v", list[0])
	}
}

func TestSummaryHidesURLSecrets(t *testing.T) {
	s, err := summarize(json.RawMessage(`{"type":"http","url":"https://u:pw@actions.zapier.com/mcp/sk-123/sse?api_key=k"}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.URL != "https://actions.zapier.com" {
		t.Fatalf("url %q", s.URL)
	}
	if s, _ := summarize(json.RawMessage(`{"url":"not a url"}`)); s.URL != "" {
		t.Fatalf("unparsable url %q", s.URL)
	}
}

func TestOldIndexKeepsEntriesOnForEveryAgent(t *testing.T) {
	ctx := context.Background()
	src := skillDir(t, t.TempDir(), "meego", "工作项")
	dir := filepath.Join(t.TempDir(), "extensions")
	writeFile(t, filepath.Join(dir, "index.json"), `{"items":[
		{"id":"x_on","kind":"skill","name":"meego","origin":"link","source":{"agent":"claude-code","path":"`+src+`"},"enabled":true},
		{"id":"x_off","kind":"skill","name":"other","origin":"link","source":{"agent":"claude-code","path":"`+src+`"},"enabled":false}]}`)
	lib := Open(dir)
	list, err := lib.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	on, off := byName(t, list, "meego"), byName(t, list, "other")
	if !on.Enabled || !slices.Equal(on.EnabledAgents, []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity}) {
		t.Fatalf("on entry = %+v", on)
	}
	if off.Enabled || len(off.EnabledAgents) != 0 {
		t.Fatalf("off entry = %+v", off)
	}
	// Turning one agent off keeps the other, and survives a reload.
	if _, err := lib.SetEnabled(ctx, "x_on", []protocol.AgentKind{protocol.AgentAntigravity}); err != nil {
		t.Fatal(err)
	}
	list, _ = Open(dir).List(ctx)
	if e := byName(t, list, "meego"); !e.Enabled || !slices.Equal(e.EnabledAgents, []protocol.AgentKind{protocol.AgentAntigravity}) {
		t.Fatalf("after reload = %+v", e)
	}
	// An agent an entry cannot load is dropped, not stored.
	if e, err := lib.SetEnabled(ctx, "x_off", []protocol.AgentKind{"codex", protocol.AgentClaudeCode}); err != nil || !slices.Equal(e.EnabledAgents, []protocol.AgentKind{protocol.AgentClaudeCode}) {
		t.Fatalf("unknown agent = %+v, %v", e, err)
	}
}
