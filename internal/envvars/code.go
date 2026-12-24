package envvars

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"strings"
)

// codeBytes makes a code of 16 characters: short enough to compare by eye, too long to make a key that matches it.
const codeBytes = 10

// Code is a device's public key hash as a person compares it on two screens; "" for what is no key hash.
func Code(keyHash string) string {
	h, err := base64.RawURLEncoding.DecodeString(keyHash)
	if err != nil || len(h) != sha256.Size {
		return ""
	}
	c := base32.StdEncoding.EncodeToString(h[:codeBytes])
	return strings.Join([]string{c[:4], c[4:8], c[8:12], c[12:]}, "-")
}
