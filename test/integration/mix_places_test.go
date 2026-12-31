//go:build realtime

package integration

import (
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixPlaces: the user leaves a device out of a project's memories and takes it back, again and again, beside an earlier
// Rift. Nothing goes where it is not to go, nothing breaks, and where they said it may go it gets in the end.
func TestMixPlaces(t *testing.T) {
	// clicks is where the user does so, other the device it is about.
	for _, c := range []struct{ clicks, other string }{
		{today, today}, {today, "v0.1.9"}, {"v0.1.9", today}, {today, "v0.1.8"}, {today, "v0.1.7"}, {today, "v0.1.6"}, {"v0.1.8", today}, {"v0.1.7", today}, {"v0.1.6", today},
	} {
		t.Run(c.clicks+"_about_"+c.other, func(t *testing.T) {
			t.Parallel()
			a := mixTwo(t, serverNow, c.clicks, c.other)
			shares := func(ver string) bool { return ver == today || ver == "v0.1.9" }
			both := shares(c.clicks) && shares(c.other)
			a.desk.note(appScope, "desk-one")
			a.box.note(appScope, "box-one")
			set := func(what string, req protocol.SetMemoryDevicesRequest) protocol.SetMemoryDevicesResponse {
				t.Helper()
				req.Scope = appScope
				var resp protocol.SetMemoryDevicesResponse
				if code, body := a.desk.doRaw("PUT", "/v1/memory-scopes", req, &resp); code != 200 {
					t.Errorf("%s = %d %s", what, code, body)
				}
				return resp
			}
			apart := func(when string) {
				t.Helper()
				if x, y := a.remembers(a.desk), a.remembers(a.box); strings.Contains(x, "box-") || strings.Contains(y, "desk-") {
					t.Fatalf("%s: it went over: desk %q, box %q", when, x, y)
				}
			}
			only, box := []string{a.id[a.desk]}, []string{a.id[a.box]}
			if both {
				within(t, 60*time.Second, "it waits for the word to begin", func() bool { return a.why(a.desk, a.box, appScope) == string(protocol.MemoryPaused) })
			}
			// Before anything is shared.
			for i := range 12 {
				set("leave out", protocol.SetMemoryDevicesRequest{DeviceIDs: only, LeaveOut: box})
				time.Sleep(time.Duration(i*40) * time.Millisecond)
				set("take back", protocol.SetMemoryDevicesRequest{DeviceIDs: only, TakeBack: box})
				time.Sleep(time.Duration(i*25) * time.Millisecond)
				apart("while clicking")
			}
			time.Sleep(3 * time.Second)
			why := a.why(a.desk, a.box, appScope)
			t.Logf("NOTE taken back it is shown as %q", why)
			if both && c.other == today && why != string(protocol.MemoryPaused) {
				t.Errorf("taken back it is shown as %q", why)
			}
			apart("after clicking")

			// Left out for good, then the sharing begins.
			set("leave out", protocol.SetMemoryDevicesRequest{DeviceIDs: only, LeaveOut: box})
			begins := a.desk
			if !shares(c.clicks) {
				begins = a.box
			}
			a.begin(begins)
			a.desk.note(appScope, "desk-two")
			a.box.note(appScope, "box-two")
			time.Sleep(8 * time.Second)
			apart("left out, and shared by now")
			if !both {
				return
			}
			if got := a.why(a.desk, a.box, appScope); got != string(protocol.MemoryOff) {
				t.Errorf("left out it is shown as %q", got)
			}
			// And in after all.
			set("put in", protocol.SetMemoryDevicesRequest{DeviceIDs: append(only, box...), Agreed: box})
			a.desk.note(appScope, "desk-three")
			within(t, 90*time.Second, "both have all of it", func() bool {
				x, y := a.remembers(a.desk), a.remembers(a.box)
				return x == y && x == "box-one box-two desk-one desk-three desk-two"
			})
			// Taken off again it gets nothing more.
			set("take off", protocol.SetMemoryDevicesRequest{DeviceIDs: only, TakeOff: box})
			a.desk.note(appScope, "desk-four")
			time.Sleep(8 * time.Second)
			if got := a.remembers(a.box); strings.Contains(got, "desk-four") {
				t.Errorf("taken off it got %q", got)
			}
		})
	}
}
