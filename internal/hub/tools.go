package hub

import (
	"cmp"
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"rift/internal/protocol"
)

// commands are those a task may well ask for. Not everything installed is listed: that is of no use to an agent, and
// says more about the user than it needs to.
var commands = []string{
	"git", "gh", "glab", "docker", "podman", "kubectl", "helm", "terraform", "go", "node", "npm", "pnpm", "yarn", "bun", "deno",
	"python3", "uv", "java", "mvn", "gradle", "cargo", "ruby", "php", "dotnet", "swift", "xcodebuild", "fastlane", "adb", "flutter",
	"make", "cmake", "clang", "gcc", "ffmpeg", "psql", "mysql", "redis-cli", "sqlite3", "aws", "gcloud", "az", "claude", "agy", "codex",
	"rg", "jq", "tmux",
}

// stubs are commands every Mac has a stand-in for that only offers to install the developer tools.
var stubs = map[string]bool{"git": true, "python3": true, "swift": true, "make": true, "clang": true, "gcc": true}

const commandsFor = 10 * time.Minute

// Tools finds what this device has.
type Tools struct {
	Home string
	// Dirs are where to look for commands beside PATH; nil means where installers put them.
	Dirs []string
	// Library lists the skills and MCP servers in Rift; Scan those the agents installed themselves, which count where
	// Host lets tasks load them.
	Library func(ctx context.Context) ([]protocol.Extension, error)
	Scan    func(ctx context.Context) ([]protocol.FoundExtension, error)
	Host    func(kind protocol.AgentKind) bool
	// Own is what the user says of the device.
	Own func() []protocol.OwnTool

	mu     sync.Mutex
	found  []string
	readAt time.Time
}

// List is what there is now: names and descriptions only.
func (t *Tools) List(ctx context.Context) protocol.DeviceTools {
	out := []protocol.DeviceTool{{Kind: protocol.ToolSystem, Name: map[string]string{"darwin": "macos"}[runtime.GOOS], Note: runtime.GOARCH}}
	out[0].Name = cmp.Or(out[0].Name, runtime.GOOS)
	lib, err := t.Library(ctx)
	if err != nil {
		log.Printf("list skills and MCP: %v", err)
	}
	for _, e := range lib {
		if e.Status == protocol.ExtensionOK {
			out = append(out, protocol.DeviceTool{Kind: protocol.ToolKind(e.Kind), Name: e.Name, Note: e.Description, Agents: append([]protocol.AgentKind{}, e.EnabledAgents...),
				Off: len(e.EnabledAgents) == 0, ID: e.ID})
		}
	}
	out = append(out, t.host(ctx, out)...)
	for _, c := range t.commands() {
		out = append(out, protocol.DeviceTool{Kind: protocol.ToolCommand, Name: c})
	}
	for _, o := range t.Own() {
		out = append(out, protocol.DeviceTool{Kind: protocol.ToolOther, Name: o.Name, Note: o.Note})
	}
	return protocol.DeviceTools{Tools: out}
}

// host are the ones the agents installed themselves that tasks load, but for those in have.
func (t *Tools) host(ctx context.Context, have []protocol.DeviceTool) []protocol.DeviceTool {
	if !t.Host(protocol.AgentClaudeCode) && !t.Host(protocol.AgentAntigravity) {
		return nil
	}
	found, err := t.Scan(ctx)
	if err != nil {
		log.Printf("look for skills and MCP of the agents: %v", err)
		return nil
	}
	var out []protocol.DeviceTool
	for _, f := range found {
		if f.Status != protocol.ExtensionOK || f.Agent != "" && !t.Host(f.Agent) {
			continue
		}
		is := func(x protocol.DeviceTool) bool { return x.Kind == protocol.ToolKind(f.Kind) && x.Name == f.Name }
		if slices.ContainsFunc(have, is) {
			continue
		}
		var by []protocol.AgentKind
		if f.Agent != "" {
			by = []protocol.AgentKind{f.Agent}
		}
		if i := slices.IndexFunc(out, is); i < 0 {
			out = append(out, protocol.DeviceTool{Kind: protocol.ToolKind(f.Kind), Name: f.Name, Note: f.Description, Agents: by})
		} else if out[i].Agents != nil {
			out[i].Agents = append(out[i].Agents, by...)
		}
	}
	return out
}

func (t *Tools) commands() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.readAt.IsZero() || time.Since(t.readAt) > commandsFor {
		t.found, t.readAt = findCommands(t.dirs()), time.Now()
	}
	return t.found
}

// dirs: a background service starts with little in its PATH; these are where installers put things.
func (t *Tools) dirs() []string {
	if t.Dirs != nil {
		return t.Dirs
	}
	return []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/local/go/bin", filepath.Join(t.Home, ".local", "bin"), filepath.Join(t.Home, "go", "bin"),
		filepath.Join(t.Home, ".cargo", "bin"), filepath.Join(t.Home, ".bun", "bin"), filepath.Join(t.Home, "Library", "Android", "sdk", "platform-tools")}
}

func findCommands(dirs []string) []string {
	xcode, tools := true, true
	if runtime.GOOS == "darwin" {
		xcode = exists("/Applications/Xcode.app")
		tools = xcode || exists("/Library/Developer/CommandLineTools/usr/bin")
	}
	out := []string{}
	for _, c := range commands {
		p, err := exec.LookPath(c)
		if err != nil {
			p = ""
			for _, d := range dirs {
				if st, err := os.Stat(filepath.Join(d, c)); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
					p = filepath.Join(d, c)
					break
				}
			}
		}
		if p == "" || c == "xcodebuild" && !xcode || filepath.Dir(p) == "/usr/bin" && stubs[c] && !tools {
			continue
		}
		out = append(out, c)
	}
	return out
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
