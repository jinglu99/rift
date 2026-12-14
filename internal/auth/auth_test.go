package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoteDeniesByDefault(t *testing.T) {
	reached := false
	h := Remote(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/info"},
		{http.MethodGet, "/v1/devices"},
		{http.MethodPost, "/v1/sessions"},
		{http.MethodGet, "/v1/tasks"},
		{http.MethodPost, "/v1/tasks"},
		{http.MethodGet, "/v1/tasks/t_1/events"},
		{http.MethodPost, "/v1/tasks/t_1/messages"},
		{http.MethodPost, "/v1/tasks/t_1/permissions/perm_1"},
		{http.MethodPost, "/v1/tasks/t_1/interrupt"},
		{http.MethodPut, "/v1/tasks/t_1/permission_mode"},
		{http.MethodGet, "/v1/events"},
		{http.MethodGet, "/v1/workdirs"},
		{http.MethodPost, "/v1/workdirs"},
		{http.MethodDelete, "/v1/workdirs"},
		{http.MethodGet, "/v1/not-yet-written"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			if reached {
				t.Fatal("remote request reached the inner handler")
			}
		})
	}
}

func TestLocalIsOwner(t *testing.T) {
	var got Principal
	var ok bool
	h := Local("alice", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, ok = From(r.Context()) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/info", nil))
	if !ok || got != (Principal{UserID: "alice", Local: true}) {
		t.Fatalf("principal = %+v, %v", got, ok)
	}
}

func TestFromWithoutPrincipal(t *testing.T) {
	if _, ok := From(httptest.NewRequest(http.MethodGet, "/", nil).Context()); ok {
		t.Fatal("request without auth middleware must have no principal")
	}
}
