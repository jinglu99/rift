package policy

import (
	"regexp"
	"slices"
	"strings"
)

// ListEnvCommand prints the names of the account's variables and nothing else.
const ListEnvCommand = "rift-env --list"

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\z`)

// word is one word of a shell command: where it stands, and whether it reads exactly as it would run.
type word struct {
	text       string
	start, end int
	plain      bool
}

// EnvUse finds every `rift-env NAME… -- command` in a shell command: names are the variables, inner is the command
// without those parts. ok is false when a rift-env does not say its names plainly; then none count. Text in quotes and in
// here-documents is left alone: a rift-env that runs from there is refused its values rather than guessed at.
func EnvUse(cmd string) (names []string, inner string, ok bool) {
	words, closed := shellWords(cmd)
	var out strings.Builder
	last := 0
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !w.isRiftEnv() {
			continue
		}
		j := i + 1
		if j < len(words) && words[j].plain && (words[j].text == "--list" || words[j].text == "--set") {
			continue
		}
		var here []string
		for ; j < len(words) && words[j].plain && envName.MatchString(words[j].text); j++ {
			here = append(here, words[j].text)
		}
		if len(here) == 0 || j == len(words) || !words[j].plain || words[j].text != "--" {
			return nil, cmd, false
		}
		for _, n := range here {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		out.WriteString(cmd[last:w.start])
		last = words[j].end
		for last < len(cmd) && (cmd[last] == ' ' || cmd[last] == '\t') {
			last++
		}
		i = j
	}
	if !closed && strings.Contains(cmd, "rift-env") {
		return nil, cmd, false
	}
	if len(names) == 0 {
		return nil, cmd, true
	}
	out.WriteString(cmd[last:])
	return names, out.String(), true
}

// Only the bare name counts: the agent's PATH begins with riftd's own, while a path may lead to a program of that name the
// agent wrote.
func (w word) isRiftEnv() bool { return w.plain && w.text == "rift-env" }

// StartsRiftEnv is whether a command begins with a program called rift-env, riftd's or not: allowing every command that
// begins so would allow whatever follows.
func StartsRiftEnv(cmd string) bool {
	f := strings.Fields(cmd)
	return len(f) > 0 && (f[0] == "rift-env" || strings.HasSuffix(f[0], "/rift-env"))
}

// EnvSets finds the variables a shell command saves with `rift-env --set NAME`; one that does not say its name plainly is
// left out, and refused when it runs.
func EnvSets(cmd string) []string {
	words, closed := shellWords(cmd)
	if !closed {
		return nil
	}
	var names []string
	for i := 0; i+2 < len(words); i++ {
		if n := words[i+2]; words[i].isRiftEnv() && words[i+1].plain && words[i+1].text == "--set" && n.plain && envName.MatchString(n.text) && !slices.Contains(names, n.text) {
			names = append(names, n.text)
		}
	}
	return names
}

// shellWords splits cmd the way a shell would, as far as telling plain words apart needs. An operator is a word of its
// own that is not plain, so nothing reads across it. closed is false when a quote is left open.
func shellWords(cmd string) (words []word, closed bool) {
	start, plain, heredoc := -1, true, false
	end := func(at int) {
		if start >= 0 {
			words = append(words, word{cmd[start:at], start, at, plain})
		}
		start, plain = -1, true
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if start < 0 && c == '#' {
			n := strings.IndexByte(cmd[i:], '\n')
			if n < 0 {
				return words, true
			}
			i += n - 1
			continue
		}
		switch {
		case c == ' ' || c == '\t':
			end(i)
		case c == '\n' && heredoc:
			end(i)
			return words, true
		case strings.IndexByte("\n;&|()`<>", c) >= 0:
			end(i)
			if strings.HasPrefix(cmd[i:], "<<") {
				if strings.HasPrefix(cmd[i:], "<<<") {
					i++
				} else {
					heredoc = true
				}
				i++
			}
			words = append(words, word{start: i, end: i + 1})
		default:
			if start < 0 {
				start = i
			}
			switch c {
			case '\'', '"':
				plain = false
				n := closing(cmd[i+1:], c)
				if n < 0 {
					return words, false
				}
				i += n + 1
			case '\\':
				plain = false
				i++
			case '$', '*', '?', '[', '{', '}', '~':
				plain = false
			}
		}
	}
	end(len(cmd))
	return words, true
}

// closing is where quote q ends in s; in all but single quotes a backslash keeps the next character from ending them.
func closing(s string, q byte) int {
	for i := 0; i < len(s); i++ {
		if q != '\'' && s[i] == '\\' {
			i++
			continue
		}
		if s[i] == q {
			return i
		}
	}
	return -1
}
