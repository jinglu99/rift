package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// ForTask is what a task of kind started now loads from the library; hostAllowed is the device's switch.
func (l *Library) ForTask(ctx context.Context, home string, kind protocol.AgentKind, hostAllowed bool) (*agent.Extensions, error) {
	l.mu.Lock()
	ix, err := l.load()
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	x := &agent.Extensions{HostAllowed: hostAllowed, MCP: map[string]json.RawMessage{}}
	for _, e := range ix.Items {
		if !e.onFor(kind) {
			continue
		}
		v := l.view(e)
		if v.Status != protocol.ExtensionOK {
			x.Skipped = append(x.Skipped, fmt.Sprintf("%s 读不到，本次没有加载：%s", e.Name, v.StatusText))
			continue
		}
		switch e.Kind {
		case protocol.ExtensionSkill:
			x.Skills = append(x.Skills, agent.SkillDir{Name: e.Name, Dir: l.skillPath(e.Name)})
		case protocol.ExtensionMCP:
			raw, _, _ := l.server(e)
			x.MCP[e.Name] = raw
		}
	}
	// Claude Code switches skills off by name, those Rift adds as a plugin too, and of two with one name keeps its own:
	// a library skill named like one Claude has here is left on, and loads as Claude's own.
	userDir := filepath.Join(home, ".claude", "skills")
	inLib := map[string]bool{}
	for _, sk := range x.Skills {
		inLib[sk.Name] = true
		own, err := filepath.EvalSymlinks(filepath.Join(userDir, sk.Name))
		if err != nil {
			continue
		}
		if mine, err := filepath.EvalSymlinks(sk.Dir); err != nil || mine != own {
			x.Skipped = append(x.Skipped, fmt.Sprintf("%s 和这台设备上 Claude Code 自己装的技能同名，Claude Code 里用的是它自己装的那个", sk.Name))
		}
	}
	if !hostAllowed {
		h := HostOnly(home)
		x.ClaudePlugins = h.ClaudePlugins
		for _, n := range h.ClaudeSkills {
			if !inLib[n] {
				x.ClaudeSkills = append(x.ClaudeSkills, n)
			}
		}
	}
	return x, nil
}

// allEntries lists every folder name in dir, hidden ones included: Claude Code loads those too.
func allEntries(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if st, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && st.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// HostReadRoots are the folders the agents keep their own skills and plugins in; tasks may read them when the switch is on.
func HostReadRoots(home string) []string {
	return []string{
		filepath.Join(home, ".claude", "skills"),
		filepath.Join(home, ".claude", "plugins"),
		filepath.Join(home, ".gemini", "config", "skills"),
		filepath.Join(home, ".gemini", "config", "plugins"),
		filepath.Join(home, ".agents", "skills"),
	}
}

// HostSwitch says whether tasks also load what the agents installed on this device themselves.
type HostSwitch interface {
	HostAllowed(kind protocol.AgentKind) bool
}

// Provider hands tasks what they load: the owner's library and switch, or for a shared user's task nothing but the host hidden.
type Provider struct {
	Lib      *Library
	Settings HostSwitch
	Home     string
}

// ForTask is the Extensions for a task of kind the device owner (owner) or a shared user started.
func (p Provider) ForTask(ctx context.Context, kind protocol.AgentKind, owner bool) (*agent.Extensions, error) {
	if !owner {
		return HostOnly(p.Home), nil
	}
	return p.Lib.ForTask(ctx, p.Home, kind, p.Settings.HostAllowed(kind))
}

// HostOnly hides what Claude installed here and adds nothing.
func HostOnly(home string) *agent.Extensions {
	x := &agent.Extensions{}
	for key := range ClaudePlugins(home) {
		x.ClaudePlugins = append(x.ClaudePlugins, key)
	}
	slices.Sort(x.ClaudePlugins)
	x.ClaudeSkills = allEntries(filepath.Join(home, ".claude", "skills"))
	return x
}

// ReadRoots are the folders x lets a task's file-reading tools into: its skills, links resolved, and the host's when allowed.
func (p Provider) ReadRoots(x *agent.Extensions) []string {
	if x == nil {
		return nil
	}
	var out []string
	for _, s := range x.Skills {
		if real, err := filepath.EvalSymlinks(s.Dir); err == nil {
			out = append(out, real)
		}
	}
	if x.HostAllowed {
		out = append(out, HostReadRoots(p.Home)...)
	}
	return out
}
