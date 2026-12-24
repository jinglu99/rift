// Package envvars keeps the credentials tasks use by name: which devices hold each one, how it travels between them, and
// nothing of its value anywhere else (decision 0162).
package envvars

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

const (
	MaxNameLen    = 64
	MaxNoteLen    = 200
	MaxValueBytes = 32 << 10
)

var nameForm = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\z`)

// These decide which programs run, or whose login and endpoint an agent uses; a variable must not reach them.
var (
	reservedNames    = map[string]bool{"PATH": true, "HOME": true, "SHELL": true}
	reservedPrefixes = []string{"LD_", "DYLD_", "ANTHROPIC_", "CLAUDE_", "RIFT_"}
)

// CheckName says why name cannot name a variable, in words for the user.
func CheckName(name string) error {
	if name == "" {
		return errors.New("请填写名字")
	}
	if len(name) > MaxNameLen {
		return fmt.Errorf("名字最长 %d 个字符", MaxNameLen)
	}
	if !nameForm.MatchString(name) {
		return errors.New("名字只能用英文字母、数字和下划线，并且不能以数字开头")
	}
	upper := strings.ToUpper(name)
	if reservedNames[upper] {
		return fmt.Errorf("%s 是系统要用的名字，请换一个", name)
	}
	for _, p := range reservedPrefixes {
		if strings.HasPrefix(upper, p) {
			return fmt.Errorf("%s 开头的名字是系统或 Agent 要用的，请换一个", p)
		}
	}
	return nil
}

// CleanNote makes note one line of plain text no longer than MaxNoteLen characters.
func CleanNote(note string) string {
	note = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, note)
	rs := []rune(strings.Join(strings.Fields(note), " "))
	if len(rs) > MaxNoteLen {
		rs = rs[:MaxNoteLen]
	}
	return string(rs)
}

// CleanValue drops the blank ends a pasted value picks up; its errors never repeat it.
func CleanValue(v string) (string, error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return "", errors.New("请填写值")
	case len(v) > MaxValueBytes:
		return "", errors.New("值太长了，最长 32 KB")
	case strings.ContainsRune(v, 0):
		return "", errors.New("值里有不能使用的字符")
	}
	return v, nil
}
