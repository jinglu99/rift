// Package policy decides whether an agent tool call is allowed, denied or needs the user's approval.
package policy

import (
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

// Confined is true for tools whose every effect is bounded by a checked path, or that only ask the user; a shared user may use only these.
func Confined(tool string) bool {
	_, ok := pathKeys[tool]
	return ok || tool == "TodoWrite" || tool == AskUserQuestion || tool == ExitPlanMode || tool == "EnterPlanMode" || tool == SendImage
}

// Decide applies the allowlist first (no mode can override it), then the task's permission mode.
func Decide(mode protocol.PermissionMode, tool string, input map[string]any, allowed func(path string) bool, alwaysPrefixes []string) (Outcome, string) {
	if key, ok := pathKeys[tool]; ok {
		p, _ := input[key].(string)
		if p == "" && !optionalPath[tool] {
			return Deny, "缺少文件路径"
		}
		if p != "" && !allowed(p) {
			return Deny, "路径不在工作目录白名单内：" + p
		}
	}
	// These tools ask the user something; approving them on the user's behalf would answer for them.
	if tool == AskUserQuestion || tool == ExitPlanMode {
		return Ask, ""
	}
	if mode == protocol.PermissionAll || tool == SendImage {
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
		return Allow, ""
	}
	return Ask, ""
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
