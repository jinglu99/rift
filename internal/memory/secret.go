package memory

import (
	"regexp"
	"slices"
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

	secretWords = `passwords?|passwd|pwd|(?:\b|_)pass|passphrase|secrets?|tokens?|api[_-]?key|access[_-]?key|private[_-]?key|credentials?|密码|口令|密钥|令牌|凭证`
	// What may stand between such a word and the secret itself.
	sets = `["']?\s*(?:[（(][^（()）\n]{0,20}[)）])?\s*(?:(?:是|为)\s*[:：=]?|\bis\b|:=|=|:|：)\s*["'“「]?`
	// Each finds a place where a secret would stand; plausible decides whether the text there is one.
	secretPlaces = []*regexp.Regexp{
		regexp.MustCompile("(?i)(?:" + secretWords + ")" + sets + `([^\s"'“”「」，。；、|]{8,})`),
		regexp.MustCompile("(?i)--?(?:" + secretWords + `)\s+["']?([^\s"'“”「」，。；、|]{8,})`),
		regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+([^\s"'|]{16,})`),
		regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{20,})`),
	}
	inAddress      = regexp.MustCompile(`://([^/\s:@]*):([^/\s@]{4,})@`)
	passwordDigits = regexp.MustCompile("(?i)(?:password|passwd|pwd|密码|口令)" + sets + `(\d{8,})`)
	// A cell that names what is in the next, or below: "token limit" does not.
	secretCell = regexp.MustCompile("(?i)^(?:" + strings.Replace(secretWords, `(?:\b|_)pass|`, "", 1) + `)(?:\s*[（(].*[)）])?$`)
	dayNumber  = regexp.MustCompile(`^(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:[0-2]\d|3[01])$`)

	placeholder = regexp.MustCompile(`(?i)^[$<{\[%*]|x{4,}|\*{3,}|\.{3}|^[~./]|your[_-]`)
	sampleWord  = regexp.MustCompile(`(?i)^(?:password|passwd|pwd|pass|secret|token|user|test|example)$`)
	algorithm   = regexp.MustCompile(`(?i)pbkdf2|sha-?\d|argon2|[bs]crypt|[hre]s256|\b(?:rsa|aes|dsa)-?\d|cl100k|o200k|^1password|ed25519|oauth2|base64|utf-?8`)
	codeOrPath  = regexp.MustCompile(`^https?://[^@]*$|^[A-Za-z_]\w*(?:\.[A-Za-z_]\w*)+$|^[\w.]+\([^)]*\)?$|/.*\.|^process\.|\.env\b|^os\.`)
	// Names of variables, which is what should stand there, and names made of words, as of models and resources.
	variable = regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)
	wordName = regexp.MustCompile(`^(?:[a-z]+|[a-z0-9]{1,3})(?:[-_.](?:[a-z]+|[a-z0-9]{1,3}))+$`)
	weakName = regexp.MustCompile(`^(?:admin|root|test|user|pass|guest)[-_.]?.*\d`)
	// Agents write Markdown, whose marks come between a word and what it is set to.
	markdown = strings.NewReplacer("*", "", "`", "")
)

// Secret says why text should not be remembered, in words that do not repeat it; empty when nothing stands out. known
// maps values of this device's variables to their names. It is a safety net, not a guarantee.
func Secret(text string, known map[string]string) (why string) {
	if why := knownValue(text, known); why != "" {
		return why
	}
	const found = "里面有像密码或密钥的内容。凭证请存成环境变量，记忆里只写变量名"
	if secretFormats.MatchString(text) {
		return found
	}
	text = markdown.Replace(text)
	if inTable(text) {
		return found
	}
	for _, m := range passwordDigits.FindAllStringSubmatch(text, -1) {
		if !dayNumber.MatchString(m[1]) {
			return found
		}
	}
	for _, m := range inAddress.FindAllStringSubmatch(text, -1) {
		if m[1] != m[2] && !placeholder.MatchString(m[2]) && !sampleWord.MatchString(m[2]) {
			return found
		}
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

// inTable looks for a secret in a Markdown table: beside a cell that names it, or below in the same column.
func inTable(text string) bool {
	var columns []int
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			columns = nil
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i, c := range cells {
			c = strings.TrimSpace(c)
			named := i > 0 && secretCell.MatchString(strings.TrimSpace(cells[i-1])) || slices.Contains(columns, i)
			if named && len(c) >= 8 && !strings.ContainsAny(c, " \t") && plausible(c) {
				return true
			}
		}
		if columns == nil {
			columns = []int{}
			for i, c := range cells {
				if secretCell.MatchString(strings.TrimSpace(c)) {
					columns = append(columns, i)
				}
			}
		}
	}
	return false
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
	if placeholder.MatchString(s) || algorithm.MatchString(s) || codeOrPath.MatchString(s) || variable.MatchString(s) || wordName.MatchString(s) && !weakName.MatchString(s) {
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
