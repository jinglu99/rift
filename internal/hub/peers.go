// Package hub is how tasks reach the account's other devices, and what this device has that they may need (decision 0208).
package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"

	"rift/internal/protocol"
	"rift/internal/tasks"
)

// MaxBody bounds what is read of one call or answer.
const MaxBody = 4 << 20

// Peers reaches the account's other computers and servers over mutual TLS 1.3.
type Peers struct {
	Self    func() string
	Devices func() []protocol.Device
	// Listed is whether Devices was filled since this device logged in or riftd started.
	Listed func() bool
	// Dial reaches them; nil while not connected.
	Dial func() http.RoundTripper
}

// List are the account's other computers and servers.
func (p *Peers) List() []protocol.Device {
	self := p.Self()
	var out []protocol.Device
	if self == "" {
		return out
	}
	for _, d := range p.Devices() {
		if d.Mine && d.Info.DeviceID != "" && d.Info.DeviceID != self && (d.Kind == protocol.KindComputer || d.Kind == protocol.KindServer) {
			out = append(out, d)
		}
	}
	return out
}

// Unlisted is whether this device has an account whose devices it has not heard of yet.
func (p *Peers) Unlisted() bool { return p.Self() != "" && !p.Listed() }

func (p *Peers) Call(ctx context.Context, device string, c protocol.HubCall) (ans protocol.HubAnswer, err error) {
	return ans, p.post(ctx, device, "/v1/hub/calls", c, &ans)
}

func (p *Peers) Report(ctx context.Context, device string, r protocol.HubReport) error {
	return p.post(ctx, device, "/v1/hub/reports", r, &struct{}{})
}

// Image asks for what the task has itself: two conversations that only heard of an image from each other must not go on
// asking one another. A Rift from before does not know the question and does so anyway.
func (p *Peers) Image(ctx context.Context, device, task, id string) (string, []byte, error) {
	rt := p.Dial()
	if rt == nil {
		return "", nil, errors.New("not connected")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://%s:%d/v1/tasks/%s/attachments/%s?own=1", device, protocol.Port, url.PathEscape(task), url.PathEscape(id)), nil)
	if err != nil {
		return "", nil, err
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return "", nil, fmt.Errorf("no answer: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return "", nil, tasks.ErrImageGone
	default:
		return "", nil, fmt.Errorf("answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, tasks.MaxImageBytes+1))
	if err != nil {
		return "", nil, fmt.Errorf("read the image: %w", err)
	}
	_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	return params["filename"], data, nil
}

func (p *Peers) post(ctx context.Context, device, path string, in, out any) error {
	rt := p.Dial()
	if rt == nil {
		return errors.New("not connected")
	}
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("https://%s:%d%s", device, protocol.Port, path), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("no answer: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	if err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		var e protocol.ErrorResponse
		if resp.StatusCode/100 == 4 && json.Unmarshal(data, &e) == nil && e.Error != "" {
			return &tasks.UserError{Msg: e.Error}
		}
		return fmt.Errorf("answered %d", resp.StatusCode)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}
	return nil
}
