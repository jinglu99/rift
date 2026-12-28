// Package policy decides whether an agent tool call is allowed, denied or needs the user's approval.
package policy

import (
	"os"
	"path/filepath"
	"strings"

	"rift/internal/protocol"
)

type Outcome int

const (
	Ask Outcome = iota
	Allow
	Deny
)

func (o Outcome) String() string { return [...]string{"ask", "allow", "deny"}[o] }

// pathKeys lists the input fields that carry a filesystem path, per file tool.
var pathKeys = map[string]string{
	"Read": "file_path", "Write": "file_path", "Edit": "file_path", "MultiEdit": "file_path",
	"NotebookEdit": "notebook_path", "NotebookRead": "notebook_path",
	"Glob": "path", "Grep": "path", "LS": "path",
}

// optionalPath tools default to the working directory when no path is given.
var optionalPath = map[string]bool{"Glob": true, "Grep": true, "LS": true}

var readOnly = map[string]bool{"Read": true, "NotebookRead": true, "Glob": true, "Grep": true, "LS": true, "TodoWrite": true}

// ReadOnly is true for tools that only read what they are pointed at.
func ReadOnly(tool string) bool { return readOnly[tool] }

var writes = map[string]bool{"Write": true, "Edit": true, "MultiEdit": true, "NotebookEdit": true}

// Writes is true for the tools that change a file.
func Writes(tool string) bool { return writes[tool] }

// Confined is true for tools whose every effect is bounded by a checked path, or that only ask the user; a shared user may use only these.
func Confined(tool string) bool {
	_, ok := pathKeys[tool]
	return ok || tool == "TodoWrite" || tool == AskUserQuestion || tool == ExitPlanMode || tool == "EnterPlanMode" || tool == SendImage
}

// Decide applies the allowlist first, then the task's permission mode. For the owner's own task a read outside the
// allowlist goes to the user instead of being denied (decision 0115), and "all" sets the allowlist aside (decision 0142);
// for anyone else no mode does.
func Decide(mode protocol.PermissionMode, tool string, input map[string]any, allowed func(path string) bool, own bool, alwaysPrefixes []string) (Outcome, string) {
	if p, ok := ToolPath(tool, input); ok {
		if p == "" && !optionalPath[tool] {
			return Deny, "缺少文件路径"
		}
		if p != "" && !allowed(p) && !(own && mode == protocol.PermissionAll) {
			if own && readOnly[tool] {
				return Ask, ""
			}
			return Deny, "路径不在工作目录白名单内：" + p
		}
	}
	// These tools ask the user something; approving them on the user's behalf would answer for them.
	if tool == AskUserQuestion || tool == ExitPlanMode {
		return Ask, ""
	}
	if mode == protocol.PermissionAll || tool == SendImage || tool == ViewImage || tool == ListEnv || MemoryTool(tool) {
		return Allow, ""
	}
	if tool == "Bash" {
		cmd, _ := input["command"].(string)
		for _, pre := range alwaysPrefixes {
			if MatchPrefix(cmd, pre) {
				return Allow, ""
			}
		}
	}
	if mode == protocol.PermissionAuto && (readOnly[tool] || writes[tool]) {
		if p, _ := ToolPath(tool, input); writes[tool] && TouchesGit(p) {
			return Ask, ""
		}
		return Allow, ""
	}
	return Ask, ""
}

// ToolPath is the path a file tool is pointed at; ok is false for tools that take none.
func ToolPath(tool string, input map[string]any) (string, bool) {
	key, ok := pathKeys[tool]
	if !ok {
		return "", false
	}
	p, _ := input[key].(string)
	return p, true
}

// credentialDirs, relative to home, are folders of keys and tokens. Remembering one with a single click would
// let every later task read all of it, so they are never offered (decision 0126).
const credentialDirs = ".ssh .gnupg .aws .azure .kube .docker .claude .gemini .rift .rift-test .config/gh .config/gcloud Library/Keychains"

// inCredentialDirs reports whether rel, slash-separated and relative to home, is one of them or lies inside one.
func inCredentialDirs(rel string) bool {
	for _, d := range strings.Fields(credentialDirs) {
		if rel == d || strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	return false
}

// mixedDir reports whether the folder right under home keeps ordinary data next to credentials (Library) or
// the settings of many tools (.config): from them only the file's own folder is offered.
func mixedDir(first string) bool {
	return first == "Library" || first == ".config"
}

// ownDir offers p itself when it is a folder, otherwise its folder; never home or the root, which would open
// everything.
func ownDir(p, home string) string {
	dir := filepath.Dir(p)
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		dir = p
	}
	if dir == string(filepath.Separator) || dir == home {
		return ""
	}
	return dir
}

// SuggestReadDir offers the directory to remember for reading p: the folder right under home, otherwise p's own
// folder; never home or the root, which would open everything, and never a folder of credentials.
// "" when there is nothing safe to offer.
func SuggestReadDir(p, home string) string {
	if !filepath.IsAbs(p) {
		return ""
	}
	p = filepath.Clean(p)
	home = filepath.Clean(home)
	if rel, err := filepath.Rel(home, p); home != "" && err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		rel = filepath.ToSlash(rel)
		first := strings.Split(rel, "/")[0]
		dir := filepath.Join(home, first)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return ""
		}
		if inCredentialDirs(rel) {
			return ""
		}
		if mixedDir(first) {
			if rel == first {
				return ""
			}
			return ownDir(p, home)
		}
		return dir
	}
	return ownDir(p, home)
}

const shellControl = ";&|`$<>\n\r(){}"

// SuggestPrefix offers the first two words of a simple command for "always allow"; "" if it is not simple.
func SuggestPrefix(cmd string) string {
	f := strings.Fields(cmd)
	if len(f) == 0 || strings.ContainsAny(cmd, shellControl) {
		return ""
	}
	if len(f) == 1 || strings.HasPrefix(f[1], "-") || strings.ContainsAny(f[1], "/.") {
		return f[0]
	}
	return f[0] + " " + f[1]
}

// MatchPrefix is true when cmd is a simple command whose leading words equal prefix's words.
func MatchPrefix(cmd, prefix string) bool {
	pf := strings.Fields(prefix)
	if len(pf) == 0 || strings.ContainsAny(cmd, shellControl) {
		return false
	}
	cf := strings.Fields(cmd)
	if len(cf) < len(pf) {
		return false
	}
	for i := range pf {
		if cf[i] != pf[i] {
			return false
		}
	}
	return true
}
