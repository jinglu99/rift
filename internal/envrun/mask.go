package envrun

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"sync"
)

// minMasked is the shortest text worth hiding: anything shorter turns up in ordinary output by chance.
const minMasked = 8

type pattern struct {
	text []byte
	name []byte
}

// Masker passes output on with every value written as [NAME], also when a value arrives in pieces. It keeps back only
// what may be the beginning of one. A value changed on the way out, such as encoded, is not recognised.
type Masker struct {
	mu   sync.Mutex
	w    io.Writer
	pats []pattern
	held []byte
}

func NewMasker(w io.Writer, values map[string]string) *Masker {
	m := &Masker{w: w}
	for name, v := range values {
		add := func(s string) {
			if len(s) >= minMasked {
				m.pats = append(m.pats, pattern{[]byte(s), []byte("[" + name + "]")})
			}
		}
		add(v)
		if strings.Contains(v, "\n") {
			for line := range strings.Lines(v) {
				add(strings.TrimRight(line, "\r\n"))
			}
		}
	}
	// The longest first, so a value that begins with another is taken whole.
	slices.SortFunc(m.pats, func(a, b pattern) int {
		if d := len(b.text) - len(a.text); d != 0 {
			return d
		}
		return bytes.Compare(a.name, b.name)
	})
	return m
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
	var out []byte
	i := 0
scan:
	for i < len(m.held) {
		rest := m.held[i:]
		for _, p := range m.pats {
			if p.text[0] != rest[0] {
				continue
			}
			if bytes.HasPrefix(rest, p.text) {
				out = append(out, p.name...)
				i += len(p.text)
				continue scan
			}
			if !last && bytes.HasPrefix(p.text, rest) {
				break scan
			}
		}
		out = append(out, rest[0])
		i++
	}
	m.held = append(m.held[:0], m.held[i:]...)
	if len(out) == 0 {
		return nil
	}
	_, err := m.w.Write(out)
	return err
}
