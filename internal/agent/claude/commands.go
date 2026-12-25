package claude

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

const commandsRequestID = "riftd_commands"

type initProbeReply struct {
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
			Models []struct {
				Value       string `json:"value"`
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"models"`
			Account struct {
				TokenSource  string `json:"tokenSource"`
				APIKeySource string `json:"apiKeySource"`
				Email        string `json:"email"`
			} `json:"account"`
		} `json:"response"`
	} `json:"response"`
}

type initProbeResult struct {
	Commands []protocol.SlashCommand
	Models   []protocol.ModelInfo
	LoggedIn bool
}

// probeInit runs a throwaway CLI and sends only initialize (no model call), returning commands, login state and models.
func (a *Adapter) probeInit(ctx context.Context, workdir string, baseEnv []string) (initProbeResult, error) {
	path, err := agent.LookPath(a.Bin)
	if err != nil {
		return initProbeResult{}, fmt.Errorf("本机没有安装 Claude Code: %w", err)
	}
	// The list must show what a task here would load, so the probe gets the same extensions.
	spec := agent.SessionSpec{Workdir: workdir}
	if a.Extensions != nil {
		spec.Extensions = a.Extensions(ctx)
	}
	base := os.Environ()
	if baseEnv != nil {
		base = baseEnv
	}
	base = agent.WithPWD(base, workdir)
	prep, err := a.prepare(&spec, base)
	if err != nil {
		return initProbeResult{}, err
	}
	defer prep.cleanup()
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}
	if spec.Extensions != nil || len(spec.Proxy) > 0 {
		args = append(args, "--settings", prep.settings(spec))
		if mcp := extensionMCP(spec, prep); len(mcp) > 0 {
			args = append(append(args, "--mcp-config"), mcp...)
		}
		if hidesHost(spec) {
			args = append(args, "--strict-mcp-config")
		}
		if prep.pluginDir != "" {
			args = append(args, "--plugin-dir", prep.pluginDir)
		}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = workdir
	env, err := BuildEnv(base, agent.SessionSpec{Proxy: spec.Proxy})
	if err != nil {
		return initProbeResult{}, err
	}
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return initProbeResult{}, fmt.Errorf("claude stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return initProbeResult{}, fmt.Errorf("claude stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return initProbeResult{}, fmt.Errorf("start claude: %w", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	req, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": commandsRequestID,
		"request": map[string]any{"subtype": "initialize", "hooks": nil}})
	if _, err := stdin.Write(append(req, '\n')); err != nil {
		return initProbeResult{}, fmt.Errorf("write to claude: %w", err)
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m initProbeReply
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "control_response" || m.Response.RequestID != commandsRequestID {
			continue
		}
		if m.Response.Subtype != "success" {
			return initProbeResult{}, fmt.Errorf("Claude Code 拒绝了 initialize：%s", m.Response.Error)
		}
		res := m.Response.Response
		out := initProbeResult{
			Commands: make([]protocol.SlashCommand, 0, len(res.Commands)),
			LoggedIn: (res.Account.TokenSource != "" && res.Account.TokenSource != "none") ||
				(res.Account.APIKeySource != "" && res.Account.APIKeySource != "none") ||
				res.Account.Email != "",
		}
		for _, c := range res.Commands {
			if c.Name == "" {
				continue
			}
			sc := protocol.SlashCommand{Name: c.Name, Description: c.Description}
			// A malformed hint from one plugin should not lose the whole list.
			_ = json.Unmarshal(c.ArgumentHint, &sc.ArgumentHint)
			out.Commands = append(out.Commands, sc)
		}
		for _, md := range res.Models {
			id := md.Value
			if id == "" {
				id = md.ID
			}
			if id == "" {
				continue
			}
			name := md.DisplayName
			if name == "" {
				name = md.Name
			}
			if name == "" {
				name = id
			}
			out.Models = append(out.Models, protocol.ModelInfo{ID: id, Name: name, Description: md.Description})
		}
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return initProbeResult{}, fmt.Errorf("Claude Code 没有及时返回初始化信息: %w", err)
	}
	return initProbeResult{}, errors.New("Claude Code 没有返回初始化信息就退出了")
}

// Commands starts a throwaway CLI in workdir and asks only for initialize, which lists the commands
// without calling the model; the process is killed as soon as the answer arrives or ctx ends.
func (a *Adapter) Commands(ctx context.Context, workdir string) ([]protocol.SlashCommand, error) {
	return a.CommandsWithEnv(ctx, workdir, nil)
}

// CommandsWithEnv is Commands with a prepared base environment (decision 0114).
func (a *Adapter) CommandsWithEnv(ctx context.Context, workdir string, baseEnv []string) ([]protocol.SlashCommand, error) {
	res, err := a.probeInit(ctx, workdir, baseEnv)
	if err != nil {
		return nil, err
	}
	return res.Commands, nil
}
