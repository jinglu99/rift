package tasks

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"rift/internal/agenttools"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// AgentTools says how agents start riftd's MCP server: Command is the riftd binary, Socket its local socket.
type AgentTools struct {
	Command string
	Socket  string
}

// ErrAgentToken means the token belongs to no current task.
var ErrAgentToken = errors.New("这个任务现在不能用 Rift 的工具")

// claudeTempDirs are where Claude Code keeps its scratch files; only the device owner's tasks may deliver from them.
func claudeTempDirs() []string {
	name := fmt.Sprintf("claude-%d", os.Getuid())
	dirs := []string{filepath.Join("/tmp", name)}
	if d := filepath.Join(os.TempDir(), name); d != dirs[0] {
		dirs = append(dirs, d)
	}
	return dirs
}

// toolsConfig writes the task's MCP config and returns its path; "" when agent tools are off. Caller holds t.mu or owns t.
func (m *Manager) toolsConfig(t *task) string {
	if m.opt.AgentTools == nil || m.opt.DataDir == "" {
		return ""
	}
	if t.toolToken == "" {
		t.toolToken = randHex(32)
		m.tokMu.Lock()
		m.tokens[t.toolToken] = t
		m.tokMu.Unlock()
	}
	dir := filepath.Join(m.opt.DataDir, "agent-tools")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	args := []string{"mcp", "--socket", m.opt.AgentTools.Socket}
	switch {
	case !m.ownAgent(t) && (m.opt.EnvVars != nil || m.opt.Memory != nil):
		args = append(args, "--only", agenttools.ToolName)
	case t.remembers:
		args = append(args, "--memory")
	}
	if hub := m.hubToolsOf(t); hub != "" {
		args = append(args, "--hub", hub)
	}
	cfg := map[string]any{"mcpServers": map[string]any{agenttools.ServerName: map[string]any{
		"type":    "stdio",
		"command": m.opt.AgentTools.Command,
		"args":    args,
		"env":     map[string]string{agenttools.TokenEnv: t.toolToken},
	}}}
	data, err := json.Marshal(cfg)
	if err != nil {
		return ""
	}
	p := filepath.Join(dir, t.t.ID+".json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return ""
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return ""
	}
	return p
}

func (m *Manager) taskByToken(token string) *task {
	m.tokMu.Lock()
	defer m.tokMu.Unlock()
	for k, t := range m.tokens {
		if subtle.ConstantTimeCompare([]byte(k), []byte(token)) == 1 {
			return t
		}
	}
	return nil
}

// OthersToken is whether token belongs to another task than id, whose command brought it. One that belongs to none is
// for the call itself to refuse.
func (m *Manager) OthersToken(token, id string) bool {
	t := m.taskByToken(token)
	if token == "" || t == nil || t.lock() != nil {
		return false
	}
	defer t.mu.Unlock()
	return t.t.ID != id
}

// PublishImage stores an image file the agent of the token's task points at as that task's attachment.
func (m *Manager) PublishImage(ctx context.Context, token, path string) (protocol.PublishImageResponse, error) {
	var none protocol.PublishImageResponse
	t := m.taskByToken(token)
	if token == "" || t == nil {
		return none, ErrAgentToken
	}
	if err := t.lock(); err != nil {
		return none, ErrAgentToken
	}
	id, workdir, createdBy := t.t.ID, t.t.Workdir, t.t.CreatedBy
	t.mu.Unlock()
	path = strings.TrimSpace(path)
	if path == "" {
		return none, &UserError{"缺少图片路径"}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(workdir, path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return none, &UserError{"找不到这个文件：" + path}
	}
	if err := t.lock(); err != nil {
		return none, ErrAgentToken
	}
	inScope := m.taskAllows(t, real)
	t.mu.Unlock()
	if !inScope && (createdBy != "" || !workdirs.Within(real, "", m.agentTemp)) {
		return none, &UserError{"只能交付项目目录或临时目录里的图片：" + path}
	}
	before, err := os.Lstat(real)
	if err != nil || !before.Mode().IsRegular() {
		return none, &UserError{"不是普通文件：" + path}
	}
	if before.Size() > MaxImageBytes {
		return none, &TooLargeError{Msg: "图片不能超过 5 MB"}
	}
	f, err := os.OpenFile(real, os.O_RDONLY, 0)
	if err != nil {
		return none, &UserError{"读不了这个文件：" + path}
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		return none, &UserError{"文件在读取时被替换了：" + path}
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxImageBytes+1))
	if err != nil {
		return none, fmt.Errorf("read image: %w", err)
	}
	if int64(len(data)) > MaxImageBytes {
		return none, &TooLargeError{Msg: "图片不能超过 5 MB"}
	}
	if !isImage(real, data) {
		return none, &UserError{"只能交付 PNG、JPEG、GIF、WebP 或 SVG 图片：" + path}
	}
	ref, err := m.saveForTask(ctx, id, Creator{UserID: createdBy}, filepath.Base(real), "", strings.NewReader(string(data)))
	if err != nil {
		return none, err
	}
	return protocol.PublishImageResponse{URL: protocol.AttachmentURLPrefix + ref.ID, Attachment: ref}, nil
}

var svgRoot = regexp.MustCompile(`(?i)<svg[\s>]`)

// isSVG accepts a .svg text file with an <svg> element; it is only ever shown inside <img>, where
// scripts do not run, and riftd serves it sandboxed (decision 0079).
func isSVG(name string, data []byte) bool {
	return strings.EqualFold(filepath.Ext(name), ".svg") && utf8.Valid(data) &&
		bytes.IndexByte(data, 0) < 0 && svgRoot.Match(data)
}
