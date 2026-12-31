package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"rift/internal/protocol"
)

// maxCleaned is how many records of what was cleaned are kept.
const maxCleaned = 200

// cleaning is one task being cleaned, or that was.
type cleaning struct {
	protocol.CleanRecord
	// Aside is where the folder waits to be deleted; empty when there was none.
	Aside string `json:"aside,omitempty"`
	Tips  []tip  `json:"tips,omitempty"`
	// Put means that its task is in the archive and its branches are seen to: only files are left to delete.
	Put bool `json:"put,omitempty"`
	// Unsure means that nobody has seen yet whether something was saved in the folder just before it was moved: when
	// riftd stops there, it goes back.
	Unsure bool `json:"unsure,omitempty"`
}

// cleanLog keeps what was cleaned in cleanups.json. What is under way is written down before anything is touched, so that
// a riftd that stops halfway goes on where it was.
type cleanLog struct {
	path string
	mu   sync.Mutex
	kept cleanFile
}

type cleanFile struct {
	Doing []cleaning `json:"doing"`
	Done  []cleaning `json:"done"`
	// Back are tasks the user brought back from the archive: those are theirs to clean.
	Back []string `json:"back"`
	// Jobs is what the user had cleaned last, one for each category.
	Jobs []keptJob `json:"jobs,omitempty"`
}

type keptJob struct {
	CategoryID string `json:"category_id"`
	protocol.CleanJob
}

func openCleanLog(dataDir string) (*cleanLog, error) {
	if dataDir == "" {
		return nil, nil
	}
	l := &cleanLog{path: filepath.Join(dataDir, "cleanups.json")}
	b, err := os.ReadFile(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read cleanups: %w", err)
	}
	if err := json.Unmarshal(b, &l.kept); err != nil {
		// Records are no reason not to start; the file stays beside for whoever wants to look.
		log.Printf("cleanups.json cannot be read, starting a new one: %v", err)
		l.kept = cleanFile{}
		if err := os.Rename(l.path, l.path+".bad"); err != nil {
			return nil, fmt.Errorf("put cleanups aside: %w", err)
		}
	}
	return l, nil
}

func (l *cleanLog) read() cleanFile {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.kept.copied()
}

func (l *cleanLog) change(f func(*cleanFile)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := l.kept.copied()
	f(&next)
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("encode cleanups: %w", err)
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("save cleanups: %w", err)
	}
	if err := os.Rename(tmp, l.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("save cleanups: %w", err)
	}
	l.kept = next
	return nil
}

func (f cleanFile) copied() cleanFile {
	return cleanFile{Doing: slices.Clone(f.Doing), Done: slices.Clone(f.Done), Back: slices.Clone(f.Back), Jobs: slices.Clone(f.Jobs)}
}

// setAsideBefore is whether a cleaning of the task has moved its folder away and has not come to its end.
func (m *Manager) setAsideBefore(task string) bool {
	return m.cleans != nil && slices.ContainsFunc(m.cleans.read().Doing, func(c cleaning) bool {
		return c.TaskID == task && c.Aside != "" && !missing(c.Aside)
	})
}

func (l *cleanLog) begin(c cleaning) error {
	return l.change(func(f *cleanFile) { f.Doing = append(f.Doing, c) })
}

// note writes down what has come of one under way.
func (l *cleanLog) note(c cleaning) error {
	return l.change(func(f *cleanFile) {
		for i := range f.Doing {
			if f.Doing[i].ID == c.ID {
				f.Doing[i] = c
			}
		}
	})
}

// drop forgets one that came to nothing.
func (l *cleanLog) drop(id string) error {
	return l.change(func(f *cleanFile) {
		f.Doing = slices.DeleteFunc(f.Doing, func(c cleaning) bool { return c.ID == id })
	})
}

func (l *cleanLog) done(c cleaning) error {
	return l.change(func(f *cleanFile) {
		f.Doing = slices.DeleteFunc(f.Doing, func(x cleaning) bool { return x.ID == c.ID })
		f.Done = append(slices.DeleteFunc(f.Done, func(x cleaning) bool { return x.ID == c.ID }), c)
		old := max(0, len(f.Done)-maxCleaned)
		// What can only be brought back by its record stays for as long as that is so.
		// Its files may have been deleted only after a restart.
		for i := range f.Jobs {
			for k, it := range f.Jobs[i].Items {
				if f.Jobs[i].Ended != "" && c.of(it.TaskID, f.Jobs[i].At) && (it.State != protocol.CleanCleaned || it.Bytes == 0) {
					f.Jobs[i].Items = slices.Clone(f.Jobs[i].Items)
					it.State, it.Why, it.Bytes = protocol.CleanCleaned, "", c.Bytes
					f.Jobs[i].Items[k] = it
				}
			}
		}
		f.Done = append(slices.DeleteFunc(slices.Clone(f.Done[:old]), func(x cleaning) bool { return !x.keeping() }), f.Done[old:]...)
	})
}

func (l *cleanLog) back(task string) error {
	if slices.Contains(l.read().Back, task) {
		return nil
	}
	return l.change(func(f *cleanFile) { f.Back = append(f.Back, task) })
}

func (l *cleanLog) restored(id, at string) error {
	return l.change(func(f *cleanFile) {
		for i := range f.Done {
			if f.Done[i].ID == id {
				f.Done[i].RestoredAt = at
			}
		}
	})
}
