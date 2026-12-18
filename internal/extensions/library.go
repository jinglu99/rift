package extensions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"rift/internal/protocol"
)

var ErrNotFound = errors.New("技能或 MCP 不存在")

// NameTakenError refuses a second entry of the same kind and name: agents address skills and servers by name.
type NameTakenError struct {
	Kind protocol.ExtensionKind
	Name string
}

func (e *NameTakenError) Error() string {
	if e.Kind == protocol.ExtensionMCP {
		return "已有同名 MCP：" + e.Name
	}
	return "已有同名技能：" + e.Name
}

// allAgents are the agents every entry works with today; a kind one agent cannot load would narrow this.
var allAgents = []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity}

// entry is one library item as index.json keeps it; status is worked out on every read.
type entry struct {
	ID          string                    `json:"id"`
	Kind        protocol.ExtensionKind    `json:"kind"`
	Name        string                    `json:"name"`
	Description string                    `json:"description,omitempty"`
	Origin      protocol.ExtensionOrigin  `json:"origin"`
	Source      *protocol.ExtensionSource `json:"source,omitempty"`
	CopiedFrom  string                    `json:"copied_from,omitempty"`
	// Enabled is kept for an older riftd reading this file; EnabledAgents is what counts (decision 0123).
	Enabled bool `json:"enabled"`
	// EnabledAgents is nil only in an index written before decision 0123.
	EnabledAgents []protocol.AgentKind `json:"enabled_agents"`
}

// onFor reports whether the entry loads for agent.
func (e entry) onFor(agent protocol.AgentKind) bool { return slices.Contains(e.EnabledAgents, agent) }

// setAgents keeps the agents the entry can load, in allAgents order.
func (e *entry) setAgents(agents []protocol.AgentKind) {
	e.EnabledAgents = []protocol.AgentKind{}
	for _, a := range allAgents {
		if slices.Contains(agents, a) {
			e.EnabledAgents = append(e.EnabledAgents, a)
		}
	}
	e.Enabled = len(e.EnabledAgents) > 0
}

type index struct {
	Items []entry `json:"items"`
}

// Library is this device's Rift library under dir: index.json, skills/<name> (a link or a copied folder)
// and mcp/<id>.json for copied MCP servers, whose env values stay in these 0600 files only.
type Library struct {
	dir string
	mu  sync.Mutex
}

func Open(dir string) *Library { return &Library{dir: dir} }

func (l *Library) skillPath(name string) string { return filepath.Join(l.dir, "skills", name) }
func (l *Library) mcpPath(id string) string     { return filepath.Join(l.dir, "mcp", id+".json") }

func (l *Library) load() (index, error) {
	var ix index
	b, err := os.ReadFile(filepath.Join(l.dir, "index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return ix, nil
	}
	if err != nil {
		return ix, fmt.Errorf("read extensions index: %w", err)
	}
	if err := json.Unmarshal(b, &ix); err != nil {
		return ix, fmt.Errorf("parse extensions index: %w", err)
	}
	// Before decision 0123 one switch served every agent: keep what was on, on for all of them.
	for i := range ix.Items {
		if e := &ix.Items[i]; e.EnabledAgents == nil {
			if e.Enabled {
				e.setAgents(allAgents)
			} else {
				e.setAgents(nil)
			}
		}
	}
	return ix, nil
}

func (l *Library) save(ix index) error {
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return fmt.Errorf("create extensions dir: %w", err)
	}
	b, err := json.MarshalIndent(ix, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(l.dir, "index.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write extensions index: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(l.dir, "index.json")); err != nil {
		return fmt.Errorf("write extensions index: %w", err)
	}
	return nil
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "x_" + hex.EncodeToString(b)
}

// safeName keeps a name usable as one folder name under skills/.
func safeName(name string) error {
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`+"\x00") || len(name) > 128 {
		return fmt.Errorf("名称不能用作文件夹名：%q", name)
	}
	return nil
}

func taken(ix index, kind protocol.ExtensionKind, name string) bool {
	for _, e := range ix.Items {
		if e.Kind == kind && e.Name == name {
			return true
		}
	}
	return false
}

// List returns every entry with its current status.
func (l *Library) List(ctx context.Context) ([]protocol.Extension, error) {
	l.mu.Lock()
	ix, err := l.load()
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Extension, 0, len(ix.Items))
	for _, e := range ix.Items {
		out = append(out, l.view(e))
	}
	return out, nil
}

func (l *Library) view(e entry) protocol.Extension {
	x := protocol.Extension{ID: e.ID, Kind: e.Kind, Name: e.Name, Description: e.Description, Origin: e.Origin,
		Source: e.Source, CopiedFrom: e.CopiedFrom, Enabled: e.Enabled, EnabledAgents: e.EnabledAgents, Status: protocol.ExtensionOK, Agents: allAgents}
	switch e.Kind {
	case protocol.ExtensionSkill:
		var meta skillMeta
		meta, x.Status, x.StatusText = l.skillStatus(e)
		if meta.Description != "" {
			x.Description = meta.Description
		}
	case protocol.ExtensionMCP:
		raw, status, text := l.server(e)
		x.Status, x.StatusText = status, text
		if raw != nil {
			if s, err := summarize(raw); err == nil {
				x.MCP = s
			} else {
				x.Status, x.StatusText = protocol.ExtensionInvalid, err.Error()
			}
		}
	}
	return x
}

// skillStatus reads the skill as the agents will; a linked skill's description follows its source.
func (l *Library) skillStatus(e entry) (skillMeta, protocol.ExtensionStatus, string) {
	p := l.skillPath(e.Name)
	if _, err := os.Stat(p); err != nil {
		if e.Source != nil {
			return skillMeta{}, protocol.ExtensionMissing, "来源已不存在：" + e.Source.Path
		}
		return skillMeta{}, protocol.ExtensionMissing, "技能文件夹已不存在"
	}
	meta, err := readSkill(p)
	if err != nil {
		return skillMeta{}, protocol.ExtensionInvalid, "无法读取：" + err.Error()
	}
	return meta, protocol.ExtensionOK, ""
}

// server reads an MCP entry's config: from its source file when linked, from the library when copied.
func (l *Library) server(e entry) (json.RawMessage, protocol.ExtensionStatus, string) {
	if e.Origin == protocol.OriginCopy {
		b, err := os.ReadFile(l.mcpPath(e.ID))
		if err != nil {
			return nil, protocol.ExtensionMissing, "配置文件已不存在"
		}
		return b, protocol.ExtensionOK, ""
	}
	if e.Source == nil {
		return nil, protocol.ExtensionInvalid, "没有记录来源"
	}
	servers, err := readServers(e.Source.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, protocol.ExtensionMissing, "来源已不存在：" + e.Source.Path
	case err != nil:
		return nil, protocol.ExtensionInvalid, "无法读取：" + err.Error()
	}
	raw, ok := servers[e.Source.Server]
	if !ok {
		return nil, protocol.ExtensionMissing, "来源里已没有 " + e.Source.Server + "：" + e.Source.Path
	}
	return raw, protocol.ExtensionOK, ""
}

// ImportFound links what a scan found; all or nothing, so a refused batch leaves the library as it was.
func (l *Library) ImportFound(ctx context.Context, found []protocol.FoundExtension) ([]protocol.Extension, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ix, err := l.load()
	if err != nil {
		return nil, err
	}
	var add []entry
	for _, f := range found {
		if f.Status != protocol.ExtensionOK {
			return nil, fmt.Errorf("%s 无法读取，不能导入", f.Name)
		}
		if err := safeName(f.Name); err != nil {
			return nil, err
		}
		if taken(ix, f.Kind, f.Name) || taken(index{Items: add}, f.Kind, f.Name) {
			return nil, &NameTakenError{Kind: f.Kind, Name: f.Name}
		}
		e := entry{ID: newID(), Kind: f.Kind, Name: f.Name, Description: f.Description, Origin: protocol.OriginLink, Enabled: true, EnabledAgents: allAgents,
			Source: &protocol.ExtensionSource{Agent: f.Agent, Path: f.Path, Plugin: f.Plugin}}
		switch f.Kind {
		case protocol.ExtensionSkill:
		case protocol.ExtensionMCP:
			e.Source.Server = f.Name
			if _, status, text := l.server(e); status != protocol.ExtensionOK {
				return nil, errors.New(text)
			}
		default:
			return nil, fmt.Errorf("不认识的类别：%s", f.Kind)
		}
		add = append(add, e)
	}
	var made []string
	undo := func() {
		for _, p := range made {
			_ = os.Remove(p)
		}
	}
	for _, e := range add {
		if e.Kind != protocol.ExtensionSkill {
			continue
		}
		if err := os.MkdirAll(filepath.Join(l.dir, "skills"), 0o700); err != nil {
			undo()
			return nil, fmt.Errorf("create skills dir: %w", err)
		}
		p := l.skillPath(e.Name)
		// A leftover from an entry removed by hand would make Symlink fail; it is not in the index, so it is ours to replace.
		_ = os.Remove(p)
		if err := os.Symlink(e.Source.Path, p); err != nil {
			undo()
			return nil, fmt.Errorf("link skill %s: %w", e.Name, err)
		}
		made = append(made, p)
	}
	ix.Items = append(ix.Items, add...)
	if err := l.save(ix); err != nil {
		undo()
		return nil, err
	}
	out := make([]protocol.Extension, 0, len(add))
	for _, e := range add {
		out = append(out, l.view(e))
	}
	return out, nil
}

// SetEnabled sets the agents an entry loads for; agents it cannot load are dropped.
func (l *Library) SetEnabled(ctx context.Context, id string, agents []protocol.AgentKind) (protocol.Extension, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ix, err := l.load()
	if err != nil {
		return protocol.Extension{}, err
	}
	for i := range ix.Items {
		if ix.Items[i].ID == id {
			ix.Items[i].setAgents(agents)
			if err := l.save(ix); err != nil {
				return protocol.Extension{}, err
			}
			return l.view(ix.Items[i]), nil
		}
	}
	return protocol.Extension{}, ErrNotFound
}

// Remove drops an entry; for a linked skill only the link goes, never what it points to.
func (l *Library) Remove(ctx context.Context, id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	ix, err := l.load()
	if err != nil {
		return err
	}
	for i, e := range ix.Items {
		if e.ID != id {
			continue
		}
		ix.Items = append(ix.Items[:i], ix.Items[i+1:]...)
		if err := l.save(ix); err != nil {
			return err
		}
		switch {
		case e.Kind == protocol.ExtensionSkill && e.Origin == protocol.OriginLink:
			_ = os.Remove(l.skillPath(e.Name))
		case e.Kind == protocol.ExtensionSkill:
			_ = os.RemoveAll(l.skillPath(e.Name))
		default:
			_ = os.Remove(l.mcpPath(e.ID))
		}
		return nil
	}
	return ErrNotFound
}
