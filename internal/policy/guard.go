package policy

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// secretFiles, in a data directory of riftd, are what it keeps credentials in: keys of providers, what this device proves
// itself with, variables, and the passwords of proxies.
var secretFiles = []string{"provider-secrets.json", "local-provider-secrets.json", "device.key", "account.json", "env-vars.json", "device-settings.json"}

// secretDirs hold nothing else: the tokens of tasks, copied MCP servers with their variables, this device's key in the
// tailnet.
var secretDirs = []string{"agent-tools", "extensions/mcp", "tailnet"}

const refusal = "这里存着 Rift 的密钥或登录凭证，打开后会留在对话里、发给模型供应商，所以任何权限下都不能打开或修改。" +
	"不要换脚本、复制等办法绕过。要用凭证请用 rift-env；确实要看或改这个文件，请用户自己来"

// GuardBrief tells an agent the same at its start: its own rules refuse without a reason.
const GuardBrief = "## Rift 的密钥文件\nRift 的数据文件夹（主目录下 .rift 开头的）里，存密钥和登录凭证的文件不能打开、修改或复制，“完全放行”也一样：内容会留在对话里，也会发给模型供应商。" +
	"被拒绝时不要换脚本或别的办法绕过。要用凭证请用 rift-env；确实要看或改，请用户自己来。同一个文件夹里的日志等其他文件照常能看。"

const dataRefusal = "这里是 Rift 自己的数据，总管的命令不能打开或修改，不要换脚本、复制等办法绕过。" +
	"看任务和记忆用 list_tasks、read_task、search_memory；批准事情和改设置请用户自己来；要查 Rift 自己的问题，派一个任务去看"

// Guard keeps agents from the files riftd has credentials in, whatever a task may do otherwise (decision 0230). It stops
// what names such a file, not a program that opens it by itself. nil keeps them from nothing.
type Guard struct {
	home string
	dirs []string
	// homes and roots are home and dirs under each name they have.
	homes, roots []string
}

// NewGuard guards dataDirs, and every folder in home that is called like a data directory of Rift: the other edition's
// and the backups people make of them.
func NewGuard(home string, dataDirs ...string) *Guard {
	g := &Guard{home: filepath.Clean(home)}
	for _, d := range dataDirs {
		if abs, err := filepath.Abs(d); err == nil {
			g.dirs = append(g.dirs, abs)
			g.roots = append(g.roots, abs, follow(abs))
		}
	}
	g.homes = []string{g.home, follow(g.home)}
	return g
}

// Refuses says why tool may not do what input asks for, in dir; "" leaves that to the other rules.
func (g *Guard) Refuses(tool string, input map[string]any, dir string) string {
	if g == nil {
		return ""
	}
	if p, ok := ToolPath(tool, input); ok {
		// Searching such a folder shows what is in it, while listing it shows only names.
		if g.Holds(p, dir) || tool == "Grep" && p != "" && g.Holds(p+"/x", dir) {
			return refusal
		}
	}
	if cmd, _ := input["command"].(string); tool == "Bash" && g.opens(cmd, dir, g.Holds) {
		return refusal
	}
	return ""
}

// RefusesData says why a command may not touch anything in the data directories; free are the folders in there that are not
// meant. It sees as much as Refuses does.
func (g *Guard) RefusesData(cmd, dir string, free []string) string {
	if g == nil {
		return ""
	}
	open := make([]string, 0, 2*len(free))
	for _, f := range free {
		open = append(open, filepath.Clean(f), follow(f))
	}
	shut := func(p, dir string) bool {
		p = g.abs(p, dir)
		return slices.ContainsFunc([]string{filepath.Clean(p), follow(p)}, func(at string) bool {
			// The directory itself counts as well.
			if _, ok := g.inside(at + "/x"); !ok {
				return false
			}
			return !slices.ContainsFunc(open, func(f string) bool { _, in := below(at+"/x", f); return in })
		})
	}
	if g.opens(cmd, dir, shut) {
		return dataRefusal
	}
	return ""
}

// Holds is whether p, relative to dir, is one of the files, by whatever name or link it is reached.
func (g *Guard) Holds(p, dir string) bool {
	if g == nil || p == "" {
		return false
	}
	p = g.abs(p, dir)
	if g.named(filepath.Clean(p)) || g.named(follow(p)) {
		return true
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	// A hard link has a name of its own.
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Nlink < 2 {
		return false
	}
	return slices.ContainsFunc(g.Files(), func(f string) bool {
		other, err := os.Stat(f)
		return err == nil && os.SameFile(fi, other)
	})
}

// abs is where p leads; not cleaned, as behind a link .. leads elsewhere than it reads.
func (g *Guard) abs(p, dir string) string {
	for _, home := range []string{"~/", "$HOME/", "${HOME}/"} {
		if rest, ok := strings.CutPrefix(p, home); ok {
			return g.home + "/" + rest
		}
	}
	if !filepath.IsAbs(p) {
		return dir + "/" + p
	}
	return p
}

// follow resolves the links in p as far as it exists, and one at its end that leads to nothing yet.
func follow(p string) string {
	for range 8 {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return real
		}
		to, err := os.Readlink(p)
		if err != nil {
			break
		}
		if !filepath.IsAbs(to) {
			to = p[:strings.LastIndexByte(p, '/')+1] + to
		}
		p = to
	}
	for i := len(p); i > 0; {
		i = strings.LastIndexByte(p[:i], '/')
		if i <= 0 {
			break
		}
		if real, err := filepath.EvalSymlinks(p[:i]); err == nil {
			return filepath.Join(real, p[i:])
		}
	}
	return filepath.Clean(p)
}

// named is whether a clean path reads like one of the files. Case is set aside: some disks do not tell it apart.
func (g *Guard) named(p string) bool {
	rel, ok := g.inside(p)
	if !ok {
		return false
	}
	rel = strings.ToLower(filepath.ToSlash(rel))
	for _, d := range secretDirs {
		if strings.HasPrefix(rel, d+"/") || strings.Contains(rel, "/"+d+"/") {
			return true
		}
	}
	base := rel[strings.LastIndexByte(rel, '/')+1:]
	return slices.ContainsFunc(secretFiles, func(name string) bool {
		// What follows it is what a copy beside it is called by, such as .bak, .tmp or ~.
		rest, ok := strings.CutPrefix(base, name)
		return ok && (rest == "" || strings.IndexByte(".-_~ ", rest[0]) >= 0)
	})
}

// inside is p as seen from the data directory it is in.
func (g *Guard) inside(p string) (rel string, ok bool) {
	for _, d := range g.roots {
		if rel, ok := below(p, d); ok {
			return rel, true
		}
	}
	for _, h := range g.homes {
		if rel, ok := below(p, h); ok {
			first, rest, _ := strings.Cut(filepath.ToSlash(rel), "/")
			if len(first) >= len(ownDirs) && strings.EqualFold(first[:len(ownDirs)], ownDirs) && rest != "" {
				return rest, true
			}
		}
	}
	return "", false
}

// ownDirs is what the data directories in home begin with.
const ownDirs = ".rift"

func below(p, dir string) (rel string, ok bool) {
	n := len(dir)
	if len(p) <= n+1 || p[n] != filepath.Separator || !strings.EqualFold(p[:n], dir) {
		return "", false
	}
	return p[n+1:], true
}

// Files are the files and folders there are now, and those in the data directories that may still come, for an agent's own
// rules where those know no patterns.
func (g *Guard) Files() []string {
	if g == nil {
		return nil
	}
	var out []string
	add := func(p string) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	backups, _ := filepath.Glob(literal(g.home) + "/" + ownDirs + "*")
	for _, d := range slices.Concat(g.dirs, backups) {
		for _, name := range slices.Concat(secretFiles, secretDirs) {
			if slices.Contains(g.dirs, d) {
				add(filepath.Join(d, name))
			}
			for _, at := range []string{"/", "/*/"} {
				found, _ := filepath.Glob(literal(d) + at + name + "*")
				for _, f := range found {
					if g.named(f) || g.named(f+"/x") {
						add(f)
					}
				}
			}
		}
		for _, dir := range secretDirs {
			found, _ := filepath.Glob(literal(d) + "/" + dir + "/*")
			for _, f := range found {
				add(f)
			}
		}
	}
	return out
}

// Patterns are the files as absolute gitignore patterns, for an agent's own rules.
func (g *Guard) Patterns() []string {
	if g == nil {
		return nil
	}
	roots := []string{literal(g.home) + "/" + ownDirs + "*"}
	for _, d := range g.dirs {
		// The first one has those right under home already.
		if filepath.Dir(d) != g.home || !strings.HasPrefix(filepath.Base(d), ownDirs) {
			roots = append(roots, literal(d))
		}
	}
	var out []string
	for _, r := range roots {
		for _, name := range secretFiles {
			out = append(out, r+"/**/"+name+"*")
		}
		for _, dir := range secretDirs {
			out = append(out, r+"/**/"+dir+"/**")
		}
	}
	return out
}

// literal has a pattern take p as it is.
func literal(p string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(p)
}

// tellNames are commands that say something about what they are pointed at, or repeat it, and do not open it.
var tellNames = strings.Fields("ls stat du test [ file find basename dirname realpath readlink echo printf")

// opens is whether a shell command names something shut where it may open it. Only what is plain to see counts: a
// variable, a script or another shell in it is not looked into.
func (g *Guard) opens(cmd, dir string, shut func(p, dir string) bool) bool {
	name := ""
	for _, w := range commandWords(cmd) {
		switch {
		case w.op:
			// What a redirection leads to is opened whatever the command.
			if name = ""; w.text == "<" || w.text == ">" {
				name = w.text
			}
			continue
		case name == "":
			name = w.text
			continue
		case name == "cd":
			dir = strings.TrimSuffix(g.abs(w.text, dir), "/")
			continue
		case slices.Contains(tellNames, name):
			continue
		}
		words := []string{w.text}
		if i := strings.LastIndexAny(w.text, "=@"); i >= 0 {
			words = append(words, w.text[i+1:])
		}
		// sqlite3 takes a file this way too.
		if p, ok := strings.CutPrefix(w.text, "file:"); ok {
			p, _, _ = strings.Cut(p, "?")
			words = append(words, p)
		}
		for _, p := range words {
			if shut(p, dir) {
				return true
			}
			if at := g.abs(p, dir); strings.ContainsAny(p, "*?[") {
				if _, ok := g.inside(follow(filepath.Dir(at)) + "/x"); !ok {
					continue
				}
				if found, _ := filepath.Glob(at); slices.ContainsFunc(found, func(f string) bool { return shut(f, dir) }) {
					return true
				}
			}
		}
	}
	return false
}

// commandWord is one word of a shell command without its quotes, or an operator between commands.
type commandWord struct {
	text string
	op   bool
}

// commandWords takes a command apart as far as finding the files it names needs. Unlike shellSteps it never gives up:
// what it cannot read is passed over. What a here-document holds is text, not a command.
func commandWords(cmd string) []commandWord {
	var out []commandWord
	var b strings.Builder
	open, heredoc := false, false
	// nested are the commands in a word whose output is a part of it.
	var nested []commandWord
	end := func() {
		if open {
			out = append(out, commandWord{text: b.String()})
		}
		b.Reset()
		open = false
	}
	for i := 0; i < len(cmd); i++ {
		switch c := cmd[i]; {
		case c == ' ' || c == '\t':
			end()
		case c == '\n' && heredoc:
			end()
			return append(out, nested...)
		case strings.IndexByte("\n;&|()<>`", c) >= 0:
			end()
			if strings.HasPrefix(cmd[i:], "<<") && !strings.HasPrefix(cmd[i:], "<<<") {
				heredoc = true
			}
			out = append(out, commandWord{text: string(c), op: true})
		case c == '\'' || c == '"':
			open = true
			n := closing(cmd[i+1:], c)
			if n < 0 {
				b.WriteString(cmd[i+1:])
				end()
				return append(out, nested...)
			}
			in := cmd[i+1 : i+1+n]
			b.WriteString(in)
			if _, run, ok := strings.Cut(in, "$("); ok && c == '"' {
				nested = append(append(nested, commandWord{op: true}), commandWords(run)...)
			}
			i += n + 1
		case c == '\\' && i+1 < len(cmd):
			if i++; cmd[i] != '\n' {
				open = true
				b.WriteByte(cmd[i])
			}
		default:
			open = true
			b.WriteByte(c)
		}
	}
	end()
	return append(out, nested...)
}
