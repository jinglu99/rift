// Package boss keeps the categories of the user's business on this device and how the boss of each works, and says it
// in words to the boss (decision 0204).
package boss

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
)

const (
	// MaxHands is how many tasks of one boss may be at work at a time at most.
	MaxHands = 8

	maxName       = 20
	maxLine       = 200
	maxWishes     = 4000
	maxCategories = 20
	maxHistory    = 10
	usualPerDay   = 5
	maxPerDay     = 50
)

// ErrNotFound means there is no such category.
var ErrNotFound = errors.New("没有这个总管")

// ValidationError is a user-facing reason a change was refused.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// kept is a category with what it was before, latest last.
type kept struct {
	protocol.Category
	Before []protocol.Category `json:"before,omitempty"`
	// N counts the changes of what other devices are told of, on whichever device they were made.
	N int64 `json:"n,omitempty"`
	// Begun is how many things were begun by themselves on Day.
	Day   string `json:"day,omitempty"`
	Begun int    `json:"begun,omitempty"`
	// B counts the changes of Ways that all devices go by; Living and Gone are as in protocol.BossRule. One of this
	// device has no device ID until that has one.
	B      int64             `json:"b,omitempty"`
	Living []protocol.BossAt `json:"living,omitempty"`
	Gone   []string          `json:"gone,omitempty"`
	// AvatarN counts the changes of Avatar.
	AvatarN int64 `json:"avatar_n,omitempty"`
	// OffN counts the changes of Off.
	OffN int64 `json:"off_n,omitempty"`
	// ReachN counts the changes of Reach.
	ReachN int64 `json:"reach_n,omitempty"`
	// CleanN counts the changes of Clean.
	CleanN int64 `json:"clean_n,omitempty"`
	// MoreN counts the changes of CleanMore.
	MoreN int64 `json:"more_n,omitempty"`
	// ModelsN and WorkerModelN count the changes of Models and WorkerModel.
	ModelsN      int64 `json:"models_n,omitempty"`
	WorkerModelN int64 `json:"worker_model_n,omitempty"`
	// QueueN counts the changes of QueueOff; Stopped is what else holds up the line of the boss on this device.
	QueueN  int64                `json:"queue_n,omitempty"`
	Stopped []protocol.QueueStop `json:"stopped,omitempty"`
}

// Store holds the categories in categories.json.
type Store struct {
	// Nudge is called after a change other devices are to hear of; nil leaves it at that.
	Nudge func()
	// Changed is called after other devices changed how a boss works or which one there is; nil leaves it at that.
	Changed func()
	// Self is this device as the others know it, empty while logged out; nil is always that.
	Self func() string

	path string
	mu   sync.Mutex
	list []kept
	// told is what each device and this one agreed on last, and when.
	told map[string]agreed
}

func steady(name string) protocol.BossWays {
	return protocol.BossWays{Name: name, Style: protocol.StyleSteady, Talk: "简短，说人话", Batch: "由你判断", Worker: protocol.AgentClaudeCode, WorkerMode: protocol.PermissionAuto, Hands: 4, Wishes: []string{}}
}

func usual() []kept {
	return []kept{
		{Category: protocol.Category{ID: "work", Name: "工作", Projects: []string{}, Ways: steady("小北")}},
		{Category: protocol.Category{ID: "personal", Name: "个人", Projects: []string{}, Ways: steady("阿满")}},
	}
}

// Open reads the categories at path; without the file there are two, work and personal, that hold no project yet.
func Open(path string) (*Store, error) {
	s := &Store{path: path, list: usual()}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read categories: %w", err)
	}
	s.list = nil
	if err := json.Unmarshal(b, &s.list); err != nil {
		return nil, errors.New("categories.json 读不出来，请删除这个文件后重新启动 Rift")
	}
	for i := range s.list {
		// One the user made before devices told each other.
		if strings.HasPrefix(s.list[i].ID, "c_") && s.list[i].N == 0 {
			s.list[i].N = 1
		}
		s.list[i].join()
	}
	return s, nil
}

func (s *Store) view(k kept) protocol.Category {
	c := k.Category
	c.Ways = s.waysOf(k)
	c.Bosses = s.living(k)
	c.BossTaskID, c.HomeDeviceID = s.main(k)
	c.Projects, c.Also, c.Ways.Wishes = append([]string{}, c.Projects...), append([]string{}, c.Also...), append([]string{}, c.Ways.Wishes...)
	c.Repos, c.Devices, c.Extensions = append([]string{}, c.Repos...), append([]string{}, c.Devices...), append([]string{}, c.Extensions...)
	c.Matched, c.Reach, c.Clean, c.CleanMore = []string{}, reachOf(k), cleanOf(k), moreOf(k)
	c.Models, c.WorkerModel = modelsOf(k), workerModelOf(k)
	if c.Auto.PerDay == 0 {
		c.Auto.PerDay = usualPerDay
	}
	c.Auto.Today = 0
	if k.Day == time.Now().Format(time.DateOnly) {
		c.Auto.Today = k.Begun
	}
	c.CanUndo = len(k.Before) > 0
	// One kept before there was such a setting.
	if c.Ways.WorkerMode == "" {
		c.Ways.WorkerMode = protocol.PermissionAuto
	}
	return c
}

// List is all categories in the order they were made.
func (s *Store) List() []protocol.Category {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]protocol.Category, len(s.list))
	for i, k := range s.list {
		out[i] = s.view(k)
	}
	return out
}

func (s *Store) Get(id string) (protocol.Category, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(id); i >= 0 {
		return s.view(s.list[i]), true
	}
	return protocol.Category{}, false
}

func (s *Store) find(id string) int {
	return slices.IndexFunc(s.list, func(k kept) bool { return k.ID == id })
}

// Of is the category project belongs to; empty when it is in none.
func (s *Store) Of(project string) string {
	if project == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.list {
		if slices.Contains(k.Projects, project) {
			return k.ID
		}
	}
	return ""
}

// Make adds a category.
func (s *Store) Make(ch protocol.CategoryChange) (protocol.Category, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.list) >= maxCategories {
		return protocol.Category{}, &ValidationError{fmt.Sprintf("总管最多 %d 个", maxCategories)}
	}
	// An older client names what the boss is for and may leave its own name to us.
	var name string
	switch {
	case ch.Ways != nil && ch.Ways.Name != nil:
		name = strings.TrimSpace(*ch.Ways.Name)
	case ch.Name != nil:
		name = strings.TrimSpace(*ch.Name) + "总管"
	default:
		return protocol.Category{}, &ValidationError{"请给总管起个名字"}
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	k := kept{Category: protocol.Category{ID: "c_" + hex.EncodeToString(b[:]), Name: name, Projects: []string{}, Ways: steady(name)}, N: 1, B: 1}
	next := append(slices.Clone(s.list), k)
	c, err := s.change(next, len(next)-1, ch)
	if err == nil {
		s.nudge()
	}
	return c, err
}

// AlsoOf are the categories whose bosses look after a project that belongs to another.
func (s *Store) AlsoOf(project string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, k := range s.list {
		if !k.Off && slices.Contains(k.Also, project) {
			out = append(out, k.ID)
		}
	}
	return out
}

// Update changes the category; what it was can be brought back with Undo.
func (s *Store) Update(id string, ch protocol.CategoryChange) (protocol.Category, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return protocol.Category{}, ErrNotFound
	}
	next := slices.Clone(s.list)
	before := s.view(next[i])
	next[i].Before = append(slices.Clone(next[i].Before), before)
	next[i].Before = next[i].Before[max(0, len(next[i].Before)-maxHistory):]
	return s.change(next, i, ch)
}

// Undo brings back what the category was before its last change.
func (s *Store) Undo(id string) (protocol.Category, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return protocol.Category{}, ErrNotFound
	}
	next := slices.Clone(s.list)
	n := len(next[i].Before)
	if n == 0 {
		return protocol.Category{}, &ValidationError{"没有可以撤销的修改"}
	}
	old := next[i].Before[n-1]
	was := rule(next[i])
	next[i].Name, next[i].Projects, next[i].Also = old.Name, old.Projects, old.Also
	if s.setWays(&next[i], old.Ways) {
		defer s.nudge()
	}
	if next[i].setAvatar(old.Avatar) {
		defer s.nudge()
	}
	if old.Clean != nil {
		if changed, err := next[i].setClean(protocol.CleanChange{On: &old.Clean.On, AfterHours: &old.Clean.AfterHours}); err != nil {
			return protocol.Category{}, err
		} else if changed {
			defer s.nudge()
		}
	}
	if old.CleanMore != nil {
		if changed, err := next[i].setMore(protocol.CleanMoreChange{IdleHours: &old.CleanMore.IdleHours, Match: &old.CleanMore.Match}); err != nil {
			return protocol.Category{}, err
		} else if changed {
			defer s.nudge()
		}
	}
	next[i].Repos, next[i].Devices, next[i].Extensions, next[i].Auto = old.Repos, old.Devices, old.Extensions, old.Auto
	if !same(was, rule(next[i])) {
		next[i].N, next[i].Clash = next[i].N+1, false
		defer s.nudge()
	}
	next[i].Before = slices.Clone(next[i].Before[:n-1])
	// A project may have gone to another category since.
	next[i].Projects = slices.DeleteFunc(slices.Clone(next[i].Projects), func(p string) bool {
		return slices.ContainsFunc(next, func(k kept) bool { return k.ID != id && slices.Contains(k.Projects, p) })
	})
	if err := s.save(next); err != nil {
		return protocol.Category{}, err
	}
	return s.view(s.list[i]), nil
}

// Begin counts one thing the category began by itself on day.
func (s *Store) Begin(id, day string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return ErrNotFound
	}
	next := slices.Clone(s.list)
	if next[i].Day != day {
		next[i].Day, next[i].Begun = day, 0
	}
	next[i].Begun++
	return s.save(next)
}

// Begun is how many that were.
func (s *Store) Begun(id, day string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(id); i >= 0 && s.list[i].Day == day {
		return s.list[i].Begun
	}
	return 0
}

// SetBoss says which conversation is the boss's now, on this device; every other one has handed over to it.
func (s *Store) SetBoss(id, task string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return ErrNotFound
	}
	next := slices.Clone(s.list)
	ways := s.waysOf(next[i])
	s.leave(&next[i], "")
	next[i].Living = []protocol.BossAt{{TaskID: task, DeviceID: s.self(), N: 1, Ways: ways}}
	s.turnOff(&next[i], false)
	if err := s.save(next); err != nil {
		return err
	}
	s.nudge()
	return nil
}

func (s *Store) change(next []kept, i int, ch protocol.CategoryChange) (protocol.Category, error) {
	if ch.KeepBoss != "" {
		if err := s.keep(&next[i], ch.KeepBoss); err != nil {
			return protocol.Category{}, err
		}
		defer func() { s.nudge(); s.changed() }()
	}
	if ch.Off != nil && s.turnOff(&next[i], *ch.Off) {
		// Undo is for how a boss works, not for whether there is one.
		next[i].Before = nil
		defer func() { s.nudge(); s.changed() }()
	}
	if len(ch.Reach) > 0 {
		changed, err := s.setReach(next, i, ch.Reach)
		if err != nil {
			return protocol.Category{}, err
		}
		if changed {
			defer s.nudge()
		}
	}
	if ch.Clean != nil {
		changed, err := next[i].setClean(*ch.Clean)
		if err != nil {
			return protocol.Category{}, err
		}
		if changed {
			defer s.nudge()
		}
	}
	if ch.CleanMore != nil {
		changed, err := next[i].setMore(*ch.CleanMore)
		if err != nil {
			return protocol.Category{}, err
		}
		if changed {
			defer s.nudge()
		}
	}
	if w := workerModelOf(next[i]); ch.WorkerModel == nil && ch.Ways != nil && ch.Ways.Worker != nil && w.Agent != "" && w.Agent != *ch.Ways.Worker {
		// Another agent was asked for since the model was picked.
		if _, err := next[i].setModels(nil, &protocol.ModelChoice{}); err != nil {
			return protocol.Category{}, err
		}
		defer s.nudge()
	}
	if ch.Models != nil || ch.WorkerModel != nil {
		changed, err := next[i].setModels(ch.Models, ch.WorkerModel)
		if err != nil {
			return protocol.Category{}, err
		}
		// Undo leaves these alone: taking back a stricter limit would loosen it without a word.
		if n := len(next[i].Before); n > 0 && ch.Ways == nil && ch.Devices == nil {
			next[i].Before = next[i].Before[:n-1]
		}
		if changed {
			defer s.nudge()
		}
	}
	c := s.view(next[i])
	if ch.Name != nil {
		c.Name = cmp.Or(strings.TrimSpace(*ch.Name), c.Ways.Name)
		if err := named(c.Name, "负责什么"); err != nil {
			return protocol.Category{}, err
		}
	}
	if ch.Avatar != nil {
		var err error
		if c.Avatar, err = pickAvatar(*ch.Avatar); err != nil {
			return protocol.Category{}, err
		}
	}
	if ch.Projects != nil {
		c.Projects = append([]string{}, *ch.Projects...)
	}
	if ch.Also != nil {
		c.Also = append([]string{}, *ch.Also...)
	}
	if ch.Ways != nil {
		if p := ch.Ways.AddProject; p != "" && !slices.Contains(c.Projects, p) && !slices.Contains(c.Also, p) {
			if slices.ContainsFunc(next, func(k kept) bool { return k.ID != c.ID && !k.Off && slices.Contains(k.Projects, p) }) {
				c.Also = append(c.Also, p)
			} else {
				c.Projects = append(c.Projects, p)
			}
		}
		var err error
		silent := c.Name == c.Ways.Name
		if c.Ways, err = Apply(c.Ways, *ch.Ways); err != nil {
			return protocol.Category{}, err
		}
		if silent {
			c.Name = c.Ways.Name
		}
	}
	if ch.Auto != nil {
		if ch.Auto.PerDay < 1 || ch.Auto.PerDay > maxPerDay {
			return protocol.Category{}, &ValidationError{fmt.Sprintf("每天自动开始的件数要在 1 到 %d 之间", maxPerDay)}
		}
		c.Auto = protocol.AutoStart{On: ch.Auto.On, PerDay: ch.Auto.PerDay}
	}
	if err := applyRule(&c, ch); err != nil {
		return protocol.Category{}, err
	}
	if ch.Devices != nil && len(c.Devices) > 0 {
		for _, b := range next[i].Living {
			if b.DeviceID != "" && !slices.Contains(c.Devices, b.DeviceID) {
				return protocol.Category{}, &ValidationError{c.Ways.Name + "住的设备要留在里面；想移出它，先让" + c.Ways.Name + "住到别的设备"}
			}
		}
	}
	for j := range next {
		if j == i {
			continue
		}
		// Two devices may each have made one of the same name; that must not keep the user from changing anything else.
		if s.waysOf(next[j]).Name == c.Ways.Name && ch.Ways != nil && ch.Ways.Name != nil {
			return protocol.Category{}, &ValidationError{"已经有叫“" + c.Ways.Name + "”的总管了"}
		}
		// A project belongs to one boss only: it leaves the one it was with.
		next[j].Projects = slices.DeleteFunc(slices.Clone(next[j].Projects), func(p string) bool { return slices.Contains(c.Projects, p) })
	}
	c.Also = slices.DeleteFunc(slices.Clone(c.Also), func(p string) bool { return slices.Contains(c.Projects, p) })
	inherit(next, i, slices.DeleteFunc(slices.Clone(next[i].Projects), func(p string) bool { return slices.Contains(c.Projects, p) }))
	was := rule(next[i])
	ways, avatar := c.Ways, c.Avatar
	c.Ways, c.Avatar, c.Clean, c.CleanMore, c.BossTaskID, c.HomeDeviceID, c.Bosses = next[i].Ways, next[i].Avatar, next[i].Clean, next[i].CleanMore, "", "", nil
	c.Models, c.WorkerModel = next[i].Models, next[i].WorkerModel
	c.QueueOff = next[i].QueueOff
	next[i].Category = c
	if s.setWays(&next[i], ways) {
		defer s.nudge()
	}
	if next[i].setAvatar(avatar) {
		defer s.nudge()
	}
	if ch.Settled || !same(was, rule(next[i])) {
		next[i].N, next[i].Clash = next[i].N+1, false
		defer s.nudge()
	}
	if err := s.save(next); err != nil {
		return protocol.Category{}, err
	}
	return s.view(s.list[i]), nil
}

// inherit gives projects that i no longer has to the first boss that looks after them as well, so that they do not end up
// with none that they belong to.
func inherit(next []kept, i int, left []string) {
	for _, p := range left {
		j := slices.IndexFunc(next, func(k kept) bool { return slices.Contains(k.Also, p) })
		if j < 0 || j == i || slices.ContainsFunc(next, func(k kept) bool { return k.ID != next[i].ID && slices.Contains(k.Projects, p) }) {
			continue
		}
		next[j].Projects = append(slices.Clone(next[j].Projects), p)
		next[j].Also = slices.DeleteFunc(slices.Clone(next[j].Also), func(x string) bool { return x == p })
	}
}

func (s *Store) save(next []kept) error {
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("encode categories: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("save categories: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("save categories: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("save categories: %w", err)
	}
	s.list = next
	return nil
}

func named(s, what string) error {
	switch n := utf8.RuneCountInString(s); {
	case n == 0:
		return &ValidationError{what + "不能为空"}
	case n > maxName:
		return &ValidationError{fmt.Sprintf("%s最长 %d 个字", what, maxName)}
	}
	return nil
}

var quietTime = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)\s*-\s*([01]?\d|2[0-3]):([0-5]\d)$`)

// Apply changes w by ch, or says what is wrong with it.
func Apply(w protocol.BossWays, ch protocol.WaysChange) (protocol.BossWays, error) {
	w.Wishes = append([]string{}, w.Wishes...)
	if ch.Name != nil {
		w.Name = strings.TrimSpace(*ch.Name)
		if err := named(w.Name, "总管的名字"); err != nil {
			return w, err
		}
	}
	if ch.Style != nil {
		if !slices.Contains([]protocol.BossStyle{protocol.StyleQuiet, protocol.StyleSteady, protocol.StyleClose}, *ch.Style) {
			return w, &ValidationError{"做事风格只能是 quiet、steady 或 close"}
		}
		w.Style = *ch.Style
	}
	for _, f := range []struct {
		to   *string
		from *string
		what string
	}{{&w.Talk, ch.Talk, "说话方式"}, {&w.Batch, ch.Batch, "合并方式"}} {
		if f.from == nil {
			continue
		}
		v := strings.TrimSpace(*f.from)
		if v == "" || utf8.RuneCountInString(v) > maxLine {
			return w, &ValidationError{fmt.Sprintf("%s要写 1 到 %d 个字", f.what, maxLine)}
		}
		*f.to = v
	}
	if ch.Worker != nil {
		if *ch.Worker != protocol.AgentClaudeCode && *ch.Worker != protocol.AgentAntigravity {
			return w, &ValidationError{"不认识的 Agent"}
		}
		w.Worker = *ch.Worker
	}
	if ch.WorkerMode != nil {
		if !ch.WorkerMode.Valid() {
			return w, &ValidationError{"派出去的权限只能是 ask、auto 或 all"}
		}
		w.WorkerMode = *ch.WorkerMode
	}
	if ch.Hands != nil {
		if *ch.Hands < 1 || *ch.Hands > MaxHands {
			return w, &ValidationError{fmt.Sprintf("同时做的件数要在 1 到 %d 之间", MaxHands)}
		}
		w.Hands = *ch.Hands
	}
	if ch.Quiet != nil {
		w.QuietFrom, w.QuietTo = "", ""
		if q := strings.TrimSpace(*ch.Quiet); q != "" {
			m := quietTime.FindStringSubmatch(q)
			if m == nil {
				return w, &ValidationError{"免打扰时间要写成 22:00-09:00"}
			}
			w.QuietFrom, w.QuietTo = fmt.Sprintf("%02s:%s", m[1], m[2]), fmt.Sprintf("%02s:%s", m[3], m[4])
			if w.QuietFrom == w.QuietTo {
				return w, &ValidationError{"免打扰的开始和结束不能一样"}
			}
		}
	}
	if d := strings.TrimSpace(ch.DropWish); d != "" {
		n := len(w.Wishes)
		w.Wishes = slices.DeleteFunc(w.Wishes, func(x string) bool { return x == d })
		if len(w.Wishes) == n {
			return w, &ValidationError{"没有这一条要求，请照原文写"}
		}
	}
	if a := strings.Join(strings.Fields(ch.AddWish), " "); a != "" && !slices.Contains(w.Wishes, a) {
		w.Wishes = append(w.Wishes, a)
		if utf8.RuneCountInString(strings.Join(w.Wishes, "\n")) > maxWishes {
			return w, &ValidationError{fmt.Sprintf("要求加起来最多 %d 个字，先去掉一些", maxWishes)}
		}
	}
	return w, nil
}

// freer has the permission modes from the strictest on.
var freer = []protocol.PermissionMode{protocol.PermissionAsk, protocol.PermissionAuto, protocol.PermissionAll}

// Stricter is whichever of two permission modes lets a task do less without asking.
func Stricter(a, b protocol.PermissionMode) protocol.PermissionMode {
	if slices.Index(freer, a) < slices.Index(freer, b) {
		return a
	}
	return b
}

// Loosens is whether ch lets the boss do more without asking, spend more, reach more or disturb the user more: only the
// user may say so, with a click.
func Loosens(c protocol.Category, ch protocol.WaysChange) bool {
	w := c.Ways
	switch {
	case ch.AddProject != "" && !slices.Contains(c.Projects, ch.AddProject):
		return true
	case ch.Hands != nil && *ch.Hands > w.Hands:
		return true
	case ch.WorkerMode != nil && slices.Index(freer, *ch.WorkerMode) > slices.Index(freer, w.WorkerMode):
		return true
	case ch.AddWish != "" && ch.WishAsksLess:
		return true
	case ch.Style != nil && w.Style == protocol.StyleClose && *ch.Style != protocol.StyleClose:
		return true
	case ch.Quiet != nil && w.QuietFrom != "":
		n, err := Apply(w, protocol.WaysChange{Quiet: ch.Quiet})
		return err == nil && (n.QuietFrom != w.QuietFrom || n.QuietTo != w.QuietTo)
	}
	return false
}

// Quiet is whether now, by the clock here, is in the time only what is major may disturb the user.
func Quiet(w protocol.BossWays, now time.Time) bool {
	if w.QuietFrom == "" {
		return false
	}
	at := now.Format("15:04")
	if w.QuietFrom < w.QuietTo {
		return w.QuietFrom <= at && at < w.QuietTo
	}
	return at >= w.QuietFrom || at < w.QuietTo
}
