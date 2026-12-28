package protocol

import "strings"

// SplitMessage takes the long texts pasted into a message apart from what was typed, and leaves out what it quotes
// (Quotes). shared/pasted.ts writes them.
func SplitMessage(msg string) (text string, pastes []string) {
	text, blocks := splitBlocks(msg)
	for _, b := range blocks {
		if strings.HasPrefix(b.tag, pastedTag) {
			pastes = append(pastes, b.body)
		}
	}
	return text, pastes
}
