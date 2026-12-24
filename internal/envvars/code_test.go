package envvars

import (
	"context"
	"regexp"
	"testing"

	"rift/internal/protocol"
	"rift/internal/token"
)

func TestCode(t *testing.T) {
	a, b := token.KeyHash(make([]byte, 32)), token.KeyHash(append(make([]byte, 31), 1))
	if !regexp.MustCompile(`^([A-Z2-7]{4}-){3}[A-Z2-7]{4}$`).MatchString(Code(a)) || Code(a) == Code(b) || Code(a) != Code(a) {
		t.Errorf("codes %q %q", Code(a), Code(b))
	}
	for _, bad := range []string{"", "not a hash", "AAAA"} {
		if c := Code(bad); c != "" {
			t.Errorf("Code(%q) = %q", bad, c)
		}
	}
}

func TestListTellsTheCodes(t *testing.T) {
	w := newWorld(t, "a", "b", "gone")
	for id := range w.keys {
		w.keys[id] = token.KeyHash([]byte(id))
	}
	w.add("phone", protocol.KindPhone)
	w.keys["gone"] = ""
	l, err := w.dev["a"].List(context.Background())
	if err != nil || len(l.Codes) != 2 || l.Codes["a"] != Code(w.keys["a"]) || l.Codes["b"] != Code(w.keys["b"]) {
		t.Errorf("codes = %v, %v", l.Codes, err)
	}
}
