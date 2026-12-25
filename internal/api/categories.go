package api

import (
	"errors"
	"net/http"

	"rift/internal/boss"
	"rift/internal/protocol"
)

const categoriesOwnerOnly = "只有设备主人能查看和设置分类与总管"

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
			t, err := s.Tasks.StartBoss(r.Context(), r.PathValue("id"), req.Fresh)
			categoryReply(w, t, err)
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
