package tasks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"rift/internal/protocol"
)

// held is what a task's own folder and branch hold that is not in the main branch of its project.
type held struct {
	// loses would be gone for good, or cannot be told apart from that; unmerged stays on a branch or in a stash.
	loses, unmerged []string
	// apart is what of both is, or may be, work that the main branch lacks: with some, the user cannot have it all.
	apart []string
	// onBranch means that some of unmerged is on its own branch. matched says where in the main branch the same changes
	// are, for what only that shows to be merged.
	onBranch bool
	matched  []string
	// moved means that the task made commits.
	moved bool
	tips  []tip
	// vague means that something could not be found out.
	vague bool
	// mark changes with anything of this.
	mark string
}

// tip is where one repository's part of a task stood when it was looked at.
type tip struct {
	Repo   string `json:"repo"`
	Dir    string `json:"dir"`
	Head   string `json:"head,omitempty"`
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
	// Drop means that Branch is to go: all of it is merged, or the user said so. Keep means that Commit may be nowhere
	// else then, so that it is kept for a while.
	Drop bool `json:"drop,omitempty"`
	Keep bool `json:"keep,omitempty"`
}

// look runs a git command that changes nothing, not even git's own notes on the files.
func look(ctx context.Context, dir string, args ...string) (string, error) {
	return git(ctx, dir, []string{"GIT_OPTIONAL_LOCKS=0"}, args...)
}

// lookInto works out what cleaning t's folder and branch would lose. What it cannot find out counts as lost. match has the
// same changes in other commits count as merged. With notes it is for the list (cleanlook.go).
func (m *Manager) lookInto(ctx context.Context, t protocol.Task, match bool, n *gitNotes) held {
	want := ""
	if p, ok := m.opt.Workdirs.ProjectFor(t.WorktreeOf); ok {
		want = p.DefaultBranch
	}
	if len(t.WorktreeRepos) == 0 {
		return m.folderHeld(ctx, n, t.WorktreeOf, t.Workdir, t.Branch, want, match)
	}
	parts := make([]held, len(t.WorktreeRepos))
	eachRepo(len(parts), func(i int) {
		name := t.WorktreeRepos[i].Name
		parts[i] = m.folderHeld(ctx, n, filepath.Join(t.WorktreeOf, name), filepath.Join(t.Workdir, name), t.Branch, want, match)
	})
	var all held
	for i, p := range parts {
		in := func(list []string) (out []string) {
			for _, s := range list {
				out = append(out, t.WorktreeRepos[i].Name+"："+s)
			}
			return out
		}
		all.loses, all.unmerged = append(all.loses, in(p.loses)...), append(all.unmerged, in(p.unmerged)...)
		all.apart = append(all.apart, in(p.apart)...)
		all.onBranch, all.matched = all.onBranch || p.onBranch, append(all.matched, in(p.matched)...)
		all.moved, all.tips, all.mark = all.moved || p.moved, append(all.tips, p.tips...), all.mark+p.mark
		all.vague = all.vague || p.vague
	}
	if !missing(t.Workdir) {
		if more := groupExtras(t); len(more) > 0 {
			all.loses = append(all.loses, "文件夹里另外放的 "+some(more))
			all.mark += strings.Join(more, "\x00") + stamps(t.Workdir, more)
		}
	}
	return all
}

func lookRepo(ctx context.Context, n *gitNotes, d onDisk, src, dir, branch, want string, match bool) (h held) {
	h.tips = []tip{{Repo: src, Dir: dir, Branch: branch}}
	at := &h.tips[0]
	raw := []string{}
	unsure := func(why string, err error) {
		h.vague = true
		if err != nil {
			raw = append(raw, err.Error())
		}
		h.loses = append(h.loses, "查不清有没有会丢的："+why)
		h.apart = append(h.apart, "查不清合没合好："+why)
	}
	defer func() {
		sum := sha256.Sum256([]byte(strings.Join(slices.Concat(raw, h.loses, h.unmerged, h.matched, []string{at.Head, at.Commit}), "\x00")))
		h.mark = hex.EncodeToString(sum[:])
	}()
	if missing(src) {
		unsure("项目里原来的仓库找不到了", nil)
		return h
	}
	mains, err := mainlines(ctx, n, src, want, branch)
	if err != nil || len(mains) == 0 {
		unsure("找不到这个项目的主线分支", err)
		return h
	}
	// count is how many commits of rev no main branch has. Those merged by squashing or picking count as well.
	count := func(rev string, not ...string) (int, error) {
		out, err := look(ctx, src, slices.Concat([]string{"rev-list", "--count", rev, "--not"}, mains, not)...)
		if err != nil {
			return 0, err
		}
		return strconv.Atoi(out)
	}
	titles := func(rev string, n int) string {
		out, _ := look(ctx, src, slices.Concat([]string{"log", "--format=%s", "-n3", rev, "--not"}, mains)...)
		list := strings.Split(out, "\n")
		if n > len(list) {
			return strings.Join(list, "、") + " 等"
		}
		return strings.Join(list, "、")
	}
	if branch != "" && hasLocalBranch(ctx, src, branch) {
		n := 0
		if at.Commit, err = look(ctx, src, "rev-parse", "--verify", "refs/heads/"+branch+"^{commit}"); err == nil {
			n, err = count(at.Commit)
		}
		switch {
		case err != nil:
			unsure("读不了分支 "+branch, err)
		case n > 0:
			if match {
				if in := sameInMain(ctx, src, at.Commit, mains); in != "" {
					h.matched, at.Drop, at.Keep = append(h.matched, in), true, true
					break
				}
			}
			h.onBranch = true
			h.unmerged = append(h.unmerged, fmt.Sprintf("%d 个提交还没合进主线：%s", n, titles(at.Commit, n)))
			h.apart = append(h.apart, h.unmerged[len(h.unmerged)-1])
		default:
			at.Drop = true
		}
		// Only its making is noted of a branch without commits of its own; without notes nobody can tell.
		moves, err := look(ctx, src, "reflog", "show", "--format=%H", "refs/heads/"+branch)
		h.moved = err != nil || len(strings.Fields(moves)) != 1
	} else {
		h.moved = true
	}
	if missing(dir) {
		if at.Commit == "" {
			h.apart = append(h.apart, "它的分支和文件夹都不在了，查不清合没合好")
		}
		return h
	}
	if at.Head, err = look(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}"); err != nil {
		unsure("读不了它的文件夹", err)
		return h
	}
	on, _ := look(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if at.Head != at.Commit {
		h.moved = true
		var not []string
		if at.Commit != "" {
			not = []string{at.Commit}
		}
		n, err := count(at.Head, not...)
		if err != nil {
			unsure("读不了它现在的提交", err)
		} else if n > 0 {
			h.apart = append(h.apart, fmt.Sprintf("还有 %d 个提交没合进主线", n))
			if in, err := look(ctx, src, "for-each-ref", "--count=1", "--contains", at.Head, "refs/heads", "refs/remotes", "refs/tags"); err == nil && in != "" {
				h.unmerged = append(h.unmerged, fmt.Sprintf("另一个分支 %s 上有 %d 个提交还没合进主线", orElse(on, "（不详）"), n))
			} else {
				h.loses = append(h.loses, fmt.Sprintf("%d 个不在任何分支上的提交：%s", n, titles(at.Head, n)))
			}
		}
	}
	changed, fresh := d.changed, d.fresh
	if d.err != nil {
		unsure("看不了改动", d.err)
		return h
	}
	if len(changed) > 0 {
		h.loses = append(h.loses, fmt.Sprintf("没提交的改动 %d 个文件：%s", len(changed), some(changed)))
		h.apart = append(h.apart, h.loses[len(h.loses)-1])
	}
	if len(fresh) > 0 {
		h.loses = append(h.loses, fmt.Sprintf("没提交的新文件 %d 个：%s", len(fresh), some(fresh)))
		h.apart = append(h.apart, h.loses[len(h.loses)-1])
	}
	keep := d.worthKeeping(ctx, src, dir)
	if d.ignoredErr != nil {
		unsure("看不了被忽略的文件", d.ignoredErr)
	} else if len(keep) > 0 {
		h.loses = append(h.loses, fmt.Sprintf("被 git 忽略、重新生成不了的 %d 个文件：%s", len(keep), some(keep)))
	}
	all := slices.Concat(changed, fresh, keep)
	raw = append(raw, strings.Join(all, "\x00"), stamps(dir, all))
	stashes, err := n.look(ctx, src, stashArgs...)
	if err != nil {
		unsure("看不了储藏的改动", err)
	}
	stashed := 0
	for _, s := range strings.Split(stashes, "\n") {
		for _, b := range slices.Compact([]string{branch, on}) {
			if b != "" && (strings.HasPrefix(s, "WIP on "+b+":") || strings.HasPrefix(s, "On "+b+":")) {
				stashed++
			}
		}
	}
	if stashed > 0 {
		h.unmerged = append(h.unmerged, fmt.Sprintf("储藏了 %d 份改动（git stash）", stashed))
	}
	if why, err := midway(ctx, src, dir); why != "" || err != nil {
		unsure(orElse(why, "看不了它的状态"), err)
	}
	return h
}

var (
	refsArgs  = []string{"for-each-ref", "--format=%(refname) %(objectname) %(symref)", "refs/heads", "refs/remotes/origin"}
	stashArgs = []string{"stash", "list", "--format=%gs"}
)

// mainNames are what the branch everyone's work ends up in is usually called.
var mainNames = []string{"main", "master", "dev", "develop", "development", "trunk"}

// mainlines are the branches of the repository in src whose commits count as merged: want, the one the user named, what
// origin says is its main one, and those with a usual name; when there is none of them, the one src is on. not is the
// task's own.
func mainlines(ctx context.Context, n *gitNotes, src, want, not string) ([]string, error) {
	out, err := n.look(ctx, src, refsArgs...)
	if err != nil {
		return nil, err
	}
	const here, there = "refs/heads/", "refs/remotes/origin/"
	names := append([]string{want}, mainNames...)
	var refs []string
	for _, line := range strings.Split(out, "\n") {
		at := strings.SplitN(line, " ", 3)
		if at[0] == there+"HEAD" {
			names = append(names, strings.TrimPrefix(at[len(at)-1], there))
			continue
		}
		refs = append(refs, at[0])
	}
	refs = slices.DeleteFunc(refs, func(ref string) bool {
		name, local := strings.CutPrefix(ref, here)
		if !local {
			name = strings.TrimPrefix(ref, there)
		}
		return name == "" || local && name == not || !slices.Contains(names, name)
	})
	if len(refs) > 0 {
		return refs, nil
	}
	if on, err := n.look(ctx, src, "symbolic-ref", "--quiet", "HEAD"); err == nil && on != here+not {
		if _, err := n.look(ctx, src, "rev-parse", "--verify", "--quiet", on+"^{commit}"); err == nil {
			return []string{on}, nil
		}
	}
	return nil, nil
}

// changesIn lists the files in dir with changes that are not committed, and the new ones git is not told to ignore.
func changesIn(ctx context.Context, dir string) (changed, fresh []string, err error) {
	changed, fresh, _, err = statusOf(ctx, dir, false)
	return changed, fresh, err
}

// statusOf also lists, with withIgnored, the files and folders git ignores.
func statusOf(ctx context.Context, dir string, withIgnored bool) (changed, fresh, ignored []string, err error) {
	args := []string{"status", "--porcelain=v2", "-z", "--untracked-files=all", "--ignore-submodules=none"}
	if withIgnored {
		// With matching git does not go through the folders it ignores as a whole, node_modules above all.
		args = append(args, "--ignored=matching")
	}
	out, err := look(ctx, dir, args...)
	if err != nil {
		return nil, nil, nil, err
	}
	list := strings.Split(out, "\x00")
	for i := 0; i < len(list); i++ {
		kind, _, _ := strings.Cut(list[i], " ")
		// How many fields stand before the path; see git-status(1).
		fields := map[string]int{"1": 8, "2": 9, "u": 10}[kind]
		switch {
		case kind == "":
		case kind == "?":
			fresh = append(fresh, strings.TrimPrefix(list[i], "? "))
		case kind == "!":
			ignored = append(ignored, strings.TrimPrefix(list[i], "! "))
		case fields > 0:
			parts := strings.SplitN(list[i], " ", fields+1)
			changed = append(changed, parts[len(parts)-1])
			if kind == "2" {
				i++ // where it was before
			}
		default:
			return nil, nil, nil, errors.New("git status 的结果看不懂")
		}
	}
	return changed, fresh, ignored, nil
}

// midwayNames are what git has for a worktree while it is in the middle of something.
var midwayNames = []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG", "rebase-merge", "rebase-apply"}

// midway says what about the worktree in dir keeps anyone from telling whether all of it is accounted for.
func midway(ctx context.Context, src, dir string) (string, error) {
	own, err := look(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	for _, name := range midwayNames {
		if !missing(filepath.Join(own, name)) {
			return "合并或变基只做到一半", nil
		}
	}
	if !missing(filepath.Join(own, "modules")) {
		return "里面有子模块", nil
	}
	if !missing(filepath.Join(own, "locked")) {
		return "这个 worktree 被锁住了", nil
	}
	files, err := look(ctx, dir, "ls-files", "-v", "-z")
	if err != nil {
		return "", err
	}
	for _, f := range strings.Split(files, "\x00") {
		// A small letter is a file git was told to take for unchanged, S one it does not look at.
		if len(f) > 2 && (f[0] >= 'a' && f[0] <= 'z' || f[0] == 'S' && !missing(filepath.Join(dir, f[2:]))) {
			return "有文件被标记成不看改动", nil
		}
	}
	return "", nil
}

var (
	// madeDirs hold only what their tools make again.
	madeDirs = []string{"node_modules", "__pycache__", ".venv", "venv", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".gradle", ".next", ".nuxt",
		".turbo", ".vite", ".parcel-cache", ".cache", ".expo", "Pods", "DerivedData", ".dart_tool", ".nyc_output", ".svelte-kit", ".angular"}
	// builtDirs usually do, but people also put things there.
	builtDirs = []string{"dist", "build", "out", "target", "coverage", "obj", "test-results", "playwright-report"}
	madeFiles = []string{".DS_Store", "Thumbs.db", ".eslintcache", "expo-env.d.ts", "next-env.d.ts"}
	madeExts  = []string{".log", ".pyc", ".pyo", ".o", ".a", ".so", ".dylib", ".class", ".tsbuildinfo", ".aar", ".apk"}
	// plainExts are what no program or library is called: opening each of those to see takes longest of all.
	plainExts = []string{".md", ".txt", ".html", ".css", ".js", ".cjs", ".mjs", ".jsx", ".ts", ".tsx", ".mts", ".cts", ".json", ".jsonl", ".xml", ".yml", ".yaml",
		".toml", ".csv", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".pdf", ".go", ".py", ".sh", ".kt", ".java", ".swift", ".c", ".h", ".cpp", ".cmake", ".gradle"}
	// ownNames are how files with settings, keys and data are called, wherever they are.
	ownNames = []string{".env*", "*.env", "*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore", "*.sqlite*", "*.db", "*.tfstate*", "*secret*", "*credential*"}
)

// maxLooked bounds how many ignored files are looked at one by one.
const maxLooked = 200000

// fileWorkers is how many of them at the same time.
const fileWorkers = 8

var errTooMany = errors.New("被忽略的文件太多，没有看完")

// filesIn lists the files in roots, which git ignores in dir, but for those in folders that only hold what tools make
// again. A repository in there is one entry.
func filesIn(ctx context.Context, dir string, roots []string) (files []string, kinds []fs.DirEntry, err error) {
	for _, rel := range roots {
		err := filepath.WalkDir(filepath.Join(dir, filepath.FromSlash(rel)), func(p string, d fs.DirEntry, err error) error {
			if err = errors.Join(err, ctx.Err()); err != nil {
				return err
			}
			at, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() != ".git" {
				if slices.Contains(madeDirs, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if len(files) == maxLooked {
				return errTooMany
			}
			files, kinds = append(files, at), append(kinds, d)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return files, kinds, nil
}

// worthKeeping are the ignored files that nothing makes again and that the project's folder has no copy of. When in
// doubt, a file is among them.
func (d onDisk) worthKeeping(ctx context.Context, src, dir string) []string {
	worth := make([]bool, len(d.ignored))
	eachOf(len(d.ignored), fileWorkers, func(i int) {
		p := filepath.Join(dir, d.ignored[i])
		worth[i] = ctx.Err() != nil || d.kinds[i].IsDir() || !madeAgain(filepath.ToSlash(d.ignored[i]), p, d.kinds[i]) && !sameFile(p, filepath.Join(src, d.ignored[i]))
	})
	var keep []string
	for i, f := range d.ignored {
		f = filepath.ToSlash(f)
		if d.kinds[i].IsDir() {
			f += "/"
		}
		if worth[i] {
			keep = append(keep, f)
		}
	}
	return keep
}

// madeAgain is whether the ignored file at p, rel in its folder, is of a kind that is made again when it is needed.
func madeAgain(rel, p string, d fs.DirEntry) bool {
	name := path.Base(rel)
	for _, own := range ownNames {
		if ok, _ := path.Match(own, strings.ToLower(name)); ok {
			return false
		}
	}
	// A link holds nothing itself.
	if d.Type()&fs.ModeSymlink != 0 || slices.Contains(madeFiles, name) || slices.Contains(madeExts, path.Ext(name)) {
		return true
	}
	if slices.ContainsFunc(strings.Split(path.Dir(rel), "/"), func(s string) bool { return slices.Contains(builtDirs, s) }) {
		return true
	}
	return d.Type().IsRegular() && !slices.Contains(plainExts, path.Ext(name)) && compiled(p)
}

// compiled is whether the file at p is a program or library a compiler made.
func compiled(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 4)
	if _, err := io.ReadFull(f, b); err != nil {
		return false
	}
	return slices.Contains([]string{"\x7fELF", "\xcf\xfa\xed\xfe", "\xce\xfa\xed\xfe", "\xca\xfe\xba\xbe", "\x00asm"}, string(b)) || string(b[:2]) == "MZ"
}

// sameFile is whether a and b are files with the same content; large ones are not looked at.
func sameFile(a, b string) bool {
	x, err := os.Lstat(a)
	if err != nil || !x.Mode().IsRegular() || x.Size() > 20<<20 {
		return false
	}
	if y, err := os.Stat(b); err != nil || !y.Mode().IsRegular() || y.Size() != x.Size() {
		return false
	}
	p, err1 := os.ReadFile(a)
	q, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && bytes.Equal(p, q)
}

// some names the first of a list of files.
func some(list []string) string {
	if len(list) <= 5 {
		return strings.Join(list, "、")
	}
	return strings.Join(list[:5], "、") + " 等"
}

// stamps changes when one of the files does.
func stamps(dir string, files []string) string {
	var b strings.Builder
	for _, f := range files {
		if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			fmt.Fprintf(&b, "%d %d\n", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return b.String()
}

// stamp changes when the file at p does, or is another one.
func stamp(p string) string {
	fi, err := os.Lstat(p)
	if err != nil {
		return "-"
	}
	st, _ := fi.Sys().(*syscall.Stat_t)
	if st == nil {
		st = &syscall.Stat_t{}
	}
	return fmt.Sprintf("%d %d %d %s", fi.Size(), fi.ModTime().UnixNano(), st.Ino, fi.Mode())
}

// changedSince is whether a file or folder in dir was written after at, leaving out what tools make again.
func changedSince(dir string, at time.Time) bool {
	changed := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && slices.Contains(madeDirs, d.Name()) {
			return filepath.SkipDir
		}
		if fi, err := d.Info(); err == nil && fi.ModTime().After(at) {
			changed = true
			return filepath.SkipAll
		}
		return nil
	})
	return changed
}

// spaceOf is about how much disk dir takes up. A file with several names counts once.
func spaceOf(ctx context.Context, dir string) int64 {
	var sum int64
	seen := map[uint64]bool{}
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		switch {
		case !ok:
			sum += fi.Size()
		case st.Nlink == 1 || !seen[uint64(st.Ino)]:
			seen[uint64(st.Ino)] = st.Nlink > 1
			sum += int64(st.Blocks) * 512
		}
		return nil
	})
	return sum
}
