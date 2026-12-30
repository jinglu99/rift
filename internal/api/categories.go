package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"rift/internal/boss"
	"rift/internal/protocol"
)

const (
	categoriesOwnerOnly = "只有设备主人能查看和设置总管"
	categorySyncOnly    = "只有同账号的电脑和服务器能核对总管"
)

// CategorySync has the account's devices agree on the categories (boss.Syncer in production).
type CategorySync interface {
	Sync(ctx context.Context)
	Receive(req protocol.CategorySync) (protocol.CategorySync, error)
}

// mountCategorySync answers the account's other computers and servers.
func (s Services) mountCategorySync(mux *http.ServeMux) {
	mux.Handle("POST /v1/category-sync", s.ownComputer(categorySyncOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CategorySync
		// Not strict: a newer Rift may say more.
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, boss.MaxSyncBody)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求格式不对")
			return
		}
		v, err := s.Categories.Receive(req)
		categoryReply(w, v, err)
	}))
}

// mountCategories serves the categories of the user's business and their bosses.
func (s Services) mountCategories(mux *http.ServeMux) {
	mux.Handle("GET /v1/categories", ownerGuard(categoriesOwnerOnly, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.Tasks.Categories())
	}))
	mux.Handle("POST /v1/categories", ownerGuard(categoriesOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CategoryChange
		if decode(w, r, &req) {
			c, err := s.Tasks.MakeCategory(req)
			categoryReply(w, c, err)
		}
	}))
	mux.Handle("PUT /v1/categories/{id}", ownerGuard(categoriesOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CategoryChange
		if decode(w, r, &req) {
			c, err := s.Tasks.UpdateCategory(r.Context(), r.PathValue("id"), req)
			categoryReply(w, c, err)
		}
	}))
	mux.Handle("POST /v1/categories/{id}/undo", ownerGuard(categoriesOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		c, err := s.Tasks.UndoCategory(r.Context(), r.PathValue("id"))
		categoryReply(w, c, err)
	}))
	mux.Handle("POST /v1/categories/{id}/boss", ownerGuard(categoriesOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.StartBossRequest
		if decode(w, r, &req) {
			t, err := s.Tasks.StartBoss(r.Context(), r.PathValue("id"), req)
			categoryReply(w, t, err)
		}
	}))
	mux.Handle("POST /v1/categories/{id}/queue", ownerGuard(categoriesOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetQueueRequest
		if decode(w, r, &req) {
			h, err := s.Tasks.SetQueue(r.Context(), r.PathValue("id"), req.On)
			categoryReply(w, h, err)
		}
	}))
	mux.Handle("POST /v1/categories/{id}/chats", ownerGuard(categoriesOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		t, err := s.Tasks.StartBossChat(r.Context(), r.PathValue("id"))
		categoryReply(w, t, err)
	}))
}

func categoryReply(w http.ResponseWriter, v any, err error) {
	var bad *boss.ValidationError
	switch {
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Msg)
	case errors.Is(err, boss.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		reply(w, http.StatusOK, v, err)
	}
}
