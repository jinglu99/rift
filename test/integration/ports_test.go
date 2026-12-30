package integration

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/protocol"
)

// Two real riftds behind the relay: a page served on one opens on the other until the owner turns that off (decision 0167).
func TestOpenAnotherDevicesPageOverRelay(t *testing.T) {
	base := startRelayOnlyServer(t)
	b := buildRiftd(t, "rifttest")
	a := prepareRiftd(t, b, []string{"--name", "desk", "--trust-refresh=200ms"})
	a.start()
	login(t, a, base)
	box := prepareRiftd(t, b, []string{"--name", "box", "--trust-refresh=200ms"})
	box.start()
	login(t, box, base)
	var info protocol.Info
	box.do("GET", "/v1/info", nil, &info)
	eventually(t, "desk sees box", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, info.DeviceID)
		return ok && d.Online
	})

	hold := make(chan struct{})
	defer close(hold)
	entered := make(chan struct{}, 1)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hello from box")
		if r.URL.Path == "/hold" {
			w.(http.Flusher).Flush()
			entered <- struct{}{}
			select {
			case <-hold:
			case <-r.Context().Done():
			}
		}
	}))
	defer page.Close()
	port := page.Listener.Addr().(*net.TCPAddr).Port

	open := protocol.OpenPortRequest{DeviceID: info.DeviceID, Port: port, TaskID: "t1"}
	var pm protocol.PortMap
	if code := a.do("POST", "/v1/port-maps", open, &pm); code != 200 {
		t.Fatalf("open = %d", code)
	}
	// Both devices are this machine, so the port is taken and another is used.
	if pm.Port != port || pm.LocalPort == port {
		t.Fatalf("map = %+v", pm)
	}
	hc := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(path string) (string, error) {
		resp, err := hc.Get(fmt.Sprintf("http://localhost:%d%s", pm.LocalPort, path))
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return string(body), err
	}
	if got, err := get("/"); err != nil || got != "hello from box" {
		t.Fatalf("page = %q %v", got, err)
	}

	// The mapped port on desk is Rift's own: asking for it from box must not send the caller round in a circle.
	var deskInfo protocol.Info
	a.do("GET", "/v1/info", nil, &deskInfo)
	eventually(t, "box sees desk", func() bool {
		var list []protocol.Device
		box.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, deskInfo.DeviceID)
		return ok && d.Online
	})
	if code, msg := box.doRaw("POST", "/v1/port-maps", protocol.OpenPortRequest{DeviceID: deskInfo.DeviceID, Port: pm.LocalPort}, nil); code != 502 {
		t.Fatalf("mapping a mapped port = %d %s", code, msg)
	}

	// listed is the one port in desk's list, as the panel beside the settings shows it.
	listed := func() protocol.PortMap {
		t.Helper()
		var list []protocol.PortMap
		if code := a.do("GET", "/v1/port-maps", nil, &list); code != 200 || len(list) != 1 {
			t.Fatalf("list = %d %+v", code, list)
		}
		return list[0]
	}
	eventually(t, "nobody is connected", func() bool { m := listed(); return m.Connected == 0 && m.ClosesAt != "" })
	held := make(chan error, 1)
	go func() { _, err := get("/hold"); held <- err }()
	<-entered
	if m := listed(); m.ID != pm.ID || m.TaskID != "t1" || m.Connected != 1 || m.ClosesAt != "" {
		t.Fatalf("while the page is open = %+v", m)
	}
	off := false
	if code := a.do("PUT", "/v1/devices/"+info.DeviceID+"/v1/device-settings", protocol.DeviceSettings{RemotePorts: &off}, nil); code != 200 {
		t.Fatalf("turn off = %d", code)
	}
	select {
	case err := <-held:
		if err == nil {
			t.Fatal("the open page ended as if it were whole")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the open page went on after it was turned off")
	}
	if got, err := get("/"); err == nil {
		t.Fatalf("page after it was turned off = %q", got)
	}
	if code := a.do("POST", "/v1/port-maps", open, nil); code != 502 {
		t.Fatalf("open after it was turned off = %d", code)
	}
	if m := listed(); m.Error != "这台设备不允许从其他设备打开本机网页" {
		t.Fatalf("the list says %q", m.Error)
	}
	on := true
	if code := a.do("PUT", "/v1/devices/"+info.DeviceID+"/v1/device-settings", protocol.DeviceSettings{RemotePorts: &on}, nil); code != 200 {
		t.Fatalf("turn on again = %d", code)
	}
	if got, err := get("/"); err != nil || got != "hello from box" || listed().Error != "" {
		t.Fatalf("page after it was turned on again = %q %v, the list says %q", got, err, listed().Error)
	}
	if code := a.do("DELETE", "/v1/port-maps/"+pm.ID, nil, nil); code != 204 {
		t.Fatalf("close = %d", code)
	}
	if got, err := get("/"); err == nil {
		t.Fatalf("page after its port was closed = %q", got)
	}
	if code := a.do("POST", "/v1/port-maps", open, &pm); code != 200 {
		t.Fatalf("open again = %d", code)
	}

	// One asked for by its number need not be a page: whatever speaks TCP goes through as it is.
	db, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	go func() {
		for {
			c, err := db.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	var byHand protocol.PortMap
	if code := a.do("POST", "/v1/port-maps", protocol.OpenPortRequest{DeviceID: info.DeviceID, Port: db.Addr().(*net.TCPAddr).Port, Manual: true}, &byHand); code != 200 || !byHand.Manual {
		t.Fatalf("by its number = %d %+v", code, byHand)
	}
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", byHand.LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	answer := make([]byte, 4)
	if _, err := conn.Write([]byte("PING")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, answer); err != nil || string(answer) != "PING" {
		t.Fatalf("answer = %q %v", answer, err)
	}

	if code := a.do("POST", "/v1/logout", nil, nil); code != 200 {
		t.Fatalf("logout = %d", code)
	}
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", pm.LocalPort), time.Second); err == nil {
		c.Close()
		t.Fatal("the port outlived the login")
	}
}

// Someone the device is shared with opens only the port opened to them, from their own device and through the server,
// until it is taken back or the device is no longer shared (decision 0169).
func TestPagesOpenedToSomeoneElse(t *testing.T) {
	base := startRelayOnlyServer(t)
	b := buildRiftd(t, "rifttest")
	box := prepareRiftd(t, b, []string{"--name", "box", "--trust-refresh=200ms"})
	box.start()
	login(t, box, base)
	var inv protocol.InviteResponse
	if code := box.do("POST", "/v1/account/server/admin/invites", protocol.CreateInviteRequest{DisplayName: "Amy"}, &inv); code != 200 {
		t.Fatalf("invite = %d", code)
	}
	laptop := prepareRiftd(t, b, []string{"--name", "laptop", "--trust-refresh=200ms"})
	laptop.start()
	if code := laptop.do("POST", "/v1/login", protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "amy", Password: "amy's password"}, nil); code != 200 {
		t.Fatalf("amy login = %d", code)
	}
	var info protocol.Info
	box.do("GET", "/v1/info", nil, &info)
	var users []protocol.UserSummary
	box.do("GET", "/v1/account/server/users", nil, &users)
	amy := ""
	for _, u := range users {
		if u.Login == "amy" {
			amy = u.UserID
		}
	}
	shareDir := filepath.Join(box.home(), "Rift", "amy")
	if err := os.MkdirAll(shareDir, 0o700); err != nil {
		t.Fatal(err)
	}
	shares := "/v1/account/server/devices/" + info.DeviceID + "/shares"
	if code := box.do("PUT", shares, protocol.PutShareRequest{UserID: amy, Workdirs: []string{shareDir}}, nil); code != 200 {
		t.Fatalf("share = %d", code)
	}
	eventually(t, "laptop sees box, box knows amy", func() bool {
		var list []protocol.Device
		laptop.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, info.DeviceID)
		var g protocol.PortGrants
		box.do("GET", "/v1/port-grants", nil, &g)
		return ok && d.Online && len(g.People) == 1
	})

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "hello") }))
	defer page.Close()
	port := page.Listener.Addr().(*net.TCPAddr).Port
	open := func(port int) int {
		return laptop.do("POST", "/v1/port-maps", protocol.OpenPortRequest{DeviceID: info.DeviceID, Port: port}, nil)
	}
	preview := func() (int, protocol.Preview) {
		var pv protocol.Preview
		code := laptop.do("POST", "/v1/account/server/previews", protocol.CreatePreviewRequest{DeviceID: info.DeviceID, Port: port, Path: "/"}, &pv)
		return code, pv
	}
	if code := open(port); code != 502 {
		t.Fatalf("not opened to amy, yet = %d", code)
	}
	if code, _ := preview(); code != 502 {
		t.Fatalf("not opened to amy, through the server = %d", code)
	}
	if code := box.do("PUT", "/v1/port-grants", protocol.PutPortGrantRequest{Port: port, UserID: amy}, nil); code != 200 {
		t.Fatalf("grant = %d", code)
	}
	var seen protocol.PortGrants
	if code := laptop.do("GET", "/v1/devices/"+info.DeviceID+"/v1/port-grants", nil, &seen); code != 200 || len(seen.Grants) != 1 || seen.Grants[0].Port != port {
		t.Fatalf("amy sees %d %+v", code, seen)
	}
	if code := open(port); code != 200 {
		t.Fatalf("opened to amy = %d", code)
	}
	code, pv := preview()
	if code != 200 {
		t.Fatalf("through the server = %d", code)
	}
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if code := open(other.Listener.Addr().(*net.TCPAddr).Port); code != 502 {
		t.Fatalf("another port = %d", code)
	}

	if code := box.do("DELETE", shares+"?user_id="+amy, nil, nil); code != 200 {
		t.Fatalf("unshare = %d", code)
	}
	eventually(t, "the grant goes with the share", func() bool {
		var g protocol.PortGrants
		box.do("GET", "/v1/port-grants", nil, &g)
		return len(g.Grants) == 0 && len(g.People) == 0
	})
	if resp, err := http.Get(base + pv.Path); err != nil || resp.StatusCode != 410 {
		t.Fatalf("amy's preview after that = %v %v", resp, err)
	}
	if code := open(port); code == 200 {
		t.Fatal("amy still opens it")
	}
}
