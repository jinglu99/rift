package update

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"errors"
	"strings"
)

//go:embed release.pub
var releaseKey string

// PublicKey decodes the key releases are signed with; an empty one means the key built into every release.
func PublicKey(key string) (ed25519.PublicKey, error) {
	if key == "" {
		key = releaseKey
	}
	return decodeKey(key)
}

func decodeKey(key string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("更新公钥无效")
	}
	return b, nil
}
