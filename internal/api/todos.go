package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"rift/internal/protocol"
)

const todosOwnerOnly = "只有设备主人能看任务板"

// mountTodos serves the board: what is to be done, being done and done (decision 0206).
func (s Services) mountTodos(mux *http.ServeMux) {
	mux.Handle("GET /v1/todos", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("dropped") != "" {
			list, err := s.Tasks.Dropped(r.Context())
			reply(w, http.StatusOK, protocol.TodoList{Todos: list}, err)
			return
		}
		limit, _ := strconv.Atoi(q.Get("done"))
		// A client from before takes what was dropped for done, so only those that ask for it get it.
		list, err := s.Tasks.Board(r.Context(), q.Get("q"), limit, q.Get("ended") != "")
		reply(w, http.StatusOK, list, err)
	}))
	mux.Handle("POST /v1/todos", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.TodoChange
		if decode(w, r, &req) {
			t, err := s.Tasks.AddTodo(r.Context(), req)
			reply(w, http.StatusCreated, t, err)
		}
	}))
	mux.Handle("PATCH /v1/todos/{id}", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.TodoChange
		if decode(w, r, &req) {
			t, err := s.Tasks.ChangeTodo(r.Context(), r.PathValue("id"), req)
			reply(w, http.StatusOK, t, err)
		}
	}))
	mux.Handle("DELETE /v1/todos/{id}", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, struct{}{}, s.Tasks.DeleteTodo(r.Context(), r.PathValue("id")))
	}))
	mux.Handle("POST /v1/todos/{id}/back", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.TodoText
		if decode(w, r, &req) {
			t, err := s.Tasks.TodoBack(r.Context(), r.PathValue("id"), req.Text)
			reply(w, http.StatusOK, t, err)
		}
	}))
	mux.Handle("POST /v1/todos/{id}/start", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.TodoStart
		// One from before sends no body.
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "请求格式不对")
			return
		}
		t, err := s.Tasks.StartTodo(r.Context(), r.PathValue("id"), req.Version)
		reply(w, http.StatusOK, t, err)
	}))
	mux.Handle("POST /v1/todos/{id}/queue", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.MoveTodoRequest
		if decode(w, r, &req) {
			t, err := s.Tasks.MoveTodo(r.Context(), r.PathValue("id"), req)
			reply(w, http.StatusOK, t, err)
		}
	}))
	mux.Handle("POST /v1/todos/{id}/hand", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.TodoHand
		if decode(w, r, &req) {
			t, err := s.Tasks.HandTodo(r.Context(), r.PathValue("id"), req)
			reply(w, http.StatusOK, t, err)
		}
	}))
	mux.Handle("GET /v1/todos/{id}/talk", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.TodoTalk(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, list, err)
	}))
	mux.Handle("POST /v1/todos/{id}/talk", ownerGuard(todosOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.TodoText
		if decode(w, r, &req) {
			t, err := s.Tasks.AskTodo(r.Context(), r.PathValue("id"), req.Text)
			reply(w, http.StatusOK, t, err)
		}
	}))
}
