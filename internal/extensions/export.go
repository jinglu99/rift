package extensions

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"rift/internal/protocol"
)

const (
	maxFiles = 500
	maxBytes = 20 << 20
)

var ErrTooLarge = fmt.Errorf("技能太大：最多 %d 个文件、%d MB", maxFiles, maxBytes>>20)

func (l *Library) find(id string) (entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ix, err := l.load()
	if err != nil {
		return entry{}, err
	}
	for _, e := range ix.Items {
		if e.ID == id {
			return e, nil
		}
	}
	return entry{}, ErrNotFound
}

// Export packs an entry for another of the owner's devices; a linked skill is exported as its source is now.
func (l *Library) Export(ctx context.Context, id string) (protocol.ExtensionExport, error) {
	e, err := l.find(id)
	if err != nil {
		return protocol.ExtensionExport{}, err
	}
	v := l.view(e)
	if v.Status != protocol.ExtensionOK {
		return protocol.ExtensionExport{}, errors.New(v.StatusText)
	}
	exp := protocol.ExtensionExport{Kind: e.Kind, Name: e.Name, Description: v.Description}
	if e.Kind == protocol.ExtensionMCP {
		raw, _, text := l.server(e)
		if raw == nil {
			return protocol.ExtensionExport{}, errors.New(text)
		}
		exp.MCPConfig = raw
		return exp, nil
	}
	exp.Files, err = packSkill(l.skillPath(e.Name))
	return exp, err
}

// packSkill reads every regular file under dir; a link is followed only while it stays inside the skill.
func packSkill(dir string) ([]protocol.ExportFile, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve skill: %w", err)
	}
	var files []protocol.ExportFile
	total := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		real := p
		if d.Type()&fs.ModeSymlink != 0 {
			if real, err = filepath.EvalSymlinks(p); err != nil || !within(real, root) {
				return nil
			}
		}
		st, err := os.Stat(real)
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if len(files) >= maxFiles || total+int(st.Size()) > maxBytes {
			return ErrTooLarge
		}
		data, err := os.ReadFile(real)
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		total += len(data)
		files = append(files, protocol.ExportFile{Path: filepath.ToSlash(rel), Mode: uint32(st.Mode().Perm()), Data: data})
		return nil
	})
	return files, err
}

func within(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ImportCopy keeps an entry exported by another device as a copy; nothing is left behind when it is refused.
func (l *Library) ImportCopy(ctx context.Context, device string, exp protocol.ExtensionExport) (protocol.Extension, error) {
	if err := safeName(exp.Name); err != nil {
		return protocol.Extension{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ix, err := l.load()
	if err != nil {
		return protocol.Extension{}, err
	}
	if taken(ix, exp.Kind, exp.Name) {
		return protocol.Extension{}, &NameTakenError{Kind: exp.Kind, Name: exp.Name}
	}
	e := entry{ID: newID(), Kind: exp.Kind, Name: exp.Name, Description: exp.Description, Origin: protocol.OriginCopy, CopiedFrom: device, Enabled: true, EnabledAgents: allAgents}
	switch exp.Kind {
	case protocol.ExtensionSkill:
		if err := l.unpackSkill(e.ID, exp.Name, exp.Files); err != nil {
			return protocol.Extension{}, err
		}
	case protocol.ExtensionMCP:
		if _, err := summarize(exp.MCPConfig); err != nil {
			return protocol.Extension{}, err
		}
		if err := os.MkdirAll(filepath.Join(l.dir, "mcp"), 0o700); err != nil {
			return protocol.Extension{}, fmt.Errorf("create mcp dir: %w", err)
		}
		if err := os.WriteFile(l.mcpPath(e.ID), exp.MCPConfig, 0o600); err != nil {
			return protocol.Extension{}, fmt.Errorf("write mcp config: %w", err)
		}
	default:
		return protocol.Extension{}, fmt.Errorf("不认识的类别：%s", exp.Kind)
	}
	ix.Items = append(ix.Items, e)
	if err := l.save(ix); err != nil {
		if e.Kind == protocol.ExtensionSkill {
			_ = os.RemoveAll(l.skillPath(e.Name))
		} else {
			_ = os.Remove(l.mcpPath(e.ID))
		}
		return protocol.Extension{}, err
	}
	return l.view(e), nil
}

// unpackSkill writes the files into a scratch folder and moves it into place only once all of them are in.
func (l *Library) unpackSkill(id, name string, files []protocol.ExportFile) error {
	if len(files) > maxFiles {
		return ErrTooLarge
	}
	skills := filepath.Join(l.dir, "skills")
	if err := os.MkdirAll(skills, 0o700); err != nil {
		return fmt.Errorf("create skills dir: %w", err)
	}
	tmp, err := os.MkdirTemp(skills, ".import-"+id+"-")
	if err != nil {
		return fmt.Errorf("create scratch dir: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()
	total := 0
	for _, f := range files {
		clean := path.Clean(f.Path)
		if f.Path == "" || path.IsAbs(f.Path) || strings.Contains(f.Path, `\`) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("文件路径不安全：%q", f.Path)
		}
		if total += len(f.Data); total > maxBytes {
			return ErrTooLarge
		}
		dst := filepath.Join(tmp, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return fmt.Errorf("文件路径冲突：%q", f.Path)
		}
		// O_EXCL: a path given twice, or a file where a folder already is, is refused rather than overwritten.
		w, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, os.FileMode(f.Mode&0o755|0o600))
		if err != nil {
			return fmt.Errorf("文件路径冲突：%q", f.Path)
		}
		_, werr := w.Write(f.Data)
		if cerr := w.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fmt.Errorf("write %s: %w", f.Path, werr)
		}
	}
	if _, err := readSkill(tmp); err != nil {
		return fmt.Errorf("不是可用的技能：%w", err)
	}
	dst := l.skillPath(name)
	if _, err := os.Lstat(dst); err == nil {
		return &NameTakenError{Kind: protocol.ExtensionSkill, Name: name}
	}
	if err := os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("move skill into place: %w", err)
	}
	ok = true
	return nil
}
