package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"rift/internal/devices"
	"rift/internal/portmap"
	"rift/internal/protocol"
)

const (
	portsOwnerOnly = "只有设备主人能决定这台设备上的网页开放给谁"
	portsNotYours  = "设备主人没有把这个网页开放给你"
	remotePortsOff = "这台设备不允许从其他设备打开本机网页"
)

// mountPorts connects other devices to loopback services here (decision 0167): the owner's to any, those of someone the
// device is shared with to the ports opened to them (decision 0169). It is not in the forwarding list, so only port
// mappings and previews reach it.
func (s Services) mountPorts(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/ports/{port}/connect", func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.caller(r)
		if !ok || p.Delegated {
			writeError(w, http.StatusForbidden, portsNotYours)
			return
		}
		if s.DeviceSettings != nil && !s.DeviceSettings.RemotePorts() {
			writeError(w, http.StatusForbidden, remotePortsOff)
			return
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			writeError(w, http.StatusUpgradeRequired, "要用 WebSocket 连接")
			return
		}
		port, err := strconv.Atoi(r.PathValue("port"))
		if err != nil {
			writeError(w, http.StatusBadRequest, portmap.ErrPort.Error())
			return
		}
		from := portmap.From{Device: p.Device}
		if !p.Owner {
			from.User = p.UserID
			if s.PortGrants != nil {
				from.Until = s.PortGrants.Until(p.UserID, port)
			}
			if from.Until.IsZero() {
				writeError(w, http.StatusForbidden, portsNotYours)
				return
			}
		}
		st, err := s.Ports.Dial(r.Context(), from, port)
		if err != nil {
			writeError(w, portmap.Status(err), err.Error())
			return
		}
		st.Serve(w, r)
	})
}

// mountPortGrants lets the owner open ports to people the device is shared with, who see their own (decision 0169).
func (s Services) mountPortGrants(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/port-grants", func(w http.ResponseWriter, r *http.Request) {
		p, _ := s.caller(r)
		if p.Delegated {
			writeError(w, http.StatusForbidden, portsOwnerOnly)
			return
		}
		writeJSON(w, http.StatusOK, s.portGrants(p.Owner, p.UserID))
	})
	mux.Handle("PUT /v1/port-grants", ownerGuard(portsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.PutPortGrantRequest
		if !decode(w, r, &req) {
			return
		}
		name, ok := s.SharedWith()[req.UserID]
		if !ok {
			writeError(w, http.StatusBadRequest, "这台设备没有分享给这个人")
			return
		}
		err := s.PortGrants.Put(req.UserID, name, req.Port)
		if errors.Is(err, portmap.ErrPort) || errors.Is(err, portmap.ErrTooManyGrants) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		reply(w, http.StatusOK, s.portGrants(true, ""), err)
	}))
	mux.Handle("DELETE /v1/port-grants/{port}/{user}", ownerGuard(portsOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		port, _ := strconv.Atoi(r.PathValue("port"))
		user := r.PathValue("user")
		err := s.PortGrants.Keep(func(g protocol.PortGrant) bool { return g.Port != port || g.UserID != user })
		if s.Ports != nil {
			s.Ports.CloseUnless(func(u string, p int) bool { return u != user || p != port })
		}
		reply(w, http.StatusOK, s.portGrants(true, ""), err)
	}))
}

func (s Services) portGrants(owner bool, userID string) protocol.PortGrants {
	if !owner {
		return protocol.PortGrants{Grants: s.PortGrants.List(userID)}
	}
	out := protocol.PortGrants{Grants: s.PortGrants.List(""), People: []protocol.PortPerson{}}
	for id, name := range s.SharedWith() {
		out.People = append(out.People, protocol.PortPerson{UserID: id, Name: name})
	}
	slices.SortFunc(out.People, func(a, b protocol.PortPerson) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.UserID, b.UserID))
	})
	return out
}

// PortReach is how a logged-in device reaches the others; Dial is nil while logged out.
type PortReach struct {
	Devices *devices.Directory
	Dial    portmap.Dial
}

// MountPortMaps serves the ports opened here for other devices' pages; riftd and the phone node mount it only where the
// person at this device calls, never for other devices.
func MountPortMaps(mux *http.ServeMux, m *portmap.Mapper, reach func() PortReach) {
	mux.HandleFunc("GET /v1/port-maps", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, m.List())
	})
	mux.HandleFunc("DELETE /v1/port-maps/{id}", func(w http.ResponseWriter, r *http.Request) {
		m.Close(r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/port-maps", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.OpenPortRequest
		if !decode(w, r, &req) {
			return
		}
		to := reach()
		if to.Dial == nil || to.Devices == nil {
			writeError(w, http.StatusConflict, "还没有登录")
			return
		}
		dev, ok := to.Devices.Get(req.DeviceID)
		switch {
		case !ok:
			writeError(w, http.StatusNotFound, "没有这台设备")
			return
		case !dev.Online:
			writeError(w, http.StatusBadGateway, "这台设备现在离线")
			return
		case dev.Error != "":
			writeError(w, http.StatusBadGateway, dev.Error)
			return
		}
		pm, err := m.Open(r.Context(), to.Dial, req.DeviceID, req.Port)
		switch {
		case errors.Is(err, portmap.ErrPort):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, portmap.ErrTooMany):
			writeError(w, http.StatusTooManyRequests, err.Error())
		case err != nil:
			writeError(w, http.StatusBadGateway, err.Error())
		default:
			writeJSON(w, http.StatusOK, pm)
		}
	})
}
