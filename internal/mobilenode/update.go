package mobilenode

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path/filepath"

	"rift/internal/protocol"
	"rift/internal/update"
)

// updates follows the releases of the app this node is part of. The app installs what it downloads: only the system can.
type updates struct {
	opt     update.Options
	checker *update.Checker
	status  func() protocol.UpdateStatus
}

func newUpdates(opt update.Options, dataDir string) *updates {
	opt.Dir, opt.Asset = filepath.Join(dataDir, "update"), update.PhoneAsset
	c := update.New(opt)
	// Installing the app ends nothing on other devices, so there is never anything to wait for.
	i := update.NewInstaller(update.InstallOptions{Checker: c, Busy: func() (protocol.UpdateBusy, error) { return protocol.UpdateBusy{}, nil }})
	return &updates{opt: opt, checker: c, status: func() protocol.UpdateStatus {
		st := i.Status()
		// The screens have no use for it: the native side asks for the package itself.
		st.File = ""
		return st
	}}
}

// UpdatePackage is the downloaded app, checked once more right before it is handed to the system.
func (n *Node) UpdatePackage() (string, error) { return n.updates.checker.Verified() }

func (u *updates) mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/update", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, u.status())
	})
	mux.HandleFunc("POST /v1/update/check", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			// Download is the user's word that it may cost data.
			Download bool `json:"download"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil && err != io.EOF {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "请求格式不对"})
			return
		}
		st := u.status()
		switch st.State {
		case protocol.UpdateCurrent, protocol.UpdateAvailable, protocol.UpdateFailed:
			st = protocol.UpdateStatus{State: protocol.UpdateChecking, Version: st.Version}
		}
		download := req.Download || u.opt.AutoDownload == nil || u.opt.AutoDownload()
		ctx := context.WithoutCancel(r.Context())
		go func() {
			if err := u.checker.Check(ctx, download); err != nil {
				log.Printf("检查更新：%v", err)
			}
		}()
		writeJSON(w, http.StatusAccepted, st)
	})
}
