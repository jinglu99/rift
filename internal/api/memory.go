package api

import (
	"errors"
	"log"
	"net/http"

	"rift/internal/memory"
	"rift/internal/protocol"
	"rift/internal/tasks"
)

// agentMemory serves the memory tools of a running task; the local socket only, and only by the task's token.
func (s Services) agentMemory(w http.ResponseWriter, r *http.Request) {
	var req protocol.AgentMemoryRequest
	if !decode(w, r, &req) {
		return
	}
	text, err := s.Tasks.AgentMemory(r.Context(), bearerToken(r), req)
	if errors.Is(err, tasks.ErrAgentToken) {
		writeError(w, http.StatusNotFound, "这个任务不能使用记忆")
		return
	}
	memoryReply(w, protocol.AgentMemoryResponse{Text: text}, err)
}

// memoryReply passes on what is meant for the user or the agent. What goes to the log never has text of a memory.
func memoryReply(w http.ResponseWriter, v any, err error) {
	var said *memory.Error
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.As(err, &said):
		writeError(w, said.Status, said.Msg)
	default:
		log.Printf("memory: %v", err)
		writeError(w, http.StatusInternalServerError, "记忆读写失败，请稍后再试")
	}
}
