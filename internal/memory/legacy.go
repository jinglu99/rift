package memory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"rift/internal/protocol"
)

const (
	legacyIndex = "MEMORY.md"
	// maxLegacyFile is more than a memory can hold in any script, so a bigger one is only named, not read.
	maxLegacyFile = 64 << 10
	// maxDirName is where Claude Code cuts a project's folder name and adds a hash.
	maxDirName = 200
)

var (
	notInDirName = regexp.MustCompile(`[^a-zA-Z0-9]`)
	indexEntry   = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+\.md)\)`)
)

// legacyDirs are the folders where Claude Code itself keeps the memories of the projects at paths.
func (s *Service) legacyDirs(paths []string) []string {
	root := filepath.Join(s.Home, ".claude", "projects")
	var out []string
	for _, p := range paths {
		name := notInDirName.ReplaceAllString(p, "-")
		dirs := []string{filepath.Join(root, name)}
		if len(name) > maxDirName {
			dirs, _ = filepath.Glob(filepath.Join(root, name[:maxDirName]+"-*"))
		}
		for _, d := range dirs {
			d = filepath.Join(d, "memory")
			if fi, err := os.Stat(d); err == nil && fi.IsDir() && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

// legacyFiles are the names of the memories in dir, not of its table of contents.
func legacyFiles(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		// A link could lead anywhere, and what is imported goes to other devices.
		if n := e.Name(); e.Type().IsRegular() && strings.HasSuffix(n, ".md") && !strings.HasPrefix(n, ".") && n != legacyIndex {
			if fi, err := e.Info(); err == nil && fi.Size() > 0 {
				out = append(out, n)
			}
		}
	}
	return out
}

// LegacyPending is whether Claude Code has memories of the project at paths, its own path first, that the user has not
// decided about.
func (s *Service) LegacyPending(ctx context.Context, paths []string) (bool, error) {
	for _, dir := range s.legacyDirs(paths) {
		if len(legacyFiles(dir)) == 0 {
			continue
		}
		done, err := s.Store.LegacyDone(ctx, dir, paths[0])
		if err != nil || !done {
			return !done && err == nil, err
		}
	}
	return false, nil
}

type legacyMemory struct {
	protocol.LegacyMemory
	body string
}

// readLegacy reads every memory in dir; one that cannot be imported says why.
func (s *Service) readLegacy(dir string) ([]legacyMemory, error) {
	titles := map[string]string{}
	if index, err := os.ReadFile(filepath.Join(dir, legacyIndex)); err == nil {
		for _, m := range indexEntry.FindAllStringSubmatch(string(index), -1) {
			titles[m[2]] = m[1]
		}
	}
	var out []legacyMemory
	for _, name := range legacyFiles(dir) {
		m := legacyMemory{LegacyMemory: protocol.LegacyMemory{File: name, Title: strings.TrimSuffix(name, ".md"), Scope: protocol.MemoryScopeProject}}
		path := filepath.Join(dir, name)
		if fi, err := os.Lstat(path); err != nil || fi.Size() > maxLegacyFile {
			m.Problem = "文件太大，放不进一条记忆"
			out = append(out, m)
			continue
		}
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read a memory of Claude Code: %w", err)
		}
		head, body := splitHeader(string(b))
		m.body = strings.TrimSpace(body)
		if first, rest, _ := strings.Cut(m.body, "\n"); strings.HasPrefix(first, "# ") && head["name"] == "" {
			m.Title, m.body = strings.TrimSpace(first[2:]), strings.TrimSpace(rest)
		}
		for _, t := range []string{head["name"], titles[name]} {
			if t != "" {
				m.Title = t
			}
		}
		if head["type"] == "user" {
			m.Scope = protocol.MemoryScopeUser
		}
		m.Title, m.Summary = cut(oneLine(m.Title), maxTitle), cut(oneLine(head["description"]), maxSummary)
		err = s.check(protocol.Memory{Title: m.Title, Summary: m.Summary, Body: m.body}, false)
		if said := (*Error)(nil); errors.As(err, &said) {
			m.Problem = said.Msg
		}
		out = append(out, m)
	}
	return out, nil
}

// splitHeader takes the lines "key: value" between two lines of dashes off text, whatever level they are at. Without
// the second there is no header.
func splitHeader(text string) (head map[string]string, body string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil, text
	}
	lines, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return nil, text
	}
	head = map[string]string{}
	for l := range strings.Lines(lines) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), ":")
		v = strings.TrimSpace(v)
		if q, err := strconv.Unquote(v); err == nil {
			v = q
		}
		head[k] = v
	}
	return head, body
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// Legacy lists what Claude Code itself remembers of the project at paths.
func (s *Service) Legacy(ctx context.Context, paths []string, project string) (protocol.LegacyProject, error) {
	out := protocol.LegacyProject{Done: true, Memories: []protocol.LegacyMemory{}}
	for _, dir := range s.legacyDirs(paths) {
		ms, err := s.readLegacy(dir)
		if err != nil {
			return out, err
		}
		for _, m := range ms {
			out.Memories = append(out.Memories, m.LegacyMemory)
		}
		done, err := s.Store.LegacyDone(ctx, dir, paths[0])
		if err != nil {
			return out, err
		}
		out.Done = out.Done && (done || len(ms) == 0)
	}
	return out, nil
}

// ImportLegacy copies the named ones into project or the user's own, and settles what is left: no files means the user
// wants none. Claude Code's files stay as they are.
func (s *Service) ImportLegacy(ctx context.Context, paths []string, project string, files []string) (protocol.ImportMemoriesResponse, error) {
	resp := protocol.ImportMemoriesResponse{Refused: []protocol.LegacyMemory{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	dirs := s.legacyDirs(paths)
	for _, dir := range dirs {
		ms, err := s.readLegacy(dir)
		if err != nil {
			return resp, err
		}
		for _, m := range ms {
			if !slices.Contains(files, m.File) {
				continue
			}
			if m.Problem != "" {
				resp.Refused = append(resp.Refused, m.LegacyMemory)
				continue
			}
			added, err := s.importOne(ctx, m, project)
			var said *Error
			if errors.As(err, &said) {
				m.Problem = said.Msg
				resp.Refused = append(resp.Refused, m.LegacyMemory)
				continue
			}
			if err != nil {
				return resp, err
			}
			if added {
				resp.Imported++
			}
		}
	}
	for _, dir := range dirs {
		if err := s.Store.SettleLegacy(ctx, dir, paths[0]); err != nil {
			return resp, err
		}
	}
	return resp, nil
}

// importOne adds m unless it is there already. Its id follows from what it says, so importing it on two devices that
// share the project makes one memory of it.
func (s *Service) importOne(ctx context.Context, m legacyMemory, project string) (added bool, err error) {
	next := protocol.Memory{Scope: project, Title: m.Title, Summary: m.Summary, Body: m.body}
	if m.Scope == protocol.MemoryScopeUser {
		next.Scope = UserScope
	}
	sum := sha256.Sum256([]byte(next.Scope + "\x00" + m.File + "\x00" + m.Title + "\x00" + m.Summary + "\x00" + m.body))
	next.ID = "m_" + hex.EncodeToString(sum[:9])
	prev, err := s.Store.Get(ctx, next.ID)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return false, err
	case !prev.Deleted:
		return false, nil
	default:
		next.Clock = prev.Clock
	}
	if err := s.room(ctx, next.Scope); err != nil {
		return false, err
	}
	_, err = s.write(ctx, next, nil, Writer{})
	return err == nil, err
}
