package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"rift/internal/protocol"
)

// The list of what can be cleaned looks into dozens of folders at a time. What goes for all of them is asked once, and a
// folder in which nothing changed is not looked into again. Whoever is about to delete one looks into it anew: none of
// this is used then.

// gitNotes are git's answers about the repositories while one list is worked out. Without notes git is asked each time.
type gitNotes struct {
	mu   sync.Mutex
	said map[string]func() (string, error)
}

func (n *gitNotes) look(ctx context.Context, dir string, args ...string) (string, error) {
	if n == nil {
		return look(ctx, dir, args...)
	}
	key := dir + "\x00" + strings.Join(args, "\x00")
	n.mu.Lock()
	ask, ok := n.said[key]
	if !ok {
		if n.said == nil {
			n.said = map[string]func() (string, error){}
		}
		ask = sync.OnceValues(func() (string, error) { return look(ctx, dir, args...) })
		n.said[key] = ask
	}
	n.mu.Unlock()
	return ask()
}

// onDisk is what a worktree's folder holds besides what is committed.
type onDisk struct {
	changed, fresh []string
	// ignored are the files git ignores, but for those in folders that only hold what tools make again.
	ignored []string
	kinds   []fs.DirEntry
	// err and ignoredErr are why the first two, or the ignored ones, are not known.
	err, ignoredErr error
}

func readDisk(ctx context.Context, dir string) (d onDisk) {
	var roots []string
	if d.changed, d.fresh, roots, d.err = statusOf(ctx, dir, true); d.err != nil {
		return d
	}
	d.ignored, d.kinds, d.ignoredErr = filesIn(ctx, dir, roots)
	return d
}

// looked are the folders the list looked into, each with what it was like then.
type looked struct {
	mu   sync.Mutex
	seen map[string]lookedAt
}

type lookedAt struct {
	sign string
	held held
}

// folderHeld is lookRepo for the list: it goes by what it found before when nothing that it goes by changed.
func (m *Manager) folderHeld(ctx context.Context, n *gitNotes, src, dir, branch, want string, match bool) held {
	d := readDisk(ctx, dir)
	if n == nil {
		return lookRepo(ctx, nil, d, src, dir, branch, want, match)
	}
	sign := signOf(ctx, n, d, src, dir, branch, want, match)
	m.looked.mu.Lock()
	was, ok := m.looked.seen[dir]
	m.looked.mu.Unlock()
	if ok && sign != "" && was.sign == sign {
		return was.held
	}
	h := lookRepo(ctx, n, d, src, dir, branch, want, match)
	// Commits outside its branch may be on any other one, and what could not be told may be the next time.
	if sign != "" && !h.vague && h.tips[0].Head == h.tips[0].Commit && ctx.Err() == nil {
		m.looked.mu.Lock()
		if m.looked.seen == nil {
			m.looked.seen = map[string]lookedAt{}
		}
		m.looked.seen[dir] = lookedAt{sign, h}
		m.looked.mu.Unlock()
	}
	return h
}

// signOf changes with anything lookRepo goes by; empty when that cannot be told.
func signOf(ctx context.Context, n *gitNotes, d onDisk, src, dir, branch, want string, match bool) string {
	if d.err != nil || d.ignoredErr != nil {
		return ""
	}
	mains, err := mainlines(ctx, n, src, want, branch)
	if err != nil {
		return ""
	}
	refs, err := n.look(ctx, src, refsArgs...)
	if err != nil {
		return ""
	}
	stashes, err := n.look(ctx, src, stashArgs...)
	if err != nil {
		return ""
	}
	own, common, err := gitDirs(dir)
	if err != nil {
		return ""
	}
	sum := sha256.New()
	fmt.Fprintf(sum, "%q %q %q %t %q\n", src, branch, want, match, stashes)
	for _, line := range strings.Split(refs, "\n") {
		if ref, _, _ := strings.Cut(line, " "); ref == "refs/heads/"+branch || slices.Contains(mains, ref) {
			// Of the last line the space at its end is gone.
			fmt.Fprintln(sum, strings.TrimSpace(line))
		}
	}
	head, err := os.ReadFile(filepath.Join(own, "HEAD"))
	if err != nil {
		return ""
	}
	fmt.Fprintf(sum, "%q\n", head)
	for _, name := range slices.Concat([]string{"index", "modules", "locked"}, midwayNames) {
		fmt.Fprintln(sum, stamp(filepath.Join(own, name)))
	}
	fmt.Fprintln(sum, stamp(filepath.Join(common, "logs", "refs", "heads", filepath.FromSlash(branch))))
	for _, f := range slices.Concat(d.changed, []string{""}, d.fresh, []string{""}, d.ignored) {
		fmt.Fprintf(sum, "%q %s\n", f, stamp(filepath.Join(dir, f)))
	}
	// Those the project's folder has as well do not count, for as long as it has them.
	for _, f := range d.ignored {
		fmt.Fprintln(sum, stamp(filepath.Join(src, f)))
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// gitDirs are where git keeps what it knows of the worktree in dir, and of its repository.
func gitDirs(dir string) (own, common string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return "", "", err
	}
	own, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return "", "", errors.New("not a worktree")
	}
	if !filepath.IsAbs(own) {
		own = filepath.Join(dir, own)
	}
	if b, err = os.ReadFile(filepath.Join(own, "commondir")); err != nil {
		return "", "", err
	}
	if common = strings.TrimSpace(string(b)); !filepath.IsAbs(common) {
		common = filepath.Join(own, common)
	}
	return own, common, nil
}

// sizes is about how much disk the folders take up. It only is there to be shown, and counting takes longer than all the
// rest: the list does not wait for it.
type sizes struct {
	mu   sync.Mutex
	of   map[string]*size
	gate gate
}

// size is that of one folder once done is closed, as its task was at seq.
type size struct {
	seq   int64
	done  chan struct{}
	bytes int64
}

// sizeKnown is that of t's folder if it is measured or being measured already.
func (m *Manager) sizeKnown(t protocol.Task) *size {
	m.sizes.mu.Lock()
	defer m.sizes.mu.Unlock()
	if s := m.sizes.of[t.Workdir]; s != nil && s.seq == t.LastSeq {
		return s
	}
	return nil
}

// sizeOf begins to measure t's folder, unless nothing was done there since it was.
func (m *Manager) sizeOf(t protocol.Task) *size {
	m.sizes.mu.Lock()
	defer m.sizes.mu.Unlock()
	if s := m.sizes.of[t.Workdir]; s != nil && s.seq == t.LastSeq {
		return s
	}
	if m.sizes.of == nil {
		m.sizes.of = map[string]*size{}
	}
	s := &size{seq: t.LastSeq, done: make(chan struct{})}
	m.sizes.of[t.Workdir] = s
	m.cloneWG.Go(func() {
		if !m.sizes.gate.enter(m.cloneCtx, m.beside(sizeWorkers, sizeWorkersBeside)) {
			return
		}
		defer m.sizes.gate.leave()
		if s.bytes = spaceOf(m.cloneCtx, t.Workdir); m.cloneCtx.Err() == nil {
			close(s.done)
		}
	})
	return s
}

// wait is how much that is; more means that it is not known yet once ctx is over.
func (s *size) wait(ctx context.Context) (bytes int64, more bool) {
	select {
	case <-s.done:
		return s.bytes, false
	default:
	}
	select {
	case <-s.done:
		return s.bytes, false
	case <-ctx.Done():
		return 0, true
	}
}

// forgetLook has the folder looked into and measured anew, should there be one in its place again.
func (m *Manager) forgetLook(dir string) {
	m.looked.mu.Lock()
	for d := range m.looked.seen {
		if d == dir || strings.HasPrefix(d, dir+string(filepath.Separator)) {
			delete(m.looked.seen, d)
		}
	}
	m.looked.mu.Unlock()
	m.sizes.mu.Lock()
	delete(m.sizes.of, dir)
	m.sizes.mu.Unlock()
}
