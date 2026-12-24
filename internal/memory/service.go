package memory

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"rift/internal/protocol"
)

const (
	maxPerScope = 300
	maxFound    = 20
)

// UserScope holds what applies to the user in every project.
const UserScope = "user"

const (
	repoPrefix   = "repo:"
	folderPrefix = "dir:"
)

// RepoScope is the project in dir of the repository at remote, the same on every device that has it.
func RepoScope(remote, dir string) string { return repoPrefix + remote + "#" + dir }

// FolderScope is a project that is in no repository with an address. Nothing says which folder of another device would
// be the same project, so it stays here.
func FolderScope(path string) string { return folderPrefix + path }

// Shareable is whether other devices can have the scope too.
func Shareable(scope string) bool {
	return scope == UserScope || strings.HasPrefix(scope, repoPrefix)
}

// Error is a failure in words for the user or the agent, with the HTTP status to answer. Its first line never holds
// text of a memory.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

var errGone = &Error{http.StatusNotFound, ErrNotFound.Error()}

// Writer is the task a change comes from.
type Writer struct {
	TaskID    string
	TaskTitle string
}

// Service is what this device remembers.
type Service struct {
	Store *Store
	// Self is this device's id in the account; "" while logged out.
	Self func() string
	// Known maps the values of this device's variables to their names: none may be remembered.
	Known func() (map[string]string, error)
	// Home is the user's home directory, where Claude Code keeps its own memories.
	Home string

	// mu covers every read-then-write of Store.
	mu sync.Mutex
}

// Agent does what a task's agent asks for. It reaches the memories of project, "" for a chat, and the user's own.
// note is set when something changed.
func (s *Service) Agent(ctx context.Context, project string, req protocol.AgentMemoryRequest, w Writer) (text string, note *protocol.MemoryNote, err error) {
	switch req.Action {
	case protocol.MemorySave:
		return s.save(ctx, project, req, w)
	case protocol.MemoryRead:
		m, err := s.get(ctx, project, req.ID)
		if err != nil {
			return "", nil, err
		}
		return describe(m), nil, nil
	case protocol.MemorySearch:
		text, err := s.search(ctx, project, req.Query)
		return text, nil, err
	case protocol.MemoryDelete:
		return s.remove(ctx, project, req.ID, w)
	}
	return "", nil, &Error{http.StatusBadRequest, "不认识的操作"}
}

func scopesOf(project string) []string {
	if project == "" {
		return []string{UserScope}
	}
	return []string{project, UserScope}
}

// get answers the same for a memory of another project as for one that does not exist.
func (s *Service) get(ctx context.Context, project, id string) (protocol.Memory, error) {
	m, err := s.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) || err == nil && (m.Deleted || !slices.Contains(scopesOf(project), m.Scope)) {
		return protocol.Memory{}, errGone
	}
	return m, err
}

func (s *Service) save(ctx context.Context, project string, req protocol.AgentMemoryRequest, w Writer) (string, *protocol.MemoryNote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prev *protocol.Memory
	next, change := protocol.Memory{ID: "m_" + randomID()}, protocol.MemoryCreated
	if req.ID != "" {
		m, err := s.get(ctx, project, req.ID)
		if err != nil {
			return "", nil, err
		}
		if req.Version != version(m) {
			why := "这条记忆读取之后已经改过，没有保存。请在最新内容上改，并带上它的 version："
			if req.Version == "" {
				why = "修改记忆要带上 version，没有保存。先看最新内容："
			}
			return "", nil, &Error{http.StatusConflict, why + "\n" + describe(m)}
		}
		prev, next, change = &m, m, protocol.MemoryUpdated
	} else {
		switch {
		case req.Scope == protocol.MemoryScopeUser:
			next.Scope = UserScope
		case req.Scope != protocol.MemoryScopeProject:
			return "", nil, &Error{http.StatusBadRequest, "scope 只能是 project 或 user"}
		case project == "":
			return "", nil, &Error{http.StatusBadRequest, "对话不属于任何项目，只能存用户的偏好（scope 用 user）"}
		default:
			next.Scope = project
		}
		if err := s.room(ctx, next.Scope); err != nil {
			return "", nil, err
		}
	}
	next.Title, next.Summary, next.Body = oneLine(req.Title), oneLine(req.Summary), strings.TrimSpace(req.Body)
	if err := s.check(next); err != nil {
		return "", nil, err
	}
	next, err := s.write(ctx, next, prev, w)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("已记住：%s（编号：%s，版本：%s）", next.Title, next.ID, version(next)), noteOf(next, next.Title, change), nil
}

// room refuses one more memory in a scope that is full.
func (s *Service) room(ctx context.Context, scope string) error {
	all, err := s.Store.List(ctx, scope, false)
	if err != nil {
		return err
	}
	if len(all) >= maxPerScope {
		return &Error{http.StatusConflict, fmt.Sprintf("这里已经有 %d 条记忆，存不下了。请先合并相近的或删掉过时的", maxPerScope)}
	}
	return nil
}

// check refuses what must not be kept: too long, or with something in it that looks like a credential.
func (s *Service) check(m protocol.Memory) error {
	if err := Validate(m); err != nil {
		return &Error{http.StatusBadRequest, err.Error() + "。没有保存"}
	}
	known, err := s.Known()
	if err != nil {
		return &Error{http.StatusConflict, "没有保存：暂时不能检查里面有没有环境变量的值"}
	}
	if why := Secret(m.Title+"\n"+m.Summary+"\n"+m.Body, known); why != "" {
		return &Error{http.StatusUnprocessableEntity, "没有保存：" + why}
	}
	return nil
}

// write stores m, changed from prev, as written by this device now. Caller holds s.mu.
func (s *Service) write(ctx context.Context, m protocol.Memory, prev *protocol.Memory, w Writer) (protocol.Memory, error) {
	device := s.Self()
	if device == "" {
		var err error
		if device, err = s.Store.LocalID(ctx); err != nil {
			return m, err
		}
	}
	m.TaskID, m.TaskTitle, m.UpdatedAt = w.TaskID, w.TaskTitle, s.Store.now().UTC().Format(timeFormat)
	m = Stamp(m, device)
	return m, s.Store.Put(ctx, m, prev, false)
}

func (s *Service) remove(ctx context.Context, project, id string, w Writer) (string, *protocol.MemoryNote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(ctx, project, id)
	if err != nil {
		return "", nil, err
	}
	gone := m
	gone.Title, gone.Summary, gone.Body, gone.Deleted = "", "", "", true
	if gone, err = s.write(ctx, gone, &m, w); err != nil {
		return "", nil, err
	}
	return "已删除：" + m.Title, noteOf(gone, m.Title, protocol.MemoryDeleted), nil
}

func noteOf(m protocol.Memory, title string, change protocol.MemoryChange) *protocol.MemoryNote {
	return &protocol.MemoryNote{ID: m.ID, Scope: m.Scope, Title: title, Change: change}
}

// search finds the memories with every word of query in them, those with it in the title first. No words find all.
func (s *Service) search(ctx context.Context, project, query string) (string, error) {
	words := strings.Fields(strings.ToLower(query))
	type hit struct {
		m     protocol.Memory
		place int
	}
	var hits []hit
	for _, scope := range scopesOf(project) {
		all, err := s.Store.List(ctx, scope, false)
		if err != nil {
			return "", err
		}
		for _, m := range all {
			place := 0
			title, summary, body := strings.ToLower(m.Title), strings.ToLower(m.Summary), strings.ToLower(m.Body)
		word:
			for _, w := range words {
				switch {
				case strings.Contains(title, w):
				case strings.Contains(summary, w):
					place = max(place, 1)
				case strings.Contains(body, w):
					place = max(place, 2)
				default:
					place = -1
					break word
				}
			}
			if place >= 0 {
				hits = append(hits, hit{m, place})
			}
		}
	}
	if len(hits) == 0 {
		return "没有找到相关的记忆", nil
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(a.place, b.place) })
	var b strings.Builder
	fmt.Fprintf(&b, "找到 %d 条，用 read_memory 看全文：", len(hits))
	for i, h := range hits {
		if i == maxFound {
			fmt.Fprintf(&b, "\n还有 %d 条没有列出，请换更具体的词。", len(hits)-i)
			break
		}
		fmt.Fprintf(&b, "\n%s", entry(h.m))
	}
	return b.String(), nil
}

// entry is a memory's one line in a list.
func entry(m protocol.Memory) string {
	// One that came from another device may hold line breaks this device would not have stored.
	line := "- [" + m.ID + "] " + oneLine(m.Title)
	if m.Summary != "" {
		line += "：" + oneLine(m.Summary)
	}
	return line
}

// describe is a memory in full, as an agent reads it.
func describe(m protocol.Memory) string {
	whose := "这个项目"
	if m.Scope == UserScope {
		whose = "用户在所有项目里的偏好"
	}
	day, _, _ := strings.Cut(m.UpdatedAt, "T")
	return fmt.Sprintf("标题：%s\n摘要：%s\n范围：%s\n编号：%s\n版本：%s\n最后修改：%s\n\n%s", m.Title, m.Summary, whose, m.ID, version(m), day, m.Body)
}

// version names one content of a memory; N alone does not, as two devices can reach the same count.
func version(m protocol.Memory) string { return fmt.Sprintf("%d.%s", m.N, m.By) }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func randomID() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Adopt gives a project's memories to the repository its folder has become part of.
func (s *Service) Adopt(ctx context.Context, folder, repo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Store.Rescope(ctx, folder, repo)
}

// Forget drops everything: another account is taking over this device.
func (s *Service) Forget(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Store.DeleteAll(ctx)
}
