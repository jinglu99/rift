package policy

import (
	"errors"
	"maps"
	"strings"
	"unicode/utf8"
)

// Tools that ask the user instead of acting; Decide never settles them on its own.
const (
	AskUserQuestion = "AskUserQuestion"
	ExitPlanMode    = "ExitPlanMode"
)

// SendImage is riftd's own MCP tool; it only publishes a file riftd itself checks, so no mode needs to ask.
const SendImage = "mcp__rift__send_image"

// ViewImage is riftd's own MCP tool as well; which images it opens riftd checks itself.
const ViewImage = "mcp__rift__view_image"

// ListEnv is riftd's own MCP tool too; it tells names, never values.
const ListEnv = "mcp__rift__list_env"

// MemoryTool is true for riftd's own tools that keep and read memories. They touch nothing else, and the user sees and
// can undo each change, so no mode asks.
func MemoryTool(tool string) bool {
	switch strings.TrimPrefix(tool, "mcp__rift__") {
	case "save_memory", "read_memory", "search_memory", "delete_memory":
		return strings.HasPrefix(tool, "mcp__rift__")
	}
	return false
}

// RequestEnv asks the user to type in a variable the agent needs; approving it means the value is there.
const RequestEnv = "mcp__rift__request_env"

// RiftAPI is the tool name of a request riftd makes up itself: a command of the agent calls riftd's own interface, where
// it would count as the user. No mode answers it on its own.
const RiftAPI = "rift_api"

// MaxAnswerLen bounds one answer, in characters.
const MaxAnswerLen = 2000

// MergeAnswers returns the AskUserQuestion input Claude Code accepts as updatedInput: the original
// fields untouched plus answers keyed by question text. Every question must be answered; a list is
// only valid for a multiSelect question. annotations are never sent: Claude refuses them unless
// init declared ask_user_question_unanswered_v1, so skipping is a denial instead.
func MergeAnswers(input map[string]any, answers map[string]any) (map[string]any, error) {
	if len(answers) == 0 {
		return nil, errors.New("Claude 在提问，请在电脑上回答")
	}
	multi := map[string]bool{}
	qs, _ := input["questions"].([]any)
	for _, q := range qs {
		qm, _ := q.(map[string]any)
		text, _ := qm["question"].(string)
		if text != "" {
			multi[text] = qm["multiSelect"] == true
		}
	}
	for q := range answers {
		if _, ok := multi[q]; !ok {
			return nil, errors.New("回答了一个没有问过的问题")
		}
	}
	for q, isMulti := range multi {
		v, ok := answers[q]
		if !ok {
			return nil, errors.New("每个问题都要回答")
		}
		if err := checkAnswer(v, isMulti); err != nil {
			return nil, err
		}
	}
	out := maps.Clone(input)
	out["answers"] = answers
	return out, nil
}

func checkAnswer(v any, multi bool) error {
	switch a := v.(type) {
	case string:
		return checkText(a)
	case []any:
		if !multi {
			return errors.New("单选题只能选一个")
		}
		if len(a) == 0 {
			return errors.New("每个问题都要回答")
		}
		for _, x := range a {
			s, ok := x.(string)
			if !ok {
				return errors.New("回答只能是文字")
			}
			if err := checkText(s); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New("回答只能是文字")
	}
}

func checkText(s string) error {
	if s == "" {
		return errors.New("每个问题都要回答")
	}
	if utf8.RuneCountInString(s) > MaxAnswerLen {
		return errors.New("回答太长了")
	}
	return nil
}
