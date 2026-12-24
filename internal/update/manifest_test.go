package update

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func testKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

var goodSum = strings.Repeat("0a", 32)

func manifestJSON(version, name, size, sum string) []byte {
	return []byte(`{"version":"` + version + `","files":{"` + name + `":{"size":` + size + `,"sha256":"` + sum + `"}}}`)
}

func TestParse(t *testing.T) {
	pub, priv := testKey(t)
	raw := manifestJSON("0.1.5", "riftd-linux-amd64", "7", goodSum)
	m, err := Parse(raw, Sign(raw, priv), pub)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.1.5" || len(m.Files) != 1 || m.Files["riftd-linux-amd64"] != (File{Size: 7, SHA256: goodSum}) {
		t.Fatalf("manifest = %+v", m)
	}
}

func TestParseRefusesWhatTheKeyDidNotSign(t *testing.T) {
	pub, priv := testKey(t)
	_, other := testKey(t)
	raw := manifestJSON("0.1.5", "riftd-linux-amd64", "7", goodSum)
	html := []byte("<html><body>请先登录</body></html>")
	for name, c := range map[string]struct{ raw, sig []byte }{
		"changed manifest":   {bytes.Replace(raw, []byte("0.1.5"), []byte("0.1.6"), 1), Sign(raw, priv)},
		"another key":        {raw, Sign(raw, other)},
		"no signature":       {raw, nil},
		"not base64":         {raw, []byte("%%%")},
		"short signature":    {raw, []byte(base64.StdEncoding.EncodeToString([]byte("short")))},
		"a page, not a file": {html, html},
	} {
		if m, err := Parse(c.raw, c.sig, pub); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: manifest = %+v, err = %v", name, m, err)
		}
	}
}

func TestParseRefusesASignedButMalformedManifest(t *testing.T) {
	pub, priv := testKey(t)
	cases := map[string][]byte{"not JSON": []byte("hello")}
	for _, v := range []string{"", "v0.1.5", "0.1", "0.1.5-rc1", "01.1.5", "0.1.5.1", "0.1.99999999999999999999"} {
		cases["version "+v] = manifestJSON(v, "a", "7", goodSum)
	}
	for _, size := range []string{"0", "-1"} {
		cases["size "+size] = manifestJSON("0.1.5", "a", size, goodSum)
	}
	for _, sum := range []string{"", "0a", strings.Repeat("0A", 32), strings.Repeat("zz", 32)} {
		cases["sum "+sum] = manifestJSON("0.1.5", "a", "7", sum)
	}
	for _, name := range []string{"", ".", "..", "../a", "a/b", `a\\b`} {
		cases["name "+name] = manifestJSON("0.1.5", name, "7", goodSum)
	}
	for name, raw := range cases {
		if m, err := Parse(raw, Sign(raw, priv), pub); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: manifest = %+v, err = %v", name, m, err)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		candidate, current string
		want               bool
	}{
		{"0.1.5", "0.1.4", true}, {"0.1.10", "0.1.9", true}, {"1.0.0", "0.99.99", true},
		{"0.1.4", "0.1.4", false}, {"0.1.3", "0.1.4", false}, {"0.1.5", "dev", false}, {"x", "0.1.4", false},
	} {
		if got := Newer(c.candidate, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.candidate, c.current, got)
		}
	}
}

func TestPublicKey(t *testing.T) {
	pub, _ := testKey(t)
	got, err := PublicKey(base64.StdEncoding.EncodeToString(pub) + "\n")
	if err != nil || !got.Equal(pub) {
		t.Fatalf("key = %v, err = %v", got, err)
	}
	for _, bad := range []string{"%%%", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, err := PublicKey(bad); err == nil {
			t.Errorf("PublicKey(%q) worked", bad)
		}
	}
	// What a build has until the release key is made.
	if _, err := decodeKey(""); err == nil {
		t.Error("an empty key worked")
	}
}
