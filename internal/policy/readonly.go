package policy

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Look is what a command may look at without asking, judged from Dir, where it runs (decision 0210).
type Look struct {
	Dir string
	// May is whether a path may be looked at; nil means that nothing is let through for only looking.
	May func(path string) bool
	// Always are the beginnings of commands the user has allowed for good, each on its own line.
	Always []string
}

// Harmless is whether each part of a shell command only looks at what it may, or begins with what the user has always
// allowed. When a single kind of command stands in the way, prefix is what the user could allow for good to let this one
// through; empty when there is nothing of the kind.
func (l Look) Harmless(cmd string) (ok bool, prefix string) {
	steps, ok := shellSteps(cmd)
	if !ok || len(steps) == 0 || !filepath.IsAbs(l.Dir) {
		return false, ""
	}
	var other []string
	if !(&looker{dir: l.Dir, may: l.May, always: l.Always}).steps(steps, &other) {
		return false, ""
	}
	switch {
	case len(other) == 0:
		return true, ""
	case slices.ContainsFunc(other, func(p string) bool { return p != other[0] }):
		return false, ""
	}
	return false, other[0]
}

// steps judges them one after another and collects in other how those begin that the user could allow. false means that
// something else is wrong, which no such leave would mend.
func (l *looker) steps(steps []shellStep, other *[]string) bool {
	for i, s := range steps {
		if s.sub != nil {
			// What it does to the folder it is in ends with it.
			in := *l
			if !in.steps(s.sub, other) {
				return false
			}
			continue
		}
		if s.words[0].text == "cd" {
			// In a pipe it moves nobody, and what follows a cd that failed would run where it is not expected to.
			if l.may == nil || s.piped || i+1 < len(steps) && steps[i+1].piped || !l.cd(s.words[1:]) {
				return false
			}
			continue
		}
		unknown := slices.ContainsFunc(s.words, func(w said) bool { return len(w.runs) > 0 })
		// Only to print can what a command says be passed on without knowing it.
		if unknown && (l.may == nil || s.words[0].text != "echo" || len(s.words[0].runs) > 0 || !l.inner(s.words)) {
			return false
		}
		if unknown || l.may != nil && l.step(s.words) || l.allowed(s.words) {
			continue
		}
		p := beginning(s.words)
		if p == "" {
			return false
		}
		*other = append(*other, p)
	}
	return true
}

// inner is whether the commands whose output is a part of words only look, all of them.
func (l *looker) inner(words []said) bool {
	for _, w := range words {
		if w.glob && !l.expands(w.text) {
			return false
		}
		for _, cmd := range w.runs {
			if ok, _ := (Look{Dir: l.dir, May: l.may}).Harmless(cmd); !ok {
				return false
			}
		}
	}
	return true
}

// allowed is whether words begin with something the user has always allowed.
func (l *looker) allowed(words []said) bool {
	return slices.ContainsFunc(l.always, func(prefix string) bool {
		pf := strings.Fields(prefix)
		if len(pf) == 0 || len(words) < len(pf) {
			return false
		}
		for i, p := range pf {
			if words[i].text != p || words[i].glob {
				return false
			}
		}
		return true
	})
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+:,./-]+$`)

// beginning is what the user could allow for good to have a command like words run: SuggestPrefix for one part of a
// longer command. Empty when there is nothing to offer.
func beginning(words []said) string {
	first := words[0]
	if first.glob || first.text[0] == '-' || !plainWord.MatchString(first.text) || StartsRiftEnv(first.text) {
		return ""
	}
	if len(words) == 1 || words[1].glob || !plainWord.MatchString(words[1].text) || strings.HasPrefix(words[1].text, "-") || strings.ContainsAny(words[1].text, "/.") {
		return first.text
	}
	return first.text + " " + words[1].text
}

// TouchesGit is whether p is part of a repository's own data. git runs programs its configuration names, also when it
// is only asked to look, so writing there comes down to running commands.
func TouchesGit(p string) bool {
	parts := strings.Split(filepath.ToSlash(p), "/")
	// A folder with a HEAD can pass for a repository without being called .git.
	return strings.EqualFold(parts[len(parts)-1], "HEAD") || slices.ContainsFunc(parts, func(s string) bool { return strings.EqualFold(s, ".git") })
}

// said is one word as the command gets it; glob means the shell first puts the names of files in its place, and runs
// are the commands whose output is a part of it, so that its text is not known.
type said struct {
	text string
	glob bool
	runs []string
}

type shellStep struct {
	words []said
	// sub is what stands in parentheses instead of words.
	sub []shellStep
	// piped is whether it reads what the step before it writes.
	piped bool
}

// shellSteps takes apart what is made of plain commands joined by ; && || | and new lines, some of them in parentheses;
// ok is false for anything else, such as variables, redirections to files and background jobs.
func shellSteps(cmd string) (steps []shellStep, ok bool) {
	steps, n, ok := readSteps(cmd, false)
	return steps, ok && n == len(cmd)
}

// readSteps is shellSteps up to the closing parenthesis when in is set; end is where that is.
func readSteps(cmd string, in bool) (steps []shellStep, end int, ok bool) {
	var cur shellStep
	var b strings.Builder
	var runs []string
	open, glob, more := false, false, false // more: an operator still waits for what comes after it
	word := func() {
		if open {
			cur.words = append(cur.words, said{b.String(), glob, runs})
		}
		b.Reset()
		open, glob, runs = false, false, nil
	}
	none := func() bool { return len(cur.words) == 0 && cur.sub == nil }
	step := func(piped bool) bool {
		word()
		if none() {
			// Nothing stands beside an operator only at an empty line or a last semicolon.
			return !more
		}
		steps = append(steps, cur)
		cur, more = shellStep{piped: piped}, false
		return true
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		rest := cmd[i:]
		if !open {
			if n := harmlessRedirect(rest); n > 0 {
				i += n - 1
				continue
			}
			if c == '#' {
				if n := strings.IndexByte(rest, '\n'); n >= 0 {
					i += n - 1
					continue
				}
				break
			}
		}
		// The shell turns these into a home folder or the path of a program.
		if (c == '~' || c == '=') && b.Len() == 0 || c == '~' && strings.IndexByte("=:", cmd[i-1]) >= 0 {
			return nil, 0, false
		}
		switch {
		case c == ' ' || c == '\t':
			word()
		case c == ')' && in:
			word()
			if none() {
				return steps, i, !more && len(steps) > 0
			}
			return append(steps, cur), i, true
		case c == '(' && !open && none():
			sub, n, ok := readSteps(cmd[i+1:], true)
			if !ok {
				return nil, 0, false
			}
			cur.sub = sub
			i += n + 1
		case cur.sub != nil && strings.IndexByte("\n;&|", c) < 0:
			// Nothing but an operator goes after the parenthesis.
			return nil, 0, false
		case c == '\n' || c == ';':
			if strings.HasPrefix(rest, ";;") || !step(false) {
				return nil, 0, false
			}
		case strings.HasPrefix(rest, "&&"), strings.HasPrefix(rest, "||"):
			if word(); none() || !step(false) {
				return nil, 0, false
			}
			more = true
			i++
		case c == '|' && !strings.HasPrefix(rest, "|&"):
			if word(); none() || !step(true) {
				return nil, 0, false
			}
			more = true
		case c == '\'':
			n := strings.IndexByte(cmd[i+1:], '\'')
			if n < 0 {
				return nil, 0, false
			}
			b.WriteString(cmd[i+1 : i+1+n])
			open = true
			i += n + 1
		case c == '"':
			n := closing(cmd[i+1:], '"')
			if n < 0 {
				return nil, 0, false
			}
			s, inner, ok := inDoubleQuotes(cmd[i+1 : i+1+n])
			if !ok {
				return nil, 0, false
			}
			runs = append(runs, inner...)
			b.WriteString(s)
			open = true
			i += n + 1
		case c == '\\':
			if i++; i == len(cmd) {
				return nil, 0, false
			}
			if cmd[i] != '\n' {
				b.WriteByte(cmd[i])
				open = true
			}
		case lastStatus(rest):
			b.WriteByte('0')
			open = true
			i++
		case c < ' ' || c == 0x7f || strings.IndexByte("&$`(){}<>", c) >= 0:
			return nil, 0, false
		default:
			if strings.IndexByte("*?[", c) >= 0 {
				glob = true
			}
			b.WriteByte(c)
			open = true
		}
	}
	word()
	switch {
	case in:
		return nil, 0, false
	case none():
		return steps, len(cmd), !more
	}
	return append(steps, cur), len(cmd), true
}

// lastStatus is whether s begins with $?, a number whatever happens; zsh lets more follow that makes something else of it.
func lastStatus(s string) bool {
	return strings.HasPrefix(s, "$?") && (len(s) == 2 || s[2] != ':' && s[2] != '[')
}

// harmlessRedirect is how long a redirection at the start of s is that only throws output away or joins it; 0 for none.
func harmlessRedirect(s string) int {
	for _, r := range []string{"2>&1", "1>&2", ">&2", "2>/dev/null", "2> /dev/null", "1>/dev/null", ">/dev/null", "> /dev/null", "&>/dev/null", "&> /dev/null"} {
		if strings.HasPrefix(s, r) && (len(s) == len(r) || strings.IndexByte(" \t\n;|&)", s[len(r)]) >= 0) {
			return len(r)
		}
	}
	return 0
}

// inDoubleQuotes is what the text between double quotes stands for, and the commands in it, whose output is left out; ok
// is false when something else is looked up there, or a command is too involved to tell where it ends.
func inDoubleQuotes(s string) (text string, runs []string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case strings.HasPrefix(s[i:], "\\\n"):
			// The shell reads on in the next line as if there were none.
			i++
		case c == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\", s[i+1]) >= 0:
			i++
			b.WriteByte(s[i])
		case lastStatus(s[i:]):
			i++
			b.WriteByte('0')
		case strings.HasPrefix(s[i:], "$("):
			inner, _, closed := strings.Cut(s[i+2:], ")")
			if !closed || strings.ContainsAny(inner, "\"`\\(#") {
				return "", nil, false
			}
			runs = append(runs, inner)
			i += 2 + len(inner)
		case c == '`', c == '$' && i+1 < len(s), c < ' ' && c != '\t' && c != '\n':
			return "", nil, false
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), runs, true
}

// looker judges one step after another, following each cd.
type looker struct {
	dir    string
	may    func(string) bool
	always []string
}

func (l *looker) cd(words []said) bool {
	if len(words) != 1 || words[0].glob || words[0].text == "" || words[0].text[0] == '-' {
		return false
	}
	to := l.abs(words[0].text)
	if fi, err := os.Stat(to); err != nil || !fi.IsDir() || !l.may(to) {
		return false
	}
	l.dir = to
	return true
}

func (l *looker) abs(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	// Not cleaned: behind a link, .. leads elsewhere than it reads.
	return l.dir + string(filepath.Separator) + p
}

// path is whether p, should it be a file, may be looked at.
func (l *looker) path(p string) bool {
	if p == "" || p == "-" || p == "/dev/null" {
		return true
	}
	return l.may(l.abs(p))
}

// arg checks a word that may be a path or carry one, as in --file=/x and -f/x.
func (l *looker) arg(w said) bool {
	if w.glob && !l.expands(w.text) {
		return false
	}
	t := w.text
	if !strings.HasPrefix(t, "-") {
		return l.path(t)
	}
	if _, v, ok := strings.Cut(t, "="); ok && !l.path(v) {
		return false
	}
	// A short option may have its value right behind it.
	if i := strings.IndexAny(t, "/~"); i >= 0 && !strings.HasPrefix(t, "--") && !l.path(t[i:]) {
		return false
	}
	return !strings.Contains(t, "..") || strings.HasPrefix(t, "--") && strings.Contains(t, "=")
}

// expands checks the files a pattern stands for: a link among them may lead out, and a name may read as an option.
func (l *looker) expands(pattern string) bool {
	if strings.Contains(pattern, "**") || strings.Contains(pattern, "[") || strings.HasPrefix(pattern, "-") {
		return false
	}
	found, err := filepath.Glob(l.abs(pattern))
	if err != nil {
		return false
	}
	for _, f := range found {
		if strings.HasPrefix(filepath.Base(f), "-") && !strings.Contains(pattern, "/") || !l.may(f) {
			return false
		}
	}
	return true
}

func (l *looker) all(words []said) bool {
	return !slices.ContainsFunc(words, func(w said) bool { return !l.arg(w) })
}

// talks take words to print or to look up, not files.
var talks = strings.Fields("echo tr true false pwd which type basename dirname uname whoami id")

// looks only print what they are given to read; the letters are the short options, and the words the long ones, with
// which they would do more than that, or follow links.
var looks = map[string]struct {
	short string
	long  []string
}{
	"cat": {}, "head": {}, "nl": {}, "cut": {}, "stat": {}, "du": {short: "LX", long: []string{"dereference", "files0-from", "exclude-from"}},
	"df": {}, "cmp": {}, "comm": {}, "od": {}, "column": {}, "realpath": {}, "readlink": {}, "test": {},
	"ls":    {},
	"tail":  {short: "fF", long: []string{"follow", "retry"}},
	"wc":    {long: []string{"files0-from"}},
	"sort":  {short: "oT", long: []string{"output", "compress-program", "files0-from", "temporary-directory"}},
	"diff":  {short: "lr", long: []string{"paginate", "recursive", "from-file", "to-file"}},
	"grep":  {short: "RSO", long: []string{"dereference-recursive"}},
	"egrep": {short: "RSO", long: []string{"dereference-recursive"}},
	"fgrep": {short: "RSO", long: []string{"dereference-recursive"}},
	"rg":    {short: "Lz", long: []string{"follow", "pre", "pre-glob", "hostname-bin", "search-zip"}},
}

var versions = []string{"go version", "node --version", "node -v", "npm --version", "npm -v", "python3 --version", "git --version"}

// printLines is a sed script that prints lines by number and nothing else.
var printLines = regexp.MustCompile(`^(\d+|\$)(,(\d+|\$))?p(; *(\d+|\$)(,(\d+|\$))?p)*$`)

func (l *looker) step(words []said) bool {
	name, args := words[0], words[1:]
	if name.glob {
		return false
	}
	var texts []string
	for _, w := range words {
		texts = append(texts, w.text)
	}
	if slices.Contains(versions, strings.Join(texts, " ")) {
		return true
	}
	switch name.text {
	case "git":
		return l.git(args)
	case "find":
		return l.find(args)
	case "printf":
		return len(args) > 0 && !strings.HasPrefix(args[0].text, "-") && !slices.ContainsFunc(args, func(w said) bool { return w.glob })
	case "date":
		return len(args) == 0 || len(args) == 1 && strings.HasPrefix(args[0].text, "+")
	case "sed":
		return len(args) >= 2 && args[0].text == "-n" && printLines.MatchString(args[1].text) && !args[1].glob &&
			!slices.ContainsFunc(args[2:], func(w said) bool { return strings.HasPrefix(w.text, "-") }) && l.all(args[2:])
	case "uniq":
		// A second file is where it writes to.
		files := 0
		for _, w := range args {
			if w.glob || w.text == "--" {
				return false
			}
			if !strings.HasPrefix(w.text, "-") || w.text == "-" {
				files++
			}
		}
		return files <= 1 && l.all(args)
	}
	if slices.Contains(talks, name.text) {
		return !slices.ContainsFunc(args, func(w said) bool { return w.glob && !l.expands(w.text) })
	}
	more, ok := looks[name.text]
	if !ok || hasOption(args, more.short, more.long) {
		return false
	}
	if strings.HasSuffix(name.text, "grep") || name.text == "rg" {
		return l.all(withoutPattern(name.text, args))
	}
	return l.all(args)
}

// hasOption is whether args have one of the options; a long one counts from its first letter on, since programs take
// beginnings of names, and a short one anywhere among others behind one dash.
func hasOption(args []said, short string, long []string) bool {
	for _, w := range args {
		name, isLong := strings.CutPrefix(w.text, "--")
		if isLong {
			name, _, _ = strings.Cut(name, "=")
			if name != "" && slices.ContainsFunc(long, func(o string) bool { return strings.HasPrefix(o, name) }) {
				return true
			}
			continue
		}
		if s, ok := strings.CutPrefix(w.text, "-"); ok && short != "" && strings.ContainsAny(s, short) {
			return true
		}
	}
	return false
}

var digits = regexp.MustCompile(`^\d+$`)

// withoutPattern leaves out of a search's words what it looks for, which may well read like a path. When it cannot be
// told which that is, all are left in.
func withoutPattern(name string, args []said) []said {
	for i := 0; i < len(args); i++ {
		t := args[i].text
		switch {
		case args[i].glob:
			return args
		case t == "--":
			if i+1 < len(args) && !args[i+1].glob {
				return slices.Concat(args[:i], args[i+2:])
			}
			return args
		case strings.HasPrefix(t, "--"):
			o, _, _ := strings.Cut(t[2:], "=")
			// The pattern, or there being none, is said by an option.
			if slices.ContainsFunc([]string{"regexp", "file", "files", "type-list"}, func(x string) bool { return strings.HasPrefix(x, o) }) {
				return args
			}
		case strings.HasPrefix(t, "-") && len(t) > 1:
			if strings.ContainsAny(t, "ef") {
				return args
			}
			last := t[len(t)-1]
			if i+1 < len(args) && (strings.IndexByte("ABCm", last) >= 0 && digits.MatchString(args[i+1].text) || name == "rg" && len(t) == 2 && strings.IndexByte("gtT", last) >= 0) {
				i++
			}
		default:
			return slices.Concat(args[:i], args[i+1:])
		}
	}
	return args
}

// findTests are what find may be told; what is not among them may run something, delete or write.
var findTests = strings.Fields("-name -iname -path -ipath -wholename -type -maxdepth -mindepth -size -mtime -mmin -newer -not -o -or -a -and -print -print0 -prune -empty -regex -iregex -perm -user ! ( )")

func (l *looker) find(args []said) bool {
	for _, w := range args {
		if w.glob || strings.HasPrefix(w.text, "-") && !slices.Contains(findTests, w.text) && !regexp.MustCompile(`^-\d+[a-zA-Z]?$`).MatchString(w.text) {
			return false
		}
		if !slices.Contains(findTests, w.text) && !l.arg(w) {
			return false
		}
	}
	return true
}

// gitLooks are the parts of git that only tell of a repository; gitLists do as long as they are given options alone.
var (
	gitLooks = strings.Fields("status log show diff blame rev-parse ls-files ls-tree cat-file merge-base rev-list for-each-ref show-ref shortlog describe name-rev diff-tree count-objects grep")
	gitLists = strings.Fields("branch tag")
	// gitListOptions leave branch and tag at listing.
	gitListOptions = strings.Fields("-a -r -v -vv -l --list --all --remotes --verbose --show-current --no-color")
	// gitMore are options with which even those write, run something or read files from outside the repository.
	gitMore = []string{"output", "no-index", "ext-diff", "open-files-in-pager", "contents", "textconv", "filters", "exec-path", "git-dir", "work-tree", "show-signature",
		"exclude-from", "exclude-per-directory", "upload-pack", "recurse-submodules", "file"}
)

func (l *looker) git(args []said) bool {
	dir := l.dir
	for len(args) > 0 {
		if args[0].text == "--no-pager" {
			args = args[1:]
			continue
		}
		if args[0].text != "-C" || len(args) < 2 || args[1].glob {
			break
		}
		at := looker{dir: dir, may: l.may}
		if dir = at.abs(args[1].text); !l.may(dir) {
			return false
		}
		args = args[2:]
	}
	if len(args) == 0 || !l.ownRepo(dir) {
		return false
	}
	what, args := args[0].text, args[1:]
	at := &looker{dir: dir, may: l.may}
	switch {
	case slices.Contains(gitLists, what):
		return !slices.ContainsFunc(args, func(w said) bool { return !slices.Contains(gitListOptions, w.text) })
	case what == "stash" || what == "worktree":
		return len(args) >= 1 && args[0].text == "list" && !hasOption(args[1:], "", gitMore) && at.all(args[1:])
	case !slices.Contains(gitLooks, what) || hasOption(args, "", gitMore):
		return false
	case what == "grep":
		return !hasOption(args, "Of", nil) && at.all(withoutPattern("grep", args))
	}
	return at.all(args)
}

// ownRepo is whether git, asked in dir, looks at a repository that lies in what may be read as a whole. One without a
// .git of its own is not trusted: any folder with the right files in it passes for that.
func (l *looker) ownRepo(dir string) bool {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return l.may(dir)
		}
		if _, err := os.Lstat(filepath.Join(dir, "HEAD")); err == nil {
			return false
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}
