package policy

import (
	"reflect"
	"strings"
	"testing"
)

func askInput() map[string]any {
	return map[string]any{"questions": []any{
		map[string]any{"question": "用哪种数据库？", "header": "数据库", "multiSelect": false},
		map[string]any{"question": "要哪些功能？", "header": "功能", "multiSelect": true},
	}}
}

func TestMergeAnswers(t *testing.T) {
	both := func(db, feat any) map[string]any {
		return map[string]any{"用哪种数据库？": db, "要哪些功能？": feat}
	}
	for _, tc := range []struct {
		name    string
		input   map[string]any
		answers map[string]any
		wantErr string
	}{
		{"single as text and multi as list", askInput(), both("SQLite", []any{"登录", "导出"}), ""},
		{"multi with one choice", askInput(), both("SQLite", []any{"登录"}), ""},
		{"multi with its own words", askInput(), both("我自己写", []any{"自己写"}), ""},
		{"no answers", askInput(), nil, "Claude 在提问"},
		{"answers an unasked question", askInput(), map[string]any{"用哪种数据库？": "SQLite", "要哪些功能？": []any{"登录"}, "颜色？": "红"}, "没有问过的问题"},
		{"misses a question", askInput(), map[string]any{"用哪种数据库？": "SQLite"}, "每个问题都要回答"},
		{"list for a single-choice question", askInput(), both([]any{"SQLite"}, []any{"登录"}), "单选题只能选一个"},
		{"empty list for a multi-choice question", askInput(), both("SQLite", []any{}), "每个问题都要回答"},
		{"empty text", askInput(), both("  ", []any{"登录"}), ""},
		{"number", askInput(), both(3, []any{"登录"}), "回答只能是文字"},
		{"number in a list", askInput(), both("SQLite", []any{"登录", 1}), "回答只能是文字"},
		{"empty item in a list", askInput(), both("SQLite", []any{"登录", ""}), "每个问题都要回答"},
		{"too long", askInput(), both(strings.Repeat("长", MaxAnswerLen+1), []any{"登录"}), "回答太长了"},
		{"too long item in a list", askInput(), both("SQLite", []any{strings.Repeat("长", MaxAnswerLen+1)}), "回答太长了"},
		{"longest allowed", askInput(), both(strings.Repeat("长", MaxAnswerLen), []any{strings.Repeat("长", MaxAnswerLen)}), ""},
		{"input without questions", map[string]any{"questions": "oops"}, map[string]any{"x": "y"}, "没有问过的问题"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(tc.input)
			got, err := MergeAnswers(tc.input, tc.answers)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("MergeAnswers() = %v, want an error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("MergeAnswers() = %v", err)
			}
			// The original fields stay and the caller's input is not modified.
			if _, ok := got["answers"]; !ok || len(got) != before+1 || len(tc.input) != before {
				t.Fatalf("merged = %v, input = %v", got, tc.input)
			}
			if !reflect.DeepEqual(got["answers"], tc.answers) {
				t.Fatalf("answers = %v, want %v", got["answers"], tc.answers)
			}
		})
	}
}
