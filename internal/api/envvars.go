package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"rift/internal/auth"
	"rift/internal/envvars"
	"rift/internal/protocol"
	"rift/internal/tasks"
)

// EnvVars is the account's variables as this device manages them (decision 0180); nothing it returns holds the value of a secret.
type EnvVars interface {
	List(ctx context.Context) (protocol.EnvVarsView, error)
	Create(ctx context.Context, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error)
	Update(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error)
	Replace(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error)
	Delete(ctx context.Context, id string, revision int64) error
	SoleValues(ctx context.Context) (int, error)
	// Receive takes a variable another of the account's devices pushed; keyHash is the key that device proved to have.
	Receive(ctx context.Context, fromDevice, keyHash string, p protocol.EnvVarPush) error
	Sync(ctx context.Context)
}

const (
	envVarsOwnerOnly = "只有设备主人能查看和修改环境变量"
	envPushOwnerOnly = "只有同账号的电脑和服务器能传送环境变量"
)

// mountEnvVars serves the list to the owner everywhere. Values are typed in on the device itself, so every edit stays on
// the local socket, which offers no way to read a secret back: agents on this device can reach it too.
func (s Services) mountEnvVars(mux *http.ServeMux) {
	e := s.EnvVars
	mux.Handle("GET /v1/env-vars", ownerGuard(envVarsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		v, err := e.List(r.Context())
		envReply(w, v, err)
	}))
	carry := func(r *http.Request) { go e.Sync(context.WithoutCancel(r.Context())) }
	if s.Remote {
		mux.Handle("PUT /v1/env-var/{id}", s.ownComputer(envPushOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
			var p protocol.EnvVarPush
			if !decodeStrict(w, r, &p) {
				return
			}
			if p.ID != r.PathValue("id") {
				writeError(w, http.StatusBadRequest, "请求格式不对")
				return
			}
			from, _ := auth.From(r.Context())
			if err := e.Receive(r.Context(), from.Device, from.KeyHash, p); err != nil {
				envReply(w, nil, err)
				return
			}
			carry(r)
			w.WriteHeader(http.StatusNoContent)
		}))
		return
	}
	save := func(do func(*http.Request, protocol.SaveEnvVarRequest) (protocol.EnvVarView, error)) http.Handler {
		return ownerGuard(envVarsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
			var req protocol.SaveEnvVarRequest
			if !decode(w, r, &req) {
				return
			}
			v, err := do(r, req)
			// Also after a failure: the server may have taken the write, which only the next look at it tells.
			carry(r)
			envReply(w, v, err)
		})
	}
	mux.Handle("POST /v1/env-vars", save(func(r *http.Request, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
		return e.Create(r.Context(), req)
	}))
	mux.Handle("PUT /v1/env-vars/{id}", save(func(r *http.Request, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
		return e.Update(r.Context(), r.PathValue("id"), req)
	}))
	mux.Handle("POST /v1/env-vars/{id}/replace", save(func(r *http.Request, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
		return e.Replace(r.Context(), r.PathValue("id"), req)
	}))
	mux.Handle("DELETE /v1/env-vars/{id}", ownerGuard(envVarsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		rev, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "缺少 revision")
			return
		}
		if err = e.Delete(r.Context(), r.PathValue("id"), rev); err == nil {
			carry(r)
		}
		envReply(w, struct{}{}, err)
	}))
	mux.Handle("GET /v1/env-vars-sole", ownerGuard(envVarsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		n, err := e.SoleValues(r.Context())
		envReply(w, protocol.EnvVarsSole{Count: n}, err)
	}))
}

// agentEnv hands a running task the values of names approved in it; the local socket only, and only by the task's token.
func (s Services) agentEnv(w http.ResponseWriter, r *http.Request) {
	var req protocol.AgentEnvRequest
	if !decode(w, r, &req) {
		return
	}
	got, err := s.Tasks.EnvValues(r.Context(), bearerToken(r), req.Names)
	agentEnvReply(w, got, err)
}

// agentEnvSave keeps a credential a running task found on this device; what it answers never repeats the value.
func (s Services) agentEnvSave(w http.ResponseWriter, r *http.Request) {
	var req protocol.AgentSaveEnvRequest
	if !decode(w, r, &req) {
		return
	}
	agentEnvReply(w, struct{}{}, s.Tasks.EnvSave(r.Context(), bearerToken(r), req))
}

func (s Services) agentEnvList(w http.ResponseWriter, r *http.Request) {
	refs, err := s.Tasks.EnvRefs(r.Context(), bearerToken(r))
	agentEnvReply(w, protocol.AgentEnvList{Vars: append([]protocol.EnvVarRef{}, refs...)}, err)
}

func bearerToken(r *http.Request) string {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return tok
}

func agentEnvReply(w http.ResponseWriter, v any, err error) {
	var (
		denied  *tasks.EnvDeniedError
		missing *tasks.EnvMissingError
	)
	switch {
	case errors.Is(err, tasks.ErrAgentToken):
		writeError(w, http.StatusNotFound, "这个任务不能使用环境变量")
	case errors.As(err, &denied):
		writeError(w, http.StatusForbidden, denied.Error())
	case errors.As(err, &missing):
		writeError(w, http.StatusNotFound, missing.Error())
	default:
		envReply(w, v, err)
	}
}

// envReply passes on what is meant for the user and keeps the rest to the log.
func envReply(w http.ResponseWriter, v any, err error) {
	var said *envvars.Error
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.Is(err, envvars.ErrLooksSecret):
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{Error: envvars.ErrLooksSecret.Msg, Code: protocol.ErrorLooksSecret})
	case errors.As(err, &said):
		writeError(w, said.Status, said.Msg)
	default:
		log.Printf("envvars: a request failed on the variables file: %T", err)
		writeError(w, http.StatusInternalServerError, "环境变量文件读写失败，没有保存")
	}
}
