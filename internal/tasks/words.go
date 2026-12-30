package tasks

import (
	"errors"
	"log"
	"regexp"
	"strings"
	"unicode"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// raw is where the words of a program begin in an error: a path, what Go puts between errors, or another line.
var raw = regexp.MustCompile(`/|: |\n`)

// inWords is what the user reads of err: what it says to them, without what programs said after that, or otherwise when
// nothing is left. The whole of it belongs in the log.
func inWords(err error, otherwise string) string {
	text := err.Error()
	var ue *UserError
	if errors.As(err, &ue) {
		// A list is Rift's own, such as why none of the devices can do something.
		text = strings.NewReplacer("：\n- ", "：", "\n- ", "；").Replace(ue.Msg)
	}
	if at := raw.FindStringIndex(text); at != nil {
		text = text[:at[0]]
		end := strings.LastIndex(text, "。")
		if end < 0 {
			end = max(strings.LastIndex(text, "："), 0)
		}
		text = text[:end]
	}
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return otherwise
	}
	return text
}

// reason is inWords for what Rift itself says, places and all: only what a program said is cut.
func reason(err error, otherwise string) string {
	var ue *UserError
	if errors.As(err, &ue) {
		return ue.Msg
	}
	return inWords(err, otherwise)
}

var agentNames = map[protocol.AgentKind]string{protocol.AgentClaudeCode: "Claude Code", protocol.AgentAntigravity: "Antigravity"}

// notStarted is what the user reads when the agent of t did not start or take what it was sent. Caller holds t.mu or
// owns t.
func notStarted(t *task, err error) string {
	log.Printf("task %s: its agent does not start: %v", t.t.ID, err)
	switch {
	case missing(t.t.Workdir):
		return "它工作的文件夹已经不在了"
	case errors.Is(err, agent.ErrNotInstalled):
		return "这台设备上没有安装 " + agentNames[t.t.Agent]
	}
	return inWords(err, "没能启动 Agent")
}

// failure is what the user reads of why the last turn of t failed, away from where the conversation says it.
func (t *task) failure() string {
	if strings.Contains(t.t.LastError, "API Error") {
		return "模型服务没有正常回应"
	}
	return inWords(errors.New(t.t.LastError), "写在上面的出错提示里")
}
