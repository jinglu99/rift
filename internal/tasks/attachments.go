package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	// MaxImageBytes is the upload and Claude inline-image ceiling (5 MiB).
	MaxImageBytes int64 = 5 << 20
	// MaxFileBytes is the upload ceiling for non-image files (20 MiB).
	MaxFileBytes int64 = 20 << 20
	// MaxMessageAttachments is the maximum number of attachments per message.
	MaxMessageAttachments = 5
	// DefaultStagingTTL is how long an unclaimed pre-task upload stays in staging.
	DefaultStagingTTL = 30 * time.Minute
)

var ErrAttachmentNotFound = errors.New("附件不存在")

// TooLargeError reports an upload that exceeds the image or file size limit (HTTP 413).
type TooLargeError struct{ Msg string }

func (e *TooLargeError) Error() string { return e.Msg }

var attachmentImageExts = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".bmp":  "image/bmp",
	".ico":  "image/x-icon",
	".heic": "image/heic",
	".heif": "image/heif",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	".avif": "image/avif",
}

var commonFileExts = map[string]string{
	".pdf":      "application/pdf",
	".txt":      "text/plain",
	".log":      "text/plain",
	".md":       "text/markdown",
	".markdown": "text/markdown",
	".json":     "application/json",
	".yaml":     "application/yaml",
	".yml":      "application/yaml",
	".toml":     "application/toml",
	".csv":      "text/csv",
	".xml":      "application/xml",
	".html":     "text/html",
	".htm":      "text/html",
	".css":      "text/css",
	".js":       "text/javascript",
	".mjs":      "text/javascript",
	".cjs":      "text/javascript",
	".ts":       "text/typescript",
	".tsx":      "text/typescript",
	".jsx":      "text/javascript",
	".go":       "text/x-go",
	".py":       "text/x-python",
	".rs":       "text/x-rust",
	".sh":       "text/x-shellscript",
	".sql":      "application/sql",
	".zip":      "application/zip",
	".gz":       "application/gzip",
}

var sniffedRasterMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
}

func (m *Manager) attachmentsRoot() (string, error) {
	if m.opt.DataDir == "" {
		return "", fmt.Errorf("未配置附件存储目录")
	}
	return filepath.Join(m.opt.DataDir, "attachments"), nil
}

func (m *Manager) stagingTTL() time.Duration {
	if m.opt.StagingTTL > 0 {
		return m.opt.StagingTTL
	}
	return DefaultStagingTTL
}

// ownerDirKey maps a caller to a path-safe staging subdirectory name.
func ownerDirKey(by Creator) string {
	if by.UserID == "" {
		return "owner"
	}
	var b strings.Builder
	b.WriteString("u_")
	for _, r := range by.UserID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "_%x", r)
		}
	}
	return b.String()
}

func validSegment(s string) bool {
	if s == "" || s == "." || s == ".." || strings.HasPrefix(s, ".") {
		return false
	}
	for _, r := range s {
		if r == '/' || r == '\\' || r == 0 || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// sanitizeFilename strips paths and unsafe characters while keeping a readable name and extension.
func sanitizeFilename(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	s = path.Base(s)
	if s == "" || s == "." || s == ".." || s == "/" {
		return "attachment"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimLeft(b.String(), ". ")
	for strings.Contains(out, "..") {
		out = strings.ReplaceAll(out, "..", "_")
	}
	out = strings.TrimRight(out, " ")
	if out == "" {
		return "attachment"
	}
	const maxRunes = 120
	if utf8.RuneCountInString(out) <= maxRunes {
		return out
	}
	ext := path.Ext(out)
	if utf8.RuneCountInString(ext) > 16 {
		ext = ""
	}
	stem := strings.TrimSuffix(out, ext)
	limit := maxRunes - utf8.RuneCountInString(ext)
	rs := []rune(stem)
	if len(rs) > limit {
		rs = rs[:limit]
	}
	return string(rs) + ext
}

func cleanMIME(raw string) string {
	mt, _, err := mime.ParseMediaType(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(mt)
}

func detectAttachment(name, hintedMIME string, head []byte) (string, protocol.AttachmentKind) {
	sniffed := cleanMIME(http.DetectContentType(head))
	ext := strings.ToLower(path.Ext(name))
	hint := cleanMIME(hintedMIME)

	if sniffedRasterMIMEs[sniffed] {
		return sniffed, protocol.AttachmentImage
	}
	if imgMIME, ok := attachmentImageExts[ext]; ok {
		return imgMIME, protocol.AttachmentImage
	}
	if strings.HasPrefix(hint, "image/") {
		return hint, protocol.AttachmentImage
	}
	if m, ok := commonFileExts[ext]; ok {
		return m, protocol.AttachmentFile
	}
	if ext != "" {
		if m := cleanMIME(mime.TypeByExtension(ext)); m != "" {
			return m, protocol.AttachmentFile
		}
	}
	if hint != "" && hint != "application/octet-stream" {
		return hint, protocol.AttachmentFile
	}
	if sniffed != "" {
		return sniffed, protocol.AttachmentFile
	}
	return "application/octet-stream", protocol.AttachmentFile
}

// UploadStaging stores an uploaded file in the caller's staging folder until CreateAs claims it.
func (m *Manager) UploadStaging(ctx context.Context, by Creator, filename, hintedMIME string, src io.Reader) (protocol.AttachmentRef, error) {
	_, _ = m.CleanStaging(ctx)
	return m.saveAttachment(ctx, "", by, filename, hintedMIME, src)
}

// UploadTaskAttachment stores an uploaded file directly inside task id's attachment folder.
func (m *Manager) UploadTaskAttachment(ctx context.Context, id string, by Creator, filename, hintedMIME string, src io.Reader) (protocol.AttachmentRef, error) {
	if _, err := m.get(id); err != nil {
		return protocol.AttachmentRef{}, err
	}
	return m.saveForTask(ctx, id, by, filename, hintedMIME, src)
}

// saveForTask is saveAttachment for whoever does not hold the task, which may be deleted while the file comes in.
func (m *Manager) saveForTask(ctx context.Context, id string, by Creator, filename, hintedMIME string, src io.Reader) (protocol.AttachmentRef, error) {
	ref, err := m.saveAttachment(ctx, id, by, filename, hintedMIME, src)
	if err == nil {
		return ref, nil
	}
	// That explains whatever went wrong; Remove only takes an empty folder.
	if _, gone := m.get(id); gone != nil {
		_ = os.Remove(filepath.Join(m.opt.DataDir, "attachments", id))
		return ref, gone
	}
	return ref, err
}

// saveAttachment stores a file for a task, or in by's staging folder when taskID is empty. An agent's images come here
// with the task locked, so nothing in it may take m.mu.
func (m *Manager) saveAttachment(ctx context.Context, taskID string, by Creator, filename, hintedMIME string, src io.Reader) (protocol.AttachmentRef, error) {
	return m.saveAttachmentAs(ctx, "a_"+randHex(8), taskID, by, filename, hintedMIME, src)
}

func (m *Manager) saveAttachmentAs(ctx context.Context, attID, taskID string, by Creator, filename, hintedMIME string, src io.Reader) (protocol.AttachmentRef, error) {
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return protocol.AttachmentRef{}, err
	}
	ownerKey := ownerDirKey(by)
	var dir string
	if taskID == "" {
		dir = filepath.Join(rootBase, "_staging", ownerKey)
	} else {
		if !validSegment(taskID) {
			return protocol.AttachmentRef{}, ErrNotFound
		}
		dir = filepath.Join(rootBase, taskID)
	}

	head := make([]byte, 512)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return protocol.AttachmentRef{}, fmt.Errorf("read upload head: %w", err)
	}
	head = head[:n]
	if len(head) == 0 {
		return protocol.AttachmentRef{}, &UserError{"不能上传空文件"}
	}

	safeName := sanitizeFilename(filename)
	mimeType, kind := detectAttachment(safeName, hintedMIME, head)
	limit := MaxFileBytes
	tooLargeMsg := "文件不能超过 20 MB"
	if kind == protocol.AttachmentImage {
		limit = MaxImageBytes
		tooLargeMsg = "图片不能超过 5 MB"
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return protocol.AttachmentRef{}, fmt.Errorf("create attachments dir: %w", err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return protocol.AttachmentRef{}, fmt.Errorf("open attachments dir: %w", err)
	}
	defer r.Close()

	diskName := attID + "-" + safeName
	tmpName := ".tmp-" + attID
	f, err := r.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return protocol.AttachmentRef{}, fmt.Errorf("create temp attachment: %w", err)
	}
	cleanupTmp := func() {
		_ = f.Close()
		_ = r.Remove(tmpName)
	}

	if _, err := f.Write(head); err != nil {
		cleanupTmp()
		return protocol.AttachmentRef{}, fmt.Errorf("write attachment head: %w", err)
	}
	copied, err := io.Copy(f, io.LimitReader(src, limit-int64(len(head))+1))
	if err != nil {
		cleanupTmp()
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return protocol.AttachmentRef{}, &TooLargeError{Msg: tooLargeMsg}
		}
		return protocol.AttachmentRef{}, fmt.Errorf("write attachment body: %w", err)
	}
	total := int64(len(head)) + copied
	if total > limit {
		cleanupTmp()
		return protocol.AttachmentRef{}, &TooLargeError{Msg: tooLargeMsg}
	}
	if err := f.Close(); err != nil {
		_ = r.Remove(tmpName)
		return protocol.AttachmentRef{}, fmt.Errorf("close attachment: %w", err)
	}
	if err := os.Rename(filepath.Join(dir, tmpName), filepath.Join(dir, diskName)); err != nil {
		_ = r.Remove(tmpName)
		return protocol.AttachmentRef{}, fmt.Errorf("finalize attachment: %w", err)
	}

	rec := store.AttachmentRecord{
		AttachmentRef: protocol.AttachmentRef{
			ID:   attID,
			Name: safeName,
			MIME: mimeType,
			Size: total,
			Kind: kind,
		},
		TaskID:    taskID,
		OwnerKey:  ownerKey,
		DiskName:  diskName,
		CreatedAt: m.now().UTC().Format(time.RFC3339Nano),
	}
	if _, err := m.opt.Store.CreateAttachment(ctx, rec); err != nil {
		_ = r.Remove(diskName)
		return protocol.AttachmentRef{}, err
	}
	return rec.AttachmentRef, nil
}

var rasterExts = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// saveResultImages stores the raster images of a tool result in the task's attachment folder;
// unsupported, oversized or surplus images are skipped because the agent already has them.
func (m *Manager) saveResultImages(ctx context.Context, t *task, imgs []protocol.InlineImage) []protocol.AttachmentRef {
	if m.opt.DataDir == "" {
		return nil
	}
	var refs []protocol.AttachmentRef
	for _, img := range imgs {
		if len(refs) == MaxMessageAttachments {
			break
		}
		ext, ok := rasterExts[cleanMIME(http.DetectContentType(img.Data))]
		if !ok || int64(len(img.Data)) > MaxImageBytes {
			continue
		}
		name := fmt.Sprintf("image-%d%s", len(refs)+1, ext)
		ref, err := m.saveAttachment(ctx, t.t.ID, Creator{UserID: t.t.CreatedBy}, name, "", bytes.NewReader(img.Data))
		if err != nil {
			log.Printf("task %s: save tool result image: %v", t.t.ID, err)
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}

func validateAttachmentIDs(ids []string) error {
	if len(ids) > MaxMessageAttachments {
		return &UserError{fmt.Sprintf("单条消息最多只能附带 %d 个附件", MaxMessageAttachments)}
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validSegment(id) || seen[id] {
			return &UserError{"附件列表包含无效或重复的附件"}
		}
		seen[id] = true
	}
	return nil
}

// checkStagingAttachments verifies every id belongs to by, is still in staging and has not expired.
func (m *Manager) checkStagingAttachments(ctx context.Context, by Creator, ids []string) ([]store.AttachmentRecord, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if err := validateAttachmentIDs(ids); err != nil {
		return nil, err
	}
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return nil, err
	}
	ownerKey := ownerDirKey(by)
	cutoff := m.now().Add(-m.stagingTTL())
	recs := make([]store.AttachmentRecord, 0, len(ids))
	for _, id := range ids {
		rec, err := m.opt.Store.Attachment(ctx, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err != nil || rec.TaskID != "" || rec.OwnerKey != ownerKey {
			return nil, &UserError{"附件不存在或已过期，请重新上传"}
		}
		if ts, err := time.Parse(time.RFC3339Nano, rec.CreatedAt); err == nil && ts.Before(cutoff) {
			return nil, &UserError{"附件不存在或已过期，请重新上传"}
		}
		src := filepath.Join(rootBase, "_staging", ownerKey, rec.DiskName)
		if st, err := os.Stat(src); err != nil || !st.Mode().IsRegular() {
			return nil, &UserError{"附件文件已丢失，请重新上传"}
		}
		recs = append(recs, rec)
	}
	return recs, nil
}

// claimStagingAttachments atomically moves verified staged files into taskID's directory and updates SQLite.
func (m *Manager) claimStagingAttachments(ctx context.Context, recs []store.AttachmentRecord, taskID string) ([]protocol.AttachmentRef, error) {
	if len(recs) == 0 {
		return nil, nil
	}
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return nil, err
	}
	dstDir := filepath.Join(rootBase, taskID)
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return nil, fmt.Errorf("create task attachments dir: %w", err)
	}
	type moved struct{ src, dst string }
	done := make([]moved, 0, len(recs))
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			_ = os.Rename(done[i].dst, done[i].src)
		}
		_ = os.Remove(dstDir)
	}
	ids := make([]string, 0, len(recs))
	refs := make([]protocol.AttachmentRef, 0, len(recs))
	for _, rec := range recs {
		src := filepath.Join(rootBase, "_staging", rec.OwnerKey, rec.DiskName)
		dst := filepath.Join(dstDir, rec.DiskName)
		if err := os.Rename(src, dst); err != nil {
			rollback()
			return nil, fmt.Errorf("move attachment %s: %w", rec.ID, err)
		}
		done = append(done, moved{src: src, dst: dst})
		ids = append(ids, rec.ID)
		refs = append(refs, rec.AttachmentRef)
	}
	if err := m.opt.Store.AssignAttachments(ctx, ids, taskID); err != nil {
		rollback()
		if errors.Is(err, store.ErrNotFound) {
			return nil, &UserError{"附件已被其他任务使用或已过期，请重新上传"}
		}
		return nil, err
	}
	return refs, nil
}

// resolveTaskAttachments checks that every id belongs to taskID and still exists on disk.
func (m *Manager) resolveTaskAttachments(ctx context.Context, taskID string, ids []string) ([]protocol.AttachmentRef, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if err := validateAttachmentIDs(ids); err != nil {
		return nil, err
	}
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return nil, err
	}
	refs := make([]protocol.AttachmentRef, 0, len(ids))
	for _, id := range ids {
		rec, err := m.opt.Store.Attachment(ctx, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err != nil || rec.TaskID != taskID {
			return nil, &UserError{"附件不存在或不属于这个任务"}
		}
		p := filepath.Join(rootBase, taskID, rec.DiskName)
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
			return nil, &UserError{"附件文件已丢失，请重新上传"}
		}
		refs = append(refs, rec.AttachmentRef)
	}
	return refs, nil
}

// agentAttachments resolves protocol refs into local disk paths for the agent adapter.
func (m *Manager) agentAttachments(ctx context.Context, taskID string, refs []protocol.AttachmentRef) ([]agent.Attachment, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return nil, err
	}
	out := make([]agent.Attachment, 0, len(refs))
	for _, ref := range refs {
		rec, err := m.opt.Store.Attachment(ctx, ref.ID)
		if err != nil {
			return nil, fmt.Errorf("load attachment %s: %w", ref.ID, err)
		}
		if rec.TaskID != taskID {
			return nil, fmt.Errorf("attachment %s belongs to another task", ref.ID)
		}
		out = append(out, agent.Attachment{
			ID:   rec.ID,
			Name: rec.Name,
			MIME: rec.MIME,
			Size: rec.Size,
			Kind: rec.Kind,
			Path: filepath.Join(rootBase, taskID, rec.DiskName),
		})
	}
	return out, nil
}

type rootedFile struct {
	f *os.File
	r *os.Root
}

func (rf *rootedFile) Read(p []byte) (int, error) { return rf.f.Read(p) }
func (rf *rootedFile) Close() error               { return errors.Join(rf.f.Close(), rf.r.Close()) }

// OpenAttachment opens one attachment of taskID through os.Root after symlink verification.
func (m *Manager) OpenAttachment(ctx context.Context, taskID, attID string) (protocol.AttachmentRef, io.ReadCloser, error) {
	var none protocol.AttachmentRef
	if !validSegment(taskID) || !validSegment(attID) {
		return none, nil, ErrAttachmentNotFound
	}
	rec, err := m.opt.Store.Attachment(ctx, attID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return none, nil, err
	}
	if err != nil || rec.TaskID != taskID {
		return none, nil, ErrAttachmentNotFound
	}
	if !validSegment(rec.DiskName) {
		return none, nil, ErrAttachmentNotFound
	}
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return none, nil, err
	}
	dir := filepath.Join(rootBase, taskID)
	dirReal, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return none, nil, ErrAttachmentNotFound
	}
	fileReal, err := filepath.EvalSymlinks(filepath.Join(dirReal, rec.DiskName))
	if err != nil {
		return none, nil, ErrAttachmentNotFound
	}
	rel, err := filepath.Rel(dirReal, fileReal)
	if err != nil || rel != rec.DiskName {
		return none, nil, ErrAttachmentNotFound
	}
	r, err := os.OpenRoot(dirReal)
	if err != nil {
		return none, nil, ErrAttachmentNotFound
	}
	f, err := r.Open(rec.DiskName)
	if err != nil {
		_ = r.Close()
		if errors.Is(err, fs.ErrNotExist) {
			return none, nil, ErrAttachmentNotFound
		}
		return none, nil, fmt.Errorf("open attachment %s: %w", attID, err)
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		_ = f.Close()
		_ = r.Close()
		return none, nil, ErrAttachmentNotFound
	}
	return rec.AttachmentRef, &rootedFile{f: f, r: r}, nil
}

// allowedTaskAttachment permits read-only access strictly to regular files directly inside taskID's
// own attachment directory; symlinks escaping the folder, subdirectories and other tasks are refused.
func (m *Manager) allowedTaskAttachment(taskID, p, base string) bool {
	if m.opt.DataDir == "" || !validSegment(taskID) || p == "" {
		return false
	}
	dir := filepath.Join(m.opt.DataDir, "attachments", taskID)
	dirReal, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	cand := p
	if !filepath.IsAbs(cand) {
		cand = filepath.Join(base, cand)
	}
	real, err := filepath.EvalSymlinks(cand)
	if err != nil {
		return false
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	rel, err := filepath.Rel(dirReal, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !strings.Contains(rel, string(filepath.Separator))
}

// CleanStaging removes unclaimed staging attachments older than StagingTTL.
func (m *Manager) CleanStaging(ctx context.Context) (int, error) {
	if m.opt.DataDir == "" {
		return 0, nil
	}
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return 0, err
	}
	cutoff := m.now().Add(-m.stagingTTL())
	expired, err := m.opt.Store.ExpiredStagingAttachments(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, rec := range expired {
		if validSegment(rec.OwnerKey) && validSegment(rec.DiskName) {
			_ = os.Remove(filepath.Join(rootBase, "_staging", rec.OwnerKey, rec.DiskName))
		}
		if err := m.opt.Store.DeleteAttachment(ctx, rec.ID); err == nil {
			removed++
		}
	}
	// Sweep abandoned temp files left behind by interrupted uploads.
	stagingRoot := filepath.Join(rootBase, "_staging")
	owners, err := os.ReadDir(stagingRoot)
	if err == nil {
		for _, o := range owners {
			if !o.IsDir() || !validSegment(o.Name()) {
				continue
			}
			ownerDir := filepath.Join(stagingRoot, o.Name())
			ents, err := os.ReadDir(ownerDir)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if !strings.HasPrefix(e.Name(), ".tmp-") {
					continue
				}
				if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
					_ = os.Remove(filepath.Join(ownerDir, e.Name()))
				}
			}
		}
	}
	return removed, nil
}

// cleanupUnreferencedAttachments removes attachments of a withdrawn queued message that never entered the conversation.
func (m *Manager) cleanupUnreferencedAttachments(ctx context.Context, taskID string, atts []protocol.AttachmentRef) {
	if len(atts) == 0 || m.opt.DataDir == "" {
		return
	}
	rootBase, err := m.attachmentsRoot()
	if err != nil {
		return
	}
	for _, a := range atts {
		used, err := m.opt.Store.AttachmentReferenced(ctx, taskID, a.ID)
		if err != nil || used {
			continue
		}
		// An image of another task is there once, however often this one was told of it.
		if said, err := m.opt.Store.Mentions(ctx, taskID, protocol.AttachmentURLPrefix+a.ID); err != nil || len(said) > 0 {
			continue
		}
		rec, err := m.opt.Store.Attachment(ctx, a.ID)
		if err != nil || rec.TaskID != taskID {
			continue
		}
		if validSegment(rec.DiskName) {
			_ = os.Remove(filepath.Join(rootBase, taskID, rec.DiskName))
		}
		_ = m.opt.Store.DeleteAttachment(ctx, a.ID)
	}
}
