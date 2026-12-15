// Package auth decides who a request comes from: the local owner over the
// local socket, or a remote user via tailnet tags + a server-signed identity token.
package auth

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"time"

	"rift/internal/protocol"
	"rift/internal/tailnet"
	"rift/internal/token"
)

type Principal struct {
	UserID string
	Local  bool
	// Device is the caller's tailnet node ID; empty for local requests.
	Device string
	// Owner is set for the device owner; owner-only routes check it (decision 0040).
	Owner bool
}

type ctxKey struct{}

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// Local marks every request on this listener as the device owner.
func Local(owner string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxKey{}, Principal{UserID: owner, Local: true, Owner: true})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Trust is what a remote request is checked against; ok is false until the device has joined.
type Trust struct {
	Pubkey ed25519.PublicKey
	// Owner is the rift-server user ID that owns this device.
	Owner string
}

type RemoteConfig struct {
	WhoIs func(ctx context.Context, remoteAddr string) (tailnet.Peer, error)
	Trust func() (Trust, bool)
	Now   func() time.Time
}

// Remote admits a request only if the tailnet peer is tagged as Rift, the identity token verifies,
// the token is bound to that same peer, and the user owns this device (sharing comes in M6).
// Every failure gets the same 403 so callers cannot probe which check failed.
func Remote(cfg RemoteConfig, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := check(cfg, r)
		if !ok {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

func check(cfg RemoteConfig, r *http.Request) (Principal, bool) {
	if cfg.WhoIs == nil || cfg.Trust == nil {
		return Principal{}, false
	}
	trust, ok := cfg.Trust()
	if !ok || len(trust.Pubkey) != ed25519.PublicKeySize || trust.Owner == "" {
		return Principal{}, false
	}
	peer, err := cfg.WhoIs(r.Context(), r.RemoteAddr)
	if err != nil || peer.NodeID == "" || !peer.HasTag(protocol.TagDevice, protocol.TagClient) {
		return Principal{}, false
	}
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	claims, err := token.Verify(trust.Pubkey, token.FromHeader(r.Header.Get("Authorization")), now())
	if err != nil || claims.Device != peer.NodeID || claims.User != trust.Owner {
		return Principal{}, false
	}
	return Principal{UserID: claims.User, Device: peer.NodeID, Owner: claims.User == trust.Owner}, true
}
