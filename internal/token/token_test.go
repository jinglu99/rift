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
		// Correctly signed by the server, but the payload is not the base64 of a claims object.
		{"signed payload that is not encoded", "!." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte("!"))), now},
		{"signed payload that is not claims", base64.RawURLEncoding.EncodeToString([]byte("[]")) + "." +
			base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(base64.RawURLEncoding.EncodeToString([]byte("[]"))))), now},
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

func TestDelegationSignVerifyAndRejects(t *testing.T) {
	pub, priv := keys(t)
	_, otherPriv := keys(t)
	now := time.Unix(1_800_000_000, 0)
	good := Delegation{User: "uY", Exec: "dE", ExecKey: "kE", Agent: "dG", IssuedAt: now.Unix(), Expires: now.Add(DelegationTTL).Unix()}
	tok := SignDelegation(priv, good)
	d, err := VerifyDelegation(pub, tok, now.Add(time.Minute))
	if err != nil || d != good {
		t.Fatalf("verify = %+v %v", d, err)
	}
	idTok := Sign(priv, Claims{User: "uY", Device: "dE", Key: "kE", IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()})
	for name, c := range map[string]struct {
		tok string
		at  time.Time
	}{
		"expired":          {tok, now.Add(DelegationTTL + Skew + time.Second)},
		"from the future":  {tok, now.Add(-Skew - time.Second)},
		"other signer":     {SignDelegation(otherPriv, good), now},
		"identity token":   {idTok, now},
		"missing exec key": {SignDelegation(priv, Delegation{User: "uY", Exec: "dE", Agent: "dG", IssuedAt: now.Unix(), Expires: now.Add(time.Minute).Unix()}), now},
		"garbage":          {"x.y", now},
		"no domain":        {noDomain(priv, good), now},
	} {
		if _, err := VerifyDelegation(pub, c.tok, c.at); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// A delegation is never accepted as an identity token either.
	if _, err := Verify(pub, tok, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("delegation passed as identity token: %v", err)
	}
}

// noDomain signs a delegation payload the way identity tokens are signed, as a server bug or a cross-use attack would.
func noDomain(priv ed25519.PrivateKey, d Delegation) string {
	b, _ := json.Marshal(d)
	payload := enc.EncodeToString(b)
	return payload + "." + enc.EncodeToString(ed25519.Sign(priv, []byte(payload)))
}
