package server

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
	"rift/internal/token"
)

// delegationRig: X (admin) owns box and desk and shares box with Y (mom); Y owns laptop; Z (dad) shares his mac with X.
type delegationRig struct {
	*rig
	box, desk, laptop, dadMac protocol.LoginResponse
	x, y, z                   string
}

func newDelegationRig(t *testing.T) *delegationRig {
	t.Helper()
	r := &delegationRig{rig: newRig(t)}
	ctx := context.Background()
	r.box = r.device(t, "admin", adminPass, protocol.KindServer, "nBox")
	r.desk = r.device(t, "admin", adminPass, protocol.KindComputer, "nDesk")
	mom := r.invite(t, r.box.DeviceCredential, "mom", "longenough")
	dad := r.invite(t, r.box.DeviceCredential, "dad", "longenough")
	r.laptop = r.device(t, "mom", "longenough", protocol.KindComputer, "nLaptop")
	r.dadMac = r.device(t, "dad", "longenough", protocol.KindComputer, "nDad")
	r.x, r.y, r.z = r.box.Account.UserID, mom.UserID, dad.UserID
	if _, err := r.s.PutShare(ctx, r.box.DeviceCredential, r.box.DeviceID, protocol.PutShareRequest{UserID: r.y}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.PutShare(ctx, r.dadMac.DeviceCredential, r.dadMac.DeviceID, protocol.PutShareRequest{UserID: r.x}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *delegationRig) grant(exec, agent string) error {
	return r.s.CreateDelegation(context.Background(), r.laptop.DeviceCredential, protocol.CreateDelegationRequest{ExecDeviceID: exec, AgentDeviceID: agent})
}

func (r *delegationRig) tokenFor(cred, user, agent string) (protocol.DelegationTokenResponse, error) {
	return r.s.DelegationToken(context.Background(), cred, protocol.DelegationTokenRequest{UserID: user, AgentDeviceID: agent})
}

func pubOf(t *testing.T, d protocol.LoginResponse, s *Server) ed25519.PublicKey {
	t.Helper()
	var enc string
	if err := s.db.QueryRow(`SELECT pubkey FROM devices WHERE id = ?`, d.DeviceID).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	pub, err := peerlink.DecodePubkey(enc)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestDelegationTokenBindsUserExecAndAgent(t *testing.T) {
	r := newDelegationRig(t)
	if err := r.grant(r.box.DeviceID, r.laptop.DeviceID); err != nil {
		t.Fatal(err)
	}
	resp, err := r.tokenFor(r.box.DeviceCredential, r.y, r.laptop.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	d, err := token.VerifyDelegation(r.s.priv.Public().(ed25519.PublicKey), resp.Token, r.now)
	if err != nil {
		t.Fatal(err)
	}
	want := token.Delegation{User: r.y, Exec: r.box.DeviceID, ExecKey: token.KeyHash(pubOf(t, r.box, r.s)), Agent: r.laptop.DeviceID,
		IssuedAt: r.now.Unix(), Expires: r.now.Add(5 * time.Minute).Unix(), IssuedAtMS: r.now.UnixMilli()}
	if d != want {
		t.Fatalf("claims = %+v, want %+v", d, want)
	}
	if resp.Agent.DeviceID != r.laptop.DeviceID || resp.Agent.OwnerID != r.y || resp.Agent.NodeID != "nLaptop" || resp.Agent.Pubkey == "" {
		t.Fatalf("agent = %+v", resp.Agent)
	}
	trust, err := r.s.Trust(context.Background(), r.laptop.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	if len(trust.Delegations) != 1 || trust.Delegations[0] != (protocol.DelegationGrant{UserID: r.y, ExecDeviceID: r.box.DeviceID}) || trust.IssuedAtMS != r.now.UnixMilli() {
		t.Fatalf("trust = %+v", trust)
	}
	if _, ok, err := r.s.authorizeRelayDial(context.Background(), relay.Caller{DeviceID: r.box.DeviceID, UserID: r.x}, r.laptop.DeviceID); err != nil || !ok {
		t.Fatalf("delegated relay dial = %v %v", ok, err)
	}
}

func TestDelegationRefusals(t *testing.T) {
	r := newDelegationRig(t)
	if err := r.grant(r.box.DeviceID, r.laptop.DeviceID); err != nil {
		t.Fatal(err)
	}
	// Y cannot consent to devices Y may not use: X's other device, or a device someone shared with X.
	for name, agent := range map[string]string{"X's other device": r.desk.DeviceID, "shared with X": r.dadMac.DeviceID} {
		if err := r.grant(r.box.DeviceID, agent); !errors.Is(err, ErrNotFound) {
			t.Errorf("grant %s: %v", name, err)
		}
		if _, err := r.tokenFor(r.box.DeviceCredential, r.y, agent); err != ErrNoDelegation {
			t.Errorf("token for %s: %v", name, err)
		}
	}
	if err := r.grant(r.laptop.DeviceID, r.laptop.DeviceID); err == nil {
		t.Error("grant to itself accepted")
	}
	// Only the execution device Y named may fetch tokens, and only for Y.
	if _, err := r.tokenFor(r.desk.DeviceCredential, r.y, r.laptop.DeviceID); err != ErrNoDelegation {
		t.Errorf("other device of X: %v", err)
	}
	if _, err := r.tokenFor(r.box.DeviceCredential, r.z, r.laptop.DeviceID); err != ErrNoDelegation {
		t.Errorf("other user: %v", err)
	}
	if _, ok, _ := r.s.authorizeRelayDial(context.Background(), relay.Caller{DeviceID: r.desk.DeviceID, UserID: r.x}, r.laptop.DeviceID); ok {
		t.Error("undelegated device may relay to laptop")
	}
}

func TestDelegationEndsWithShareDeviceOrAccount(t *testing.T) {
	ctx := context.Background()
	for name, revoke := range map[string]func(r *delegationRig) error{
		"share revoked": func(r *delegationRig) error {
			return r.s.DeleteShare(ctx, r.box.DeviceCredential, r.box.DeviceID, r.y)
		},
		"agent device removed": func(r *delegationRig) error {
			return r.s.RemoveDevice(ctx, r.laptop.DeviceCredential, r.laptop.DeviceID)
		},
		"user disabled": func(r *delegationRig) error {
			return r.s.SetDisabled(ctx, r.box.DeviceCredential, r.y, true)
		},
		"exec device removed": func(r *delegationRig) error {
			return r.s.RemoveDevice(ctx, r.desk.DeviceCredential, r.box.DeviceID)
		},
		"consent expired": func(r *delegationRig) error {
			r.now = r.now.Add(DelegationGrantTTL + time.Second)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDelegationRig(t)
			if err := r.grant(r.box.DeviceID, r.laptop.DeviceID); err != nil {
				t.Fatal(err)
			}
			if _, err := r.tokenFor(r.box.DeviceCredential, r.y, r.laptop.DeviceID); err != nil {
				t.Fatal(err)
			}
			if err := revoke(r); err != nil {
				t.Fatal(err)
			}
			if _, err := r.tokenFor(r.box.DeviceCredential, r.y, r.laptop.DeviceID); err == nil {
				t.Fatal("token still issued")
			}
			if ok, _ := r.s.delegatedDial(ctx, r.box.DeviceID, r.laptop.DeviceID); ok {
				t.Fatal("relay still allowed")
			}
			if got, _ := r.s.validDelegations(ctx, r.laptop.DeviceID); len(got) != 0 {
				t.Fatalf("trust still lists %+v", got)
			}
		})
	}
}
