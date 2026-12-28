package envrun

import (
	"bytes"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
)

// minMasked is the shortest text worth hiding: anything shorter turns up in ordinary output by chance.
const minMasked = 8

type pattern struct {
	text []byte
	name string
}

// Hidden are texts to keep out of what is shown, the longest first, so a value that begins with another is taken whole.
type Hidden []pattern

// Hide has every value replaced, given as value to name. The lines of a value of several count each for themselves too.
// telling, unless nil, says whether a value, or a line of one, is no ordinary text that turns up by itself.
func Hide(names map[string]string, telling func(text string, line bool) bool) Hidden {
	var h Hidden
	for v, name := range names {
		add := func(s string, line bool) {
			if len(s) >= minMasked && (telling == nil || telling(s, line)) {
				h = append(h, pattern{[]byte(s), name})
			}
		}
		add(v, false)
		if strings.Contains(v, "\n") {
			for line := range strings.Lines(v) {
				add(strings.TrimRight(line, "\r\n"), true)
			}
		}
	}
	slices.SortFunc(h, func(a, b pattern) int {
		if d := len(b.text) - len(a.text); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	return h
}

// Replace writes as(name) for every value in text. Unless it is the last there is, rest is the end of it that may be the
// beginning of a value; found names the values there were. A value changed on the way out, such as encoded, is not
// recognised.
func (h Hidden) Replace(text []byte, last bool, as func(name string) string) (out, rest []byte, found []string) {
	i := 0
scan:
	for i < len(text) {
		here := text[i:]
		for _, p := range h {
			if p.text[0] != here[0] {
				continue
			}
			if bytes.HasPrefix(here, p.text) {
				out = append(out, as(p.name)...)
				i += len(p.text)
				if !slices.Contains(found, p.name) {
					found = append(found, p.name)
				}
				continue scan
			}
			if !last && bytes.HasPrefix(p.text, here) {
				break scan
			}
		}
		out = append(out, here[0])
		i++
	}
	return out, text[i:], found
}

// Masker passes output on with every value written as [NAME], also when a value arrives in pieces. It keeps back only
// what may be the beginning of one.
type Masker struct {
	mu   sync.Mutex
	w    io.Writer
	hide Hidden
	held []byte
}

func NewMasker(w io.Writer, values map[string]string) *Masker {
	names := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if _, ok := names[values[name]]; !ok {
			names[values[name]] = name
		}
	}
	return &Masker{w: w, hide: Hide(names, nil)}
}

func (m *Masker) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.held = append(m.held, p...)
	if err := m.pass(false); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush writes out what was kept back; nothing more is coming that could complete it.
func (m *Masker) Flush() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pass(true)
}

func (m *Masker) pass(last bool) error {
	out, rest, _ := m.hide.Replace(m.held, last, func(name string) string { return "[" + name + "]" })
	m.held = append(m.held[:0], rest...)
	if len(out) == 0 {
		return nil
	}
	_, err := m.w.Write(out)
	return err
}
