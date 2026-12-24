package protocol

import (
	"slices"
	"testing"
)

func TestSplitMessage(t *testing.T) {
	for _, tc := range []struct {
		name, msg, text string
		pastes          []string
	}{
		{"words", "你好\n再一行", "你好\n再一行", nil},
		{"words and texts", "看下\n\n<pasted_text>\na\n\nb\n</pasted_text>\n\n<pasted_text>\nc\n</pasted_text>", "看下", []string{"a\n\nb", "c"}},
		{"a text alone", "<pasted_text>\na\n</pasted_text>", "", []string{"a"}},
		{"an empty text", "x\n\n<pasted_text>\n\n</pasted_text>", "x", []string{""}},
		{"tags inside", "x\n\n<pasted_text_2>\na\n</pasted_text>\n\n<pasted_text>\nb\n</pasted_text_2>", "x", []string{"a\n</pasted_text>\n\n<pasted_text>\nb"}},
		{"words after", "<pasted_text>\na\n</pasted_text>\n\n然后", "<pasted_text>\na\n</pasted_text>\n\n然后", nil},
		{"no such opening", "x\n\n<pasted_text>\na\n</pasted_text_2>", "x\n\n<pasted_text>\na\n</pasted_text_2>", nil},
	} {
		text, pastes := SplitMessage(tc.msg)
		if text != tc.text || !slices.Equal(pastes, tc.pastes) {
			t.Errorf("%s = %q %q, want %q %q", tc.name, text, pastes, tc.text, tc.pastes)
		}
	}
}
