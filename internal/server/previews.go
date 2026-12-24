package server

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"rift/internal/portmap"
	"rift/internal/protocol"
	"rift/internal/server/preview"
)

var (
	errPreviewOff    = &Error{http.StatusNotFound, "服务端没有开启网页预览"}
	errPreviewDevice = &Error{http.StatusNotFound, "没有这台设备"}
)

// CreatePreview makes a page served on a device reachable under this server's own address (decision 0168). The device
// decides whether this user may have the port, on this first connection and on every later one.
func (s *Server) CreatePreview(ctx context.Context, cred string, req protocol.CreatePreviewRequest) (protocol.Preview, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.Preview{}, err
	}
	if s.previews == nil || s.relay == nil {
		return protocol.Preview{}, errPreviewOff
	}
	if !strings.HasPrefix(req.Path, "/") {
		return protocol.Preview{}, &Error{http.StatusBadRequest, "网址不对"}
	}
	if err := s.mayUse(ctx, c, req.DeviceID); err != nil {
		return protocol.Preview{}, err
	}
	dial := func(ctx context.Context) (net.Conn, error) {
		// Asked for each time: an idle user's way to the devices is taken down and built anew.
		u := s.gateway.user(c)
		u.waitReady(ctx)
		dev, ok := u.dir.Get(req.DeviceID)
		switch {
		case !ok:
			return nil, &preview.UserError{Msg: errPreviewDevice.Msg}
		case !dev.Online:
			return nil, &preview.UserError{Msg: "这台设备现在离线"}
		case dev.Error != "":
			return nil, &preview.UserError{Msg: dev.Error}
		}
		ws, err := portmap.DialVia(u.rt)(ctx, req.DeviceID, req.Port)
		if err != nil {
			return nil, &preview.UserError{Msg: err.Error()}
		}
		return portmap.NetConn(ws), nil
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	conn, err := dial(pctx)
	if err != nil {
		return protocol.Preview{}, &Error{http.StatusBadGateway, err.Error()}
	}
	_ = conn.Close()

	login := c.deviceID
	still := func(ctx context.Context) error {
		_, err := s.authenticate(ctx, cred)
		return err
	}
	if c.webSession != "" {
		login = c.webSession
		still = func(ctx context.Context) error { return s.webSessionLives(ctx, c.webSession) }
	}
	at, expires := s.previews.Open(preview.Owner{UserID: c.userID, Login: login, Valid: func(ctx context.Context) error {
		if err := still(ctx); err != nil {
			return err
		}
		return s.mayUse(ctx, c, req.DeviceID)
	}}, req.DeviceID, req.Port, dial)
	return protocol.Preview{Path: at + req.Path, ExpiresAt: expires.UTC().Format(time.RFC3339)}, nil
}

// mayUse fails unless the device is c's user's own or shared with them.
func (s *Server) mayUse(ctx context.Context, c caller, deviceID string) error {
	list, err := s.accessibleDevices(ctx, c)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(d protocol.AccessibleDevice) bool { return d.DeviceID == deviceID }) {
		return errPreviewDevice
	}
	return nil
}
