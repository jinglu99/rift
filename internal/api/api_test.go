package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"rift/internal/protocol"
)

func TestInfoReturnsDeviceInfo(t *testing.T) {
	h := Handler(func(*http.Request) protocol.Info {
		return protocol.Info{Name: "gpu-box", Protocol: protocol.Version}
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/info", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got protocol.Info
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "gpu-box" || got.Protocol != protocol.Version {
		t.Fatalf("got %+v", got)
	}
}

func TestInfoRejectsOtherMethods(t *testing.T) {
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/info", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}
