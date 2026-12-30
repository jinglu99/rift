package memory

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	// manyPerScope is when an agent is told to put some together. Devices that begin to share a scope can bring any
	// number, so only what this device wrote itself is bounded, and nothing new is refused for what came from others.
	manyPerScope = 300
	maxPerDevice = 1000
	maxFound     = 20
)

// UserScope holds what applies to the user in every project.
const UserScope = "user"

const (
	repoPrefix     = "repo:"
	folderPrefix   = "dir:"
	categoryPrefix = "cat:"
)

// RepoScope is the project in dir of the repository at remote, the same on every device that has it.
func RepoScope(remote, dir string) string { return repoPrefix + remote + "#" + dir }

// RepoOf is the repository a scope is about, and where in it the project is.
func RepoOf(scope string) (remote, dir string, ok bool) {
	rest, ok := strings.CutPrefix(scope, repoPrefix)
	remote, dir, _ = strings.Cut(rest, "#")
	return remote, dir, ok
}

// FolderScope is a project that is in no repository with an address. Nothing says which folder of another device would
// be the same project, so it stays here.
func FolderScope(path string) string { return folderPrefix + path }

// CategoryScope holds what applies to all projects of a category. The devices its business may be done on share it.
func CategoryScope(id string) string { return categoryPrefix + id }

// CategoryOf is the category whose scope this is.
func CategoryOf(scope string) (id string, ok bool) { return strings.CutPrefix(scope, categoryPrefix) }

// Reach is whose memories an agent gets at besides the user's own; nothing else exists for it.
type Reach struct {
	// Project and Category are scopes; empty when it is in none.
	Project  string
	Category string
	// Before is what the project's folder remembered until it got its repository, where the user has not put the two
	// together yet; it can be read, and stays on this device.
	Before string
	// Others are the projects a boss looks after.
	Others []Named
}

// Named is a project's scope with the name the agent knows it by.
type Named struct {
	Name  string
	Scope string
	// Away names the devices that have the project when this one has not. What is noted of it here goes to them; what
	// they have is looked up there, so that a search or a read leaves the scope out.
	Away string
}

func (r Reach) scopes() []string {
	var out []string
	for _, s := range []string{r.Project, r.Before, r.Category} {
		if s != "" {
			out = append(out, s)
		}
	}
	for _, o := range r.Others {
		out = append(out, o.Scope)
	}
	return append(out, UserScope)
}

// here are the scopes this device can answer for by itself.
func (r Reach) here() []string {
	return slices.DeleteFunc(r.scopes(), func(s string) bool {
		return slices.ContainsFunc(r.Others, func(o Named) bool { return o.Scope == s && o.Away != "" })
	})
}

// place is the scope a new memory goes to.
func (r Reach) place(req protocol.AgentMemoryRequest) (string, error) {
	bad := func(msg string) (string, error) { return "", &Error{http.StatusBadRequest, msg} }
	switch req.Scope {
	case protocol.MemoryScopeUser:
		return UserScope, nil
	case protocol.MemoryScopeCategory:
		if r.Category == "" {
			return bad("这个任务没有总管，scope 用 project 或 user")
		}
		return r.Category, nil
	case protocol.MemoryScopeProject:
		switch {
		case r.Project != "":
			return r.Project, nil
		case r.Category == "":
			return bad("对话不属于任何项目，只能存用户的偏好（scope 用 user）")
		}
		var names []string
		for _, o := range r.Others {
			if strings.EqualFold(o.Name, req.Project) {
				return o.Scope, nil
			}
			names = append(names, o.Name)
		}
		return bad("请用 project 写明是哪个项目：" + strings.Join(names, "、"))
	}
	if r.Category == "" {
		return bad("scope 只能是 project 或 user")
	}
	return bad("scope 只能是 project、category 或 user")
}

// Shareable is whether other devices can have the scope too.
func Shareable(scope string) bool {
	return scope == UserScope || strings.HasPrefix(scope, repoPrefix) || strings.HasPrefix(scope, categoryPrefix)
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

	// Devices is this device's directory of the others.
	Devices func() []protocol.Device
	// DeviceKey is the hash of the public key this device has pinned for another; SelfKey is its own.
	DeviceKey func(deviceID string) (string, error)
	SelfKey   func() string
	// Dial reaches the other devices' riftd over mutual TLS 1.3; nil while logged out.
	Dial func() http.RoundTripper
	// Nudge is called after a change other devices may want, to have Sync run; nil leaves that to whoever runs it.
	Nudge func()
	// Categories are the categories there are; nil means none.
	Categories func() []string
	// Stand is how this device stands to a scope: whether its project is here, whose that is and which devices it allows.
	// Without it every device of the account may have everything, and the user picks them. Here are the scopes of the
	// projects on this device.
	Stand func(scope string) protocol.MemoryStand
	Here  func() []string
	// Kept is what is noted of that; nil keeps it in memory only.
	Kept *Places
	// RetryEvery is how long to wait before trying a device again that could not be reached; 0 is a minute.
	RetryEvery time.Duration

	// syncMu keeps two runs of Sync from saying the same thing twice.
	syncMu sync.Mutex

	// mu covers what follows and every read-then-write of Store. It is never held while talking to anyone.
	mu   sync.Mutex
	revs map[string]int64 // by scope: local changes since riftd started
	met  map[string]meeting
	// told is how the other devices said they stand to each scope, by device; asked are those that said all of it, and
	// toldAt when this device last told them the same.
	told   map[string]map[string]protocol.MemoryStand
	asked  map[string]bool
	toldAt map[string]toldPlaces
}

// Agent does what a task's agent asks for, within r and the user's own memories.
// note is set when something changed.
func (s *Service) Agent(ctx context.Context, r Reach, req protocol.AgentMemoryRequest, w Writer) (text string, note *protocol.MemoryNote, err error) {
	switch req.Action {
	case protocol.MemorySave:
		return s.save(ctx, r, req, w)
	case protocol.MemoryRead:
		m, err := s.get(ctx, r, req.ID)
		if errors.Is(err, errGone) || err == nil && !slices.Contains(r.here(), m.Scope) {
			return "", nil, s.gone(ctx, r)
		}
		if err != nil {
			return "", nil, err
		}
		return describe(m), nil, nil
	case protocol.MemorySearch:
		text, err := s.search(ctx, r, req.Query)
		return text, nil, err
	case protocol.MemoryDelete:
		return s.remove(ctx, r, req.ID, w)
	}
	return "", nil, &Error{http.StatusBadRequest, "不认识的操作"}
}

// gone says that a memory is not here, and which devices may have it still to send.
func (s *Service) gone(ctx context.Context, r Reach) error {
	if late := s.late(ctx, r.here()); late != "" {
		return &Error{errGone.Status, errGone.Msg + late}
	}
	return errGone
}

// late are the devices that share one of scopes and may have something new that has not come yet.
func (s *Service) late(ctx context.Context, scopes []string) string {
	own, self := s.own(), s.Self()
	s.mu.Lock()
	defer s.mu.Unlock()
	var notes []string
	for _, scope := range scopes {
		sh, err := s.Store.Share(ctx, scope)
		if err != nil || !sh.members[self].In {
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(sh.members)) {
			d, mine := own[id]
			last := s.met[meetingKey(scope, id)]
			why := "还没同步完"
			switch {
			case !mine || !sh.members[id].In || last.held:
				continue
			case !d.Online:
				why = "离线，它新记的可能还没送来"
			case last.settled:
				continue
			}
			if n := "「" + d.Info.Name + "」" + why; !slices.Contains(notes, n) {
				notes = append(notes, n)
			}
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return "\n" + strings.Join(notes, "；") + "。"
}

// get answers the same for a memory out of reach as for one that does not exist.
func (s *Service) get(ctx context.Context, r Reach, id string) (protocol.Memory, error) {
	m, err := s.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) || err == nil && (m.Deleted || !slices.Contains(r.scopes(), m.Scope)) {
		return protocol.Memory{}, errGone
	}
	return m, err
}

func (s *Service) save(ctx context.Context, r Reach, req protocol.AgentMemoryRequest, w Writer) (string, *protocol.MemoryNote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prev *protocol.Memory
	next, change := protocol.Memory{ID: "m_" + randomID()}, protocol.MemoryCreated
	if req.ID != "" {
		m, err := s.get(ctx, r, req.ID)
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
		var err error
		if next.Scope, err = r.place(req); err != nil {
			return "", nil, err
		}
		if err := s.room(ctx, next.Scope); err != nil {
			return "", nil, err
		}
	}
	next.Title, next.Summary, next.Body = oneLine(req.Title), oneLine(req.Summary), strings.TrimSpace(req.Body)
	if err := s.check(next, false); err != nil {
		return "", nil, err
	}
	next, err := s.write(ctx, next, prev, w)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("已记住：%s（编号：%s，版本：%s）", next.Title, next.ID, version(next)) + s.crowded(ctx, next.Scope), noteOf(next, next.Title, change), nil
}

// room refuses one more memory in a scope that is full.
func (s *Service) room(ctx context.Context, scope string) error {
	self, err := s.writer(ctx)
	if err != nil {
		return err
	}
	_, own, err := s.Store.Count(ctx, scope, self)
	if err != nil {
		return err
	}
	if own >= maxPerDevice {
		return &Error{http.StatusConflict, fmt.Sprintf("这台设备在这里已经记了 %d 条，存不下了。请先合并相近的或删掉过时的", maxPerDevice)}
	}
	return nil
}

// crowded asks an agent to tidy up a scope that has become hard to find anything in; empty while it has not.
func (s *Service) crowded(ctx context.Context, scope string) string {
	all, _, err := s.Store.Count(ctx, scope, "")
	if err != nil || all <= manyPerScope {
		return ""
	}
	return fmt.Sprintf("\n这里已经有 %d 条记忆，不好找了。有空时把相近的合并、过时的删掉。", all)
}

// writer is who this device writes as.
func (s *Service) writer(ctx context.Context) (string, error) {
	if self := s.Self(); self != "" {
		return self, nil
	}
	return s.Store.LocalID(ctx)
}

// check refuses what must not be kept: too long, or with something in it that is, or unless sure says otherwise looks
// like, a credential.
func (s *Service) check(m protocol.Memory, sure bool) error {
	if err := Validate(m); err != nil {
		return &Error{http.StatusBadRequest, err.Error() + "。没有保存"}
	}
	known, err := s.Known()
	if err != nil {
		return &Error{http.StatusServiceUnavailable, "没有保存：暂时不能检查里面有没有环境变量的值"}
	}
	text := m.Title + "\n" + m.Summary + "\n" + m.Body
	why := knownValue(text, known)
	if why == "" && !sure {
		why = Secret(text, nil)
	}
	if why != "" {
		return &Error{http.StatusUnprocessableEntity, "没有保存：" + why}
	}
	return nil
}

// write stores m, changed from prev, as written by this device now. Caller holds s.mu.
func (s *Service) write(ctx context.Context, m protocol.Memory, prev *protocol.Memory, w Writer) (protocol.Memory, error) {
	device, err := s.writer(ctx)
	if err != nil {
		return m, err
	}
	// A task is named after what the user said first, which may hold anything, and the name goes where the memory goes.
	if w.TaskTitle != "" {
		if known, err := s.Known(); err != nil || Secret(w.TaskTitle, known) != "" {
			w.TaskTitle = ""
		}
	}
	m.TaskID, m.TaskTitle, m.UpdatedAt = w.TaskID, w.TaskTitle, s.Store.now().UTC().Format(timeFormat)
	m, m.Conflict, m.Version = Stamp(m, device), false, ""
	if err := s.Store.Put(ctx, m, prev, false); err != nil {
		return m, err
	}
	// What it was noted under counts from the first one on.
	s.stand(ctx, m.Scope)
	s.touched(m.Scope)
	return m, nil
}

func (s *Service) remove(ctx context.Context, r Reach, id string, w Writer) (string, *protocol.MemoryNote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(ctx, r, id)
	if err != nil {
		return "", nil, err
	}
	gone, err := s.erase(ctx, m, w)
	if err != nil {
		return "", nil, err
	}
	return "已删除：" + m.Title, noteOf(gone, m.Title, protocol.MemoryDeleted), nil
}

// erase leaves the marker of m. Caller holds s.mu.
func (s *Service) erase(ctx context.Context, m protocol.Memory, w Writer) (protocol.Memory, error) {
	gone := m
	gone.Title, gone.Summary, gone.Body, gone.Deleted = "", "", "", true
	return s.write(ctx, gone, &m, w)
}

func noteOf(m protocol.Memory, title string, change protocol.MemoryChange) *protocol.MemoryNote {
	return &protocol.MemoryNote{ID: m.ID, Scope: m.Scope, Title: title, Change: change, Version: version(m)}
}

// search finds the memories with every word of query in them, those with it in the title first. No words find all.
func (s *Service) search(ctx context.Context, r Reach, query string) (string, error) {
	found, err := s.find(ctx, r.here(), query)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "这台设备上没有找到相关的记忆，别的设备上记的不一定在这里" + s.late(ctx, r.here()), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "找到 %d 条，用 read_memory 看全文：", len(found))
	for i, m := range found {
		if i == maxFound {
			fmt.Fprintf(&b, "\n还有 %d 条没有列出，请换更具体的词。", len(found)-i)
			break
		}
		fmt.Fprintf(&b, "\n%s", Entry(m))
	}
	return b.String(), nil
}

func (s *Service) find(ctx context.Context, scopes []string, query string) ([]protocol.Memory, error) {
	words := strings.Fields(strings.ToLower(query))
	type hit struct {
		m     protocol.Memory
		place int
	}
	var hits []hit
	for _, scope := range scopes {
		all, err := s.Store.List(ctx, scope, false)
		if err != nil {
			return nil, err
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
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(a.place, b.place) })
	out := make([]protocol.Memory, len(hits))
	for i, h := range hits {
		out[i] = h.m
	}
	return out, nil
}

// Look is what a boss on another device finds in scopes, or reads there: no more of a memory than it is to see. more is
// how many were left out.
func (s *Service) Look(ctx context.Context, scopes []string, req protocol.AgentMemoryRequest) (out []protocol.Memory, more int, err error) {
	if req.Action == protocol.MemoryRead {
		m, err := s.Store.Get(ctx, req.ID)
		if errors.Is(err, ErrNotFound) || err == nil && (m.Deleted || !slices.Contains(scopes, m.Scope)) {
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	} else {
		if out, err = s.find(ctx, scopes, req.Query); err != nil {
			return nil, 0, err
		}
		if len(out) > maxFound {
			out, more = out[:maxFound], len(out)-maxFound
		}
		for i := range out {
			out[i].Body = ""
		}
	}
	for i, m := range out {
		out[i] = protocol.Memory{ID: m.ID, Scope: m.Scope, Title: m.Title, Summary: m.Summary, Body: m.Body, N: m.N, By: m.By, UpdatedAt: m.UpdatedAt}
	}
	return out, more, nil
}

// Entry is a memory's one line in a list.
func Entry(m protocol.Memory) string {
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
	return Describe(m, whose)
}

// Describe is a memory in full, with whose it is in words.
func Describe(m protocol.Memory, whose string) string {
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

// Adopt gives a project's memories to the repository its folder has become part of. Where other devices could get them by
// that, they wait for Join: the user was told that they stay on this device.
func (s *Service) Adopt(ctx context.Context, folder, repo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Self() != "" {
		return nil
	}
	return s.join(ctx, folder, repo)
}

// Join is Adopt once the user has seen where the memories go then.
func (s *Service) Join(ctx context.Context, folder, repo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.join(ctx, folder, repo)
}

func (s *Service) join(ctx context.Context, folder, repo string) error {
	moved, err := s.Store.Rescope(ctx, folder, repo)
	if moved {
		s.touched(repo)
	}
	return err
}

// Forget drops everything: another account is taking over this device.
func (s *Service) Forget(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.told, s.asked, s.toldAt = nil, nil, nil
	return errors.Join(s.Store.DeleteAll(ctx), s.places().forget())
}
