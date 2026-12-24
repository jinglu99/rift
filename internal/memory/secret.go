package memory

import (
	"regexp"
	"strings"
	"unicode"
)

// minKnown matches what rift-env masks: anything shorter turns up in ordinary text by chance.
const minKnown = 8

var (
	secretFormats = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY` +
		`|\b(?:AKIA|ASIA)[0-9A-Z]{16}\b` +
		`|\bgh[pousr]_[A-Za-z0-9]{30,}|\bgithub_pat_[A-Za-z0-9_]{30,}|\bglpat-[A-Za-z0-9_-]{20,}` +
		`|\bxox[abeprs]-[A-Za-z0-9-]{10,}|\bnpm_[A-Za-z0-9]{36}\b|\bAIza[0-9A-Za-z_-]{35}` +
		`|\b[rs]k_live_[A-Za-z0-9]{16,}` +
		`|\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)

	secretWords = `password|passwd|pwd|passphrase|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|密码|口令|密钥|令牌|凭证`
	// Each finds a place where a secret would stand; plausible decides whether the text there is one.
	secretPlaces = []*regexp.Regexp{
		regexp.MustCompile("(?i)(?:" + secretWords + ")[\"'`]?" + `\s*(?::=|=|:|：|是|为)\s*` + "[\"'`]?([^\\s\"'`，。；、]{8,})"),
		regexp.MustCompile("(?i)--?(?:" + secretWords + ")\\s+[\"'`]?([^\\s\"'`，。；、]{8,})"),
		regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+([^\s"'` + "`" + `]{16,})`),
		regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{20,})`),
		regexp.MustCompile(`://[^/\s:@]+:([^/\s@]{4,})@`),
	}
	passwordDigits = regexp.MustCompile("(?i)(?:password|passwd|pwd|密码|口令)[\"'`]?" + `\s*(?:=|:|：|是|为)\s*["']?\d{8,}`)

	placeholder = regexp.MustCompile(`(?i)^[$<{\[%*]|x{4,}|\*{3,}|\.{3}|^[~./]|your[_-]`)
	algorithm   = regexp.MustCompile(`(?i)pbkdf2|sha-?\d|argon2|[bs]crypt|[hre]s256|ed25519|oauth2|base64|utf-?8`)
	codeOrPath  = regexp.MustCompile(`[(\[]|/.*\.|^process\.|\.env\b|^os\.`)
)

// Secret says why text should not be remembered, in words that do not repeat it; empty when nothing stands out. known
// maps values of this device's variables to their names. It is a safety net, not a guarantee.
func Secret(text string, known map[string]string) (why string) {
	if why := knownValue(text, known); why != "" {
		return why
	}
	const found = "里面有像密码或密钥的内容。凭证请存成环境变量，记忆里只写变量名"
	if secretFormats.MatchString(text) || passwordDigits.MatchString(text) {
		return found
	}
	for _, place := range secretPlaces {
		for _, m := range place.FindAllStringSubmatch(text, -1) {
			if plausible(m[1]) {
				return found
			}
		}
	}
	return ""
}

func knownValue(text string, known map[string]string) (why string) {
	for v, name := range known {
		if len(v) >= minKnown && strings.Contains(text, v) {
			return "里面有环境变量 " + name + " 的值，请改成只写变量名"
		}
	}
	return ""
}

// plausible tells a password or key from the words, names and paths that stand in the same places.
func plausible(s string) bool {
	if placeholder.MatchString(s) || algorithm.MatchString(s) || codeOrPath.MatchString(s) {
		return false
	}
	letter, digit := false, false
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
		letter = letter || unicode.IsLetter(r)
		digit = digit || unicode.IsDigit(r)
	}
	return letter && digit
}
