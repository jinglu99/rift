package agy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"rift/internal/agent"
)

const tokenFile = "antigravity-oauth-token"

var errNoLogin = errors.New("agy 还没有登录")

// prepareHome makes dir a --gemini-dir with the user's agy login but none of the skills, plugins or MCP servers
// agy installed itself; skills are Rift's, as links. realHome is the user's home.
func prepareHome(dir, realHome string, skills []agent.SkillDir) error {
	own := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if _, err := os.Stat(filepath.Join(own, tokenFile)); err != nil {
		return errNoLogin
	}
	cli := filepath.Join(dir, "antigravity-cli")
	if err := os.MkdirAll(cli, 0o700); err != nil {
		return fmt.Errorf("create agy home: %w", err)
	}
	// A link, never a copy: signing in again or a refreshed token in the user's folder reaches the isolated one.
	tok := filepath.Join(cli, tokenFile)
	if target, err := os.Readlink(tok); err != nil || target != filepath.Join(own, tokenFile) {
		_ = os.Remove(tok)
		if err := os.Symlink(filepath.Join(own, tokenFile), tok); err != nil {
			return fmt.Errorf("link agy login: %w", err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(own, "settings.json")); err == nil {
		if err := os.WriteFile(filepath.Join(cli, "settings.json"), b, 0o600); err != nil {
			return fmt.Errorf("copy agy settings: %w", err)
		}
	}
	skillsDir := filepath.Join(dir, "config", "skills")
	if err := os.RemoveAll(skillsDir); err != nil {
		return fmt.Errorf("reset agy skills: %w", err)
	}
	if err := os.MkdirAll(skillsDir, 0o700); err != nil {
		return fmt.Errorf("create agy skills: %w", err)
	}
	for _, s := range skills {
		if err := os.Symlink(s.Dir, filepath.Join(skillsDir, s.Name)); err != nil {
			return fmt.Errorf("link skill %s: %w", s.Name, err)
		}
	}
	return nil
}

type nameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type acpServer struct {
	Name    string      `json:"name"`
	Type    string      `json:"type,omitempty"`
	Command string      `json:"command,omitempty"`
	Args    []string    `json:"args,omitempty"`
	Env     []nameValue `json:"env,omitempty"`
	URL     string      `json:"url,omitempty"`
	Headers []nameValue `json:"headers,omitempty"`
}

func pairs(m map[string]string) []nameValue {
	var out []nameValue
	for k, v := range m {
		out = append(out, nameValue{k, v})
	}
	slices.SortFunc(out, func(a, b nameValue) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return out
}

// acpServers turns Claude-form server configs into ACP's mcpServers list, sorted by name; one it cannot read is left out.
func acpServers(servers map[string]json.RawMessage) []acpServer {
	out := []acpServer{}
	for name, raw := range servers {
		var c struct {
			Type    string            `json:"type"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		}
		if json.Unmarshal(raw, &c) != nil || c.Command == "" && c.URL == "" {
			continue
		}
		s := acpServer{Name: name}
		if c.Command != "" {
			s.Command, s.Args, s.Env = c.Command, c.Args, pairs(c.Env)
		} else {
			s.Type, s.URL, s.Headers = c.Type, c.URL, pairs(c.Headers)
			if s.Type == "" {
				s.Type = "http"
			}
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b acpServer) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return out
}
