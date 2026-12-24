package protocol

import (
	"regexp"
	"strings"
)

var (
	pastedOpen = regexp.MustCompile(`^<(pasted_text(?:_\d+)?)>\n`)
	pastedEnd  = regexp.MustCompile(`</pasted_text(?:_\d+)?>$`)
)

// SplitMessage takes the long texts pasted into a message apart from what was typed. shared/pasted.ts writes them.
func SplitMessage(msg string) (text string, pastes []string) {
	if !pastedEnd.MatchString(msg) {
		return msg, nil
	}
	if p := pastedFrom(msg); p != nil {
		return "", p
	}
	for at := 0; ; {
		i := strings.Index(msg[at:], "\n\n<pasted_text")
		if i < 0 {
			return msg, nil
		}
		at += i
		if p := pastedFrom(msg[at+2:]); p != nil {
			return msg[:at], p
		}
		at++
	}
}

// pastedFrom reads s as pasted texts and nothing else, or gives nil.
func pastedFrom(s string) []string {
	var out []string
	for {
		m := pastedOpen.FindStringSubmatch(s)
		if m == nil {
			return nil
		}
		s = s[len(m[0]):]
		end := "\n</" + m[1] + ">"
		body, rest, ok := strings.Cut("\n"+s, end)
		if !ok {
			return nil
		}
		out = append(out, strings.TrimPrefix(body, "\n"))
		if rest == "" {
			return out
		}
		if s, ok = strings.CutPrefix(rest, "\n\n"); !ok {
			return nil
		}
	}
}
