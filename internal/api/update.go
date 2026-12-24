package api

import (
	"context"
	"log"
	"net/http"

	"rift/internal/protocol"
)

const updateOwnerOnly = "只有设备主人能更新这台设备"

// Updates is what riftd knows of newer releases.
type Updates interface {
	Status() protocol.UpdateStatus
	Check(ctx context.Context, download bool) error
}

func (s Services) mountUpdate(mux *http.ServeMux) {
	status := func() protocol.UpdateStatus {
		st := s.Updates.Status()
		if s.Remote {
			st.File = ""
		}
		return st
	}
	mux.Handle("GET /v1/update", ownerGuard(updateOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, status(), nil)
	}))
	mux.Handle("POST /v1/update/check", ownerGuard(updateOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		// A download takes minutes; it goes on after this request, and its outcome is read from the status.
		ctx := context.WithoutCancel(r.Context())
		go func() {
			if err := s.Updates.Check(ctx, true); err != nil {
				log.Printf("检查更新：%v", err)
			}
		}()
		st := status()
		// The check may not have got to saying so yet, and the last one's outcome is not this one's.
		switch st.State {
		case protocol.UpdateCurrent, protocol.UpdateAvailable, protocol.UpdateFailed:
			st = protocol.UpdateStatus{State: protocol.UpdateChecking}
		}
		reply(w, http.StatusAccepted, st, nil)
	}))
}
