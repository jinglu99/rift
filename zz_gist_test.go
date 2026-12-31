package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"
)

func TestZZDocs(t *testing.T) {
	docs, _ := filepath.Glob("../../docs/decisions/02*.md")
	whole, short, cut := 0, 0, 0
	for _, p := range docs {
		b, _ := os.ReadFile(p)
		n := utf8.RuneCount(b)
		if n < gistOver {
			continue
		}
		g, left := gist(string(b))
		whole, short = whole+n, short+utf8.RuneCountInString(g)
		if left > 0 {
			cut++
		}
		t.Logf("DOC %s %d -> %d", filepath.Base(p), n, utf8.RuneCountInString(g))
	}
	t.Logf("SIZE docs: %d -> %d, %d cut", whole, short, cut)
}
