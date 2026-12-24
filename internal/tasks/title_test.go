package tasks

import "testing"

func TestTaskTitleOfPastedText(t *testing.T) {
	const paste = "<pasted_text>\n\n  panic: 空指针\nmain.go:3\n</pasted_text>"
	for prompt, want := range map[string]string{
		"看下日志\n\n" + paste: "看下日志",
		paste:              "复制的文本：panic: 空指针",
		"没有粘贴":             "没有粘贴",
	} {
		if got := taskTitle(prompt, nil); got != want {
			t.Errorf("title of %q = %q, want %q", prompt, got, want)
		}
	}
}
