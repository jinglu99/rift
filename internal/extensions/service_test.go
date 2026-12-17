package extensions

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func service(t *testing.T, home string) Service {
	t.Helper()
	return Service{Provider: Provider{Lib: Open(filepath.Join(t.TempDir(), "extensions")),
		Settings: OpenSettings(filepath.Join(t.TempDir(), "s.json")), Home: home}}
}

func TestServiceImportByScanID(t *testing.T) {
	ctx := context.Background()
	home := fakeHome(t)
	s := service(t, home)
	if _, err := s.Import(ctx, []string{"claude:skill:/nowhere"}); !errors.Is(err, ErrUnknownFound) {
		t.Fatalf("unknown id: %v", err)
	}
	found, _ := s.Scan(ctx)
	var id string
	for _, f := range found {
		if f.Name == "feishu" {
			id = f.ID
		}
	}
	got, err := s.Import(ctx, []string{id})
	if err != nil || len(got) != 1 || got[0].Name != "feishu" || got[0].Origin != protocol.OriginLink {
		t.Fatalf("import %+v %v", got, err)
	}
}

// peer serves another device's library export the way riftd's remote listener does.
func peer(t *testing.T, lib *Library) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/extensions/"), "/export")
		exp, err := lib.Export(r.Context(), id)
		if errors.Is(err, ErrNotFound) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"技能或 MCP 不存在"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(exp)
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	return &http.Client{Transport: tr}
}

func TestImportFromDevice(t *testing.T) {
	ctx := context.Background()
	other := Open(filepath.Join(t.TempDir(), "extensions"))
	got, err := other.ImportFound(ctx, []protocol.FoundExtension{foundSkill(skillDir(t, t.TempDir(), "gpu-check", "训练前检查"), "gpu-check")})
	if err != nil {
		t.Fatal(err)
	}
	devs := map[string]protocol.Device{
		"d_mine":    {Info: protocol.Info{Name: "工作站"}, Online: true, Mine: true},
		"d_off":     {Info: protocol.Info{Name: "笔记本"}, Mine: true},
		"d_friends": {Info: protocol.Info{Name: "朋友的"}, Online: true},
	}
	remote := Remote{Device: func(id string) (protocol.Device, bool) { d, ok := devs[id]; return d, ok }, Client: peer(t, other)}
	s := service(t, t.TempDir())
	s.Fetch = remote.Fetch

	for _, c := range []struct {
		dev, id string
		want    error
	}{
		{"d_friends", got[0].ID, ErrNoDevice},
		{"d_unknown", got[0].ID, ErrNoDevice},
		{"d_off", got[0].ID, ErrUnreachable},
		{"d_mine", "x_missing", ErrNotFound},
	} {
		if _, err := s.ImportFromDevice(ctx, c.dev, []string{c.id}); !errors.Is(err, c.want) {
			t.Errorf("%s %s: %v, want %v", c.dev, c.id, err, c.want)
		}
	}
	items, err := s.ImportFromDevice(ctx, "d_mine", []string{got[0].ID})
	if err != nil || len(items) != 1 || items[0].Origin != protocol.OriginCopy || items[0].CopiedFrom != "工作站" {
		t.Fatalf("import %+v %v", items, err)
	}
	var taken *NameTakenError
	if _, err := s.ImportFromDevice(ctx, "d_mine", []string{got[0].ID}); !errors.As(err, &taken) {
		t.Fatalf("second import: %v", err)
	}
	if list, _ := s.List(ctx); len(list) != 1 {
		t.Fatalf("library %+v", list)
	}
}

func TestServiceReportsChanges(t *testing.T) {
	ctx := context.Background()
	s := service(t, fakeHome(t))
	n := 0
	s.Changed = func() { n++ }
	found, _ := s.Scan(ctx)
	var id string
	for _, f := range found {
		if f.Name == "feishu" {
			id = f.ID
		}
	}
	items, err := s.Import(ctx, []string{id})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetEnabled(ctx, items[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.PutDeviceSettings(protocol.DeviceSettings{HostExtensions: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, []string{"nope"}); err == nil {
		t.Fatal("imported an unknown id")
	}
	if n != 4 {
		t.Fatalf("changes reported %d, want 4", n)
	}
}
