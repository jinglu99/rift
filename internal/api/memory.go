package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"rift/internal/auth"
	"rift/internal/memory"
	"rift/internal/protocol"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

// Memories is what this device remembers, as its owner looks after it.
type Memories interface {
	List(ctx context.Context, scope string, deleted bool) ([]protocol.Memory, error)
	Save(ctx context.Context, req protocol.SaveMemoryRequest) (protocol.Memory, error)
	Delete(ctx context.Context, id string) error
	Versions(ctx context.Context, id string) ([]protocol.MemoryVersion, error)
	Restore(ctx context.Context, id, version string) (protocol.Memory, error)
	KeepCurrent(ctx context.Context, id string) error
	SetDevices(ctx context.Context, req protocol.SetMemoryDevicesRequest) (protocol.SetMemoryDevicesResponse, error)
	// Receive answers another of the account's devices; keyHash is the key that device proved to have.
	Receive(ctx context.Context, fromDevice, keyHash string, req protocol.MemorySync) (protocol.MemorySyncReply, error)
	// Begin lets the memories of projects be shared by the devices they belong on.
	Begin(ctx context.Context)
	// ReceivePlaces answers how this device stands to each scope, and hears the same of another.
	ReceivePlaces(ctx context.Context, fromDevice string, req protocol.MemoryPlaces) (protocol.MemoryPlaces, error)
	// Sync talks to the devices that share something with this one; it runs whenever those were seen anew.
	Sync(ctx context.Context)
}

const (
	memoryOwnerOnly = "只有设备主人能查看和修改记忆"
	memorySyncOnly  = "只有同账号的电脑和服务器能传送记忆"
)

// mountMemories lets the owner read and change what is remembered from any of their devices. Which devices share it is
// settled on one of those, and only there: it decides where the text goes.
func (s Services) mountMemories(mux *http.ServeMux) {
	m := s.Memories
	if s.Remote {
		mux.Handle("POST /v1/memory-sync", s.ownComputer(memorySyncOnly, func(w http.ResponseWriter, r *http.Request) {
			var req protocol.MemorySync
			// Not strict: a newer Rift may say more.
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, memory.MaxSyncBody)).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "请求格式不对")
				return
			}
			from, _ := auth.From(r.Context())
			v, err := m.Receive(r.Context(), from.Device, from.KeyHash, req)
			memoryReply(w, v, err)
		}))
		mux.Handle("POST /v1/memory-places", s.ownComputer(memorySyncOnly, func(w http.ResponseWriter, r *http.Request) {
			var req protocol.MemoryPlaces
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, memory.MaxSyncBody)).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "请求格式不对")
				return
			}
			from, _ := auth.From(r.Context())
			v, err := m.ReceivePlaces(r.Context(), from.Device, req)
			memoryReply(w, v, err)
		}))
	} else {
		mux.Handle("PUT /v1/memory-scopes", owned(func(r *http.Request, req protocol.SetMemoryDevicesRequest) (any, error) {
			v, err := m.SetDevices(r.Context(), req)
			if err == nil {
				v.Scope = s.Tasks.NamedMemoryScope(r.Context(), v.Scope)
			}
			return v, err
		}))
	}
	if !s.Remote {
		mux.Handle("POST /v1/memory-scopes/join", owned(func(r *http.Request, req protocol.JoinMemoryScopeRequest) (any, error) {
			return struct{}{}, s.Tasks.JoinMemoryScope(r.Context(), req.Scope)
		}))
	}
	if !s.Remote {
		// Like the picking of devices, that is for the user on one of them, and never for an agent.
		mux.Handle("POST /v1/memory-plan", owned(func(r *http.Request, _ struct{}) (any, error) {
			m.Begin(r.Context())
			return s.Tasks.MemoryPlan(r.Context())
		}))
	}
	get := func(do func(*http.Request) (any, error)) http.Handler {
		return ownerGuard(memoryOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
			v, err := do(r)
			memoryReply(w, v, err)
		})
	}
	mux.Handle("GET /v1/memory-scopes", get(func(r *http.Request) (any, error) { return s.Tasks.MemoryScopes(r.Context()) }))
	mux.Handle("GET /v1/memory-plan", get(func(r *http.Request) (any, error) { return s.Tasks.MemoryPlan(r.Context()) }))
	mux.Handle("GET /v1/memories", get(func(r *http.Request) (any, error) {
		return m.List(r.Context(), r.URL.Query().Get("scope"), r.URL.Query().Get("deleted") == "1")
	}))
	mux.Handle("POST /v1/memories", owned(func(r *http.Request, req protocol.SaveMemoryRequest) (any, error) {
		return m.Save(r.Context(), req)
	}))
	mux.Handle("DELETE /v1/memories/{id}", get(func(r *http.Request) (any, error) {
		return struct{}{}, m.Delete(r.Context(), r.PathValue("id"))
	}))
	mux.Handle("GET /v1/memories/{id}/versions", get(func(r *http.Request) (any, error) {
		return m.Versions(r.Context(), r.PathValue("id"))
	}))
	mux.Handle("POST /v1/memories/{id}/restore", owned(func(r *http.Request, req protocol.MemoryVersionRequest) (any, error) {
		return m.Restore(r.Context(), r.PathValue("id"), req.Version)
	}))
	mux.Handle("POST /v1/memories/{id}/keep", get(func(r *http.Request) (any, error) {
		return struct{}{}, m.KeepCurrent(r.Context(), r.PathValue("id"))
	}))
	mux.Handle("POST /v1/memories/{id}/undo", owned(func(r *http.Request, req protocol.MemoryVersionRequest) (any, error) {
		return struct{}{}, s.Tasks.UndoMemory(r.Context(), r.PathValue("id"), req)
	}))
	mux.Handle("GET /v1/legacy-memories", get(func(r *http.Request) (any, error) { return s.Tasks.LegacyMemories(r.Context()) }))
	mux.Handle("POST /v1/legacy-memories", owned(func(r *http.Request, req protocol.ImportMemoriesRequest) (any, error) {
		return s.Tasks.ImportMemories(r.Context(), req)
	}))
}

// owned reads the owner's request and answers it.
func owned[T any](do func(*http.Request, T) (any, error)) http.Handler {
	return ownerGuard(memoryOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req T
		if !decode(w, r, &req) {
			return
		}
		v, err := do(r, req)
		memoryReply(w, v, err)
	})
}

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
	case errors.Is(err, workdirs.ErrNotProject):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		log.Printf("memory: %v", err)
		writeError(w, http.StatusInternalServerError, "记忆读写失败，请稍后再试")
	}
}

// agentHub serves the tools that reach other tasks; the local socket only, and only by the task's token.
func (s Services) agentHub(w http.ResponseWriter, r *http.Request) {
	var req protocol.AgentHubRequest
	if !decode(w, r, &req) {
		return
	}
	text, err := s.Tasks.AgentHub(r.Context(), bearerToken(r), req)
	if errors.Is(err, tasks.ErrAgentToken) {
		writeError(w, http.StatusNotFound, "这个任务不能查看或操作其他任务")
		return
	}
	reply(w, http.StatusOK, protocol.AgentHubResponse{Text: text}, err)
}
