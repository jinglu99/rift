package token

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestSignVerify(t *testing.T) {
	pub, priv := keys(t)
	devPub, _ := keys(t)
	now := time.Unix(1_800_000_000, 0)
	kh := KeyHash(devPub)

	// With optional node set.
	tok := Sign(priv, Claims{User: "u1", Device: "dDEV", Key: kh, Node: "nDEV", IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()})
	c, err := Verify(pub, tok, now.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if c.User != "u1" || c.Device != "dDEV" || c.Key != kh || c.Node != "nDEV" {
		t.Fatalf("claims = %+v", c)
	}

	// Without node (relay-only device).
	tokNoNode := Sign(priv, Claims{User: "u1", Device: "dDEV", Key: kh, IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()})
	c, err = Verify(pub, tokNoNode, now.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if c.Node != "" || c.Key != kh {
		t.Fatalf("claims without node = %+v", c)
	}
}

func TestVerifyRejects(t *testing.T) {
	pub, priv := keys(t)
	_, otherPriv := keys(t)
	devPub, _ := keys(t)
	kh := KeyHash(devPub)
	now := time.Unix(1_800_000_000, 0)
	good := Claims{User: "u1", Device: "dDEV", Key: kh, Node: "nDEV", IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()}
	tok := Sign(priv, good)
	payload, sig, _ := strings.Cut(tok, ".")

	forged, _ := json.Marshal(Claims{User: "admin", Device: "dDEV", Key: kh, Node: "nDEV", IssuedAt: good.IssuedAt, Expires: good.Expires})
	tampered := base64.RawURLEncoding.EncodeToString(forged) + "." + sig

	cases := []struct {
		name string
		tok  string
		at   time.Time
	}{
		{"expired", tok, now.Add(time.Hour + 3*time.Minute)},
		{"not yet valid", tok, now.Add(-3 * time.Minute)},
		{"tampered payload", tampered, now},
		{"other key", Sign(otherPriv, good), now},
		{"empty", "", now},
		{"no dot", payload, now},
		{"bad base64", payload + ".!!!", now},
		{"bad json", base64.RawURLEncoding.EncodeToString([]byte("{")) + "." + sig, now},
		{"missing user", Sign(priv, Claims{Device: "dDEV", Key: kh, Node: "nDEV", IssuedAt: good.IssuedAt, Expires: good.Expires}), now},
		{"missing device", Sign(priv, Claims{User: "u1", Key: kh, Node: "nDEV", IssuedAt: good.IssuedAt, Expires: good.Expires}), now},
		{"missing key (legacy format)", Sign(priv, Claims{User: "u1", Device: "dDEV", Node: "nDEV", IssuedAt: good.IssuedAt, Expires: good.Expires}), now},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Verify(pub, c.tok, c.at); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestClockSkewTolerated(t *testing.T) {
	pub, priv := keys(t)
	devPub, _ := keys(t)
	now := time.Unix(1_800_000_000, 0)
	tok := Sign(priv, Claims{User: "u", Device: "d", Key: KeyHash(devPub), Node: "n", IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()})
	for _, at := range []time.Time{now.Add(-time.Minute), now.Add(time.Hour + time.Minute)} {
		if _, err := Verify(pub, tok, at); err != nil {
			t.Fatalf("at %v: %v", at.Sub(now), err)
		}
	}
}

func TestFromHeader(t *testing.T) {
	cases := map[string]string{"Rift abc.def": "abc.def", "Bearer abc.def": "", "": "", "Rift ": ""}
	for h, want := range cases {
		if got := FromHeader(h); got != want {
			t.Fatalf("FromHeader(%q) = %q, want %q", h, got, want)
		}
	}
}
