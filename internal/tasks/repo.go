package tasks

import (
	"context"
	"errors"
	"strings"
	"sync"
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
	expires     time.Time
}

// addRepos says in each project which repository it is in. One git has no time for keeps what was last read of it.
func (m *Manager) addRepos(ctx context.Context, list []protocol.Project) {
	ctx, cancel := context.WithTimeout(ctx, m.repoTimeout)
	defer cancel()
	var wg sync.WaitGroup
	slots := make(chan struct{}, repoReads)
	for _, p := range list {
		m.repoMu.Lock()
		fresh := m.now().Before(m.repoCache[p.Path].expires)
		m.repoMu.Unlock()
		if fresh {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			repo, answered := readRepo(ctx, p.Path)
			if errors.Is(ctx.Err(), context.Canceled) {
				return // whoever asked is gone, which says nothing about git
			}
			m.repoMu.Lock()
			defer m.repoMu.Unlock()
			if !answered {
				repo = m.repoCache[p.Path]
			}
			repo.expires = m.now().Add(repoTTL)
			m.repoCache[p.Path] = repo
		})
	}
	wg.Wait()
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	for i := range list {
		repo := m.repoCache[list[i].Path]
		list[i].Repo, list[i].RepoDir = repo.remote, repo.dir
	}
}

// readRepo asks git which repository dir is in; answered is false when git had no time to say. The address may hold a
// token, so nothing git prints, errors included, goes further than here.
func readRepo(ctx context.Context, dir string) (repo projectRepo, answered bool) {
	url, err := git(ctx, dir, nil, "config", "--get", "remote.origin.url")
	remote := normalizeRemote(url)
	if err != nil || remote == "" {
		return projectRepo{}, ctx.Err() == nil
	}
	prefix, err := git(ctx, dir, nil, "rev-parse", "--show-prefix")
	if err != nil {
		return projectRepo{}, ctx.Err() == nil
	}
	return projectRepo{remote: remote, dir: strings.TrimSuffix(prefix, "/")}, true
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
