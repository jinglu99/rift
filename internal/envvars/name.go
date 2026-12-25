// Package envvars keeps the credentials tasks use by name: which devices hold each one, how it travels between them, and
// nothing of its value anywhere else (decision 0180).
package envvars

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"rift/internal/protocol"
)

const (
	MaxNameLen    = 64
	MaxNoteLen    = 200
	MaxValueBytes = 32 << 10
	// MaxPlainBytes is less: the system limits what a program may be started with, and agents get them all.
	MaxPlainBytes = 4 << 10
)

var nameForm = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\z`)

// These decide which programs run, or whose login and endpoint an agent uses; a variable must not reach them.
var (
	reservedNames    = map[string]bool{"PATH": true, "HOME": true, "SHELL": true}
	reservedPrefixes = []string{"LD_", "DYLD_", "ANTHROPIC_", "CLAUDE_", "RIFT_"}
)

// A plain variable is in the environment of the agents themselves: these decide how they start and reach the network.
var (
	proxyNames         = map[string]bool{"HTTP_PROXY": true, "HTTPS_PROXY": true, "ALL_PROXY": true, "NO_PROXY": true}
	plainReservedNames = map[string]bool{"BASH_ENV": true, "ENV": true, "TMPDIR": true, "USER": true, "LOGNAME": true}
	plainReserved      = []string{"NODE_", "SSL_CERT_", "GEMINI_"}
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

// CheckPlainName is CheckName for a plain variable.
func CheckPlainName(name string) error {
	if err := CheckName(name); err != nil {
		return err
	}
	upper := strings.ToUpper(name)
	if proxyNames[upper] {
		return fmt.Errorf("%s 不能存成普通变量：每台设备的代理往往不同。请在设备的“启动环境”里设置", name)
	}
	if plainReservedNames[upper] {
		return fmt.Errorf("%s 会影响 Agent 自己的运行，不能存成普通变量，请换一个名字", name)
	}
	for _, p := range plainReserved {
		if strings.HasPrefix(upper, p) {
			return fmt.Errorf("%s 开头的名字会影响 Agent 自己的运行，不能存成普通变量，请换一个", p)
		}
	}
	return nil
}

var (
	secretInName = regexp.MustCompile(`PASSWORD|PASSWD|PASSPHRASE|SECRET|TOKEN|CREDENTIAL|APIKEY|(?:^|_)(?:PWD|PASS|KEY)(?:_|$)`)
	// What is about a credential rather than one.
	aboutSecret = regexp.MustCompile(`_(?:URL|URI|HOST|PATH|FILE|DIR|NAME|ID|LIMIT|COUNT|SIZE|TTL|TYPE)$|(?:^|_)PUBLIC_KEY`)
)

// namesSecret is whether a variable of this name most likely holds a credential, whatever its value looks like.
func namesSecret(name string) bool {
	name = strings.ToUpper(name)
	return secretInName.MatchString(name) && !aboutSecret.MatchString(name)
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

func checkName(kind protocol.EnvVarKind, name string) error {
	switch kind {
	case "":
		return CheckName(name)
	case protocol.EnvVarPlain:
		return CheckPlainName(name)
	}
	return errors.New("请求格式不对")
}

func cleanValue(kind protocol.EnvVarKind, v string) (string, error) {
	v, err := CleanValue(v)
	if err == nil && kind == protocol.EnvVarPlain && len(v) > MaxPlainBytes {
		return "", errors.New("值太长了，普通变量最长 4 KB")
	}
	return v, err
}
