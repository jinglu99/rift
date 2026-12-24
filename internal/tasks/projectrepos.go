package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

const (
	maxClones    = 3
	cloneTimeout = time.Hour
	// maxGroupRepos bounds how many repositories one project group's task makes worktrees of.
	maxGroupRepos = 50
	// cloneTemp starts the name of the folder a repository is downloaded into; only a complete one gets its own name.
	cloneTemp = ".rift-clone-"
)

var (
	repoName = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{N}._-]{0,99}$`)
	// scpAddress is git's short form of an ssh address; ext::… and folders with a colon do not match.
	scpAddress = regexp.MustCompile(`^([A-Za-z0-9._-]+@)?[A-Za-z0-9._-]+:([^:\s][^\s]*)$`)
	// addressLogin is the login in an address git prints, which its own settings may have put there.
	addressLogin = regexp.MustCompile(`://[^/\s'"]*@`)
)

// cloneJob is one repository being downloaded, or the reason it is not.
type cloneJob struct {
	url    string
	err    string // set once it failed
	cancel context.CancelFunc
	done   chan struct{}
}

// reposIn lists the git repositories directly inside dir. A hidden folder or a link is not one of a group's.
func reposIn(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, e.Name(), ".git")); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

// isGroup says whether a folder outside any repository, holding repos, is a project group: made as one, or several there.
func isGroup(made bool, repos []string) bool { return made || len(repos) >= 2 }

// groupRepos lists the repositories of the project group at dir now; ok is false when it is none.
func (m *Manager) groupRepos(dir string) (repos []string, ok bool) {
	p, known := m.opt.Workdirs.ProjectFor(dir)
	if !known || inRepo(dir) {
		return nil, false
	}
	repos = reposIn(dir)
	return repos, isGroup(p.MultiRepo && p.Path == dir, repos)
}

// addGroupRepos fills in what p has as a project group, r being what was last read of it.
func (m *Manager) addGroupRepos(p *protocol.Project, r *projectRepo) {
	p.MultiRepo = !r.inRepo && isGroup(p.MultiRepo, r.repos)
	if !p.MultiRepo {
		return
	}
	m.cloneMu.Lock()
	defer m.cloneMu.Unlock()
	jobs := m.clones[p.Path]
	for _, name := range r.repos {
		if jobs[name] == nil {
			p.Repos = append(p.Repos, protocol.ProjectRepo{Name: name, State: protocol.RepoReady})
		}
	}
	for name, j := range jobs {
		pr := protocol.ProjectRepo{Name: name, State: protocol.RepoCloning, URL: j.url, Error: j.err}
		if j.err != "" {
			pr.State = protocol.RepoFailed
		}
		p.Repos = append(p.Repos, pr)
	}
	slices.SortFunc(p.Repos, func(a, b protocol.ProjectRepo) int { return strings.Compare(a.Name, b.Name) })
}

// forgetRepo makes the next project list read dir again.
func (m *Manager) forgetRepo(dir string) {
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	if r := m.repoCache[dir]; r != nil {
		r.expires = time.Time{}
	}
}

// repoArrived has the project list show a repository just downloaded into dir, whatever it last read there.
func (m *Manager) repoArrived(dir, name string) {
	m.repoMu.Lock()
	defer m.repoMu.Unlock()
	if r := m.repoCache[dir]; r != nil {
		r.arrived = append(r.arrived, name)
		r.take(*r)
		r.expires = time.Time{}
	}
}

// repoAddress checks a git address and says what folder it goes into. The address is kept in the config file and shown,
// so one with a login in it is refused.
func repoAddress(raw string) (workdirs.Clone, error) {
	addr := strings.TrimSpace(raw)
	bad := func(why string) (workdirs.Clone, error) { return workdirs.Clone{}, &UserError{why} }
	// The address itself is left out: it may hold a password.
	const secret = "git 地址里不要带用户名、密码或令牌，请用这台设备上已有的 git 登录或 SSH 密钥"
	unknown := "看不懂这个 git 地址，请用 https:// 或 git@ 开头的完整地址"
	if strings.HasPrefix(addr, "-") || strings.ContainsFunc(addr, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return bad(unknown)
	}
	var where string
	if strings.Contains(addr, "://") {
		u, err := url.Parse(addr)
		if err != nil {
			return bad(unknown)
		}
		switch u.Scheme {
		case "https", "http", "git":
			if u.User != nil {
				return bad(secret)
			}
		case "ssh":
			if _, has := u.User.Password(); has {
				return bad(secret)
			}
		case "file":
		default:
			return bad(unknown)
		}
		if u.RawQuery != "" || u.Fragment != "" {
			return bad(secret)
		}
		if u.Host == "" && u.Scheme != "file" {
			return bad(unknown)
		}
		where = u.Path
	} else if g := scpAddress.FindStringSubmatch(addr); g != nil {
		where = g[2]
	} else {
		return bad(unknown)
	}
	name := strings.TrimSuffix(path.Base(strings.TrimRight(where, "/")), ".git")
	if !repoName.MatchString(name) {
		return bad(unknown)
	}
	return workdirs.Clone{Name: name, URL: addr}, nil
}

// cleanDefaultBranch checks a project group's default branch; empty means each repository's own main branch.
func cleanDefaultBranch(b string) (string, error) {
	b = strings.TrimSpace(b)
	if b != "" && !lookupName(b) {
		return "", &UserError{"默认分支的名字不对：" + b}
	}
	return b, nil
}

// AddRepos downloads repositories into a project group, making the group first when req names none. It answers at once:
// the project list tells how far each one is.
func (m *Manager) AddRepos(ctx context.Context, req protocol.AddReposRequest) (protocol.Project, error) {
	var none protocol.Project
	var add []workdirs.Clone
	for _, raw := range req.URLs {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		c, err := repoAddress(raw)
		if err != nil {
			return none, err
		}
		if i := slices.IndexFunc(add, func(o workdirs.Clone) bool { return strings.EqualFold(o.Name, c.Name) }); i >= 0 {
			return none, &UserError{"有两个仓库的文件夹都叫 " + c.Name + "，不能放在同一个项目组里"}
		}
		add = append(add, c)
	}
	if len(add) == 0 {
		return none, &UserError{"请至少填一个 git 地址"}
	}
	if len(add) > maxGroupRepos {
		return none, &UserError{fmt.Sprintf("一次最多添加 %d 个仓库", maxGroupRepos)}
	}
	if _, err := exec.LookPath("git"); err != nil {
		return none, &UserError{"这台设备没有安装 git"}
	}
	dir := req.Path
	if dir == "" {
		var err error
		if dir, err = m.makeGroup(req); err != nil {
			return none, err
		}
	} else {
		p, ok := m.opt.Workdirs.ProjectFor(dir)
		if _, group := m.groupRepos(p.Path); !ok || p.Path != dir || !group {
			return none, &UserError{"这个项目不是项目组"}
		}
	}
	if err := m.startClones(dir, add); err != nil {
		return none, err
	}
	return m.project(ctx, dir)
}

// project is the listed project at dir.
func (m *Manager) project(ctx context.Context, dir string) (protocol.Project, error) {
	m.forgetRepo(dir)
	list, err := m.Projects(ctx)
	if err != nil {
		return protocol.Project{}, err
	}
	for _, p := range list {
		if p.Path == dir {
			return p, nil
		}
	}
	return protocol.Project{}, workdirs.ErrNotProject
}

// makeGroup makes the folder of a new project group and adds it to the projects.
func (m *Manager) makeGroup(req protocol.AddReposRequest) (string, error) {
	name := strings.TrimSpace(req.Name)
	switch {
	case name == "":
		return "", &UserError{"请填写项目组的名称"}
	case utf8.RuneCountInString(name) > workdirs.MaxNameLen:
		return "", &UserError{fmt.Sprintf("名称最长 %d 个字", workdirs.MaxNameLen)}
	case strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\:`) || strings.ContainsFunc(name, unicode.IsControl):
		return "", &UserError{"名称会用作文件夹名，不能以 . 开头，也不能有 / \\ :"}
	}
	branch, err := cleanDefaultBranch(req.DefaultBranch)
	if err != nil {
		return "", err
	}
	parent := req.Parent
	if parent == "" {
		if parent = m.opt.GroupRoot; parent == "" {
			return "", &UserError{"请选择放在哪个文件夹"}
		}
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return "", &UserError{"建不了文件夹：" + parent}
		}
	}
	if !filepath.IsAbs(parent) {
		return "", &UserError{"文件夹必须是绝对路径：" + parent}
	}
	real, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", &UserError{"找不到这个文件夹：" + parent}
	}
	if inRepo(real) {
		return "", &UserError{"这个文件夹在一个 git 仓库里，请换一个"}
	}
	if m.inPrivateFolders(real, "") {
		return "", &UserError{"不能放在对话文件夹或工作区位置里，请换一个"}
	}
	dir := filepath.Join(real, name)
	if err := os.Mkdir(dir, 0o755); errors.Is(err, os.ErrExist) {
		return "", &UserError{"已经有这个文件夹了：" + dir + "。换个名称，或者用“添加项目”添加它"}
	} else if err != nil {
		return "", &UserError{"建不了文件夹：" + dir}
	}
	if _, err := m.opt.Workdirs.Add(dir); err != nil {
		_ = os.Remove(dir)
		return "", err
	}
	if err := m.opt.Workdirs.MarkMultiRepo(dir, branch); err != nil {
		_, _ = m.opt.Workdirs.Remove(dir)
		_ = os.Remove(dir)
		return "", err
	}
	return dir, nil
}

// startClones notes add as wanted by the group in dir and starts downloading; one that failed before is tried again.
func (m *Manager) startClones(dir string, add []workdirs.Clone) error {
	m.cloneMu.Lock()
	defer m.cloneMu.Unlock()
	for _, c := range add {
		if j := m.clones[dir][c.Name]; j != nil {
			if j.err == "" {
				return &UserError{c.Name + " 正在下载"}
			}
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, c.Name)); err == nil {
			return &UserError{"项目组里已经有 " + c.Name + " 了"}
		}
	}
	if err := m.opt.Workdirs.PutClones(dir, add); err != nil {
		return err
	}
	for _, c := range add {
		m.runClone(dir, c)
	}
	return nil
}

// resumeClones goes on with what riftd had not finished downloading when it stopped.
func (m *Manager) resumeClones() {
	if m.opt.Workdirs == nil {
		return
	}
	m.cloneMu.Lock()
	defer m.cloneMu.Unlock()
	for dir, list := range m.opt.Workdirs.Clones() {
		for _, c := range list {
			m.runClone(dir, c)
		}
	}
}

// runClone downloads c in the background. Caller holds cloneMu.
func (m *Manager) runClone(dir string, c workdirs.Clone) {
	ctx, cancel := context.WithTimeout(m.cloneCtx, cloneTimeout)
	j := &cloneJob{url: c.URL, cancel: cancel, done: make(chan struct{})}
	if m.clones[dir] == nil {
		m.clones[dir] = map[string]*cloneJob{}
	}
	m.clones[dir][c.Name] = j
	m.cloneWG.Go(func() {
		defer close(j.done)
		defer cancel()
		var err error
		select {
		case m.cloneSlot <- struct{}{}:
			err = cloneRepo(ctx, dir, c)
			<-m.cloneSlot
		case <-ctx.Done():
			err = ctx.Err()
		}
		// Before cloneMu, which the project list takes while it holds repoMu: until the job goes, the list has it.
		if err == nil {
			m.repoArrived(dir, c.Name)
		} else {
			m.forgetRepo(dir)
		}
		m.cloneMu.Lock()
		defer m.cloneMu.Unlock()
		// Stopping riftd leaves the rest for its next start; a job taken off the list has nobody left to tell.
		if m.cloneCtx.Err() != nil || m.clones[dir][c.Name] != j {
			return
		}
		if err != nil {
			j.err = err.Error()
			return
		}
		delete(m.clones[dir], c.Name)
		if err := m.opt.Workdirs.DropClone(dir, c.Name); err != nil {
			log.Printf("tasks: %s is downloaded, but the config still lists it: %v", c.Name, err)
		}
	})
}

// cloneRepo downloads c into dir. git may use the logins this device has, but never asks for one.
func cloneRepo(ctx context.Context, dir string, c workdirs.Clone) error {
	dst, tmp := filepath.Join(dir, c.Name), filepath.Join(dir, cloneTemp+c.Name)
	if _, err := os.Lstat(dst); err == nil {
		return errors.New("项目组里已经有同名的文件夹")
	}
	if err := os.RemoveAll(tmp); err != nil {
		return errors.New("清不掉上次没下完的文件夹 " + filepath.Base(tmp))
	}
	defer os.RemoveAll(tmp)
	cmd := exec.CommandContext(ctx, "git", "clone", "--quiet", "--", c.URL, tmp)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never", "LC_ALL=C",
		"GIT_ALLOW_PROTOCOL=https:http:ssh:git:file")
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		if _, err := git(ctx, dir, nil, "config", "--get", "core.sshCommand"); err != nil {
			cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
		}
	}
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("下载超过一小时还没完成，已停止")
		}
		return errors.New("下载失败：" + cloneComplaint(errOut.String(), err))
	}
	if _, err := os.Lstat(dst); err == nil {
		return errors.New("项目组里已经有同名的文件夹")
	}
	if err := os.Rename(tmp, dst); err != nil {
		return errors.New("下载完了，但放不进项目组：" + filepath.Base(dst))
	}
	return nil
}

// cloneComplaint is the end of what git printed, without any login in an address.
func cloneComplaint(out string, err error) string {
	out = strings.TrimSpace(addressLogin.ReplaceAllString(out, "://"))
	if out == "" {
		return err.Error()
	}
	lines := strings.Split(out, "\n")
	return strings.Join(lines[max(0, len(lines)-4):], "\n")
}

// RemoveRepo stops downloading a repository, or forgets one that failed. A downloaded one is the user's own to delete.
func (m *Manager) RemoveRepo(ctx context.Context, req protocol.RemoveRepoRequest) (protocol.Project, error) {
	m.cloneMu.Lock()
	j := m.clones[req.Path][req.Name]
	if j == nil {
		m.cloneMu.Unlock()
		return protocol.Project{}, &UserError{"这个仓库不在下载列表里。已经下载的仓库，直接删掉它的文件夹就行"}
	}
	if err := m.opt.Workdirs.DropClone(req.Path, req.Name); err != nil {
		m.cloneMu.Unlock()
		return protocol.Project{}, err
	}
	delete(m.clones[req.Path], req.Name)
	m.cloneMu.Unlock()
	j.cancel()
	<-j.done
	return m.project(ctx, req.Path)
}

// RemoveProject takes a project off the list and stops what was still downloading into it; its files stay.
func (m *Manager) RemoveProject(dir string) ([]string, error) {
	list, err := m.opt.Workdirs.Remove(dir)
	if err != nil {
		return nil, err
	}
	m.cloneMu.Lock()
	var stopped []*cloneJob
	for path, jobs := range m.clones {
		if slices.Contains(list, path) {
			continue
		}
		for _, j := range jobs {
			stopped = append(stopped, j)
		}
		delete(m.clones, path)
	}
	m.cloneMu.Unlock()
	for _, j := range stopped {
		j.cancel()
		<-j.done
	}
	return list, nil
}
