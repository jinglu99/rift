// Package workdirs keeps the directory allowlist and decides whether a path falls inside it.
package workdirs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"rift/internal/protocol"
)

// MaxNameLen is the longest project name, in characters.
const MaxNameLen = 40

// ErrNotProject means the path is not an allowlisted directory.
var ErrNotProject = errors.New("这个目录不是项目")

// NameError is a project name the user has to fix.
type NameError struct{ Msg string }

func (e *NameError) Error() string { return e.Msg }

// AgentEnvError is an invalid agent startup environment request.
type AgentEnvError struct{ Msg string }

func (e *AgentEnvError) Error() string { return e.Msg }

// GroupError is a project group that names no way to group or no project.
type GroupError struct{ Msg string }

func (e *GroupError) Error() string { return e.Msg }

type settings struct {
	Name            string                                          `json:"name,omitempty"`
	InitScript      string                                          `json:"init_script,omitempty"`
	AgentStartupEnv map[protocol.AgentKind]protocol.AgentStartupEnv `json:"agent_startup_env,omitempty"`
	Group           *protocol.ProjectGroup                          `json:"group,omitempty"` // nil is GroupAuto
	// MultiRepo is a project group riftd made, which is one before its repositories are there (decision 0138).
	MultiRepo     bool    `json:"multi_repo,omitempty"`
	DefaultBranch string  `json:"default_branch,omitempty"`
	Clones        []Clone `json:"clones,omitempty"`
}

// Clone is a repository a project group still has to download: its folder name and address.
type Clone struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (s settings) empty() bool {
	return s.Name == "" && s.InitScript == "" && len(s.AgentStartupEnv) == 0 && s.Group == nil && !s.MultiRepo && s.DefaultBranch == "" && len(s.Clones) == 0
}

type config struct {
	Workdirs        []string                      `json:"workdirs"`
	Projects        map[string]settings           `json:"projects,omitempty"`
	ChatRoot        string                        `json:"chat_root,omitempty"`
	WorktreeRoot    string                        `json:"worktree_root,omitempty"`
	ReadDirs        []string                      `json:"read_dirs,omitempty"`
	AgentStartupEnv map[protocol.AgentKind]string `json:"agent_startup_env,omitempty"`
}

// ChatRootError is a chat folder location the user has to fix.
type ChatRootError struct{ Msg string }

func (e *ChatRootError) Error() string { return e.Msg }

// WorktreeRootError is a worktree location the user has to fix.
type WorktreeRootError struct{ Msg string }

func (e *WorktreeRootError) Error() string { return e.Msg }

// List is the allowlist persisted in riftd's config file, with each directory's project settings.
type List struct {
	path            string
	mu              sync.RWMutex
	dirs            []string
	projects        map[string]settings
	chatRoot        string
	worktreeRoot    string
	readDirs        []string
	agentStartupEnv map[protocol.AgentKind]string
}

func Open(path string) (*List, error) {
	l := &List{path: path, projects: map[string]settings{}, agentStartupEnv: map[protocol.AgentKind]string{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var c config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	l.dirs = c.Workdirs
	l.chatRoot = c.ChatRoot
	l.worktreeRoot = c.WorktreeRoot
	l.readDirs = c.ReadDirs
	if c.Projects != nil {
		l.projects = c.Projects
	}
	if c.AgentStartupEnv != nil {
		l.agentStartupEnv = c.AgentStartupEnv
	}
	return l, nil
}

func (l *List) All() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.snapshot()
}

func (l *List) Add(dir string) ([]string, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("工作目录必须是绝对路径：%s", dir)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("目录不存在：%s", dir)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("不是目录：%s", dir)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.dirs, real) {
		dirs := slices.Clone(l.dirs)
		l.dirs = append(l.dirs, real)
		slices.Sort(l.dirs)
		if err := l.commit(dirs, l.projects); err != nil {
			return nil, err
		}
	}
	return l.snapshot(), nil
}

func (l *List) Remove(dir string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		real = filepath.Clean(dir)
	}
	dirs, projects := slices.Clone(l.dirs), maps.Clone(l.projects)
	l.dirs = slices.DeleteFunc(l.dirs, func(d string) bool { return d == real || d == filepath.Clean(dir) })
	delete(l.projects, real)
	delete(l.projects, filepath.Clean(dir))
	if err := l.commit(dirs, projects); err != nil {
		return nil, err
	}
	return l.snapshot(), nil
}

// commit saves the list and, when that fails, puts back what was about to change: riftd must not go on
// using a folder or a project setting that the config file does not have.
func (l *List) commit(dirs []string, projects map[string]settings) error {
	if err := l.save(); err != nil {
		l.dirs, l.projects = dirs, projects
		return err
	}
	return nil
}

// ChatRoot is where new chats get their folders; empty means riftd's default.
func (l *List) ChatRoot() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.chatRoot
}

// SetChatRoot changes where new chats get their folders; empty goes back to the default.
func (l *List) SetChatRoot(dir string) error {
	if dir != "" {
		if msg := writableDir(dir, "对话文件夹"); msg != "" {
			return &ChatRootError{msg}
		}
		dir = filepath.Clean(dir)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.chatRoot
	l.chatRoot = dir
	if err := l.save(); err != nil {
		l.chatRoot = old
		return err
	}
	return nil
}

// WorktreeRoot is where new git worktrees go; empty means riftd's default.
func (l *List) WorktreeRoot() string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.worktreeRoot
}

// SetWorktreeRoot changes where new git worktrees go; empty goes back to the default. A root inside a project, or
// holding one, is refused: the project's tasks could reach other tasks' worktrees, or shared users lose the project.
func (l *List) SetWorktreeRoot(dir string) error {
	if dir != "" {
		if msg := writableDir(dir, "worktree 位置"); msg != "" {
			return &WorktreeRootError{msg}
		}
		dir = filepath.Clean(dir)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if dir != "" {
		for _, p := range l.dirs {
			if Within(dir, "", []string{p}) || Within(p, "", []string{dir}) {
				return &WorktreeRootError{"worktree 位置不能在项目里，也不能包含项目：" + p}
			}
		}
	}
	old := l.worktreeRoot
	l.worktreeRoot = dir
	if err := l.save(); err != nil {
		l.worktreeRoot = old
		return err
	}
	return nil
}

// writableDir says why dir cannot hold the folders riftd makes, or "" when it can.
func writableDir(dir, what string) string {
	if !filepath.IsAbs(dir) {
		return what + "必须是绝对路径：" + dir
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return "找不到这个文件夹：" + dir
	}
	if !fi.IsDir() {
		return "这不是文件夹：" + dir
	}
	// Mode bits say nothing about ACLs or read-only mounts; only making a file here proves riftd can.
	probe, err := os.CreateTemp(dir, ".rift-*")
	if err != nil {
		return "这个文件夹不能写入，请换一个：" + dir
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return ""
}

// snapshot never returns nil: clients index the list, and nil would encode as null.
func (l *List) snapshot() []string {
	return append([]string{}, l.dirs...)
}

func (l *List) save() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	b, err := json.MarshalIndent(config{Workdirs: l.dirs, Projects: l.projects, ChatRoot: l.chatRoot, WorktreeRoot: l.worktreeRoot, ReadDirs: l.readDirs, AgentStartupEnv: l.agentStartupEnv}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp, l.path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// Projects lists every allowlisted directory with its settings, in list order.
func (l *List) Projects() []protocol.Project {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]protocol.Project, 0, len(l.dirs))
	for _, d := range l.dirs {
		out = append(out, l.project(d))
	}
	return out
}

// ProjectFor returns the project containing dir: the longest allowlisted directory it resolves into.
func (l *List) ProjectFor(dir string) (protocol.Project, bool) {
	real, ok := resolve(dir)
	if !ok {
		return protocol.Project{}, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	best := ""
	for _, d := range l.dirs {
		if (real == d || strings.HasPrefix(real, d+string(filepath.Separator))) && len(d) > len(best) {
			best = d
		}
	}
	if best == "" {
		return protocol.Project{}, false
	}
	return l.project(best), true
}

// DeviceAgentEnv returns a copy of this device's default startup environment scripts per agent.
func (l *List) DeviceAgentEnv() protocol.DeviceAgentEnv {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make(map[protocol.AgentKind]string, len(l.agentStartupEnv))
	for k, v := range l.agentStartupEnv {
		if strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	return protocol.DeviceAgentEnv{Agents: out}
}

// SetDeviceAgentEnv replaces this device's default startup environment scripts per agent.
func (l *List) SetDeviceAgentEnv(agents map[protocol.AgentKind]string) (protocol.DeviceAgentEnv, error) {
	clean := make(map[protocol.AgentKind]string, len(agents))
	for k, v := range agents {
		if !k.Valid() {
			return protocol.DeviceAgentEnv{}, &AgentEnvError{"不支持的 Agent：" + string(k)}
		}
		if strings.TrimSpace(v) != "" {
			clean[k] = v
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.agentStartupEnv
	l.agentStartupEnv = clean
	if err := l.save(); err != nil {
		l.agentStartupEnv = old
		return protocol.DeviceAgentEnv{}, err
	}
	return protocol.DeviceAgentEnv{Agents: maps.Clone(clean)}, nil
}

// EffectiveAgentEnv resolves the device default and project scripts for running kind in dir.
// When the matched project sets no_inherit for kind, deviceScript is returned empty.
func (l *List) EffectiveAgentEnv(dir string, kind protocol.AgentKind) (deviceScript, projectScript, projectPath string, noInherit bool) {
	real := ""
	if dir != "" {
		real, _ = resolve(dir)
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	deviceScript = strings.TrimSpace(l.agentStartupEnv[kind])
	if deviceScript != "" {
		deviceScript = l.agentStartupEnv[kind]
	}
	if real == "" {
		return deviceScript, "", "", false
	}
	best := ""
	for _, d := range l.dirs {
		if (real == d || strings.HasPrefix(real, d+string(filepath.Separator))) && len(d) > len(best) {
			best = d
		}
	}
	if best == "" {
		return deviceScript, "", "", false
	}
	projectPath = best
	cfg := l.projects[best].AgentStartupEnv[kind]
	noInherit = cfg.NoInherit
	if strings.TrimSpace(cfg.Script) != "" {
		projectScript = cfg.Script
	}
	if noInherit {
		deviceScript = ""
	}
	return deviceScript, projectScript, projectPath, noInherit
}

// UpdateProject replaces name and init script of an allowlisted directory, preserving agent_startup_env.
func (l *List) UpdateProject(dir, name, script string) (protocol.Project, error) {
	return l.UpdateProjectSettings(protocol.UpdateProjectRequest{Path: dir, Name: name, InitScript: script})
}

// UpdateProjectSettings replaces the settings of an allowlisted directory; an empty name restores the default.
// A nil req.AgentStartupEnv or req.Group keeps what the project has.
func (l *List) UpdateProjectSettings(req protocol.UpdateProjectRequest) (protocol.Project, error) {
	name := req.Name
	if name != "" {
		name = strings.TrimSpace(name)
		switch {
		case name == "":
			return protocol.Project{}, &NameError{"名称不能为空"}
		case utf8.RuneCountInString(name) > MaxNameLen:
			return protocol.Project{}, &NameError{fmt.Sprintf("名称最长 %d 个字", MaxNameLen)}
		}
	}
	var cleanEnv map[protocol.AgentKind]protocol.AgentStartupEnv
	if req.AgentStartupEnv != nil {
		cleanEnv = make(map[protocol.AgentKind]protocol.AgentStartupEnv, len(req.AgentStartupEnv))
		for k, v := range req.AgentStartupEnv {
			if !k.Valid() {
				return protocol.Project{}, &AgentEnvError{"不支持的 Agent：" + string(k)}
			}
			script := v.Script
			if strings.TrimSpace(script) == "" {
				script = ""
			}
			if script == "" && !v.NoInherit {
				continue
			}
			cleanEnv[k] = protocol.AgentStartupEnv{Script: script, NoInherit: v.NoInherit}
		}
		if len(cleanEnv) == 0 {
			cleanEnv = nil
		}
	}
	group, err := cleanGroup(req.Group)
	if err != nil {
		return protocol.Project{}, err
	}
	real, err := filepath.EvalSymlinks(req.Path)
	if err != nil {
		real = filepath.Clean(req.Path)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.dirs, real) {
		return protocol.Project{}, ErrNotProject
	}
	projects := maps.Clone(l.projects)
	envToSave := cleanEnv
	if req.AgentStartupEnv == nil {
		envToSave = maps.Clone(l.projects[real].AgentStartupEnv)
	}
	if req.Group == nil {
		group = l.projects[real].Group
	}
	s := l.projects[real]
	s.Name, s.InitScript, s.AgentStartupEnv, s.Group = name, req.InitScript, envToSave, group
	if req.DefaultBranch != nil {
		s.DefaultBranch = *req.DefaultBranch
	}
	l.put(real, s)
	if err := l.commit(l.dirs, projects); err != nil {
		return protocol.Project{}, err
	}
	return l.project(real), nil
}

// put replaces dir's settings, keeping none for a project without any. Caller holds l.mu.
func (l *List) put(dir string, s settings) {
	if s.empty() {
		delete(l.projects, dir)
	} else {
		l.projects[dir] = s
	}
}

// change edits the settings of the project at dir and saves them.
func (l *List) change(dir string, edit func(*settings)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.dirs, dir) {
		return ErrNotProject
	}
	projects := maps.Clone(l.projects)
	s := l.projects[dir]
	edit(&s)
	l.put(dir, s)
	return l.commit(l.dirs, projects)
}

// SetName gives the project at dir a name, or with none that of its folder again.
func (l *List) SetName(dir, name string) error {
	return l.change(dir, func(s *settings) { s.Name = name })
}

// MarkMultiRepo makes the project at dir a project group whatever is in it, with its default branch.
func (l *List) MarkMultiRepo(dir, defaultBranch string) error {
	return l.change(dir, func(s *settings) { s.MultiRepo, s.DefaultBranch = true, defaultBranch })
}

// PutClones notes repositories the project group at dir has to download, replacing those of the same name.
func (l *List) PutClones(dir string, add []Clone) error {
	return l.change(dir, func(s *settings) {
		s.Clones = slices.DeleteFunc(slices.Clone(s.Clones), func(c Clone) bool {
			return slices.ContainsFunc(add, func(a Clone) bool { return a.Name == c.Name })
		})
		s.Clones = append(s.Clones, add...)
	})
}

// DropClone forgets a repository that is downloaded or no longer wanted.
func (l *List) DropClone(dir, name string) error {
	return l.change(dir, func(s *settings) {
		s.Clones = slices.DeleteFunc(slices.Clone(s.Clones), func(c Clone) bool { return c.Name == name })
	})
}

// Clones lists what each project group still has to download, by its path.
func (l *List) Clones() map[string][]Clone {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := map[string][]Clone{}
	for dir, s := range l.projects {
		if len(s.Clones) > 0 && slices.Contains(l.dirs, dir) {
			out[dir] = slices.Clone(s.Clones)
		}
	}
	return out
}

// cleanGroup checks how a project is to be grouped and drops what that way does not use; nil for GroupAuto.
func cleanGroup(g *protocol.ProjectGroup) (*protocol.ProjectGroup, error) {
	switch {
	case g == nil || g.Mode == protocol.GroupAuto:
		return nil, nil
	case g.Mode == protocol.GroupAlone:
		return &protocol.ProjectGroup{Mode: g.Mode}, nil
	case g.Mode != protocol.GroupWith:
		return nil, &GroupError{"不支持的分组方式：" + string(g.Mode)}
	case g.DeviceID == "" || !filepath.IsAbs(g.Path):
		return nil, &GroupError{"请选择要和哪个项目放在一组"}
	}
	return &protocol.ProjectGroup{Mode: g.Mode, DeviceID: g.DeviceID, Path: filepath.Clean(g.Path)}, nil
}

// project is called with l.mu held.
func (l *List) project(dir string) protocol.Project {
	s := l.projects[dir]
	p := protocol.Project{Path: dir, Name: s.Name, InitScript: s.InitScript, Group: protocol.ProjectGroup{Mode: protocol.GroupAuto},
		MultiRepo: s.MultiRepo, DefaultBranch: s.DefaultBranch}
	if s.Group != nil {
		p.Group = *s.Group
	}
	if len(s.AgentStartupEnv) > 0 {
		p.AgentStartupEnv = maps.Clone(s.AgentStartupEnv)
	}
	if p.Name == "" {
		p.Name, p.DefaultName = filepath.Base(dir), true
	}
	return p
}

// Allowed reports whether p (relative paths are taken from base) resolves inside an allowlisted directory.
func (l *List) Allowed(p, base string) bool {
	real, ok := resolveFrom(p, base)
	if !ok {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return inside(real, l.dirs)
}

// ReadDirs lists the directories the owner let tasks read without being projects (decision 0115).
func (l *List) ReadDirs() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]string{}, l.readDirs...)
}

// AddReadDir remembers dir, resolved, as a read-only directory.
func (l *List) AddReadDir(dir string) ([]string, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("目录必须是绝对路径：%s", dir)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("目录不存在：%s", dir)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("不是目录：%s", dir)
	}
	if real == string(filepath.Separator) {
		return nil, fmt.Errorf("不能允许读取整个磁盘")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.readDirs, real) {
		old := l.readDirs
		l.readDirs = append(slices.Clone(old), real)
		slices.Sort(l.readDirs)
		if err := l.save(); err != nil {
			l.readDirs = old
			return nil, err
		}
	}
	return append([]string{}, l.readDirs...), nil
}

// RemoveReadDir forgets dir as a read-only directory.
func (l *List) RemoveReadDir(dir string) ([]string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		real = filepath.Clean(dir)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.readDirs
	l.readDirs = slices.DeleteFunc(slices.Clone(old), func(d string) bool { return d == real || d == filepath.Clean(dir) })
	if err := l.save(); err != nil {
		l.readDirs = old
		return nil, err
	}
	return append([]string{}, l.readDirs...), nil
}

// Readable reports whether p (relative paths are taken from base) resolves inside a read-only directory.
func (l *List) Readable(p, base string) bool {
	real, ok := resolveFrom(p, base)
	if !ok {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return inside(real, l.readDirs)
}

// Within reports whether p (relative paths are taken from base) resolves inside one of roots, resolved the same way.
func Within(p, base string, roots []string) bool {
	real, ok := resolveFrom(p, base)
	if !ok {
		return false
	}
	var dirs []string
	for _, r := range roots {
		if !filepath.IsAbs(r) {
			continue
		}
		if d, ok := resolve(filepath.Clean(r)); ok {
			dirs = append(dirs, d)
		}
	}
	return inside(real, dirs)
}

func resolveFrom(p, base string) (string, bool) {
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		p = base + string(filepath.Separator) + p
	}
	return resolve(p)
}

func inside(real string, dirs []string) bool {
	for _, d := range dirs {
		if real == d || strings.HasPrefix(real, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// resolve follows symlinks through the longest existing prefix. Lexical cleaning before that would be
// unsafe ("allowed/link/../x" is not "allowed/x"), so ".." is only accepted where the OS resolves it.
func resolve(p string) (string, bool) {
	parts := strings.Split(p, string(filepath.Separator))
	for i := len(parts); i > 0; i-- {
		prefix := strings.Join(parts[:i], string(filepath.Separator))
		if prefix == "" {
			prefix = string(filepath.Separator)
		}
		real, err := filepath.EvalSymlinks(prefix)
		if err != nil {
			continue
		}
		rest := parts[i:]
		if slices.Contains(rest, "..") {
			return "", false
		}
		return filepath.Join(append([]string{real}, rest...)...), true
	}
	return "", false
}

// maxFolders bounds one listing; nobody picks a project out of more.
const maxFolders = 1000

// Folders lists the visible folders directly inside dir, or inside home when dir is empty, so a project can be picked there.
func Folders(dir, home string) (protocol.FolderList, error) {
	if dir == "" {
		dir = home
	}
	if !filepath.IsAbs(dir) {
		return protocol.FolderList{}, fmt.Errorf("文件夹必须是绝对路径：%s", dir)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return protocol.FolderList{}, fmt.Errorf("文件夹不存在：%s", dir)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return protocol.FolderList{}, fmt.Errorf("不是文件夹：%s", dir)
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return protocol.FolderList{}, fmt.Errorf("读不了这个文件夹：%s", dir)
	}
	out := protocol.FolderList{Path: real, Dirs: []protocol.Folder{}}
	if parent := filepath.Dir(real); parent != real {
		out.Parent = parent
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(real, e.Name())
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			continue
		}
		out.Dirs = append(out.Dirs, protocol.Folder{Name: e.Name(), Path: p})
		if len(out.Dirs) == maxFolders {
			break
		}
	}
	return out, nil
}
