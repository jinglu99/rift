package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"rift/internal/protocol"
)

var (
	// ErrUnknownFound is an import of something the latest scan did not find.
	ErrUnknownFound = errors.New("没找到要导入的技能或 MCP，请重新扫描")
	// ErrNoDevice is a device that is not one of the account's own, or not known here.
	ErrNoDevice = errors.New("只能从自己的其他设备导入")
	// ErrUnreachable wraps a failure to reach the other device.
	ErrUnreachable = errors.New("连不上这台设备")
)

// maxExportBody bounds an export read from another device: maxBytes of files, base64-encoded, plus JSON.
const maxExportBody = maxBytes*4/3 + 1<<20

// Service is the library as the API offers it: this device's library, switch and home, and its other devices' exports.
type Service struct {
	Provider
	// Fetch reads entry id's export from the account's own device deviceID and names that device; nil disables it.
	Fetch func(ctx context.Context, deviceID, id string) (protocol.ExtensionExport, string, error)
	// Changed runs after the library or the switch changed; nil means nobody listens.
	Changed func()
}

func (s Service) changed(err error) {
	if err == nil && s.Changed != nil {
		s.Changed()
	}
}

func (s Service) List(ctx context.Context) ([]protocol.Extension, error) { return s.Lib.List(ctx) }

func (s Service) Scan(ctx context.Context) ([]protocol.FoundExtension, error) {
	return s.Lib.Scan(ctx, s.Home)
}

// Import links what a fresh scan found under ids; all of them or none.
func (s Service) Import(ctx context.Context, ids []string) ([]protocol.Extension, error) {
	found, err := s.Lib.Scan(ctx, s.Home)
	if err != nil {
		return nil, err
	}
	byID := map[string]protocol.FoundExtension{}
	for _, f := range found {
		byID[f.ID] = f
	}
	var pick []protocol.FoundExtension
	for _, id := range ids {
		f, ok := byID[id]
		if !ok {
			return nil, ErrUnknownFound
		}
		pick = append(pick, f)
	}
	items, err := s.Lib.ImportFound(ctx, pick)
	s.changed(err)
	return items, err
}

// ImportFromDevice copies entries ids from another of the account's devices; every export is read before anything is written.
func (s Service) ImportFromDevice(ctx context.Context, deviceID string, ids []string) ([]protocol.Extension, error) {
	if s.Fetch == nil {
		return nil, ErrNoDevice
	}
	exps := make([]protocol.ExtensionExport, 0, len(ids))
	var from string
	for _, id := range ids {
		exp, name, err := s.Fetch(ctx, deviceID, id)
		if err != nil {
			return nil, err
		}
		exps, from = append(exps, exp), name
	}
	have, err := s.Lib.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, exp := range exps {
		for _, e := range have {
			if e.Kind == exp.Kind && e.Name == exp.Name {
				return nil, &NameTakenError{Kind: exp.Kind, Name: exp.Name}
			}
		}
	}
	var out []protocol.Extension
	defer func() {
		if len(out) > 0 {
			s.changed(nil)
		}
	}()
	for _, exp := range exps {
		e, err := s.Lib.ImportCopy(ctx, from, exp)
		if err != nil {
			return out, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (s Service) SetEnabled(ctx context.Context, id string, on bool) (protocol.Extension, error) {
	e, err := s.Lib.SetEnabled(ctx, id, on)
	s.changed(err)
	return e, err
}

func (s Service) Remove(ctx context.Context, id string) error {
	err := s.Lib.Remove(ctx, id)
	s.changed(err)
	return err
}

func (s Service) Export(ctx context.Context, id string) (protocol.ExtensionExport, error) {
	return s.Lib.Export(ctx, id)
}

func (s Service) DeviceSettings() (protocol.DeviceSettings, error) { return s.Settings.Get() }

func (s Service) PutDeviceSettings(d protocol.DeviceSettings) error {
	err := s.Settings.Put(d)
	s.changed(err)
	return err
}

// Remote fetches exports from the account's other devices over Client (mutual TLS 1.3 to https://<device id>:<port>).
type Remote struct {
	Device func(id string) (protocol.Device, bool)
	Client *http.Client
}

func (r Remote) Fetch(ctx context.Context, deviceID, id string) (protocol.ExtensionExport, string, error) {
	var exp protocol.ExtensionExport
	dev, ok := r.Device(deviceID)
	switch {
	case !ok || !dev.Mine || dev.Local:
		return exp, "", ErrNoDevice
	case !dev.Online:
		return exp, "", fmt.Errorf("%w：设备现在离线", ErrUnreachable)
	}
	u := fmt.Sprintf("https://%s:%d/v1/extensions/%s/export", deviceID, protocol.Port, url.PathEscape(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return exp, "", err
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return exp, "", fmt.Errorf("%w：%v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxExportBody+1))
	if err != nil {
		return exp, "", fmt.Errorf("%w：%v", ErrUnreachable, err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return exp, "", ErrNotFound
	case resp.StatusCode == http.StatusRequestEntityTooLarge || len(body) > maxExportBody:
		return exp, "", ErrTooLarge
	case resp.StatusCode != http.StatusOK:
		var e protocol.ErrorResponse
		_ = json.Unmarshal(body, &e)
		return exp, "", fmt.Errorf("%w：%s", ErrUnreachable, e.Error)
	}
	if err := json.Unmarshal(body, &exp); err != nil {
		return exp, "", fmt.Errorf("%w：返回的内容读不懂", ErrUnreachable)
	}
	return exp, dev.Info.Name, nil
}
