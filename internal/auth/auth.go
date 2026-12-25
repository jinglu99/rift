// Package auth decides who a request comes from: the local owner over the
// local socket, or a remote user via mutual TLS 1.3 device key + server-signed identity token (decisions 0048, 0049).
package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"net/http"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/tailnet"
	"rift/internal/token"
)

type Principal struct {
	UserID string
	Name   string
	Local  bool
	// Owner is true for the device owner: the local socket, or any device of the same account.
	Owner bool
	// Device is the caller's server device ID; empty for local requests.
	Device string
	// KeyHash is token.KeyHash of the key the calling device proved to hold; empty for local requests.
	KeyHash string
	// AgentTask is the task whose agent made a local request with a command of its own; empty when it is the user.
	AgentTask string
	// Workdirs limits a shared user to the directories shared with them; unused for the owner.
	Workdirs []string
	// Delegated means Device acts for UserID under a rift-server delegation; such callers reach only /v1/remote-agent (decision 0072).
	Delegated bool
}

// DelegationHeader carries a delegation token next to the execution device's own identity token.
const DelegationHeader = "X-Rift-Delegation"

// DelegationPath is the only endpoint a delegated caller may use.
const DelegationPath = "/v1/remote-agent"

type ctxKey struct{}

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// WithPrincipal attaches p to ctx the way Local and Remote do, for handlers mounted without either (tests).
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// Local marks every request on this listener as the device owner.
func Local(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxKey{}, Principal{Local: true, Owner: true})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Trust is what a remote request is checked against: rift-server's latest trust snapshot for this device.
type Trust struct {
	Pubkey ed25519.PublicKey
	// Owner is the rift-server user ID that owns this device.
	Owner string
	// Shares maps a user ID to what this device shares with them.
	Shares map[string]Share
	// Removed holds server device IDs whose tokens must no longer be accepted.
	Removed  map[string]bool
	Disabled map[string]bool
	// Self is this device's server ID: the audience of delegation tokens.
	Self string
	// Delegations holds DelegationKey(user, exec device) pairs the server currently allows to reach this device.
	Delegations map[string]bool
	// IssuedAtMS is the server time of the snapshot; delegation tokens issued after it are trusted until the next one.
	IssuedAtMS int64
}

func DelegationKey(userID, execDeviceID string) string { return userID + "\x00" + execDeviceID }

type Share struct {
	Name string
	// Workdirs are absolute paths on this device.
	Workdirs []string
}

type RemoteConfig struct {
	// WhoIs is optional on relay-only devices; used when a request arrives over tsnet.
	WhoIs func(ctx context.Context, remoteAddr string) (tailnet.Peer, error)
	Trust func() (Trust, bool)
	Now   func() time.Time
}

// Remote admits a request only if mutual TLS 1.3 completed with a verified Ed25519 device key,
// the identity token verifies and binds to that exact key, tailnet requests also pass WhoIs tag checks,
// the device is not removed, its user is not disabled, and the user owns this device or has it shared with them.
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
	if cfg.Trust == nil {
		return Principal{}, false
	}
	trust, ok := cfg.Trust()
	if !ok || len(trust.Pubkey) != ed25519.PublicKeySize || trust.Owner == "" {
		return Principal{}, false
	}
	peerPub, ok := peerlink.PeerPubkey(r.TLS)
	if !ok {
		return Principal{}, false
	}
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	claims, err := token.Verify(trust.Pubkey, token.FromHeader(r.Header.Get("Authorization")), now())
	if err != nil || subtle.ConstantTimeCompare([]byte(claims.Key), []byte(token.KeyHash(peerPub))) != 1 {
		return Principal{}, false
	}
	// Requests arriving over tsnet additionally check tailnet tags and optional node ID binding (decision 0048).
	if peerlink.SourceFromContext(r.Context()) != peerlink.SourceRelay {
		if cfg.WhoIs == nil {
			return Principal{}, false
		}
		peer, err := cfg.WhoIs(r.Context(), r.RemoteAddr)
		if err != nil || peer.NodeID == "" || !peer.HasTag(protocol.TagDevice, protocol.TagClient) {
			return Principal{}, false
		}
		if claims.Node != "" && claims.Node != peer.NodeID {
			return Principal{}, false
		}
	}
	if trust.Removed[claims.Device] || trust.Disabled[claims.User] {
		return Principal{}, false
	}
	if dt := r.Header.Get(DelegationHeader); dt != "" {
		return delegated(trust, r, claims, dt, now())
	}
	if claims.User == trust.Owner {
		return Principal{UserID: claims.User, Owner: true, Device: claims.Device, KeyHash: claims.Key}, true
	}
	sh, ok := trust.Shares[claims.User]
	if !ok || len(sh.Workdirs) == 0 {
		return Principal{}, false
	}
	return Principal{UserID: claims.User, Name: sh.Name, Device: claims.Device, Workdirs: sh.Workdirs}, true
}

// delegated admits the execution device named in a delegation token as the user who delegated to it, on DelegationPath only.
func delegated(trust Trust, r *http.Request, claims token.Claims, tok string, now time.Time) (Principal, bool) {
	if r.Method != http.MethodPost || r.URL.Path != DelegationPath || trust.Self == "" {
		return Principal{}, false
	}
	d, err := token.VerifyDelegation(trust.Pubkey, tok, now)
	if err != nil || d.Agent != trust.Self || d.Exec != claims.Device || subtle.ConstantTimeCompare([]byte(d.ExecKey), []byte(claims.Key)) != 1 {
		return Principal{}, false
	}
	// A snapshot newer than the token is authoritative: a revoked delegation is missing from it.
	if !trust.Delegations[DelegationKey(d.User, d.Exec)] && d.IssuedAtMS <= trust.IssuedAtMS {
		return Principal{}, false
	}
	if trust.Disabled[d.User] {
		return Principal{}, false
	}
	if d.User == trust.Owner {
		return Principal{UserID: d.User, Owner: true, Device: claims.Device, Delegated: true}, true
	}
	sh, ok := trust.Shares[d.User]
	if !ok || len(sh.Workdirs) == 0 {
		return Principal{}, false
	}
	return Principal{UserID: d.User, Name: sh.Name, Device: claims.Device, Workdirs: sh.Workdirs, Delegated: true}, true
}
