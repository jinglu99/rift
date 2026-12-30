package tasks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

const (
	// maxRules is the longest rules file that is read or written.
	maxRules = 256 << 10
	// rulesTemp starts the name a rules file is written under until it is complete.
	rulesTemp = ".rift-rules-"
)

// rulesNow is a rules file as it is on disk; the zero value is none.
type rulesNow struct {
	found bool
	data  []byte
	mode  fs.FileMode
	at    time.Time
}

func (n rulesNow) version() string {
	if !n.found {
		return ""
	}
	sum := sha256.Sum256(n.data)
	return hex.EncodeToString(sum[:])
}

// rulesRoot opens the top folder of the project group at path, which has to be named exactly as the project list does.
func (m *Manager) rulesRoot(path string) (*os.Root, error) {
	p, ok := m.opt.Workdirs.ProjectFor(path)
	if !ok || p.Path != path {
		return nil, workdirs.ErrNotProject
	}
	if _, group := m.groupRepos(path); !group {
		return nil, &UserError{"只有项目组能在这里写规范"}
	}
	r, err := os.OpenRoot(path)
	if err != nil {
		return nil, &UserError{"打不开项目组的文件夹：" + path}
	}
	return r, nil
}

// readRules reads one of the two files. A file riftd leaves alone gives a UserError that says why.
func readRules(r *os.Root, name string) (rulesNow, error) {
	var none rulesNow
	blocked := func(why string) (rulesNow, error) { return none, &UserError{name + " " + why} }
	was, err := r.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return none, nil
	case err != nil:
		return blocked("读不出来，请检查它的权限")
	case was.Mode()&fs.ModeSymlink != 0:
		return blocked("是符号链接，Rift 不读也不改它指向的文件")
	case !was.Mode().IsRegular():
		return blocked("不是普通文件，Rift 不读也不改")
	}
	// Not to wait for a pipe swapped in since.
	f, err := r.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrPermission) {
		return blocked("没有权限读，请检查它的权限")
	} else if err != nil {
		return blocked("读不出来，请稍后再试")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(was, st) {
		return blocked("刚刚被换掉了，请重新读取")
	}
	// Renaming over one of its names would split it in two, and the other may be anywhere.
	if sys, ok := st.Sys().(*syscall.Stat_t); ok && sys.Nlink > 1 {
		return blocked("和别处的文件是同一份（硬链接），Rift 不读也不改")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRules+1))
	switch {
	case err != nil:
		return blocked("读不出来，请稍后再试")
	case len(data) > maxRules:
		return blocked("超过 256 KB，太长了，Rift 不读也不改")
	case !isRulesText(data):
		return blocked("不是文字文件，Rift 不读也不改")
	}
	return rulesNow{found: true, data: data, mode: st.Mode().Perm(), at: st.ModTime()}, nil
}

func isRulesText(b []byte) bool { return utf8.Valid(b) && bytes.IndexByte(b, 0) < 0 }

func ruleFile(name string, now rulesNow, err error) (protocol.RuleFile, error) {
	var ue *UserError
	switch {
	case errors.As(err, &ue):
		return protocol.RuleFile{Name: name, State: protocol.RuleFileBlocked, Problem: ue.Msg}, nil
	case err != nil:
		return protocol.RuleFile{}, err
	case !now.found:
		return protocol.RuleFile{Name: name, State: protocol.RuleFileMissing}, nil
	}
	return protocol.RuleFile{Name: name, State: protocol.RuleFileReady, Text: string(now.data), Version: now.version(),
		ChangedAt: now.at.UTC().Format(time.RFC3339)}, nil
}

// ProjectRules reads the rules of the project group at path.
func (m *Manager) ProjectRules(_ context.Context, path string) (protocol.ProjectRules, error) {
	r, err := m.rulesRoot(path)
	if err != nil {
		return protocol.ProjectRules{}, err
	}
	defer r.Close()
	// A file just being made has two names for a moment.
	m.rulesMu.Lock()
	defer m.rulesMu.Unlock()
	return rulesIn(r, path)
}

func rulesIn(r *os.Root, path string) (protocol.ProjectRules, error) {
	out := protocol.ProjectRules{Path: path}
	now, err := readRules(r, protocol.RulesAgents)
	if out.Agents, err = ruleFile(protocol.RulesAgents, now, err); err != nil {
		return out, err
	}
	now, err = readRules(r, protocol.RulesClaude)
	if out.Claude, err = ruleFile(protocol.RulesClaude, now, err); err != nil {
		return out, err
	}
	if out.ClaudeUses = agentsUse(out.Claude.Text, path); out.ClaudeUses == "" {
		if to, err := r.Readlink(protocol.RulesClaude); err == nil && filepath.Clean(to) == protocol.RulesAgents {
			out.ClaudeUses = protocol.UseSame
		}
	}
	return out, nil
}

// agentsUse is what a CLAUDE.md in dir that holds text makes of the AGENTS.md there.
func agentsUse(text, dir string) protocol.AgentsUse {
	home, _ := os.UserHomeDir()
	words := strings.Fields(strings.TrimPrefix(text, "\ufeff"))
	switch {
	case len(words) == 1 && namesAgents(words[0], dir, home):
		return protocol.UseOnly
	case namesAgents(text, dir, home):
		return protocol.UseAlso
	}
	return ""
}

// onlyNamesAgents is whether the CLAUDE.md of the project group in dir does nothing but name the AGENTS.md there.
func onlyNamesAgents(dir string) bool {
	if fi, err := os.Stat(filepath.Join(dir, protocol.RulesAgents)); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer r.Close()
	now, err := readRules(r, protocol.RulesClaude)
	return err == nil && agentsUse(string(now.data), dir) == protocol.UseOnly
}

// SaveProjectRules writes one rules file of a project group, only over what the user was shown (decision 0283).
func (m *Manager) SaveProjectRules(_ context.Context, req protocol.SaveRulesRequest) (protocol.ProjectRules, error) {
	var none protocol.ProjectRules
	if req.File != protocol.RulesAgents && req.File != protocol.RulesClaude {
		return none, &UserError{"只能写 AGENTS.md 和 CLAUDE.md"}
	}
	r, err := m.rulesRoot(req.Path)
	if err != nil {
		return none, err
	}
	defer r.Close()
	m.rulesMu.Lock()
	defer m.rulesMu.Unlock()
	now, err := readRules(r, req.File)
	if err != nil {
		return none, err
	}
	data := []byte(req.Text)
	if crlf(now.data) && !bytes.Contains(data, []byte("\r")) {
		data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
	}
	if now.found && bytes.Equal(data, now.data) {
		// Also the answer to a save that worked, but whose answer got lost.
		return rulesIn(r, req.Path)
	}
	if now.version() != req.Version {
		return none, rulesChanged(req.File)
	}
	empty := strings.TrimSpace(req.Text) == ""
	switch {
	case empty && !now.found:
		return none, &UserError{"还没有写内容"}
	case empty && !req.Clear:
		return none, &ConflictError{Msg: "这样会清空 " + req.File + "，请先确认", Code: protocol.ErrorRulesEmpty}
	}
	if len(data) > maxRules {
		return none, &UserError{"内容超过 256 KB，太长了，没有保存"}
	}
	if !isRulesText(data) {
		return none, &UserError{"内容里有不是文字的字符，没有保存"}
	}
	if err := putRules(r, req.File, data, now); err != nil {
		return none, err
	}
	return rulesIn(r, req.Path)
}

func rulesChanged(name string) error {
	return &ConflictError{Msg: name + " 在你打开之后被改过，没有保存。请重新读取，看过现在的内容再存", Code: protocol.ErrorRulesChanged}
}

// crlf is whether every line of b ends the way Windows ends them, which a text field does not keep.
func crlf(b []byte) bool {
	n := bytes.Count(b, []byte("\n"))
	return n > 0 && n == bytes.Count(b, []byte("\r\n"))
}

// putRules writes data beside the file called name and then has it take that name, unless the file is not now any more.
func putRules(r *os.Root, name string, data []byte, now rulesNow) error {
	failed := func(err error) error {
		if errors.Is(err, fs.ErrPermission) {
			return &UserError{"没有权限在项目组的文件夹里写 " + name}
		}
		if errors.Is(err, syscall.ENOSPC) {
			return &UserError{"磁盘满了，" + name + " 没有保存"}
		}
		return fmt.Errorf("write %s: %w", name, err)
	}
	mode := fs.FileMode(0o644)
	if now.found {
		mode = now.mode
		// Taking its name needs no leave to write the file itself.
		f, err := r.OpenFile(name, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if errors.Is(err, fs.ErrPermission) {
			return &UserError{name + " 是只读的，没有保存"}
		} else if err != nil {
			return rulesChanged(name)
		}
		f.Close()
	}
	tmp := rulesTemp + name
	if err := r.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failed(err)
	}
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return failed(err)
	}
	defer r.Remove(tmp)
	_, err = f.Write(data)
	if err == nil && now.found {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return failed(err)
	}
	if !now.found {
		// Unlike a rename, a link never takes the place of a file.
		err := r.Link(tmp, name)
		if errors.Is(err, fs.ErrExist) {
			return rulesChanged(name)
		}
		if err == nil {
			return nil
		}
		// Some disks have no links; there the look below has to do.
	}
	if again, err := readRules(r, name); err != nil || again.version() != now.version() {
		return rulesChanged(name)
	}
	if err := r.Rename(tmp, name); err != nil {
		return failed(err)
	}
	return nil
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	codeFence   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

// namesAgents is whether Claude Code reads AGENTS.md in dir along with a CLAUDE.md there that holds text: it does with
// what is written as @path, but not in code or comments. In doubt it is false, which only has both files shown.
func namesAgents(text, dir, home string) bool {
	var plain []string
	fence := ""
	for line := range strings.Lines(htmlComment.ReplaceAllString(text, " ")) {
		line = strings.TrimRight(line, "\r\n")
		if g := codeFence.FindStringSubmatch(line); g != nil {
			if fence == "" {
				fence = g[1]
			} else if strings.HasPrefix(g[1], fence) && strings.TrimSpace(line) == g[1] {
				fence = ""
			}
			continue
		}
		if fence == "" && !strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "\t") {
			plain = append(plain, withoutCode(line))
		}
	}
	for _, word := range strings.Fields(strings.Join(plain, "\n")) {
		to, ok := strings.CutPrefix(word, "@")
		if !ok {
			continue
		}
		if rest, ok := strings.CutPrefix(to, "~/"); ok {
			to = filepath.Join(home, rest)
		} else if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		if filepath.Clean(to) == filepath.Join(dir, protocol.RulesAgents) {
			return true
		}
	}
	return false
}

// withoutCode is line with what is between backquotes left out; as many end it as began it.
func withoutCode(line string) string {
	var out strings.Builder
	for {
		at := strings.IndexByte(line, '`')
		if at < 0 {
			return out.String() + line
		}
		out.WriteString(line[:at])
		line = line[at:]
		n := len(line) - len(strings.TrimLeft(line, "`"))
		mark, rest := line[:n], line[n:]
		end := -1
		for i := 0; i < len(rest); {
			if rest[i] != '`' {
				i++
				continue
			}
			run := len(rest[i:]) - len(strings.TrimLeft(rest[i:], "`"))
			if run == n {
				end = i
				break
			}
			i += run
		}
		if end < 0 {
			out.WriteString(mark)
			line = rest
			continue
		}
		out.WriteString("x")
		line = rest[end+n:]
	}
}
