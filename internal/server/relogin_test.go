package server

import (
	"context"
	"slices"
	"testing"

	"rift/internal/protocol"
)

// relogin logs d in again with its password and returns the answer.
func (r *rig) relogin(t *testing.T, login, pass string, d protocol.LoginDevice) protocol.LoginResponse {
	t.Helper()
	resp, err := r.s.Login(context.Background(), protocol.LoginRequest{Login: login, Password: pass, Device: d})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func (r *rig) find(t *testing.T, cred, id string) (protocol.AccountDevice, bool) {
	t.Helper()
	list, err := r.s.Devices(context.Background(), cred)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(d protocol.AccountDevice) bool { return d.DeviceID == id })
	if i < 0 {
		return protocol.AccountDevice{}, false
	}
	return list[i], true
}

// A device that logged out and logs in to the same account with its key is the same device: ID, name and shares (decision 0159).
func TestLogoutAndLoginKeepsTheDevice(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	other := r.device(t, "admin", adminPass, protocol.KindComputer, "nOther")
	mom := r.invite(t, other.DeviceCredential, "mom", "longenough")
	momMac := r.device(t, "mom", "longenough", protocol.KindComputer, "nMom")
	d := dev(protocol.KindServer)
	first := r.relogin(t, "admin", adminPass, d)
	if err := r.s.Register(ctx, first.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nBox"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.RenameDevice(ctx, other.DeviceCredential, first.DeviceID, "Work"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.PutShare(ctx, other.DeviceCredential, first.DeviceID, protocol.PutShareRequest{UserID: mom.UserID, Workdirs: []string{"/srv/x"}}); err != nil {
		t.Fatal(err)
	}

	if err := r.s.Logout(ctx, first.DeviceCredential); err != nil {
		t.Fatal(err)
	}
	// Logged out it is as gone as a removed one: not listed, not shared, its tokens refused.
	if _, ok := r.find(t, other.DeviceCredential, first.DeviceID); ok {
		t.Fatal("logged-out device is still listed")
	}
	if acc, _ := r.s.AccessibleDevices(ctx, momMac.DeviceCredential); len(acc) != 1 {
		t.Fatalf("mom still sees the logged-out device: %+v", acc)
	}
	if tr, _ := r.s.Trust(ctx, other.DeviceCredential); !slices.Contains(tr.RemovedDevices, first.DeviceID) {
		t.Fatalf("trust while logged out = %+v", tr)
	}

	d.Name, d.Platform = "new-hostname", "darwin/amd64"
	again := r.relogin(t, "admin", adminPass, d)
	if again.DeviceID != first.DeviceID || again.DeviceCredential == first.DeviceCredential {
		t.Fatalf("login again = %+v, first was %s", again, first.DeviceID)
	}
	if _, err := r.s.Token(ctx, first.DeviceCredential); err != ErrUnauthorized {
		t.Fatalf("the credential from before the logout: %v", err)
	}
	if got, ok := r.find(t, other.DeviceCredential, first.DeviceID); !ok || got.Name != "Work" || got.Platform != "darwin/amd64" || got.NodeID != "" {
		t.Fatalf("device = %+v %v", got, ok)
	}
	if acc, _ := r.s.AccessibleDevices(ctx, momMac.DeviceCredential); len(acc) != 2 {
		t.Fatalf("the share is gone: %+v", acc)
	}
	if tr, _ := r.s.Trust(ctx, again.DeviceCredential); slices.Contains(tr.RemovedDevices, first.DeviceID) || len(tr.Shares) != 1 || !slices.Equal(tr.Shares[0].Workdirs, []string{"/srv/x"}) {
		t.Fatalf("trust after login = %+v", tr)
	}
}

// The logout may never have reached the server; the login then takes over the record it left instead of adding a second one.
func TestLoginTakesOverARecordLeftByAnOfflineLogout(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	d := dev(protocol.KindComputer)
	first := r.relogin(t, "admin", adminPass, d)
	if err := r.s.Register(ctx, first.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nOld"}); err != nil {
		t.Fatal(err)
	}
	again := r.relogin(t, "admin", adminPass, d)
	if again.DeviceID != first.DeviceID {
		t.Fatalf("login again = %s, want %s", again.DeviceID, first.DeviceID)
	}
	if _, err := r.s.Devices(ctx, first.DeviceCredential); err != ErrUnauthorized {
		t.Fatalf("old credential: %v", err)
	}
	if list, _ := r.s.Devices(ctx, again.DeviceCredential); len(list) != 1 {
		t.Fatalf("devices = %+v", list)
	}
	if got := r.ts.Deleted(); !slices.Equal(got, []string{"nOld"}) {
		t.Fatalf("tailnet deletions = %v", got)
	}
}

// Removing a device, stopping its account or logging in to another account must not let its old name and shares come back.
func TestLoginStartsAfreshWhenTheOldRecordMayNotReturn(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, r *rig, admin protocol.LoginResponse, box protocol.LoginResponse, owner string){
		"removed by the owner": func(t *testing.T, r *rig, admin, box protocol.LoginResponse, owner string) {
			mine := r.device(t, "mom", "longenough", protocol.KindComputer, "nMine")
			if err := r.s.RemoveDevice(context.Background(), mine.DeviceCredential, box.DeviceID); err != nil {
				t.Fatal(err)
			}
		},
		"account stopped after the logout": func(t *testing.T, r *rig, admin, box protocol.LoginResponse, owner string) {
			ctx := context.Background()
			if err := r.s.Logout(ctx, box.DeviceCredential); err != nil {
				t.Fatal(err)
			}
			for _, off := range []bool{true, false} {
				if err := r.s.SetDisabled(ctx, admin.DeviceCredential, owner, off); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			ctx := context.Background()
			admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nAdmin")
			mom := r.invite(t, admin.DeviceCredential, "mom", "longenough")
			d := dev(protocol.KindServer)
			box := r.relogin(t, "mom", "longenough", d)
			if _, err := r.s.PutShare(ctx, box.DeviceCredential, box.DeviceID, protocol.PutShareRequest{UserID: admin.Account.UserID}); err != nil {
				t.Fatal(err)
			}
			end(t, r, admin, box, mom.UserID)
			again := r.relogin(t, "mom", "longenough", d)
			if again.DeviceID == box.DeviceID {
				t.Fatal("the old record came back")
			}
			if acc, _ := r.s.AccessibleDevices(ctx, admin.DeviceCredential); len(acc) != 1 {
				t.Fatalf("the old share came back: %+v", acc)
			}
		})
	}

	t.Run("another account with the same key", func(t *testing.T) {
		r := newRig(t)
		admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nAdmin")
		r.invite(t, admin.DeviceCredential, "mom", "longenough")
		d := dev(protocol.KindComputer)
		first := r.relogin(t, "admin", adminPass, d)
		if err := r.s.Logout(context.Background(), first.DeviceCredential); err != nil {
			t.Fatal(err)
		}
		if got := r.relogin(t, "mom", "longenough", d); got.DeviceID == first.DeviceID {
			t.Fatal("another account took over the device")
		}
		if got := r.relogin(t, "admin", adminPass, d); got.DeviceID != first.DeviceID {
			t.Fatalf("back on the first account = %s, want %s", got.DeviceID, first.DeviceID)
		}
	})
}

// A name given to another device in the meantime is not used twice, since devices are picked by name (decision 0109).
func TestLoginAgainGivesUpANameTakenMeanwhile(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	other := r.device(t, "admin", adminPass, protocol.KindComputer, "nOther")
	d := dev(protocol.KindServer)
	box := r.relogin(t, "admin", adminPass, d)
	if _, err := r.s.RenameDevice(ctx, other.DeviceCredential, box.DeviceID, "Work"); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Logout(ctx, box.DeviceCredential); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.RenameDevice(ctx, other.DeviceCredential, other.DeviceID, "work"); err != nil {
		t.Fatal(err)
	}
	r.relogin(t, "admin", adminPass, d)
	if got, ok := r.find(t, other.DeviceCredential, box.DeviceID); !ok || got.Name != d.Name {
		t.Fatalf("device = %+v %v, want the name %q", got, ok, d.Name)
	}
}
