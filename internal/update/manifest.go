// Package update finds newer releases of Rift, and downloads the package for this device once the release key vouches for it.
package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const ManifestName, SignatureName = "update.json", "update.json.sig"

// File is one package of a release.
type File struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest lists a release's packages by file name.
type Manifest struct {
	Version string          `json:"version"`
	Files   map[string]File `json:"files"`
}

// ErrInvalid is any manifest or package that is not exactly what was released.
var ErrInvalid = errors.New("更新包校验没通过")

// Sign returns the content of the signature file for the manifest bytes raw.
func Sign(raw []byte, key ed25519.PrivateKey) []byte {
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw)) + "\n")
}

// Parse reads a manifest, and nothing of it before its signature has been checked.
func Parse(raw, sig []byte, key ed25519.PublicKey) (Manifest, error) {
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, raw, s) {
		return Manifest{}, fmt.Errorf("%w：签名不对", ErrInvalid)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w：清单读不出来", ErrInvalid)
	}
	if _, ok := parseVersion(m.Version); !ok {
		return Manifest{}, fmt.Errorf("%w：版本号不对", ErrInvalid)
	}
	for name, f := range m.Files {
		sum, err := hex.DecodeString(f.SHA256)
		if err != nil || len(sum) != 32 || strings.ToLower(f.SHA256) != f.SHA256 || f.Size <= 0 ||
			name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			return Manifest{}, fmt.Errorf("%w：清单里的文件不对", ErrInvalid)
		}
	}
	return m, nil
}

// Newer reports whether candidate is a later x.y.z than current; anything else, like a dev build, is never replaced.
func Newer(candidate, current string) bool {
	a, okA := parseVersion(candidate)
	b, okB := parseVersion(current)
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func parseVersion(s string) (v [3]int, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != len(v) {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || strconv.Itoa(n) != p || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}
