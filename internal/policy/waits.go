package policy

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// Waits says what a shell command waits for, and whether waiting and looking is all it does, so that it may as well go on
// in the background while its agent does something else (decision 0282). What it cannot make out is no waiting: only is
// false then, and kind what is known of it, WaitCommand when that is nothing. A shell script it runs is looked into, from
// dir, where the command starts.
func Waits(cmd, dir string) (kind protocol.WaitKind, only bool) {
	w := waits{dir: dir, own: map[string]bool{}}
	only = w.all(cmd, 0) && strings.TrimSpace(cmd) != ""
	kind = protocol.WaitCommand
	if len(w.kinds) == 1 {
		kind = w.kinds[0]
	}
	return kind, only
}

type waits struct {
	dir   string
	kinds []protocol.WaitKind
	// own are the functions the command makes for itself; what they do is looked at where they are made.
	own map[string]bool
	// looked counts what was looked into: a script that runs itself would keep it at it for long.
	looked int
}

// most is how many commands within commands are looked into.
const most = 500

func (w *waits) sees(k protocol.WaitKind) {
	if !slices.Contains(w.kinds, k) {
		w.kinds = append(w.kinds, k)
	}
}

// sums are what the shell works out by itself, as in $((i+1)).
var sums = regexp.MustCompile(`\$?\(\(([^()]|\([^()]*\))*\)\)`)

// makes is where a shell function begins.
var makes = regexp.MustCompile(`(?m)(^|[;\s])([A-Za-z_][A-Za-z0-9_]*)\s*\(\)\s*\{`)

// all looks at each simple command in cmd; it goes on after one that does more, for what else there is to wait for.
func (w *waits) all(cmd string, depth int) bool {
	if w.looked++; depth > 8 || w.looked > most {
		return false
	}
	cmd = sums.ReplaceAllString(cmd, "0")
	for _, f := range makes.FindAllStringSubmatch(cmd, -1) {
		w.own[f[2]] = true
	}
	cmd = makes.ReplaceAllString(cmd, "$1{")
	only := true
	var cur []string
	// pattern is set in a case where the next words are what it compares with, up to the parenthesis.
	pattern, op := false, ""
	flush := func(by string) {
		bare := len(cur) == 0
		cur = opened(cur)
		switch {
		case len(cur) == 0:
			pattern = pattern && by != ")" || bare && by == ";" && op == ";"
		case cur[0] == "case":
			pattern = by != ")"
		case pattern:
			pattern = by != ")"
		default:
			only = w.one(cur, depth) && only
		}
		cur, op = nil, by
	}
	redirect := ""
	for _, word := range commandWords(cmd) {
		for _, run := range word.runs {
			only = w.all(run, depth+1) && only
		}
		switch {
		case word.op && word.text != ";" && word.text != "\n" && compares(cur):
			// Within [[ ]] these join what is compared.
		case word.op && (word.text == ">" || word.text == "<"):
			redirect = word.text
		case word.op:
			flush(word.text)
			redirect = ""
		case redirect != "":
			if redirect == ">" && !passing(word.text) {
				only = false
			}
			redirect = ""
		default:
			cur = append(cur, word.text)
		}
	}
	flush("")
	return only
}

// compares is whether words are the beginning of a [[ ]] that has not ended.
func compares(words []string) bool {
	words = opened(words)
	return len(words) > 0 && words[0] == "[[" && !slices.Contains(words, "]]")
}

var streams = regexp.MustCompile(`^(\d|-|/dev/(null|stdout|stderr))$`)

// passing is whether what is written to p is thrown away, shown, or a note in a folder for what does not last.
func passing(p string) bool {
	if streams.MatchString(p) {
		return true
	}
	p = strings.Replace(p, "/private/tmp/", "/tmp/", 1)
	return (strings.HasPrefix(p, "/tmp/") || strings.HasPrefix(p, "$TMPDIR/")) && !strings.Contains(p, "..")
}

var (
	assigns = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)
	// opens stand before a command and say when it runs.
	opens = strings.Fields("while until if elif then else do ! { } done fi esac time command env")
	// quiet change nothing but the shell they run in, or only look.
	quiet = strings.Fields("0 : cd pushd popd [ [[ test export local set shift read break continue exit return wait sleep pgrep ps jq seq uptime")
)

// opened is a command without what stands before it.
func opened(words []string) []string {
	for len(words) > 0 && (slices.Contains(opens, words[0]) || assigns.MatchString(words[0])) {
		words = words[1:]
	}
	return words
}

// one is whether a simple command only waits or looks.
func (w *waits) one(words []string, depth int) bool {
	words = opened(words)
	if len(words) == 0 || words[0] == "for" || w.own[words[0]] {
		// What a loop goes through are words; the commands among them are looked at already.
		return true
	}
	name, args := path.Base(words[0]), words[1:]
	switch {
	case name == "timeout" || name == "gtimeout":
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			args = args[1:]
		}
		return len(args) > 1 && w.one(args[1:], depth)
	case name == "perl" && len(args) > 1 && args[0] == "-e":
		// Where there is no timeout, and no sleep that may be used.
		return pauses.MatchString(args[1]) && len(args) == 2 || limits.MatchString(args[1]) && len(args) > 2 && w.one(args[2:], depth)
	case (name == "bash" || name == "sh") && len(args) > 1 && (args[0] == "-c" || args[0] == "-lc"):
		return w.all(args[1], depth+1)
	case (name == "bash" || name == "sh") && len(args) > 0 && strings.HasSuffix(args[0], ".sh"):
		return w.one(args, depth)
	case slices.Contains(quiet, name):
		return true
	}
	if k, only := does(name, args); k != "" {
		w.sees(k)
		return only
	}
	if strings.HasSuffix(name, ".sh") {
		// By its name when that says enough, as one of a project's may do a lot around the waiting.
		k, waits := named(name)
		if waits {
			w.sees(k)
			return true
		}
		only := w.script(words[0], depth)
		if k != "" && len(w.kinds) == 0 {
			w.sees(k)
		}
		return only
	}
	switch name {
	case "sed":
		return edits(args)
	case "gh":
		return w.gh(args)
	case "curl":
		return fetches(args)
	case "kill":
		return len(args) == 2 && args[0] == "-0"
	case "tail":
		// It follows a file until somebody stops it.
		return true
	case "awk":
		return !slices.ContainsFunc(args, func(a string) bool {
			return strings.ContainsAny(a, ">|") || strings.Contains(a, "system") || strings.Contains(a, "getline") || strings.HasPrefix(a, "-i") || strings.HasPrefix(a, "-f")
		})
	case "date":
		return !slices.ContainsFunc(args, func(a string) bool { return a == "-s" || strings.HasPrefix(a, "--set") })
	case "git":
		return looksAtGit(args)
	}
	said := make([]said, 0, len(words))
	said = append(said, saidWord(name))
	for _, a := range args {
		said = append(said, saidWord(a))
	}
	return (&looker{dir: "/", may: func(string) bool { return true }}).step(said)
}

var (
	pauses = regexp.MustCompile(`^select\(undef, *undef, *undef, *[\d.]+\);?$`)
	limits = regexp.MustCompile(`^alarm[ (]+\d+\)?; *exec @ARGV;?$`)
)

// longestScript is the most that is read of a script; one that waits is short.
const longestScript = 16 << 10

// script is whether the shell script at p only waits or looks.
func (w *waits) script(p string, depth int) bool {
	if !filepath.IsAbs(p) {
		p = filepath.Join(w.dir, p)
	}
	// A pipe or a device would keep whoever reads it waiting.
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() || fi.Size() > longestScript {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, longestScript+1))
	return err == nil && len(b) <= longestScript && w.all(string(b), depth+1)
}

// picks is a sed script that prints the lines between two others.
var picks = regexp.MustCompile(`^(\d+|\$|/[^/]*/)(,(\d+|\$|/[^/]*/))?[pd]$`)

// edits is whether sed only shows what it is given in another way.
func edits(args []string) bool {
	scripts := 0
	for _, a := range args {
		switch {
		case a == "-n" || a == "-E" || a == "-r" || a == "-e" || a == "-nE" || a == "-ne":
		case strings.HasPrefix(a, "-"):
			return false
		case picks.MatchString(a) || printLines.MatchString(a) || swapsAll(a):
			scripts++
		case scripts == 0:
			return false
		}
	}
	return scripts > 0
}

// swaps is whether a sed script puts one text in the place of another; behind it could stand a file to write to, or that
// the outcome is to be run.
func swaps(s string) bool {
	if len(s) < 4 || s[0] != 's' || strings.ContainsAny(s[1:2], "\\\n") {
		return false
	}
	end := 0
	for i, n := 2, 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
		} else if s[i] == s[1] {
			if n++; n == 2 {
				end = i + 1
			}
		}
	}
	return end > 0 && strings.Trim(s[end:], "gIp0123456789") == ""
}

// swapsAll is swaps for a script of one or more of those. One that holds a semicolon itself is not taken for any.
func swapsAll(s string) bool {
	for _, one := range strings.Split(s, ";") {
		if !swaps(strings.TrimSpace(one)) {
			return false
		}
	}
	return true
}

func saidWord(s string) said { return said{text: s} }

// parts are the words a name is made of, as in ci-watch.sh and test:unit.
func parts(name string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.TrimSuffix(name, ".sh")), func(r rune) bool { return strings.ContainsRune("-_.:/", r) })
}

func has(words []string, any ...string) bool {
	return slices.ContainsFunc(any, func(a string) bool { return slices.Contains(words, a) })
}

// named is what a target or script is for, going by its name alone.
func named(name string) (protocol.WaitKind, bool) {
	p := parts(name)
	switch {
	case has(p, "ci"):
		return protocol.WaitChecks, has(p, "watch", "wait")
	case has(p, "test", "tests", "check", "checks", "e2e", "vet"):
		return protocol.WaitTests, false
	case has(p, "build", "dist", "package", "release", "apk"):
		return protocol.WaitBuild, false
	}
	return "", false
}

var testers = strings.Fields("jest vitest playwright mocha pytest nextest")

// does is what is known of programs that take their time; "" for any other.
func does(name string, args []string) (k protocol.WaitKind, only bool) {
	plain := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-") || assigns.MatchString(a) })
	first := ""
	if len(plain) > 0 {
		first = plain[0]
	}
	switch name {
	case "make", "gmake":
		only = len(plain) > 0
		var kinds []protocol.WaitKind
		for _, t := range plain {
			is, waits := named(t)
			if only = only && waits; is != "" && !slices.Contains(kinds, is) {
				kinds = append(kinds, is)
			}
		}
		if len(kinds) == 1 {
			return kinds[0], only
		}
		return "", false
	case "go", "cargo", "xcodebuild", "swift":
		switch first {
		case "test", "vet", "nextest":
			return protocol.WaitTests, false
		case "build", "install", "archive":
			return protocol.WaitBuild, false
		}
	case "npm", "pnpm", "yarn", "bun", "npx", "bunx":
		if first == "run" || first == "exec" {
			plain = plain[1:]
		} else if first == "ci" {
			// It installs what the lock file names.
			return "", false
		}
		if len(plain) > 0 {
			if slices.Contains(testers, plain[0]) {
				return protocol.WaitTests, false
			}
			k, _ = named(plain[0])
			return k, false
		}
	case "gradle", "gradlew":
		if slices.ContainsFunc(plain, func(a string) bool { return strings.Contains(strings.ToLower(a), "test") }) {
			return protocol.WaitTests, false
		}
		return protocol.WaitBuild, false
	case "docker":
		if first == "build" || first == "buildx" {
			return protocol.WaitBuild, false
		}
	default:
		if slices.Contains(testers, name) {
			return protocol.WaitTests, false
		}
	}
	return "", false
}

// gh is whether GitHub is only asked.
func (w *waits) gh(args []string) bool {
	for len(args) > 1 && (args[0] == "-R" || args[0] == "--repo") {
		args = args[2:]
	}
	if len(args) == 0 {
		return false
	}
	what, rest := args[0], args[1:]
	if what == "api" {
		for i, a := range rest {
			name, _, _ := strings.Cut(a, "=")
			switch {
			case slices.Contains([]string{"-X", "--method"}, name):
				if a != "--method=GET" && (i+1 == len(rest) || rest[i+1] != "GET") {
					return false
				}
			case slices.Contains([]string{"-f", "-F", "--field", "--raw-field", "--input"}, name), len(a) > 2 && a[0] == '-' && strings.IndexByte("fFX", a[1]) >= 0:
				return false
			case strings.Contains(a, "/actions/") || strings.Contains(a, "/check-") || strings.HasSuffix(a, "/status"):
				w.sees(protocol.WaitChecks)
			}
		}
		return true
	}
	if len(rest) == 0 {
		return false
	}
	switch what {
	case "run":
		if slices.Contains([]string{"watch", "view", "list"}, rest[0]) {
			w.sees(protocol.WaitChecks)
			return true
		}
	case "pr":
		if rest[0] == "checks" {
			w.sees(protocol.WaitChecks)
			return true
		}
		return slices.Contains([]string{"view", "list", "status", "diff"}, rest[0])
	case "workflow", "release", "issue":
		return slices.Contains([]string{"view", "list"}, rest[0])
	}
	return false
}

// fetches is whether curl only gets something and keeps it nowhere that lasts.
func fetches(args []string) bool {
	for i := 0; i < len(args); i++ {
		a, next := args[i], ""
		if i+1 < len(args) {
			next = args[i+1]
		}
		name, value, joined := strings.Cut(a, "=")
		if joined = joined && strings.HasPrefix(a, "--"); joined {
			a, next = name, value
		}
		switch {
		case a == "--request" || a == "-X":
			if next != "GET" && next != "HEAD" {
				return false
			}
		case a == "--output" || len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.HasSuffix(a, "o"):
			if !passing(next) {
				return false
			}
			if !joined {
				i++
			}
			if strings.ContainsAny(a[:len(a)-1], "dFTXOKco") && a != "--output" {
				return false
			}
		case strings.HasPrefix(a, "--"):
			for _, more := range []string{"--data", "--form", "--json", "--upload-file", "--remote-name", "--config", "--cookie-jar", "--url-query", "--dump-header"} {
				if strings.HasPrefix(a, more) {
					return false
				}
			}
		case len(a) > 1 && a[0] == '-' && strings.ContainsAny(a, "dFTXOKcD"):
			return false
		}
	}
	return true
}

// looksAtGit is whether git only tells of a repository, or gets what is new without touching what is checked out.
func looksAtGit(args []string) bool {
	for len(args) > 1 && args[0] == "-C" {
		args = args[2:]
	}
	if len(args) == 0 {
		return false
	}
	var rest []said
	for _, a := range args[1:] {
		rest = append(rest, saidWord(a))
	}
	switch what := args[0]; {
	case what == "fetch" || what == "ls-remote":
		return !hasOption(rest, "", []string{"upload-pack"})
	case slices.Contains(gitLists, what):
		return !slices.ContainsFunc(rest, func(w said) bool { return !slices.Contains(gitListOptions, w.text) })
	default:
		return slices.Contains(gitLooks, what) && !hasOption(rest, "", gitMore)
	}
}
