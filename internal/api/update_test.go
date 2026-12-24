package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"rift/internal/auth"
	"rift/internal/protocol"
)

type fakeUpdates struct {
	started chan bool
	release chan struct{}
	ctx     context.Context
}

func (f *fakeUpdates) Status() protocol.UpdateStatus {
	return protocol.UpdateStatus{State: protocol.UpdateReady, Latest: "0.1.5", Size: 9, File: "/home/me/.rift/update/riftd-linux-amd64"}
}

func (f *fakeUpdates) Check(ctx context.Context, download bool) error {
	f.ctx = ctx
	f.started <- download
	<-f.release
	return nil
}

func TestUpdatesAreTheOwners(t *testing.T) {
	f := &fakeUpdates{started: make(chan bool, 1), release: make(chan struct{})}
	defer close(f.release)
	call := func(remote bool, who *auth.Principal, method, path string) *httptest.ResponseRecorder {
		h := Handler(infoOnly, Services{Remote: remote, Updates: f})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		req := httptest.NewRequest(method, path, nil).WithContext(ctx)
		if who != nil {
			req = req.WithContext(auth.WithPrincipal(req.Context(), *who))
		} else {
			h = auth.Local(h)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for name, c := range map[string]struct {
		remote bool
		who    *auth.Principal
		file   string
	}{
		"on the device":  {false, nil, f.Status().File},
		"another device": {true, &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}, ""},
		"the web":        {true, &auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}, ""},
	} {
		var got protocol.UpdateStatus
		if rec := call(c.remote, c.who, http.MethodGet, "/v1/update"); into(rec, &got) != http.StatusOK || got.State != protocol.UpdateReady || got.Latest != "0.1.5" || got.File != c.file {
			t.Errorf("%s reads %d %s", name, rec.Code, rec.Body)
		}
		// The check is still running when the answer is there, and goes on after the request is over.
		got = protocol.UpdateStatus{}
		if rec := call(c.remote, c.who, http.MethodPost, "/v1/update/check"); into(rec, &got) != http.StatusAccepted || got.Latest != "0.1.5" || got.File != c.file {
			t.Errorf("%s checks %d %s", name, rec.Code, rec.Body)
		}
		select {
		case download := <-f.started:
			if !download || f.ctx.Err() != nil {
				t.Errorf("%s: download = %v, ctx %v", name, download, f.ctx.Err())
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: nothing was checked", name)
		}
	}
	for name, who := range map[string]*auth.Principal{
		"shared user":      {UserID: "u_amy", Device: "nAmy"},
		"delegated device": {UserID: "u_me", Owner: true, Device: "nA", Delegated: true},
	} {
		if rec := call(true, who, http.MethodGet, "/v1/update"); rec.Code != http.StatusForbidden {
			t.Errorf("%s reads %d %s", name, rec.Code, rec.Body)
		}
		if rec := call(true, who, http.MethodPost, "/v1/update/check"); rec.Code != http.StatusForbidden {
			t.Errorf("%s checks %d %s", name, rec.Code, rec.Body)
		}
	}
	select {
	case <-f.started:
		t.Error("someone else started a check")
	case <-time.After(50 * time.Millisecond):
	}
}
