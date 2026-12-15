package server

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

// PasswordIterations is the PBKDF2-SHA256 work factor for new hashes (accounts-and-devices.md 5.2).
const PasswordIterations = 600_000

const passwordAlg = "pbkdf2-sha256"

// hashPassword returns "pbkdf2-sha256$<iterations>$<salt>$<key>", so the work factor can be raised later.
func hashPassword(password string, iterations int) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("password salt: %w", err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("%s$%d$%s$%s", passwordAlg, iterations, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// checkPassword always runs the full key derivation when the hash parses, so a wrong password costs as much as a right one.
func checkPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != passwordAlg {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

func validPassword(p string) error {
	if len([]rune(p)) < 8 {
		return badRequest("密码至少 8 位")
	}
	if len(p) > 256 {
		return badRequest("密码太长")
	}
	return nil
}
