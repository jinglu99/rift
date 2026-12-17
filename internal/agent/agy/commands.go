package agy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// Commands lists what agy offers after "/". agy sends that only once a session exists, so the probe opens one in a
// throwaway --gemini-dir holding what a task here would load, and removes it: the user's agy history stays clean.
func (a *Adapter) Commands(ctx context.Context, workdir string) ([]protocol.SlashCommand, error) {
	return a.CommandsWithEnv(ctx, workdir, nil)
}

// CommandsWithEnv lists what agy offers after "/", applying baseEnv when non-nil (decision 0118).
func (a *Adapter) CommandsWithEnv(ctx context.Context, workdir string, baseEnv []string) ([]protocol.SlashCommand, error) {
	path, err := agent.LookPath(a.Bin)
	if err != nil {
		return nil, fmt.Errorf("本机没有安装 Antigravity (agy): %w", err)
	}
	x := &agent.Extensions{HostAllowed: true}
	if a.Extensions != nil {
		if got := a.Extensions(ctx); got != nil {
			x = got
		}
	}
	dir, err := os.MkdirTemp("", "rift-agy-")
	if err != nil {
		return nil, fmt.Errorf("create agy probe home: %w", err)
	}
	defer os.RemoveAll(dir)
	home, _ := os.UserHomeDir()
	if err := prepareHome(dir, home, x); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, "acp", "--gemini-dir", dir)
	cmd.Dir = workdir
	if baseEnv != nil {
		cmd.Env = agent.WithPWD(baseEnv, workdir)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("agy stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("agy stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start agy: %w", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	enc := json.NewEncoder(stdin)
	_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false},
	}})
	if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/new", "params": map[string]any{
		"cwd": workdir, "mcpServers": acpServers(x.MCP)}}); err != nil {
		return nil, fmt.Errorf("write to agy: %w", err)
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Error  *rpcError       `json:"error"`
			Params struct {
				Update struct {
					SessionUpdate     string `json:"sessionUpdate"`
					AvailableCommands []struct {
						Name        string `json:"name"`
						Description string `json:"description"`
						Input       *struct {
							Hint string `json:"hint"`
						} `json:"input"`
					} `json:"availableCommands"`
				} `json:"update"`
			} `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Error != nil {
			return nil, fmt.Errorf("agy 拒绝了请求：%s", m.Error.Message)
		}
		if m.Params.Update.SessionUpdate != "available_commands_update" {
			continue
		}
		out := make([]protocol.SlashCommand, 0, len(m.Params.Update.AvailableCommands))
		for _, c := range m.Params.Update.AvailableCommands {
			if c.Name == "" {
				continue
			}
			sc := protocol.SlashCommand{Name: c.Name, Description: c.Description}
			if c.Input != nil {
				sc.ArgumentHint = c.Input.Hint
			}
			out = append(out, sc)
		}
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("agy 没有及时返回命令列表: %w", err)
	}
	return nil, errors.New("agy 没有返回命令列表就退出了")
}
