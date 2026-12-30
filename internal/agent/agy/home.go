package agy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"rift/internal/agent"
	"rift/internal/agenttools"
)

const tokenFile = "antigravity-oauth-token"

var errNoLogin = errors.New("agy 还没有登录")

// prepareHome makes dir a --gemini-dir with the user's agy login (a link) and copies of Rift's skills. agy's own skills
// are copied in, and its plugins and MCP servers linked in, only while x allows the host's. realHome is the user's home.
// first are rules that go before what the user's settings allow, by their kind.
func prepareHome(dir, realHome string, x *agent.Extensions, first map[string][]string) error {
	gemini := filepath.Join(realHome, ".gemini")
	own := filepath.Join(gemini, "antigravity-cli")
	if _, err := os.Stat(filepath.Join(own, tokenFile)); err != nil {
		return errNoLogin
	}
	cli := filepath.Join(dir, "antigravity-cli")
	if err := os.MkdirAll(cli, 0o700); err != nil {
		return fmt.Errorf("create agy home: %w", err)
	}
	// A link, never a copy: signing in again or a refreshed token in the user's folder reaches the isolated one.
	if err := ensureLink(filepath.Join(cli, tokenFile), filepath.Join(own, tokenFile)); err != nil {
		return fmt.Errorf("link agy login: %w", err)
	}
	if b, err := os.ReadFile(filepath.Join(own, "settings.json")); err == nil || len(first) > 0 {
		if len(first) > 0 {
			if b, err = withRules(b, first); err != nil {
				return fmt.Errorf("edit agy settings: %w", err)
			}
		}
		if err := replaceFile(filepath.Join(cli, "settings.json"), b); err != nil {
			return fmt.Errorf("copy agy settings: %w", err)
		}
	}
	config := filepath.Join(dir, "config")
	want := map[string]string{}
	if x.HostAllowed {
		for _, d := range []string{filepath.Join(realHome, ".agents", "skills"), filepath.Join(gemini, "config", "skills")} {
			ents, _ := os.ReadDir(d)
			for _, e := range ents {
				want[e.Name()] = filepath.Join(d, e.Name())
			}
		}
	}
	for _, s := range x.Skills {
		want[s.Name] = s.Dir
	}
	if err := syncSkills(filepath.Join(config, "skills"), want); err != nil {
		return err
	}
	for _, name := range []string{"plugins", "mcp_config.json", "config.json"} {
		link, target := filepath.Join(config, name), filepath.Join(gemini, "config", name)
		_, err := os.Lstat(target)
		if !x.HostAllowed || err != nil {
			if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("unlink agy %s: %w", name, err)
			}
			continue
		}
		if err := ensureLink(link, target); err != nil {
			return fmt.Errorf("link agy %s: %w", name, err)
		}
	}
	return nil
}

// probeHome makes dir a --gemini-dir with what decides whether agy is signed in: the user's login and settings. Without a
// login file agy may still be signed in, by the system's keyring or a key in its environment.
func probeHome(dir, realHome string) error {
	own, cli := filepath.Join(realHome, ".gemini", "antigravity-cli"), filepath.Join(dir, "antigravity-cli")
	if err := os.MkdirAll(cli, 0o700); err != nil {
		return fmt.Errorf("create agy home: %w", err)
	}
	if _, err := os.Stat(filepath.Join(own, tokenFile)); err == nil {
		if err := ensureLink(filepath.Join(cli, tokenFile), filepath.Join(own, tokenFile)); err != nil {
			return fmt.Errorf("link agy login: %w", err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(own, "settings.json")); err == nil {
		if err := replaceFile(filepath.Join(cli, "settings.json"), b); err != nil {
			return fmt.Errorf("copy agy settings: %w", err)
		}
	}
	return nil
}

// replaceFile has path hold b, at no time only a part of it: the agy of another task may be reading it.
func replaceFile(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path) // CreateTemp makes it 0600
}

// rules are what agy must ask about and what it may not do, whatever the user's settings allow.
func rules(spec agent.SessionSpec) map[string][]string {
	out := map[string][]string{}
	for _, c := range spec.AskCommands {
		out["ask"] = append(out["ask"], "command("+c+")")
	}
	for _, f := range spec.Guard.Files() {
		out["deny"] = append(out["deny"], "read_file("+f+")", "write_file("+f+")")
	}
	return out
}

// withRules adds rules to agy's settings: agy does what an allow rule covers without a word to riftd, and an ask or deny
// rule goes before those. Settings it cannot read are not the user's any more to agy either.
func withRules(settings []byte, rules map[string][]string) ([]byte, error) {
	all, perms := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if json.Unmarshal(settings, &all) != nil || all == nil {
		all = map[string]json.RawMessage{}
	}
	if json.Unmarshal(all["permissions"], &perms) != nil || perms == nil {
		perms = map[string]json.RawMessage{}
	}
	var err error
	for kind, add := range rules {
		var have []string
		_ = json.Unmarshal(perms[kind], &have)
		for _, r := range add {
			if !slices.Contains(have, r) {
				have = append(have, r)
			}
		}
		if perms[kind], err = json.Marshal(have); err != nil {
			return nil, err
		}
	}
	if all["permissions"], err = json.Marshal(perms); err != nil {
		return nil, err
	}
	return json.Marshal(all)
}

// ensureLink makes path a link to target, leaving it alone when it already is one.
func ensureLink(path, target string) error {
	if got, err := os.Readlink(path); err == nil && got == target {
		return nil
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	return os.Symlink(target, path)
}

// sourceMark sits in each copied skill and records what it was copied from.
const sourceMark = ".rift-source"

// skipped are folders a skill never needs at run time and that can be large.
var skipped = map[string]bool{".git": true, "node_modules": true}

// syncSkills makes dir hold exactly the skills in want (name to source folder) as copies: agy refuses to read a
// skill whose real path is in a hidden folder under home, so links do not work (decision 0115). A copy is redone
// only when its source changed, beside the old one and then swapped in: other tasks' agy may be reading the folder.
func syncSkills(dir string, want map[string]string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create agy skills: %w", err)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read agy skills: %w", err)
	}
	for _, e := range ents {
		if _, ok := want[e.Name()]; !ok {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return fmt.Errorf("remove agy skill %s: %w", e.Name(), err)
			}
		}
	}
	for name, src := range want {
		if err := syncSkill(dir, name, src); err != nil {
			return fmt.Errorf("copy skill %s: %w", name, err)
		}
	}
	return nil
}

func syncSkill(dir, name, src string) error {
	root, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	mark, err := fingerprint(root)
	if err != nil {
		return err
	}
	dest := filepath.Join(dir, name)
	if fi, err := os.Lstat(dest); err == nil && fi.IsDir() {
		if b, err := os.ReadFile(filepath.Join(dest, sourceMark)); err == nil && string(b) == mark {
			return nil
		}
	}
	tmp, err := os.MkdirTemp(dir, ".copy-"+name+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := copyTree(root, tmp); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, sourceMark), []byte(mark), 0o600); err != nil {
		return err
	}
	old := tmp + ".old"
	if err := os.Rename(dest, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	defer os.RemoveAll(old)
	return os.Rename(tmp, dest)
}

// fingerprint lists every file's path, size and modification time under root.
func fingerprint(root string) (string, error) {
	h := sha256.New()
	err := walkSkill(root, func(rel string, fi fs.FileInfo) error {
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00%d\n", rel, fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

func copyTree(root, dest string) error {
	return walkSkill(root, func(rel string, fi fs.FileInfo) error {
		to := filepath.Join(dest, rel)
		if fi.IsDir() {
			return os.MkdirAll(to, 0o700)
		}
		in, err := os.Open(filepath.Join(root, rel))
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm()|0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// walkSkill visits root's folders and regular files, following links to files; links to folders are left out so a
// loop cannot run forever, as are the skipped folders.
func walkSkill(root string, visit func(rel string, fi fs.FileInfo) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			return nil
		}
		if d.IsDir() && skipped[d.Name()] {
			return filepath.SkipDir
		}
		fi, err := os.Stat(path)
		if err != nil || d.Type()&fs.ModeSymlink != 0 && fi.IsDir() || !fi.IsDir() && !fi.Mode().IsRegular() {
			return nil
		}
		return visit(rel, fi)
	})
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

// servers are the MCP servers a session gets: the library's, and riftd's own for variables and memories.
func servers(spec agent.SessionSpec) []acpServer {
	all := map[string]json.RawMessage{}
	if spec.Extensions != nil {
		maps.Copy(all, spec.Extensions.MCP)
	}
	if spec.RiftTools {
		if raw := riftServer(spec.ToolsConfig); raw != nil {
			all[agenttools.ServerName] = raw
		}
	}
	return acpServers(all)
}

// riftServer is riftd's server from the task's config, offering only the tools about variables and memories; nil when it
// cannot be read.
func riftServer(config string) json.RawMessage {
	b, err := os.ReadFile(config)
	if err != nil {
		return nil
	}
	var cfg struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return nil
	}
	s := cfg.Servers[agenttools.ServerName]
	args, ok := s["args"].([]any)
	if !ok {
		return nil
	}
	only := agenttools.EnvTools + "," + agenttools.MemoryTools
	if i := slices.Index(args, any("--hub")); i >= 0 && i+1 < len(args) {
		only += fmt.Sprint(",", args[i+1])
	}
	s["args"] = append(args, "--only", only)
	raw, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	return raw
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
