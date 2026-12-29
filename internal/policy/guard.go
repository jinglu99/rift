package policy

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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

// tooWide is refusal for what looks through a whole folder.
const tooWide = "这个范围里有 Rift 存密钥和登录凭证的文件，翻到的内容会留在对话里、发给模型供应商，所以任何权限下都不能这样整片翻找或处理。" +
	"请换成不含它们的文件夹，或者直接写明要看的那个文件。要用凭证请用 rift-env"

// GuardBrief tells an agent the same at its start: its own rules refuse without a reason.
const GuardBrief = "## Rift 的密钥文件\nRift 的数据文件夹（主目录下 .rift 开头的）里，存密钥和登录凭证的文件不能打开、修改或复制，“完全放行”也一样：内容会留在对话里，也会发给模型供应商。" +
	"被拒绝时不要换脚本或别的办法绕过。要用凭证请用 rift-env；确实要看或改，请用户自己来。同一个文件夹里的日志等其他文件照常能看。"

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
		if g.Holds(p, dir) {
			return refusal
		}
		// Searching a folder shows what is in its files, while listing it shows only names.
		if tool == "Grep" && g.around(p, dir, func(string, string) bool { return true }) {
			return tooWide
		}
	}
	if cmd, _ := input["command"].(string); tool == "Bash" || tool == "Monitor" {
		return g.opens(cmd, dir)
	}
	if strings.HasPrefix(tool, "mcp__") && !strings.HasPrefix(tool, "mcp__rift__") && g.told(input, dir) {
		return refusal
	}
	return ""
}

// maxPath is longer than any path that opens.
const maxPath = 4096

// told is whether one of the files is among what a tool of an MCP server is given, under whatever name that takes it.
// What looks through a folder is not seen.
func (g *Guard) told(v any, dir string) bool {
	switch v := v.(type) {
	case string:
		v = strings.TrimPrefix(v, "file://")
		return len(v) <= maxPath && !strings.ContainsAny(v, "\n\x00") && g.Holds(v, dir)
	case []any:
		return slices.ContainsFunc(v, func(x any) bool { return g.told(x, dir) })
	case map[string]any:
		for _, x := range v {
			if g.told(x, dir) {
				return true
			}
		}
	}
	return false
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

// around is whether one of the files is at or below p, by default dir, and meets does not leave it out. meets gets the
// folder all this is in, and the file, both without links.
func (g *Guard) around(p, dir string, meets func(top, file string) bool) bool {
	if p == "" {
		p = dir
	}
	top := follow(g.abs(p, dir))
	places := []string{top}
	if _, ok := g.inside(top + "/x"); !ok {
		places = g.placesIn(top)
	}
	found := false
	for _, at := range places {
		_ = filepath.WalkDir(at, func(f string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && g.named(f) && meets(top, f) {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
	}
	return found
}

// placesIn are the data directories at or below dir.
func (g *Guard) placesIn(dir string) []string {
	in := func(p string) bool {
		_, ok := below(p, strings.TrimSuffix(dir, "/"))
		return ok || strings.EqualFold(p, dir)
	}
	var out []string
	for _, d := range g.roots {
		if in(d) && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	for _, h := range g.homes {
		if !in(h) {
			continue
		}
		found, _ := filepath.Glob(literal(h) + "/" + ownDirs + "*")
		for _, d := range found {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

// abs is where p leads; not cleaned, as behind a link .. leads elsewhere than it reads.
func (g *Guard) abs(p, dir string) string {
	p = g.atHome(p)
	if !filepath.IsAbs(p) {
		return dir + "/" + p
	}
	return p
}

// atHome is p with the home folder it begins with written out.
func (g *Guard) atHome(p string) string {
	for _, home := range []string{"~", "$HOME", "${HOME}"} {
		if rest, ok := strings.CutPrefix(p, home); ok && (rest == "" || rest[0] == '/') {
			return g.home + rest
		}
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
var tellNames = strings.Fields("ls stat du test [ [[ file basename dirname realpath readlink echo printf")

// tells is whether a command is one of those, and is not told to take the names from a file: it would repeat that.
func tells(words []string) bool {
	name := filepath.Base(words[0])
	return slices.Contains(tellNames, name) && !slices.ContainsFunc(words[1:], func(w string) bool {
		return strings.HasPrefix(w, "--files") || name == "file" && strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "--") && strings.Contains(w, "f")
	})
}

// leads are words the shell has before a command.
var leads = strings.Fields("{ ! if then elif else while until do time")

// opens says why a shell command may not run that names one of the files where it may open it, or empty. Only what is
// plain to see counts: a variable, a script or another shell in it is not looked into.
func (g *Guard) opens(cmd, dir string) string {
	last := dir
	var words, outer []string
	redirected := false
	for _, w := range append(commandWords(cmd), commandWord{op: true}) {
		for _, run := range w.runs {
			if why := g.opens(run, dir); why != "" {
				return why
			}
		}
		switch {
		case w.op && (w.text == "<" || w.text == ">"):
			redirected = true
			continue
		case redirected && !w.op:
			// What a redirection leads to is opened whatever the command.
			if g.names(w.text, dir) {
				return refusal
			}
		case !w.op:
			words = append(words, w.text)
		default:
			for len(words) > 0 && slices.Contains(leads, words[0]) {
				words = words[1:]
			}
			if len(words) > 0 && words[0] == "cd" {
				last, dir = dir, g.cd(words[1:], dir, last)
			} else if why := g.runs(words, dir); why != "" {
				return why
			}
			words = nil
			// What is done to the folder in parentheses ends with them.
			if n := len(outer); w.text == "(" {
				outer = append(outer, dir)
			} else if w.text == ")" && n > 0 {
				dir, outer = outer[n-1], outer[:n-1]
			}
		}
		redirected = false
	}
	return ""
}

// runs is opens for a single command, in its words.
func (g *Guard) runs(words []string, dir string) string {
	switch {
	case len(words) == 0:
		return ""
	case filepath.Base(words[0]) == "find":
		return g.finds(words[1:], dir)
	case !tells(words) && slices.ContainsFunc(words[1:], func(w string) bool { return g.names(w, dir) }):
		return refusal
	}
	return ""
}

// cd is the folder that cd with args leads to from dir; last is the one before.
func (g *Guard) cd(args []string, dir, last string) string {
	for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' {
		args = args[1:]
	}
	switch {
	case len(args) == 0:
		return g.home
	case args[0] == "-":
		return last
	case args[0] == "":
		return dir
	}
	return strings.TrimSuffix(g.abs(args[0], dir), "/")
}

// names is whether a word of a command is one of the files, or has one behind a = or @.
func (g *Guard) names(w, dir string) bool {
	words := []string{w}
	if i := strings.LastIndexAny(w, "=@"); i >= 0 {
		words = append(words, w[i+1:])
	}
	for _, p := range words {
		if g.Holds(p, dir) {
			return true
		}
		if at := g.abs(p, dir); strings.ContainsAny(p, "*?[") {
			if _, ok := g.inside(follow(filepath.Dir(at)) + "/x"); !ok {
				continue
			}
			if found, _ := filepath.Glob(at); slices.ContainsFunc(found, func(f string) bool { return g.Holds(f, dir) }) {
				return true
			}
		}
	}
	return false
}

// findRuns and findLists are what has find do more than print names: to what it comes by, and with a file of its own.
var (
	findRuns  = strings.Fields("-exec -execdir -ok -okdir -delete")
	findLists = strings.Fields("-fprint -fprint0 -fprintf -fls -files0-from")
	// findOptions stand before where it starts.
	findOptions = regexp.MustCompile(`^-([HLPEXdfsx]+|O\d|-)$`)
)

// finds is opens for find with args: only naming what it comes by opens nothing.
func (g *Guard) finds(args []string, dir string) string {
	first := len(args)
	acts := false
	for i, a := range args {
		if slices.Contains(findLists, a) && i+1 < len(args) && g.names(args[i+1], dir) {
			return refusal
		}
		if slices.Contains(findRuns, a) {
			first = min(first, i)
			acts = acts || a == "-delete" || i+1 < len(args) && !tells(args[i+1:])
		}
	}
	if !acts {
		return ""
	}
	if slices.ContainsFunc(args[first:], func(w string) bool { return g.names(w, dir) }) {
		return refusal
	}
	from := 0
	for from < first && findOptions.MatchString(args[from]) {
		from++
	}
	to := from
	for to < first && !strings.HasPrefix(args[to], "-") && args[to] != "(" && args[to] != "!" {
		to++
	}
	starts := args[from:to]
	if len(starts) == 0 {
		starts = []string{"."}
	}
	for _, start := range starts {
		tops := []string{start}
		if strings.ContainsAny(start, "*?[") {
			tops, _ = filepath.Glob(g.abs(start, dir))
		}
		for _, top := range tops {
			said := strings.TrimSuffix(g.atHome(top), "/")
			if g.around(top, dir, func(at, file string) bool { return g.comesBy(args[to:first], said, at, file) }) {
				return tooWide
			}
		}
	}
	return ""
}

// comesBy is whether find with tests gets to do something to file, or to a folder on the way there from top, which is
// called said in the command. A test it does not know lets everything through.
func (g *Guard) comesBy(tests []string, said, top, file string) bool {
	rel := strings.TrimPrefix(file[len(top):], "/")
	if rel == "" {
		return g.passes(tests, said, top, 0, false)
	}
	parts := strings.Split(rel, "/")
	top = strings.TrimSuffix(top, "/")
	for depth := 0; ; depth++ {
		if g.passes(tests, said, top, depth, depth < len(parts)) {
			return true
		}
		if depth == len(parts) {
			return false
		}
		said, top = said+"/"+parts[depth], top+"/"+parts[depth]
	}
}

// passes is comesBy for one path. Of what is joined by -o one part is enough, parentheses set aside: that lets through
// at least what find does.
func (g *Guard) passes(tests []string, said, path string, depth int, isDir bool) bool {
	ok, not := true, false
	for i := 0; i < len(tests); i++ {
		t, val := tests[i], ""
		if i+1 < len(tests) {
			val = tests[i+1]
		}
		var is bool
		switch t {
		case "!", "-not":
			not = !not
			continue
		case "(":
			if not {
				// What is denied as a whole is not looked into.
				for open := 1; open > 0 && i+1 < len(tests); {
					switch i++; tests[i] {
					case "(":
						open++
					case ")":
						open--
					}
				}
			}
			not = false
			continue
		case "-o", "-or", ",":
			if ok {
				return true
			}
			ok, not = true, false
			continue
		case "-maxdepth":
			if n, err := strconv.Atoi(val); err == nil && depth > n {
				return false
			}
			i++
			continue
		case "-type":
			is = !(val == "f" && isDir || val == "d" && !isDir)
			if not && val != "f" && val != "d" {
				is = false
			}
		case "-name":
			is = matches(val, filepath.Base(path))
		case "-iname":
			is = matches(strings.ToLower(val), strings.ToLower(filepath.Base(path)))
		case "-path", "-wholename":
			val = g.atHome(val)
			is = matches(val, said) || !not && matches(val, path)
		case "-ipath", "-iwholename":
			val = strings.ToLower(g.atHome(val))
			is = matches(val, strings.ToLower(said)) || !not && matches(val, strings.ToLower(path))
		default:
			not = false
			continue
		}
		i++
		ok = ok && is != not
		not = false
	}
	return ok
}

// matches is whether find takes s for what pattern stands for; there a * goes across folders.
func matches(pattern, s string) bool {
	flat := func(s string) string { return strings.ReplaceAll(s, "/", "\x01") }
	ok, err := filepath.Match(strings.ReplaceAll(flat(pattern), "[!", "[^"), flat(s))
	return ok || err != nil
}

// commandWord is one word of a shell command without its quotes, or an operator: < and > for any redirection, or what
// stands between commands.
type commandWord struct {
	text string
	op   bool
	// runs are the commands whose output is a part of the word.
	runs []string
}

// commandWords takes a command apart as far as finding the files it names needs. Unlike shellSteps it never gives up:
// what is left open ends with the command. What a here-document holds is text, not a command.
func commandWords(cmd string) []commandWord {
	var out []commandWord
	var b strings.Builder
	var runs, heredocs []string
	open := false
	end := func() {
		if open {
			out = append(out, commandWord{text: b.String(), runs: runs})
		}
		b.Reset()
		open, runs = false, nil
	}
	for i := 0; i < len(cmd); i++ {
		c, rest := cmd[i], cmd[i+1:]
		switch {
		case c == ' ' || c == '\t':
			end()
		case c == '#' && !open:
			i += upTo(rest, '\n')
		case c == '\n':
			end()
			out = append(out, commandWord{text: "\n", op: true})
			i += heredocText(rest, heredocs)
			heredocs = nil
		case c == '<' && strings.HasPrefix(rest, "<") && !strings.HasPrefix(rest, "<<"):
			end()
			word, n := heredocEnd(rest[1:])
			heredocs = append(heredocs, word)
			i += 1 + n
		case (c == '<' || c == '>' || c == '$') && strings.HasPrefix(rest, "("):
			n := closingParen(rest[1:])
			runs, open = append(runs, rest[1:1+n]), true
			i += n + 2
		case c == '<' || c == '>' || c == '&' && strings.HasPrefix(rest, ">"):
			if digits.MatchString(b.String()) {
				// Only which output it is about.
				b.Reset()
				open = false
			}
			end()
			if c == '&' {
				i, c = i+1, '>'
			}
			out = append(out, commandWord{text: string(c), op: true})
			for i+1 < len(cmd) && strings.IndexByte("<>&|", cmd[i+1]) >= 0 {
				i++
			}
		case strings.IndexByte(";&|()", c) >= 0:
			end()
			out = append(out, commandWord{text: string(c), op: true})
		case c == '`':
			run, n := backquoted(rest)
			runs, open = append(runs, run), true
			i += n + 1
		case c == '\'':
			n := upTo(rest, '\'')
			b.WriteString(rest[:n])
			open = true
			i += n + 1
		case c == '"':
			in, n := doubleQuoted(rest)
			b.WriteString(rest[:n])
			runs, open = append(runs, in...), true
			i += n + 1
		case c == '\\' && rest != "":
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
	return out
}

// upTo is where c is in s, or the end of s.
func upTo(s string, c byte) int {
	if n := strings.IndexByte(s, c); n >= 0 {
		return n
	}
	return len(s)
}

// doubleQuoted is where the double quotes end that s is in, and the commands in them.
func doubleQuoted(s string) (runs []string, n int) {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case s[i] == '"':
			return runs, i
		case s[i] == '`':
			run, n := backquoted(s[i+1:])
			runs = append(runs, run)
			i += n + 1
		case strings.HasPrefix(s[i:], "$("):
			n := closingParen(s[i+2:])
			runs = append(runs, s[i+2:i+2+n])
			i += n + 2
		}
	}
	return runs, len(s)
}

// backquoted is the command that s begins with, up to the backquote n that ends it.
func backquoted(s string) (cmd string, n int) {
	n = len(s)
	if at := closing(s, '`'); at >= 0 {
		n = at
	}
	return strings.ReplaceAll(s[:n], "\\`", "`"), n
}

// closingParen is where the parenthesis ends that s is in.
func closingParen(s string) int {
	depth := 0
	var heredocs []string
	for i := 0; i < len(s); i++ {
		c, rest := s[i], s[i+1:]
		switch {
		case c == '\\':
			i++
		case c == '\'':
			i += upTo(rest, '\'') + 1
		case c == '"':
			_, n := doubleQuoted(rest)
			i += n + 1
		case c == '`':
			_, n := backquoted(rest)
			i += n + 1
		case c == '#' && (i == 0 || strings.IndexByte(" \t\n;", s[i-1]) >= 0):
			i += upTo(rest, '\n')
		case strings.HasPrefix(s[i:], "<<<"):
			i += 2
		case strings.HasPrefix(s[i:], "<<"):
			word, n := heredocEnd(rest[1:])
			heredocs = append(heredocs, word)
			i += 1 + n
		case c == '\n':
			i += heredocText(rest, heredocs)
			heredocs = nil
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return len(s)
}

// heredocEnd is the line that ends a here-document, from right behind its <<, and how much of s says so.
func heredocEnd(s string) (line string, n int) {
	for n < len(s) && strings.IndexByte("- \t", s[n]) >= 0 {
		n++
	}
	from := n
	for n < len(s) && strings.IndexByte(" \t\n;&|<>()", s[n]) < 0 {
		n++
	}
	return strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(s[from:n]), n
}

// heredocText is how much of s, the lines below a command, the here-documents take that end with these lines. One that
// never ends is taken for none: it may have been a sum.
func heredocText(s string, ends []string) int {
	n := 0
	for i, end := range ends {
		at := n
		if i > 0 {
			at++
		}
		for {
			if at >= len(s) {
				return n
			}
			line := s[at : at+upTo(s[at:], '\n')]
			at += len(line)
			if strings.TrimLeft(line, "\t") == end {
				break
			}
			at++
		}
		n = at
	}
	return n
}
