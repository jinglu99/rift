// Package token signs and verifies the short-lived identity tokens issued by rift-server (decision 0013).
package token

import (
	"crypto/ed25519"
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
	// Node is the device's tailnet node ID, so a token only works from the device it was issued to.
	Node     string `json:"node"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

var enc = base64.RawURLEncoding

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
	if err := json.Unmarshal(raw, &c); err != nil || c.User == "" || c.Device == "" || c.Node == "" {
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
