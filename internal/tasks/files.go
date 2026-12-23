package tasks

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

const (
	maxListed  = 500
	maxScanned = 10000
	maxText    = 1 << 20
	maxImage   = 5 << 20
	sniffBytes = 8 << 10
)

var (
	ErrOutsideProject = errors.New("路径不在项目里")
	ErrFileNotFound   = errors.New("文件不存在")
)

var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".svg": "image/svg+xml", ".bmp": "image/bmp", ".ico": "image/x-icon",
}

// ListFiles lists one directory of the task's project; rel is slash-separated and relative to the project root.
func (m *Manager) ListFiles(ctx context.Context, id, rel string) (protocol.DirListing, error) {
	var none protocol.DirListing
	r, f, clean, err := m.openInProject(id, rel)
	if err != nil {
		return none, err
	}
	defer r.Close()
	defer f.Close()
	root := r.Name()
	if st, err := f.Stat(); err != nil {
		return none, fmt.Errorf("stat %s: %w", rel, err)
	} else if !st.IsDir() {
		return none, &UserError{"这不是文件夹"}
	}
	ents, err := f.ReadDir(maxScanned + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return none, fmt.Errorf("read dir %s: %w", rel, err)
	}
	out := protocol.DirListing{Path: rel, Entries: []protocol.FileEntry{}, Truncated: len(ents) > maxScanned}
	ents = ents[:min(len(ents), maxScanned)]
	type item struct {
		e    fs.DirEntry
		kind protocol.FileKind
	}
	// What a project group's task shows of the group itself is behind links that lead out of its own folder.
	var group *os.Root
	if gr, err := m.groupRoot(id, clean); err == nil && gr != "" {
		if group, err = os.OpenRoot(gr); err != nil {
			return none, fmt.Errorf("open project group: %w", err)
		}
		defer group.Close()
	}
	behind := func(e fs.DirEntry) (*os.Root, string) {
		if group != nil && linksTo(filepath.Join(root, e.Name()), filepath.Join(group.Name(), e.Name())) {
			return group, group.Name()
		}
		return r, root
	}
	items := make([]item, 0, len(ents))
	for _, e := range ents {
		if e.Name() == ".git" {
			continue
		}
		er, eroot := behind(e)
		items = append(items, item{e, entryKind(er, eroot, filepath.Join(clean, e.Name()), e)})
	}
	slices.SortFunc(items, func(a, b item) int {
		if ad, bd := a.kind == protocol.FileDir, b.kind == protocol.FileDir; ad != bd {
			if ad {
				return -1
			}
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.e.Name()), strings.ToLower(b.e.Name())); c != 0 {
			return c
		}
		return strings.Compare(a.e.Name(), b.e.Name())
	})
	if len(items) > maxListed {
		items, out.Truncated = items[:maxListed], true
	}
	for _, it := range items {
		fe := protocol.FileEntry{Name: it.e.Name(), Kind: it.kind}
		if it.kind == protocol.FileRegular {
			er, _ := behind(it.e)
			if info, err := er.Stat(filepath.Join(clean, it.e.Name())); err == nil {
				fe.Size = info.Size()
			}
		}
		out.Entries = append(out.Entries, fe)
	}
	return out, nil
}

// entryKind follows symlinks with the same checks as opening, so a link that cannot be opened is "other".
func entryKind(r *os.Root, root, name string, e fs.DirEntry) protocol.FileKind {
	mode := e.Type()
	if mode&fs.ModeSymlink != 0 {
		if checkInside(root, name) != nil {
			return protocol.FileOther
		}
		info, err := r.Stat(name)
		if err != nil {
			return protocol.FileOther
		}
		mode = info.Mode()
	}
	switch {
	case mode.IsDir():
		return protocol.FileDir
	case mode.IsRegular():
		return protocol.FileRegular
	}
	return protocol.FileOther
}

// ReadFile reads one project file for preview, refusing to load large text or images.
func (m *Manager) ReadFile(ctx context.Context, id, rel string) (protocol.FileContent, error) {
	var none protocol.FileContent
	if rel == "" {
		return none, &UserError{"请指定要预览的文件"}
	}
	r, f, _, err := m.openInProject(id, rel)
	if err != nil {
		return none, err
	}
	defer r.Close()
	defer f.Close()
	st, err := f.Stat()
	switch {
	case err != nil:
		return none, fmt.Errorf("stat %s: %w", rel, err)
	case st.IsDir():
		return none, &UserError{"这是文件夹，不能预览"}
	case !st.Mode().IsRegular():
		return none, &UserError{"这种文件不能预览"}
	}
	out := protocol.FileContent{Path: rel, Size: st.Size()}
	mime, image := imageTypes[strings.ToLower(path.Ext(rel))]
	limit := int64(maxText)
	if image {
		limit = maxImage
	}
	if st.Size() > limit {
		out.Kind = protocol.FileTooLarge
		return out, nil
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return none, fmt.Errorf("read %s: %w", rel, err)
	}
	switch {
	case int64(len(b)) > limit:
		out.Kind = protocol.FileTooLarge
	case image:
		out.Kind, out.Mime, out.Data = protocol.FileImage, mime, base64.StdEncoding.EncodeToString(b)
	case bytes.IndexByte(b[:min(len(b), sniffBytes)], 0) >= 0 || !utf8.Valid(b):
		out.Kind = protocol.FileBinary
	default:
		out.Kind, out.Text = protocol.FileText, string(b)
	}
	return out, nil
}

// browseRoot is the folder the owner may look at for a task: its chat folder, its worktree or its project.
func (m *Manager) browseRoot(snap protocol.Task) (string, error) {
	switch {
	case snap.Chat:
		root, err := filepath.EvalSymlinks(snap.Workdir)
		if err != nil {
			return "", ErrChatFolderGone
		}
		return root, nil
	case snap.WorktreeOf != "":
		if !m.inOwnWorktree(snap, snap.Workdir, "") {
			return "", workdirs.ErrNotProject
		}
		root, err := filepath.EvalSymlinks(snap.Workdir)
		if err != nil {
			return "", ErrProjectGone
		}
		return root, nil
	}
	p, ok := m.opt.Workdirs.ProjectFor(snap.Workdir)
	if !ok {
		return "", workdirs.ErrNotProject
	}
	return p.Path, nil
}

// groupRoot is the project group whose content the top folder of a task's worktrees links to; "" anywhere else.
func (m *Manager) groupRoot(id, clean string) (string, error) {
	t, err := m.lock(id)
	if err != nil {
		return "", err
	}
	snap := t.t
	t.mu.Unlock()
	if len(snap.WorktreeRepos) == 0 || clean != "." {
		return "", nil
	}
	return filepath.EvalSymlinks(snap.WorktreeOf)
}

// openInProject resolves rel inside the task's project and opens it through os.Root, so a link swapped
// in after the check still cannot reach outside the project.
func (m *Manager) openInProject(id, rel string) (*os.Root, *os.File, string, error) {
	t, err := m.lock(id)
	if err != nil {
		return nil, nil, "", err
	}
	snap := t.t
	t.mu.Unlock()
	clean, err := cleanRel(rel)
	if err != nil {
		return nil, nil, "", err
	}
	root, err := m.browseRoot(snap)
	if err != nil {
		return nil, nil, "", err
	}
	if first, _, _ := strings.Cut(clean, string(filepath.Separator)); len(snap.WorktreeRepos) > 0 && first != "." {
		if group, err := filepath.EvalSymlinks(snap.WorktreeOf); err == nil && linksTo(filepath.Join(root, first), filepath.Join(group, first)) {
			root = group
		}
	}
	if err := checkInside(root, clean); err != nil {
		return nil, nil, "", err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil, "", fmt.Errorf("open project: %w", err)
	}
	// Opening a pipe waits until something writes to it, so anything that is neither a file nor a
	// folder is turned away before that.
	if st, err := r.Stat(clean); err == nil && !st.Mode().IsRegular() && !st.IsDir() {
		r.Close()
		return nil, nil, "", &UserError{"这种文件不能预览"}
	}
	f, err := r.Open(clean)
	if err != nil {
		r.Close()
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, nil, "", ErrFileNotFound
		case errors.Is(err, fs.ErrPermission):
			return nil, nil, "", &UserError{"没有权限读这个文件"}
		}
		return nil, nil, "", ErrOutsideProject
	}
	return r, f, clean, nil
}

// checkInside resolves every link in clean and refuses targets outside root or inside a .git directory.
func checkInside(root, clean string) error {
	real, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrFileNotFound
	} else if err != nil {
		return ErrOutsideProject
	}
	inside, err := filepath.Rel(root, real)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return ErrOutsideProject
	}
	if slices.Contains(strings.Split(inside, string(filepath.Separator)), ".git") {
		return ErrFileNotFound
	}
	return nil
}

// cleanRel accepts only plain relative paths; .git anywhere reads as missing because it can hold credentials.
func cleanRel(rel string) (string, error) {
	if rel == "" {
		return ".", nil
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return "", ErrOutsideProject
	}
	for seg := range strings.SplitSeq(rel, "/") {
		switch seg {
		case "", ".", "..":
			return "", ErrOutsideProject
		case ".git":
			return "", ErrFileNotFound
		}
	}
	return filepath.FromSlash(rel), nil
}
