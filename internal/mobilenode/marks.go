package mobilenode

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"rift/internal/protocol"
)

// marksWait is how long a device may take to say what the user set for projects: what is told of tasks waits for it.
const marksWait = 5 * time.Second

func (n *Node) list() []protocol.Device {
	if o := n.get(); o != nil {
		return o.dir.List()
	}
	return nil
}

func (n *Node) self() string {
	if o := n.get(); o != nil {
		return o.self
	}
	return ""
}

// tellMarks passes on what was said here, or heard from one device, to the others.
func (n *Node) tellMarks() {
	if o := n.get(); o != nil {
		n.marks.Sync(o.ctx)
	}
}

func (n *Node) hearMarks(ctx context.Context, device string) {
	ctx, cancel := context.WithTimeout(ctx, marksWait)
	defer cancel()
	if err := n.marks.Meet(ctx, device); err != nil {
		log.Printf("settings of projects: %s: %v", device, err)
	}
}

// mountMarks serves what the user set for projects. With ?from= the device named, where something changed, is asked first.
func (n *Node) mountMarks(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/project-marks", func(w http.ResponseWriter, r *http.Request) {
		if from := r.URL.Query().Get("from"); from != "" {
			n.hearMarks(r.Context(), from)
		}
		writeJSON(w, http.StatusOK, n.marks.Store.View())
	})
	mux.HandleFunc("PUT /v1/project-marks", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.MuteProjectsRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "请求格式不对"})
			return
		}
		if err := n.marks.Store.Mute(req); err != nil {
			log.Printf("settings of projects: %v", err)
			writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Error: "没能保存"})
			return
		}
		writeJSON(w, http.StatusOK, n.marks.Store.View())
	})
}
