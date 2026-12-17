package extensions

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"

	"rift/internal/protocol"
)

// readServers returns the MCP servers declared in a config file: {"mcpServers": {...}} as Claude Code and agy write it,
// or a bare map of servers as some plugins do. An empty file declares none.
func readServers(path string) (map[string]json.RawMessage, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseServers(b)
}

func parseServers(b []byte) (map[string]json.RawMessage, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return nil, fmt.Errorf("不是有效的 JSON：%w", err)
	}
	if raw, ok := top["mcpServers"]; ok {
		var servers map[string]json.RawMessage
		if err := json.Unmarshal(raw, &servers); err != nil {
			return nil, fmt.Errorf("mcpServers 不是对象：%w", err)
		}
		return servers, nil
	}
	servers := map[string]json.RawMessage{}
	for name, raw := range top {
		if looksLikeServer(raw) {
			servers[name] = raw
		}
	}
	return servers, nil
}

type serverConfig struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	URL     string            `json:"url"`
	Env     map[string]string `json:"env"`
	Headers map[string]string `json:"headers"`
}

func looksLikeServer(raw json.RawMessage) bool {
	var c serverConfig
	return json.Unmarshal(raw, &c) == nil && (c.Command != "" || c.URL != "")
}

// summarize describes a server for the client, keeping only the names of its env variables and headers.
func summarize(raw json.RawMessage) (*protocol.MCPSummary, error) {
	var c serverConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("配置不是有效的对象：%w", err)
	}
	if c.Command == "" && c.URL == "" {
		return nil, fmt.Errorf("配置里没有 command 或 url")
	}
	s := &protocol.MCPSummary{Type: c.Type, Command: c.Command, URL: origin(c.URL)}
	if s.Type == "" {
		s.Type = "stdio"
		if c.Command == "" {
			s.Type = "http"
		}
	}
	for k := range c.Env {
		s.EnvKeys = append(s.EnvKeys, k)
	}
	for k := range c.Headers {
		s.HeaderKeys = append(s.HeaderKeys, k)
	}
	slices.Sort(s.EnvKeys)
	slices.Sort(s.HeaderKeys)
	return s, nil
}

// origin keeps only scheme and host: services such as Zapier put the key in the path or query.
func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
