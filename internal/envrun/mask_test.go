package envrun

import (
	"bytes"
	"strings"
	"testing"
)

func masked(t *testing.T, vals map[string]string, parts ...string) string {
	t.Helper()
	var out bytes.Buffer
	m := NewMasker(&out, vals)
	for _, p := range parts {
		if n, err := m.Write([]byte(p)); err != nil || n != len(p) {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	if err := m.Flush(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestMask(t *testing.T) {
	const key = "acme-secret-1"
	pem := "-----BEGIN KEY-----\nline-one-abc\nshort\nline-two-def\n-----END KEY-----"
	for name, tc := range map[string]struct {
		vals     map[string]string
		in, want string
	}{
		"once":                    {map[string]string{"A": key}, "x " + key + " y", "x [A] y"},
		"twice in a row":          {map[string]string{"A": key}, key + key, "[A][A]"},
		"nearly":                  {map[string]string{"A": key}, "acme-secret-2 acme-secret-", "acme-secret-2 acme-secret-"},
		"after a false start":     {map[string]string{"A": "aab-aab-aac"}, "aab-aab-aab-aac", "aab-[A]"},
		"seven characters":        {map[string]string{"A": "1234567"}, "1234567", "1234567"},
		"eight characters":        {map[string]string{"A": "12345678"}, "12345678", "[A]"},
		"one begins another":      {map[string]string{"A": "abcdefgh", "B": "abcdefgh-long"}, "abcdefgh-long abcdefgh-lon abcdefgh", "[B] [A]-lon [A]"},
		"several lines":           {map[string]string{"K": pem}, "<" + pem + ">", "<[K]>"},
		"a line of several":       {map[string]string{"K": pem}, "line-two-def short", "[K] short"},
		"lines ended with crlf":   {map[string]string{"K": pem}, strings.ReplaceAll(pem, "\n", "\r\n"), "[K]\r\n[K]\r\nshort\r\n[K]\r\n[K]"},
		"bytes that are not text": {map[string]string{"A": key}, "\x00\xff\xfe" + key + "\x00", "\x00\xff\xfe[A]\x00"},
		"nothing to hide":         {nil, "plain", "plain"},
	} {
		if got := masked(t, tc.vals, tc.in); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		for cut := range len(tc.in) {
			if got := masked(t, tc.vals, tc.in[:cut], tc.in[cut:]); got != tc.want {
				t.Errorf("%s cut at %d: %q, want %q", name, cut, got, tc.want)
			}
		}
		if got := masked(t, tc.vals, strings.Split(tc.in, "")...); got != tc.want {
			t.Errorf("%s byte by byte: %q, want %q", name, got, tc.want)
		}
	}
}

func TestMaskHoldsBackOnlyWhatMayBeAValue(t *testing.T) {
	var out bytes.Buffer
	m := NewMasker(&out, map[string]string{"A": "acme-secret-1"})
	_, _ = m.Write([]byte("progress 10%\n"))
	if out.String() != "progress 10%\n" {
		t.Errorf("held back %q", out.String())
	}
	_, _ = m.Write([]byte("now acme-"))
	if out.String() != "progress 10%\nnow " {
		t.Errorf("wrote %q before knowing", out.String())
	}
}
