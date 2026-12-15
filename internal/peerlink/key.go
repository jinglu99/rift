// Package peerlink manages device Ed25519 keys, mutual TLS 1.3 hardening, pubkey pinning, and direct/relay dialing (decisions 0048, 0051).
package peerlink

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

// GenerateKey creates a new Ed25519 device key pair.
func GenerateKey() (ed25519.PrivateKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate device key: %w", err)
	}
	return priv, nil
}

// SaveKey atomically writes priv's seed to path with mode 0600.
func SaveKey(path string, priv ed25519.PrivateKey) error {
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("invalid device private key")
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(priv.Seed())), 0o600); err != nil {
		return fmt.Errorf("write device key: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod device key: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename device key: %w", err)
	}
	return nil
}

// LoadKey reads a device private key after verifying file permissions (0600) and ownership (decision 0048).
func LoadKey(path string) (ed25519.PrivateKey, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("设备私钥文件类型不对，已拒绝使用")
	}
	if err := checkKeyPermissions(fi); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read device key: %w", err)
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("设备私钥文件已损坏，请重新登录")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// EncodePubkey encodes an Ed25519 public key as raw base64url.
func EncodePubkey(pub ed25519.PublicKey) string {
	return base64.RawURLEncoding.EncodeToString(pub)
}

// DecodePubkey decodes a raw base64url Ed25519 public key.
func DecodePubkey(s string) (ed25519.PublicKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("设备公钥格式不对")
	}
	return ed25519.PublicKey(b), nil
}
