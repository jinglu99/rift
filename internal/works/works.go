// Package works keeps the works on this device: which projects, tasks and conversation belong together, which folders are
// being made or done away with, and which task may change which folder now (decision 0296). It starts no process and runs
// no git; internal/tasks does both and writes here first what it is about to do.
package works

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// format is that of works.json. One of a later Rift is left as it is: written over, what only that knows would be lost.
const format = 1

var (
	ErrNotFound = errors.New("没有这个工作")
	// ErrMoved means that the work changed since it was looked at.
	ErrMoved = errors.New("这个工作刚刚变过，请重新看一下再改")
)

// BrokenError says why nothing can be done with works now.
type BrokenError struct{ Msg string }

func (e *BrokenError) Error() string { return e.Msg }

// Place is a folder of a work with what only riftd needs to know of it.
type Place struct {
	protocol.WorkPlace
	// Real is the folder itself with all links followed: what is taken is this, whichever way a task got there.
	Real string `json:"real"`
	// Repos are the repositories in a copy of a project group.
	Repos []protocol.TaskRepo `json:"repos,omitempty"`
	// Start is the commit a copy began from, Tip where it was when last looked at, and Clean that it held nothing then that
	// was not committed.
	Start string `json:"start,omitempty"`
	Tip   string `json:"tip,omitempty"`
	Clean bool   `json:"clean,omitempty"`
	// SetUp is set once the project's init script went through in it.
	SetUp bool `json:"set_up,omitempty"`
	// Dropped is set once its folder was done away with.
	Dropped bool `json:"dropped,omitempty"`
}

// Changed is whether tasks may change the folder.
func (p Place) Changed() bool { return p.How != protocol.WorkLook }

// Closing is that a work is being archived: Goes are the places whose folders go.
type Closing struct {
	Goes []string            `json:"goes"`
	Left []protocol.WorkFate `json:"left,omitempty"`
	At   string              `json:"at"`
}

// Work is what is kept of one.
type Work struct {
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	Version    int64               `json:"version"`
	CategoryID string              `json:"category_id"`
	Talk       protocol.Asker      `json:"talk"`
	CreatedAt  string              `json:"created_at"`
	ActiveAt   string              `json:"active_at"`
	Root       string              `json:"root"`
	Places     []Place             `json:"places"`
	Tasks      []protocol.WorkTask `json:"tasks"`
	Record     protocol.WorkRecord `json:"record"`
	EndedAt    string              `json:"ended_at,omitempty"`
	ArchivedAt string              `json:"archived_at,omitempty"`
	Left       []protocol.WorkFate `json:"left,omitempty"`
	// Making is set until all its folders are there: what is found with it as riftd starts is taken back.
	Making bool `json:"making,omitempty"`
	// Ending is set until all its things on the board are over, in the words of Words if those were the user's.
	Ending  bool                `json:"ending,omitempty"`
	Words   *protocol.TodoWords `json:"words,omitempty"`
	Closing *Closing            `json:"closing,omitempty"`
}

// Busy is whether its folders are being made or done away with: nobody is to begin in them.
func (w Work) Busy() bool { return w.Making || w.Closing != nil }

// Open is whether its folders are still to be kept from everything else.
func (w Work) Open() bool { return w.ArchivedAt == "" }

// Place finds one by its id.
func (w Work) Place(id string) (Place, bool) {
	i := slices.IndexFunc(w.Places, func(p Place) bool { return p.ID == id })
	if i < 0 {
		return Place{}, false
	}
	return w.Places[i], true
}

// Called finds the place an agent means: by its id, its name or the path of its project.
func (w Work) Called(name string) (Place, bool) {
	name = strings.Trim(strings.TrimSpace(name), "「」")
	for _, is := range []func(Place) bool{
		func(p Place) bool { return p.ID == name || p.Project == name },
		func(p Place) bool { return p.Name == name },
		func(p Place) bool {
			return strings.EqualFold(p.Name, name) || strings.EqualFold(filepath.Base(p.Project), name)
		},
	} {
		if i := slices.IndexFunc(w.Places, is); i >= 0 {
			return w.Places[i], true
		}
	}
	return Place{}, false
}

// Link is a work another device keeps, by its conversation here.
type Link struct {
	TaskID   string `json:"task_id"`
	WorkID   string `json:"work_id"`
	Title    string `json:"title"`
	DeviceID string `json:"device_id"`
	// Over is set once the work is archived there: nothing more is to be heard of it.
	Over bool `json:"over,omitempty"`
}

type file struct {
	Format int    `json:"format"`
	Works  []Work `json:"works"`
	Links  []Link `json:"links,omitempty"`
	// LetGo are the tasks that stopped half way and that the user had let others go before, until they begin again.
	LetGo []string `json:"let_go,omitempty"`
}

// Store holds the works in works.json, and in memory who has which folder.
type Store struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	f    file
	// broken says why the file could not be read.
	broken string
	table
}

// What the user can do about a file that cannot be read goes with what is wrong with it. The file is in the data folder.
const (
	meanwhile = "弄好之前不能新建或修改工作，也不会清理任何任务的文件夹；里面的东西都还在"
	putBack   = "想接着用：把它修好，改回 works.json，再重启 Rift。不要了：把它移到别的地方，再重启 Rift，原来的工作就不再列出来，文件夹和分支留在原处"
)

// Open reads the works at path, and never fails: what has nothing to do with works goes on whatever is the matter with the
// file. One that cannot be read is kept, under another name if it could be read at all but made no sense; until the user
// has seen to it nothing is written and no folder may be cleaned up. Broken says so.
func Open(path string) *Store {
	s := &Store{path: path, now: time.Now, f: file{Format: format}, table: newTable()}
	aside := func(name string) string {
		return "工作的登记读不出来，原来的文件改名留着：" + name + "。" + putBack + "。" + meanwhile
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// One put aside before is still to be seen to.
		if old, _ := filepath.Glob(path + ".broken-*"); len(old) > 0 {
			s.broken = aside(old[len(old)-1])
		}
		return s
	}
	if err != nil {
		log.Printf("read works: %v", err)
		s.broken = "工作的登记打不开：" + path + "。看一下这个文件的权限和磁盘是不是正常，弄好再重启 Rift。" + meanwhile
		return s
	}
	var head struct {
		Format int `json:"format"`
	}
	var f file
	switch err := json.Unmarshal(b, &head); {
	case err == nil && head.Format > format:
		s.broken = "工作的登记是更新的 Rift 写的，这一版读不全。把这台设备上的 Rift 更新到最新就好。" + meanwhile
		return s
	case err != nil, json.Unmarshal(b, &f) != nil, head.Format < 1:
		to := path + ".broken-" + s.now().UTC().Format("20060102150405")
		if err := os.Rename(path, to); err != nil {
			log.Printf("put the works that cannot be read aside: %v", err)
			s.broken = "工作的登记读不出来：" + path + "。想接着用：把它修好，再重启 Rift。不要了：把它移到别的地方，再重启 Rift，原来的工作就不再列出来，文件夹和分支留在原处。" + meanwhile
			return s
		}
		s.broken = aside(to)
		return s
	}
	s.f = f
	return s
}

// Broken says why what was kept could not be read; empty when it could.
func (s *Store) Broken() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.broken
}

// save writes next and goes by it from then on. Caller holds s.mu.
func (s *Store) save(next file) error {
	if s.broken != "" {
		return &BrokenError{s.broken}
	}
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("encode works: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".works-*")
	if err != nil {
		return fmt.Errorf("save works: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	// A power cut must not leave less here than there is on the disk: folders are made and deleted by it.
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), s.path)
	}
	if err != nil {
		return fmt.Errorf("save works: %w", err)
	}
	if d, err := os.Open(filepath.Dir(s.path)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	s.f = next
	return nil
}

// copyOf is a deep copy: what is handed out is changed by nobody else.
func copyOf[T any](v T) T {
	var out T
	b, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		panic("works: copy: " + err.Error())
	}
	return out
}

// All are the works on this device, those made first at the front.
func (s *Store) All() []Work {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return copyOf(s.f.Works)
}

func (s *Store) Get(id string) (Work, error) {
	if s == nil {
		return Work{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(id); i >= 0 {
		return copyOf(s.f.Works[i]), nil
	}
	return Work{}, ErrNotFound
}

func (s *Store) find(id string) int {
	return slices.IndexFunc(s.f.Works, func(w Work) bool { return w.ID == id })
}

// Add keeps a new one. Its folders are closed to all until Opened.
func (s *Store) Add(w Work) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.find(w.ID) >= 0 {
		return fmt.Errorf("work %s is there already", w.ID)
	}
	w.CreatedAt = s.stamp()
	w.ActiveAt, w.Version = w.CreatedAt, 1
	next := copyOf(s.f)
	next.Works = append(next.Works, w)
	return s.save(next)
}

// Change edits one; version is the one the change was made on, 0 for whatever it is now. What the user and the boss change
// counts as a new version, what only riftd notes does not: edit says so.
func (s *Store) Change(id string, version int64, edit func(w *Work) (counts bool, err error)) (Work, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return Work{}, ErrNotFound
	}
	if version != 0 && s.f.Works[i].Version != version {
		return Work{}, ErrMoved
	}
	next := copyOf(s.f)
	w := &next.Works[i]
	counts, err := edit(w)
	if err != nil {
		return Work{}, err
	}
	if counts {
		w.Version++
		w.ActiveAt = s.stamp()
	}
	if err := s.save(next); err != nil {
		return Work{}, err
	}
	return copyOf(s.f.Works[i]), nil
}

// Forget drops one that never came to be.
func (s *Store) Forget(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := copyOf(s.f)
	next.Works = slices.DeleteFunc(next.Works, func(w Work) bool { return w.ID == id })
	return s.save(next)
}

func (s *Store) stamp() string { return s.now().UTC().Format(time.RFC3339Nano) }

// Of is the work a task belongs to, as one of its tasks.
func (s *Store) Of(task string) (Work, protocol.WorkTask, bool) {
	return s.taskOf(func(t protocol.WorkTask) bool { return task != "" && t.TaskID == task })
}

// OfTodo is the work a thing on the board belongs to.
func (s *Store) OfTodo(todo string) (Work, protocol.WorkTask, bool) {
	return s.taskOf(func(t protocol.WorkTask) bool { return todo != "" && t.TodoID == todo })
}

func (s *Store) taskOf(is func(protocol.WorkTask) bool) (Work, protocol.WorkTask, bool) {
	if s == nil {
		return Work{}, protocol.WorkTask{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.f.Works {
		if i := slices.IndexFunc(w.Tasks, is); i >= 0 {
			return copyOf(w), copyOf(w.Tasks[i]), true
		}
	}
	return Work{}, protocol.WorkTask{}, false
}

// TalkOf is the work whose conversation a task is, here or on another device.
func (s *Store) TalkOf(task string) (Link, bool) {
	if s == nil || task == "" {
		return Link{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.f.Works {
		if w.Talk.TaskID == task && w.Talk.DeviceID == "" {
			return Link{TaskID: task, WorkID: w.ID, Title: w.Title}, true
		}
	}
	if i := slices.IndexFunc(s.f.Links, func(l Link) bool { return l.TaskID == task }); i >= 0 {
		return s.f.Links[i], true
	}
	return Link{}, false
}

// Linked is a work another device keeps whose conversation is here.
func (s *Store) Linked(work string) (Link, bool) {
	if s == nil {
		return Link{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.f.Links, func(l Link) bool { return l.WorkID == work }); i >= 0 {
		return s.f.Links[i], true
	}
	return Link{}, false
}

// Links are the works other devices keep that are not archived yet.
func (s *Store) Links() []Link {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.f.Links), func(l Link) bool { return l.Over })
}

// SetLink notes one, in the place of what was known of it.
func (s *Store) SetLink(l Link) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Contains(s.f.Links, l) {
		return nil
	}
	next := copyOf(s.f)
	next.Links = append(slices.DeleteFunc(next.Links, func(o Link) bool { return o.WorkID == l.WorkID }), l)
	return s.save(next)
}

// Keeps is whether a folder belongs to a work that is not archived: nothing but the work itself may do away with it. While
// it is not known which do, all of them may.
func (s *Store) Keeps(real string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken != "" {
		return true
	}
	for _, w := range s.f.Works {
		for _, p := range w.Places {
			if w.Open() && !p.Dropped && p.How == protocol.WorkCopy && overlap(p.Real, real) {
				return true
			}
		}
	}
	return false
}

// Reset forgets everything, for logging in as another account.
func (s *Store) Reset() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.table = newTable()
	if len(s.f.Works)+len(s.f.Links)+len(s.f.LetGo) == 0 {
		return nil
	}
	return s.save(file{Format: format})
}

// within is whether p is dir or below it; both are clean.
func within(p, dir string) bool {
	return dir != "" && (p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator)))
}

func overlap(a, b string) bool { return within(a, b) || within(b, a) }
