package policy

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// Waits says what a shell command waits for, and whether waiting and looking is all it does, so that it may as well go on
// in the background while its agent does something else (decision 0282). What it cannot make out is no waiting: only is
// false then, and kind what is known of it, WaitCommand when that is nothing.
func Waits(cmd string) (kind protocol.WaitKind, only bool) {
	w := waits{}
	only = w.all(cmd, 0) && strings.TrimSpace(cmd) != ""
	kind = protocol.WaitCommand
	if len(w.kinds) == 1 {
		kind = w.kinds[0]
	}
	return kind, only
}

type waits struct{ kinds []protocol.WaitKind }

func (w *waits) sees(k protocol.WaitKind) {
	if !slices.Contains(w.kinds, k) {
		w.kinds = append(w.kinds, k)
	}
}

// sums are what the shell works out by itself, as in $((i+1)).
var sums = regexp.MustCompile(`\$?\(\(([^()]|\([^()]*\))*\)\)`)

// all looks at each simple command in cmd; it goes on after one that does more, for what else there is to wait for.
func (w *waits) all(cmd string, depth int) bool {
	if depth > 8 {
		return false
	}
	only := true
	var cur []string
	flush := func() {
		if len(cur) > 0 && !w.one(cur) {
			only = false
		}
		cur = nil
	}
	redirect := ""
	for _, word := range commandWords(sums.ReplaceAllString(cmd, "0")) {
		for _, run := range word.runs {
			only = w.all(run, depth+1) && only
		}
		switch {
		case word.op && (word.text == ">" || word.text == "<"):
			redirect = word.text
		case word.op:
			flush()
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
	flush()
	return only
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
	opens = strings.Fields("while until if elif then else do ! { } done fi time command env")
	// quiet change nothing but the shell they run in, or only look.
	quiet = strings.Fields("0 : cd pushd popd [ [[ test export local set shift read break continue exit return wait sleep pgrep ps jq seq")
)

// one is whether a simple command only waits or looks.
func (w *waits) one(words []string) bool {
	for len(words) > 0 && (slices.Contains(opens, words[0]) || assigns.MatchString(words[0])) {
		words = words[1:]
	}
	if len(words) == 0 || words[0] == "for" {
		// What a loop goes through are words; the commands among them are looked at already.
		return true
	}
	name, args := path.Base(words[0]), words[1:]
	switch {
	case name == "timeout" || name == "gtimeout":
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			args = args[1:]
		}
		return len(args) > 1 && w.one(args[1:])
	case (name == "bash" || name == "sh") && len(args) > 0 && strings.HasSuffix(args[0], ".sh"):
		return w.one(args)
	case slices.Contains(quiet, name):
		return true
	}
	if k, only := does(name, args); k != "" {
		w.sees(k)
		return only
	}
	switch name {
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
		if strings.HasSuffix(name, ".sh") {
			return named(name)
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
