// Package token signs and verifies the short-lived identity tokens issued by rift-server (decisions 0013, 0049).
package token

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Skew is how far apart the server and device clocks may drift.
const Skew = 2 * time.Minute

// ErrInvalid covers every way a token can be wrong; callers must not tell them apart to the client.
var ErrInvalid = errors.New("invalid identity token")

type Claims struct {
	User   string `json:"uid"`
	Device string `json:"dev"`
	// Key is base64url(SHA-256(device Ed25519 pubkey)), binding the token to the TLS peer key (decision 0049).
	Key string `json:"key"`
	// Node is optional: present when the device has joined the tailnet.
	Node     string `json:"node,omitempty"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

var enc = base64.RawURLEncoding

// KeyHash returns the base64url SHA-256 digest of a device's Ed25519 public key.
func KeyHash(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return enc.EncodeToString(h[:])
}

func Sign(key ed25519.PrivateKey, c Claims) string {
	b, _ := json.Marshal(c)
	payload := enc.EncodeToString(b)
	return payload + "." + enc.EncodeToString(ed25519.Sign(key, []byte(payload)))
}

func Verify(key ed25519.PublicKey, tok string, now time.Time) (Claims, error) {
	payload, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return Claims{}, ErrInvalid
	}
	rawSig, err := enc.DecodeString(sig)
	if err != nil || !ed25519.Verify(key, []byte(payload), rawSig) {
		return Claims{}, ErrInvalid
	}
	raw, err := enc.DecodeString(payload)
	if err != nil {
		return Claims{}, ErrInvalid
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil || c.User == "" || c.Device == "" || c.Key == "" {
		return Claims{}, ErrInvalid
	}
	t := now.Unix()
	if t+int64(Skew/time.Second) < c.IssuedAt || t-int64(Skew/time.Second) > c.Expires {
		return Claims{}, ErrInvalid
	}
	return c, nil
}

// FromHeader extracts the token from an `Authorization: Rift <token>` header.
func FromHeader(h string) string {
	tok, ok := strings.CutPrefix(h, "Rift ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(tok)
}

// DelegationTTL bounds how long a delegation outlives a revoked share if the agent device misses the trust push.
const DelegationTTL = 5 * time.Minute

// delegationDomain separates delegation signatures from identity tokens, so neither can stand in for the other.
const delegationDomain = "rift-delegation-v1\x00"

// Delegation lets execution device Exec drive agents on device Agent on behalf of User (decision 0072).
type Delegation struct {
	User string `json:"uid"`
	Exec string `json:"exec"`
	// ExecKey is KeyHash of the execution device's Ed25519 key; only that TLS peer may present the token.
	ExecKey  string `json:"exec_key"`
	Agent    string `json:"agent"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
	// IssuedAtMS orders the token against the agent device's trust snapshots, which are often seconds apart.
	IssuedAtMS int64 `json:"iat_ms"`
}

func SignDelegation(key ed25519.PrivateKey, d Delegation) string {
	b, _ := json.Marshal(d)
	payload := enc.EncodeToString(b)
	return payload + "." + enc.EncodeToString(ed25519.Sign(key, []byte(delegationDomain+payload)))
}

func VerifyDelegation(key ed25519.PublicKey, tok string, now time.Time) (Delegation, error) {
	payload, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return Delegation{}, ErrInvalid
	}
	rawSig, err := enc.DecodeString(sig)
	if err != nil || !ed25519.Verify(key, []byte(delegationDomain+payload), rawSig) {
		return Delegation{}, ErrInvalid
	}
	raw, err := enc.DecodeString(payload)
	if err != nil {
		return Delegation{}, ErrInvalid
	}
	var d Delegation
	if err := json.Unmarshal(raw, &d); err != nil || d.User == "" || d.Exec == "" || d.ExecKey == "" || d.Agent == "" {
		return Delegation{}, ErrInvalid
	}
	t := now.Unix()
	if t+int64(Skew/time.Second) < d.IssuedAt || t-int64(Skew/time.Second) > d.Expires {
		return Delegation{}, ErrInvalid
	}
	return d, nil
}
