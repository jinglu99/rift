package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
)

const (
	// repoTimeout is how long the project list waits for git: a slow disk must not hold it up (decision 0130).
	repoTimeout = 2 * time.Second
	repoTTL     = 30 * time.Second
	// repoReads is how many projects are read at the same time.
	repoReads = 8
)

// projectRepo is the git repository a project is in and where in it, as last read.
type projectRepo struct {
	remote, dir string
	// repos are the repositories in a folder that is in none itself; inRepo tells such a folder from an empty one.
	repos  []string
	inRepo bool
	// known is false until git answered once.
	known bool
	// arrived are those downloaded into it since the last read began, which may have looked before they were there.
	arrived []string
	expires time.Time
	// reading is there while git is asked, and closed once its time is up: a git that cannot be ended, as on a network
	// disk that is gone, must not hold up every list from then on.
	reading <-chan struct{}
}

// addRepos says in each project which repository it is in. One git has no time for keeps what was last read of it.
func (m *Manager) addRepos(list []protocol.Project) {
	var waiting []<-chan struct{}
	slots := make(chan struct{}, repoReads)
	m.repoMu.Lock()
	for _, p := range list {
		r := m.repoCache[p.Path]
		if r == nil {
			r = &projectRepo{}
			m.repoCache[p.Path] = r
		}
		if r.reading == nil && !m.now().Before(r.expires) {
			m.startRead(p.Path, r, slots)
		}
		if r.reading != nil {
			waiting = append(waiting, r.reading)
		}
	}
	m.repoMu.Unlock()
	for _, read := range waiting {
		<-read
	}
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	for i := range list {
		r := m.repoCache[list[i].Path]
		list[i].Repo, list[i].RepoDir = r.remote, r.dir
		m.addGroupRepos(&list[i], r)
	}
}

// startRead reads the repository of the project in dir into r. Caller holds repoMu.
func (m *Manager) startRead(dir string, r *projectRepo, slots chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), m.repoTimeout)
	r.reading = ctx.Done()
	r.expires = m.now().Add(repoTTL)
	r.arrived = nil
	go func() {
		defer cancel()
		var got projectRepo
		var answered bool
		select {
		case slots <- struct{}{}:
			got, answered = readRepo(ctx, dir)
			<-slots
		case <-ctx.Done():
		}
		m.repoMu.Lock()
		defer m.repoMu.Unlock()
		if answered {
			r.take(got)
		}
		r.reading = nil
	}()
}

// take keeps what was read, and what has arrived meanwhile.
func (r *projectRepo) take(got projectRepo) {
	r.remote, r.dir, r.repos, r.inRepo, r.known = got.remote, got.dir, got.repos, got.inRepo, true
	for _, name := range r.arrived {
		if !slices.Contains(r.repos, name) {
			r.repos = append(r.repos, name)
		}
	}
}

// readRepo asks git which repository dir is in; answered is false when that cannot be told now. The address may hold a
// token, so nothing git prints, errors included, goes further than here.
func readRepo(ctx context.Context, dir string) (repo projectRepo, answered bool) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return projectRepo{}, false
	}
	if !inRepo(real) {
		return projectRepo{repos: reposIn(real)}, true
	}
	url, err := git(ctx, dir, nil, "config", "--get", "remote.origin.url")
	remote := normalizeRemote(url)
	if err != nil || remote == "" {
		return projectRepo{inRepo: true}, ctx.Err() == nil
	}
	prefix, err := git(ctx, dir, nil, "rev-parse", "--show-prefix")
	if err != nil {
		return projectRepo{inRepo: true}, ctx.Err() == nil
	}
	return projectRepo{inRepo: true, remote: remote, dir: strings.TrimSuffix(prefix, "/")}, true
}

// inRepo looks for a repository without git: on a Mac without the developer tools, each call of git opens a dialog
// offering to install them.
func inRepo(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// normalizeRemote turns a git address into host/path, the same however the repository is reached: no scheme, user,
// password, port, query or .git, all in lower case. It is empty for a folder on this device, for a remote helper, and
// whenever the result might hold part of a password.
func normalizeRemote(raw string) string {
	scheme, rest, isURL := strings.Cut(strings.ToLower(raw), "://")
	var host, path string
	if isURL {
		if scheme == "file" || strings.Contains(scheme, ":") {
			return ""
		}
		host, path, _ = strings.Cut(rest, "/")
	} else {
		// [user@]host:path. With a slash before the colon it is a folder, with a second colon after it a remote helper.
		host, path, _ = strings.Cut(scheme, ":")
		if strings.Contains(host, "/") || strings.HasPrefix(path, ":") {
			return ""
		}
	}
	host, port, _ := strings.Cut(host[strings.LastIndex(host, "@")+1:], ":")
	if strings.Trim(port, "0123456789") != "" || strings.ContainsAny(host, "?#") || strings.Contains(path, "@") {
		return ""
	}
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || path == "" {
		return ""
	}
	return host + "/" + path
}
