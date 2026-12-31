package protocol

import (
	"regexp"
	"strings"
)

// ProjectRef is a project the user names in a message, or a repository of a project group, on one device (decision 0294).
// shared/projectref.ts writes them.
type ProjectRef struct{ Device, Path, Repo, RepoDir string }

var (
	refHead  = regexp.MustCompile(`^\[[^\]]+\] (?:.*，)?在「([^「」]*)」上$`)
	refAlso  = regexp.MustCompile(`^也在「([^「」]*)」上$`)
	quoteTag = regexp.MustCompile(` kind="` + QuoteProject + `"`)
)

// CheckProjects is msg with what doubt says of a project it names below where that is; doubt says nothing of one that is
// there.
func CheckProjects(msg string, doubt func(ProjectRef) string) string {
	text, blocks := splitBlocks(msg)
	found := false
	for i, b := range blocks {
		if strings.HasPrefix(b.tag, quotedTag) && quoteTag.MatchString(b.attrs) {
			blocks[i].body, found = checked(b.body, doubt), true
		}
	}
	if !found {
		return msg
	}
	var parts []string
	if text != "" {
		parts = append(parts, text)
	}
	for _, b := range blocks {
		parts = append(parts, "<"+b.tag+b.attrs+">\n"+b.body+"\n</"+b.tag+">")
	}
	return strings.Join(parts, "\n\n")
}

func checked(body string, doubt func(ProjectRef) string) string {
	var out []string
	var at ProjectRef
	for _, line := range strings.Split(body, "\n") {
		out = append(out, line)
		if m := refHead.FindStringSubmatch(line); m != nil {
			at = ProjectRef{Device: m[1]}
		} else if m := refAlso.FindStringSubmatch(line); m != nil {
			at.Device = m[1]
		} else if repo, ok := strings.CutPrefix(line, "仓库 "); ok {
			at.Repo, at.RepoDir, _ = strings.Cut(repo, " 里的 ")
		} else if path, ok := strings.CutPrefix(line, "路径 "); ok {
			at.Path = path
			if why := doubt(at); why != "" {
				out = append(out, "（"+why+"）")
			}
		}
	}
	return strings.Join(out, "\n")
}

// RefName is a name as it stands in such a quote.
func RefName(s string) string {
	return strings.NewReplacer("@", "＠", "[", "【", "]", "】", "「", "『", "」", "』").Replace(strings.Join(strings.Fields(s), " "))
}
