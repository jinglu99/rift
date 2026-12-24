package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/update"
)

type fakeUpdates struct {
	st      protocol.UpdateStatus
	started chan bool
	release chan struct{}
	ctx     context.Context
	// installs counts how often it was asked to install, answering err.
	installs int
	err      error
}

func (f *fakeUpdates) Install(ctx context.Context) error {
	f.installs++
	f.ctx = ctx
	return f.err
}

func (f *fakeUpdates) Status() protocol.UpdateStatus {
	return f.st
}

func (f *fakeUpdates) Check(ctx context.Context, download bool) error {
	f.ctx = ctx
	f.started <- download
	<-f.release
	return nil
}

func TestUpdatesAreTheOwners(t *testing.T) {
	f := &fakeUpdates{st: protocol.UpdateStatus{State: protocol.UpdateReady, Latest: "0.1.5", Size: 9, File: "/home/me/.rift/update/riftd-linux-amd64"},
		started: make(chan bool, 1), release: make(chan struct{})}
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
		if rec := call(true, who, http.MethodPost, "/v1/update/install"); rec.Code != http.StatusForbidden || f.installs != 0 {
			t.Errorf("%s installs %d %s", name, rec.Code, rec.Body)
		}
	}
	select {
	case <-f.started:
		t.Error("someone else started a check")
	case <-time.After(50 * time.Millisecond):
	}
}

// The answer to "check now" must not repeat the last check's failure as if it were this one's.
func TestCheckAnswersThatItIsChecking(t *testing.T) {
	for _, c := range []struct{ before, want protocol.UpdateState }{
		{protocol.UpdateFailed, protocol.UpdateChecking}, {protocol.UpdateCurrent, protocol.UpdateChecking},
		{protocol.UpdateDownloading, protocol.UpdateDownloading}, {protocol.UpdateReady, protocol.UpdateReady}, {protocol.UpdateOff, protocol.UpdateOff},
	} {
		f := &fakeUpdates{st: protocol.UpdateStatus{State: c.before}, started: make(chan bool, 1), release: make(chan struct{})}
		close(f.release)
		if c.before == protocol.UpdateFailed {
			f.st.Error = "连不上 GitHub，稍后会再试"
		}
		rec := httptest.NewRecorder()
		auth.Local(Handler(infoOnly, Services{Updates: f})).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/update/check", nil))
		var got protocol.UpdateStatus
		if into(rec, &got) != http.StatusAccepted || got != (protocol.UpdateStatus{State: c.want}) {
			t.Errorf("%s: %d %s", c.before, rec.Code, rec.Body)
		}
	}
}

func TestInstallAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		code int
		says string
	}{
		"in place":                {nil, http.StatusAccepted, `"state":"installing"`},
		"nothing downloaded":      {update.ErrNotReady, http.StatusConflict, "还没有下载好的新版本"},
		"part of the desktop app": {update.ErrNotHere, http.StatusConflict, "这台设备随桌面端更新"},
		"does not work out":       {errors.New("open /home/me/.local/bin/x: permission denied"), http.StatusInternalServerError, "没能替换程序：没有写入权限"},
	} {
		f := &fakeUpdates{err: c.err, st: protocol.UpdateStatus{State: protocol.UpdateInstalling, Latest: "0.1.5"}}
		if c.code == http.StatusInternalServerError {
			f.st = protocol.UpdateStatus{State: protocol.UpdateFailed, Error: "没能替换程序：没有写入权限"}
		}
		h := Handler(infoOnly, Services{Remote: true, Updates: f})
		ctx, cancel := context.WithCancel(auth.WithPrincipal(context.Background(), auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/update/install", nil).WithContext(ctx))
		cancel()
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.says) || strings.Contains(rec.Body.String(), "/home/me") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		// Whoever asked may be gone before it is done.
		if f.installs != 1 || f.ctx.Err() != nil {
			t.Errorf("%s: %d installs, ctx %v", name, f.installs, f.ctx.Err())
		}
	}
}
