package remoteagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"rift/internal/policy"
	"rift/internal/protocol"
)

const (
	maxReadBytes   = 512 << 10
	maxBashOutput  = 128 << 10
	defaultBashSec = 60
	maxBashSec     = 120
	maxListEntries = 500
	maxGrepMatches = 200
)

// ApproveFunc runs execution device A's policy & human approval gate before any tool executes.
// It returns DecisionAllow or DecisionDeny with an optional user-facing reason.
type ApproveFunc func(ctx context.Context, tool string, input map[string]any) (protocol.Decision, string)

// Executor handles MCP JSON-RPC 2.0 requests (initialize, tools/list, tools/call) locally on execution device A.
type Executor struct {
	Workdir string
	Approve ApproveFunc
	// Began is told of each command started for the agent; what it returns is called once that has ended.
	Began func(pid int) (gone func())
	// Guard keeps searches from the files riftd has credentials in; what a tool is pointed at Approve judges.
	Guard *policy.Guard
}

type mcpRPCReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

var mcpToolSchemas = []map[string]any{
	{
		"name":        "Read",
		"description": "Read a file inside the execution project directory.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file_path": map[string]any{"type": "string"},
				"offset":    map[string]any{"type": "integer"},
				"limit":     map[string]any{"type": "integer"},
			},
			"required": []string{"file_path"},
		},
	},
	{
		"name":        "Write",
		"description": "Create or overwrite a file inside the execution project directory.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file_path": map[string]any{"type": "string"},
				"content":   map[string]any{"type": "string"},
			},
			"required": []string{"file_path", "content"},
		},
	},
	{
		"name":        "Edit",
		"description": "Replace a string in a file inside the execution project directory.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file_path":   map[string]any{"type": "string"},
				"old_string":  map[string]any{"type": "string"},
				"new_string":  map[string]any{"type": "string"},
				"replace_all": map[string]any{"type": "boolean"},
			},
			"required": []string{"file_path", "old_string", "new_string"},
		},
	},
	{
		"name":        "LS",
		"description": "List entries in a directory inside the execution project.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
		},
	},
	{
		"name":        "Glob",
		"description": "Find files matching a glob pattern inside the execution project.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern": map[string]any{"type": "string"},
				"path":    map[string]any{"type": "string"},
			},
			"required": []string{"pattern"},
		},
	},
	{
		"name":        "Grep",
		"description": "Search file contents with a regular expression inside the execution project.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern": map[string]any{"type": "string"},
				"path":    map[string]any{"type": "string"},
			},
			"required": []string{"pattern"},
		},
	},
	{
		"name":        "Bash",
		"description": "Run a shell command in the execution project directory.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{"type": "string"},
				"timeout": map[string]any{"type": "integer"},
			},
			"required": []string{"command"},
		},
	},
}

// HandleHTTP executes one MCP JSON-RPC 2.0 request body and returns the HTTP response to relay back to B.
func (e *Executor) HandleHTTP(ctx context.Context, body string) MCPHTTPResponse {
	var req mcpRPCReq
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		return rpcErrorResp(nil, -32700, "invalid JSON-RPC request")
	}
	switch req.Method {
	case "initialize":
		return rpcResultResp(req.ID, map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "rift_exec", "version": "1.0.0"},
		})
	case "notifications/initialized", "notifications/cancelled":
		return MCPHTTPResponse{Status: http.StatusAccepted, ContentType: "application/json", Body: ""}
	case "ping":
		return rpcResultResp(req.ID, map[string]any{})
	case "tools/list":
		return rpcResultResp(req.ID, map[string]any{"tools": mcpToolSchemas})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			return rpcErrorResp(req.ID, -32602, "invalid tools/call params")
		}
		text, isErr := e.callTool(ctx, p.Name, p.Arguments)
		return rpcResultResp(req.ID, map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isErr,
		})
	default:
		return rpcErrorResp(req.ID, -32601, "unsupported MCP method: "+req.Method)
	}
}

func rpcResultResp(id json.RawMessage, result any) MCPHTTPResponse {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	return MCPHTTPResponse{Status: http.StatusOK, ContentType: "application/json", Body: string(b)}
}

func rpcErrorResp(id json.RawMessage, code int, msg string) MCPHTTPResponse {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
	return MCPHTTPResponse{Status: http.StatusOK, ContentType: "application/json", Body: string(b)}
}

func (e *Executor) resolvePath(raw string) string {
	if raw == "" {
		return e.Workdir
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	return filepath.Clean(filepath.Join(e.Workdir, raw))
}

func (e *Executor) callTool(ctx context.Context, name string, args map[string]any) (string, bool) {
	if args == nil {
		args = map[string]any{}
	}
	// Resolve relative paths against execution Workdir BEFORE policy evaluation so policy.Decide checks the exact path.
	checked := make(map[string]any, len(args))
	for k, v := range args {
		checked[k] = v
	}
	switch name {
	case "Read", "Write", "Edit":
		if p, _ := checked["file_path"].(string); p != "" {
			checked["file_path"] = e.resolvePath(p)
		}
	case "LS", "Glob", "Grep":
		p, _ := checked["path"].(string)
		checked["path"] = e.resolvePath(p)
	case "Bash":
	default:
		return "不支持的工具：" + name, true
	}

	if e.Approve != nil {
		dec, reason := e.Approve(ctx, name, checked)
		if dec != protocol.DecisionAllow {
			if reason == "" {
				reason = "用户拒绝了这次操作"
			}
			return reason, true
		}
	}

	var (
		out string
		err error
	)
	switch name {
	case "Read":
		out, err = execRead(checked)
	case "Write":
		out, err = execWrite(checked)
	case "Edit":
		out, err = execEdit(checked)
	case "LS":
		out, err = execLS(checked)
	case "Glob":
		out, err = execGlob(checked)
	case "Grep":
		out, err = e.execGrep(checked)
	case "Bash":
		out, err = e.execBash(ctx, checked)
	}
	if err != nil {
		return err.Error(), true
	}
	return out, false
}

func intArg(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func execRead(args map[string]any) (string, error) {
	p, _ := args["file_path"].(string)
	if p == "" {
		return "", errors.New("缺少 file_path")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxReadBytes+1))
	if err != nil {
		return "", err
	}
	truncated := len(raw) > maxReadBytes
	if truncated {
		raw = raw[:maxReadBytes]
	}
	text := string(raw)
	offset := intArg(args, "offset")
	limit := intArg(args, "limit")
	if offset > 0 || limit > 0 {
		lines := strings.Split(text, "\n")
		start := 0
		if offset > 1 {
			start = min(offset-1, len(lines))
		}
		end := len(lines)
		if limit > 0 {
			end = min(start+limit, len(lines))
		}
		text = strings.Join(lines[start:end], "\n")
	}
	if truncated {
		text += "\n…（文件超过 512 KiB，已截断）"
	}
	return text, nil
}

func execWrite(args map[string]any) (string, error) {
	p, _ := args["file_path"].(string)
	if p == "" {
		return "", errors.New("缺少 file_path")
	}
	content, _ := args["content"].(string)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("已写入 %s（%d 字节）", p, len(content)), nil
}

func execEdit(args map[string]any) (string, error) {
	p, _ := args["file_path"].(string)
	oldStr, _ := args["old_string"].(string)
	newStr, _ := args["new_string"].(string)
	replaceAll, _ := args["replace_all"].(bool)
	if p == "" || oldStr == "" {
		return "", errors.New("缺少 file_path 或 old_string")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	src := string(b)
	count := strings.Count(src, oldStr)
	if count == 0 {
		return "", errors.New("文件中找不到要替换的文本")
	}
	if count > 1 && !replaceAll {
		return "", fmt.Errorf("找到 %d 处匹配，请提供更具体上下文或设置 replace_all", count)
	}
	var updated string
	if replaceAll {
		updated = strings.ReplaceAll(src, oldStr, newStr)
	} else {
		updated = strings.Replace(src, oldStr, newStr, 1)
	}
	if err := os.WriteFile(p, []byte(updated), 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("已更新 %s", p), nil
}

func execLS(args map[string]any) (string, error) {
	dir, _ := args["path"].(string)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var names []string
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() {
			name += "/"
		}
		names = append(names, name)
		if len(names) >= maxListEntries {
			break
		}
	}
	sort.Strings(names)
	return strings.Join(names, "\n"), nil
}

func execGlob(args map[string]any) (string, error) {
	pattern, _ := args["pattern"].(string)
	root, _ := args["path"].(string)
	if pattern == "" {
		return "", errors.New("缺少 pattern")
	}
	var matches []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if matchGlob(pattern, relSlash) {
			matches = append(matches, relSlash)
			if len(matches) >= maxListEntries {
				return filepath.SkipAll
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(matches)
	return strings.Join(matches, "\n"), nil
}

func matchGlob(pattern, name string) bool {
	pattern = filepath.ToSlash(pattern)
	if ok, _ := filepath.Match(pattern, name); ok {
		return true
	}
	if !strings.Contains(pattern, "/") {
		ok, _ := filepath.Match(pattern, filepath.Base(name))
		return ok
	}
	// Support "**/" prefix or middle wildcard by matching against suffix paths.
	if rest, ok := strings.CutPrefix(pattern, "**/"); ok {
		if ok2, _ := filepath.Match(rest, name); ok2 {
			return true
		}
		for i := 0; i < len(name); i++ {
			if name[i] == '/' {
				if ok2, _ := filepath.Match(rest, name[i+1:]); ok2 {
					return true
				}
			}
		}
	}
	return false
}

func (e *Executor) execGrep(args map[string]any) (string, error) {
	pattern, _ := args["pattern"].(string)
	root, _ := args["path"].(string)
	if pattern == "" {
		return "", errors.New("缺少 pattern")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("正则表达式无效：%w", err)
	}
	var hits []string
	walkOne := func(p, label string) error {
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, maxReadBytes))
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			return nil
		}
		for i, line := range strings.Split(string(b), "\n") {
			if re.MatchString(line) {
				hits = append(hits, fmt.Sprintf("%s:%d:%s", label, i+1, line))
				if len(hits) >= maxGrepMatches {
					return filepath.SkipAll
				}
			}
		}
		return nil
	}
	fi, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		_ = walkOne(root, filepath.Base(root))
		return strings.Join(hits, "\n"), nil
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if e.Guard.Holds(p, "") {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		return walkOne(p, filepath.ToSlash(rel))
	})
	return strings.Join(hits, "\n"), nil
}

func (e *Executor) execBash(ctx context.Context, args map[string]any) (string, error) {
	command, _ := args["command"].(string)
	if strings.TrimSpace(command) == "" {
		return "", errors.New("缺少 command")
	}
	sec := intArg(args, "timeout")
	if sec <= 0 {
		sec = defaultBashSec
	}
	if sec > maxBashSec {
		sec = maxBashSec
	}
	tctx, cancel := context.WithTimeout(ctx, time.Duration(sec)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, "sh", "-c", command)
	cmd.Dir = e.Workdir
	var buf limitedBuffer
	buf.max = maxBashOutput
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Start()
	if err == nil {
		if e.Began != nil {
			defer e.Began(cmd.Process.Pid)()
		}
		err = cmd.Wait()
	}
	out := buf.String()
	if buf.truncated {
		out += "\n…（输出超过 128 KiB，已截断）"
	}
	if err != nil {
		if out != "" {
			return "", fmt.Errorf("%s\n(%v)", out, err)
		}
		return "", err
	}
	return out, nil
}

type limitedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	orig := len(p)
	remain := b.max - b.buf.Len()
	if remain <= 0 {
		b.truncated = true
		return orig, nil
	}
	if len(p) > remain {
		p = p[:remain]
		b.truncated = true
	}
	_, _ = b.buf.Write(p)
	return orig, nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }
