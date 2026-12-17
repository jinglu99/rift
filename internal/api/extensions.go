package api

import (
	"context"
	"errors"
	"net/http"

	"rift/internal/auth"
	"rift/internal/extensions"
	"rift/internal/protocol"
)

// Extensions is this device's library of skills and MCP servers and its device settings.
type Extensions interface {
	List(ctx context.Context) ([]protocol.Extension, error)
	Scan(ctx context.Context) ([]protocol.FoundExtension, error)
	Import(ctx context.Context, ids []string) ([]protocol.Extension, error)
	ImportFromDevice(ctx context.Context, deviceID string, ids []string) ([]protocol.Extension, error)
	SetEnabled(ctx context.Context, id string, on bool) (protocol.Extension, error)
	Remove(ctx context.Context, id string) error
	Export(ctx context.Context, id string) (protocol.ExtensionExport, error)
	DeviceSettings() (protocol.DeviceSettings, error)
	PutDeviceSettings(d protocol.DeviceSettings) error
}

const extensionsOwnerOnly = "只有设备主人能管理技能和 MCP"

// extOwner lets through the owner, but not a device acting for someone under a delegation.
func extOwner(h http.HandlerFunc) http.Handler {
	return ownerGuard(extensionsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		if p, _ := auth.From(r.Context()); p.Delegated {
			writeError(w, http.StatusForbidden, extensionsOwnerOnly)
			return
		}
		h(w, r)
	})
}

func (s Services) mountExtensions(mux *http.ServeMux) {
	x := s.Extensions
	mux.Handle("GET /v1/extensions", extOwner(func(w http.ResponseWriter, r *http.Request) {
		items, err := x.List(r.Context())
		extReply(w, protocol.ExtensionsResponse{Items: items}, err)
	}))
	mux.Handle("GET /v1/extensions/scan", extOwner(func(w http.ResponseWriter, r *http.Request) {
		found, err := x.Scan(r.Context())
		extReply(w, protocol.ScanExtensionsResponse{Found: found}, err)
	}))
	mux.Handle("POST /v1/extensions/import", extOwner(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ImportExtensionsRequest
		if decode(w, r, &req) {
			items, err := x.Import(r.Context(), req.IDs)
			extReply(w, protocol.ExtensionsResponse{Items: items}, err)
		}
	}))
	mux.Handle("POST /v1/extensions/import-from-device", extOwner(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ImportFromDeviceRequest
		if decode(w, r, &req) {
			items, err := x.ImportFromDevice(r.Context(), req.DeviceID, req.IDs)
			extReply(w, protocol.ExtensionsResponse{Items: items}, err)
		}
	}))
	mux.Handle("PATCH /v1/extensions/{id}", extOwner(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetExtensionRequest
		if !decode(w, r, &req) {
			return
		}
		if req.Enabled == nil {
			writeError(w, http.StatusBadRequest, "只能打开或关闭")
			return
		}
		e, err := x.SetEnabled(r.Context(), r.PathValue("id"), *req.Enabled)
		extReply(w, e, err)
	}))
	mux.Handle("DELETE /v1/extensions/{id}", extOwner(func(w http.ResponseWriter, r *http.Request) {
		extReply(w, struct{}{}, x.Remove(r.Context(), r.PathValue("id")))
	}))
	mux.Handle("GET /v1/device-settings", extOwner(func(w http.ResponseWriter, r *http.Request) {
		d, err := x.DeviceSettings()
		extReply(w, d, err)
	}))
	mux.Handle("PUT /v1/device-settings", extOwner(func(w http.ResponseWriter, r *http.Request) {
		var d protocol.DeviceSettings
		if decode(w, r, &d) {
			extReply(w, d, x.PutDeviceSettings(d))
		}
	}))
	if s.Remote {
		// A copy carries MCP secrets, so only the account's own devices get it: not the web gateway, not the local socket.
		mux.HandleFunc("GET /v1/extensions/{id}/export", func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.From(r.Context())
			if !ok || !p.Owner || p.Local || p.Delegated || p.Device == "" || p.Device == protocol.WebGatewayDeviceID {
				writeError(w, http.StatusForbidden, "只有自己的其他设备能复制这台设备的技能和 MCP")
				return
			}
			exp, err := x.Export(r.Context(), r.PathValue("id"))
			extReply(w, exp, err)
		})
	}
}

func extReply(w http.ResponseWriter, v any, err error) {
	var taken *extensions.NameTakenError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.As(err, &taken):
		writeError(w, http.StatusConflict, taken.Error())
	case errors.Is(err, extensions.ErrNotFound), errors.Is(err, extensions.ErrNoDevice):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, extensions.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, extensions.ErrUnreachable):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}
