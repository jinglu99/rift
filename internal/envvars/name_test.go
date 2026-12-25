package envvars

import (
	"strings"
	"testing"
)

func TestCheckName(t *testing.T) {
	for _, ok := range []string{"ACME_APP_KEY", "_x", "a1", "PATHS", "HOMEPAGE", "LDAP_PASSWORD", "MY_ANTHROPIC_KEY", strings.Repeat("A", 64)} {
		if err := CheckName(ok); err != nil {
			t.Errorf("CheckName(%q) = %v, want it accepted", ok, err)
		}
	}
	for _, bad := range []string{"", "1A", "A-B", "A B", "A=B", "变量", "A\n", strings.Repeat("A", 65),
		"PATH", "path", "HOME", "SHELL", "LD_PRELOAD", "DYLD_INSERT_LIBRARIES", "ANTHROPIC_BASE_URL", "anthropic_base_url",
		"CLAUDE_CODE_OAUTH_TOKEN", "RIFT_TASK_FILE"} {
		if err := CheckName(bad); err == nil {
			t.Errorf("CheckName(%q) accepted it", bad)
		}
	}
}

func TestCleanNote(t *testing.T) {
	if got := CleanNote("  ACME\n查数\x00用\t "); got != "ACME 查数用" {
		t.Errorf("CleanNote = %q", got)
	}
	if got := CleanNote(strings.Repeat("字", 201)); got != strings.Repeat("字", 200) {
		t.Errorf("a long note keeps %d characters, want 200", len([]rune(got)))
	}
}

func TestValueTrimmed(t *testing.T) {
	for in, want := range map[string]string{
		"k\n":                 "k",
		"\r\n k \n":           "k",
		"-----A\nB\n-----C\n": "-----A\nB\n-----C",
	} {
		if got, err := CleanValue(in); err != nil || got != want {
			t.Errorf("CleanValue(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", " \n\t", "a\x00b", strings.Repeat("a", MaxValueBytes+1)} {
		_, err := CleanValue(bad)
		if err == nil {
			t.Errorf("CleanValue accepted %d bytes it should refuse", len(bad))
		} else if len(bad) > 2 && strings.Contains(err.Error(), "a\x00b") {
			t.Error("the error repeats the value")
		}
	}
	if _, err := CleanValue(strings.Repeat("a", MaxValueBytes)); err != nil {
		t.Errorf("the longest value was refused: %v", err)
	}
}

func TestCheckPlainName(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "https_proxy", "ALL_PROXY", "no_proxy", "NODE_OPTIONS", "NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE", "GEMINI_API_KEY", "BASH_ENV", "ENV",
		"TMPDIR", "USER", "LOGNAME", "PATH", "ANTHROPIC_BASE_URL", "1A", ""} {
		if CheckPlainName(name) == nil {
			t.Errorf("%q passed", name)
		}
	}
	for _, name := range []string{"DB_HOST", "ENVIRONMENT", "USER_NAME", "REGION", "PROXY_HOST"} {
		if err := CheckPlainName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	if err := CheckPlainName("HTTP_PROXY"); err == nil || !strings.Contains(err.Error(), "启动环境") {
		t.Errorf("a proxy's refusal does not say where it goes: %v", err)
	}
}
