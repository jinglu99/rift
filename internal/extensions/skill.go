// Package extensions keeps this device's Rift library of skills and MCP servers, finds what the agents
// installed here themselves, and works out what each task loads (plan agent-extensions).
package extensions

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// skillMeta is the part of a SKILL.md frontmatter the library shows.
type skillMeta struct {
	Name        string
	Description string
}

// readSkill reads dir/SKILL.md; a skill without a frontmatter name cannot be loaded by the agents.
func readSkill(dir string) (skillMeta, error) {
	f, err := os.Open(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return skillMeta{}, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	if !sc.Scan() || strings.TrimSpace(sc.Text()) != "---" {
		return skillMeta{}, errors.New("SKILL.md 开头没有 frontmatter")
	}
	var m skillMeta
	closed := false
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "---" {
			closed = true
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(k, " ") {
			continue
		}
		switch strings.TrimSpace(k) {
		case "name":
			m.Name = unquote(v)
		case "description":
			m.Description = unquote(v)
		}
	}
	if err := sc.Err(); err != nil {
		return skillMeta{}, fmt.Errorf("读取 SKILL.md：%w", err)
	}
	switch {
	case !closed:
		return skillMeta{}, errors.New("SKILL.md 的 frontmatter 没有结束")
	case m.Name == "":
		return skillMeta{}, errors.New("SKILL.md 缺少 name")
	}
	return m, nil
}

func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		v = v[1 : len(v)-1]
	}
	// Folded and literal block scalars start on the next lines; the list shows nothing rather than ">".
	if v == ">" || v == "|" || v == ">-" || v == "|-" {
		return ""
	}
	return v
}
