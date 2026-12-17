package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestCopySkillBetweenLibraries(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	src := skillDir(t, root, "gpu-check", "训练前检查")
	writeFile(t, filepath.Join(src, "scripts", "run.sh"), "#!/bin/sh\necho ok\n")
	if err := os.Chmod(filepath.Join(src, "scripts", "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "secret.txt")
	writeFile(t, secret, "outside")
	if err := os.Symlink(secret, filepath.Join(src, "leak")); err != nil {
		t.Fatal(err)
	}
	from := Open(filepath.Join(t.TempDir(), "extensions"))
	got, err := from.ImportFound(ctx, []protocol.FoundExtension{foundSkill(src, "gpu-check")})
	if err != nil {
		t.Fatal(err)
	}
	exp, err := from.Export(ctx, got[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range exp.Files {
		if f.Path == "leak" {
			t.Fatal("exported a link that points outside the skill")
		}
	}

	to := Open(filepath.Join(t.TempDir(), "extensions"))
	e, err := to.ImportCopy(ctx, "mbp", exp)
	if err != nil {
		t.Fatal(err)
	}
	if e.Origin != protocol.OriginCopy || e.CopiedFrom != "mbp" || e.Source != nil || e.Status != protocol.ExtensionOK || e.Description != "训练前检查" {
		t.Fatalf("copied %+v", e)
	}
	dir := filepath.Join(to.dir, "skills", "gpu-check")
	if fi, err := os.Lstat(dir); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("copy is not a real folder: %v", err)
	}
	st, err := os.Stat(filepath.Join(dir, "scripts", "run.sh"))
	if err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Fatalf("script lost its exec bit: %v %v", st, err)
	}
	// Later edits on the first device do not reach the copy.
	writeFile(t, filepath.Join(src, "references", "guide.md"), "新内容")
	b, _ := os.ReadFile(filepath.Join(dir, "references", "guide.md"))
	if string(b) != "参考" {
		t.Fatalf("copy followed its source: %q", b)
	}
	if _, err := to.ImportCopy(ctx, "mbp", exp); !errors.As(err, new(*NameTakenError)) {
		t.Fatalf("second copy: %v", err)
	}
}

func TestCopyMCPKeepsEnv(t *testing.T) {
	ctx := context.Background()
	cfg := filepath.Join(t.TempDir(), ".claude.json")
	writeFile(t, cfg, `{"mcpServers":{"ollama":{"command":"ollama-mcp","env":{"API_TOKEN":"tok-123"}}}}`)
	from := Open(filepath.Join(t.TempDir(), "extensions"))
	got, err := from.ImportFound(ctx, []protocol.FoundExtension{foundMCP(cfg, "ollama")})
	if err != nil {
		t.Fatal(err)
	}
	exp, err := from.Export(ctx, got[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	to := Open(filepath.Join(t.TempDir(), "extensions"))
	e, err := to.ImportCopy(ctx, "家里的 4090", exp)
	if err != nil {
		t.Fatal(err)
	}
	if e.MCP == nil || e.MCP.Command != "ollama-mcp" || e.Status != protocol.ExtensionOK {
		t.Fatalf("copied %+v", e)
	}
	raw, err := os.ReadFile(filepath.Join(to.dir, "mcp", e.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct{ Env map[string]string }
	if json.Unmarshal(raw, &c) != nil || c.Env["API_TOKEN"] != "tok-123" {
		t.Fatalf("env not copied: %s", raw)
	}
	if st, _ := os.Stat(filepath.Join(to.dir, "mcp", e.ID+".json")); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	// The source changing afterwards does not change the copy.
	writeFile(t, cfg, `{"mcpServers":{}}`)
	list, _ := to.List(ctx)
	if list[0].Status != protocol.ExtensionOK {
		t.Fatalf("copy followed its source: %+v", list[0])
	}
}

func TestImportCopyRefusesUnsafeFiles(t *testing.T) {
	ok := protocol.ExportFile{Path: "SKILL.md", Mode: 0o644, Data: []byte("---\nname: x\n---\n")}
	cases := map[string]protocol.ExtensionExport{
		"parent dir":    {Kind: protocol.ExtensionSkill, Name: "x", Files: []protocol.ExportFile{ok, {Path: "../escape", Data: []byte("x")}}},
		"absolute":      {Kind: protocol.ExtensionSkill, Name: "x", Files: []protocol.ExportFile{ok, {Path: "/tmp/escape", Data: []byte("x")}}},
		"bad name":      {Kind: protocol.ExtensionSkill, Name: "../x", Files: []protocol.ExportFile{ok}},
		"no SKILL.md":   {Kind: protocol.ExtensionSkill, Name: "x", Files: []protocol.ExportFile{{Path: "a.md", Data: []byte("x")}}},
		"bad mcp":       {Kind: protocol.ExtensionMCP, Name: "m", MCPConfig: []byte(`{"args":[]}`)},
		"unknown kind":  {Kind: "hook", Name: "x"},
		"too many":      {Kind: protocol.ExtensionSkill, Name: "x", Files: manyFiles(maxFiles + 1)},
		"too large":     {Kind: protocol.ExtensionSkill, Name: "x", Files: []protocol.ExportFile{ok, {Path: "big", Data: make([]byte, maxBytes+1)}}},
		"duplicate dir": {Kind: protocol.ExtensionSkill, Name: "x", Files: []protocol.ExportFile{ok, {Path: "a", Data: []byte("1")}, {Path: "a/b", Data: []byte("2")}}},
	}
	for name, exp := range cases {
		t.Run(name, func(t *testing.T) {
			lib := Open(filepath.Join(t.TempDir(), "extensions"))
			if _, err := lib.ImportCopy(context.Background(), "mbp", exp); err == nil {
				t.Fatal("accepted")
			}
			left, _ := os.ReadDir(filepath.Join(lib.dir, "skills"))
			if len(left) != 0 {
				t.Fatalf("left behind %v", left)
			}
			if list, _ := lib.List(context.Background()); len(list) != 0 {
				t.Fatalf("listed %+v", list)
			}
		})
	}
}

func manyFiles(n int) []protocol.ExportFile {
	out := []protocol.ExportFile{{Path: "SKILL.md", Data: []byte("---\nname: x\n---\n")}}
	for i := range n {
		out = append(out, protocol.ExportFile{Path: "f" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + "/" + string(rune('a'+i/26%26)) + string(rune('a'+i%26)), Data: []byte("1")})
	}
	return out
}

func TestExportRefusesBrokenOrUnknown(t *testing.T) {
	ctx := context.Background()
	src := skillDir(t, t.TempDir(), "gone", "x")
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	got, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundSkill(src, "gone")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Export(ctx, got[0].ID); err == nil {
		t.Fatal("exported a skill whose source is gone")
	}
	if _, err := lib.Export(ctx, "x_none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestExportRefusesTooLarge(t *testing.T) {
	ctx := context.Background()
	src := skillDir(t, t.TempDir(), "big", "x")
	writeFile(t, filepath.Join(src, "blob"), strings.Repeat("x", maxBytes+1))
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	got, err := lib.ImportFound(ctx, []protocol.FoundExtension{foundSkill(src, "big")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Export(ctx, got[0].ID); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}
