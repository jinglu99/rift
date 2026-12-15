package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"

	"rift/internal/protocol"
)

const commandsRequestID = "riftd_commands"

type commandsReply struct {
	Type     string `json:"type"`
	Response struct {
		Subtype   string `json:"subtype"`
		RequestID string `json:"request_id"`
		Error     string `json:"error"`
		Response  struct {
			Commands []struct {
				Name         string          `json:"name"`
				Description  string          `json:"description"`
				ArgumentHint json.RawMessage `json:"argumentHint"`
			} `json:"commands"`
		} `json:"response"`
	} `json:"response"`
}

// Commands starts a throwaway CLI in workdir and asks only for initialize, which lists the commands
// without calling the model; the process is killed as soon as the answer arrives or ctx ends.
func (a *Adapter) Commands(ctx context.Context, workdir string) ([]protocol.SlashCommand, error) {
	path, err := exec.LookPath(a.Bin)
	if err != nil {
		return nil, fmt.Errorf("本机没有安装 Claude Code: %w", err)
	}
	cmd := exec.CommandContext(ctx, path, "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	cmd.Dir = workdir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("claude stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("claude stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	req, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": commandsRequestID,
		"request": map[string]any{"subtype": "initialize", "hooks": nil}})
	if _, err := stdin.Write(append(req, '\n')); err != nil {
		return nil, fmt.Errorf("write to claude: %w", err)
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m commandsReply
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "control_response" || m.Response.RequestID != commandsRequestID {
			continue
		}
		if m.Response.Subtype != "success" {
			return nil, fmt.Errorf("Claude Code 拒绝了 initialize：%s", m.Response.Error)
		}
		out := make([]protocol.SlashCommand, 0, len(m.Response.Response.Commands))
		for _, c := range m.Response.Response.Commands {
			if c.Name == "" {
				continue
			}
			sc := protocol.SlashCommand{Name: c.Name, Description: c.Description}
			// A malformed hint from one plugin should not lose the whole list.
			_ = json.Unmarshal(c.ArgumentHint, &sc.ArgumentHint)
			out = append(out, sc)
		}
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("Claude Code 没有及时返回命令列表: %w", err)
	}
	return nil, errors.New("Claude Code 没有返回命令列表就退出了")
}
