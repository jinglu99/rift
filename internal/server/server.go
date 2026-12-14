// Package server implements rift-server: users, join codes, device registration, tailnet keys and policy, identity tokens.
package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/token"
)

const (
	JoinCodeTTL   = 24 * time.Hour
	TokenTTL      = time.Hour
	AuthKeyExpiry = time.Hour
)

var migrations = []string{
	`CREATE TABLE users (id TEXT PRIMARY KEY, name TEXT NOT NULL, is_admin INTEGER NOT NULL, created_at TEXT NOT NULL);
	CREATE TABLE join_codes (hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
		expires_at INTEGER NOT NULL, used_at INTEGER);
	CREATE TABLE credentials (hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
		node_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL);
	CREATE TABLE devices (node_id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
		name TEXT NOT NULL, platform TEXT NOT NULL, registered_at TEXT NOT NULL);`,
}

// KeyIssuer issues tailnet auth keys; the Tailscale API client in production, a fake in tests.
type KeyIssuer interface {
	CreateAuthKey(ctx context.Context, tags []string, expiry time.Duration) (string, error)
}

type Options struct {
	DataDir string
	// PublicURL is how devices reach this server; it goes into join commands.
	PublicURL string
	// DownloadURL is the release directory install.sh and riftd are fetched from; see DefaultDownloadURL.
	DownloadURL string
	Keys        KeyIssuer
	Now         func() time.Time
}

type Server struct {
	db        *sql.DB
	priv      ed25519.PrivateKey
	pub       ed25519.PublicKey
	publicURL string
	download  string
	keys      KeyIssuer
	now       func() time.Time
}

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrConflict     = errors.New("conflict")
	ErrNotJoined    = errors.New("device not registered")
	ErrBadRequest   = errors.New("bad request")
)

func Open(ctx context.Context, o Options) (*Server, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.DownloadURL == "" {
		o.DownloadURL = DefaultDownloadURL("dev")
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	priv, err := loadKey(filepath.Join(o.DataDir, "signing.key"))
	if err != nil {
		return nil, err
	}
	db, err := store.OpenSQLite(ctx, filepath.Join(o.DataDir, "server.db"), migrations, "rift-server")
	if err != nil {
		return nil, err
	}
	return &Server{db: db, priv: priv, pub: priv.Public().(ed25519.PublicKey),
		publicURL: strings.TrimRight(o.PublicURL, "/"), download: strings.TrimRight(o.DownloadURL, "/"),
		keys: o.Keys, now: o.Now}, nil
}

func (s *Server) Close() error { return s.db.Close() }

// loadKey reads the signing key, creating it on first start; the file is the only copy of the private key.
func loadKey(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, fmt.Errorf("generate signing key: %w", err)
		}
		if err := os.WriteFile(path, []byte(hex.EncodeToString(seed)), 0o600); err != nil {
			return nil, fmt.Errorf("write signing key: %w", err)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read signing key: %w", err)
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("signing key %s is corrupt", path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func (s *Server) Pubkey() string { return base64.StdEncoding.EncodeToString(s.pub) }

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func (s *Server) stamp() string { return s.now().UTC().Format(time.RFC3339) }

// Init creates the admin on first run and returns a join command for them either way.
func (s *Server) Init(ctx context.Context, admin string) (protocol.JoinCommandResponse, error) {
	admin = strings.TrimSpace(admin)
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE is_admin = 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if admin == "" {
			return protocol.JoinCommandResponse{}, errors.New("第一次初始化需要用 --admin 指定管理员名字")
		}
		id = "u_" + randomString(6)
		if _, err := s.db.ExecContext(ctx, `INSERT INTO users VALUES (?, ?, 1, ?)`, id, admin, s.stamp()); err != nil {
			return protocol.JoinCommandResponse{}, fmt.Errorf("create admin: %w", err)
		}
	} else if err != nil {
		return protocol.JoinCommandResponse{}, fmt.Errorf("find admin: %w", err)
	}
	return s.newJoinCode(ctx, id)
}

func (s *Server) newJoinCode(ctx context.Context, userID string) (protocol.JoinCommandResponse, error) {
	code := randomString(16)
	exp := s.now().Add(JoinCodeTTL)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO join_codes VALUES (?, ?, ?, NULL)`, hash(code), userID, exp.Unix()); err != nil {
		return protocol.JoinCommandResponse{}, fmt.Errorf("store join code: %w", err)
	}
	return protocol.JoinCommandResponse{
		Command:   fmt.Sprintf("curl -fsSL %s/install.sh | sh -s -- --join %s", s.download, shellQuote(s.publicURL+"#"+code)),
		ExpiresAt: exp.UTC().Format(time.RFC3339),
	}, nil
}

// Join trades a join code for a tailnet key and a device credential; the code is consumed only if both succeed.
func (s *Server) Join(ctx context.Context, code string) (protocol.JoinResponse, error) {
	if code == "" {
		return protocol.JoinResponse{}, ErrUnauthorized
	}
	h := hash(code)
	var userID string
	err := s.db.QueryRowContext(ctx,
		`UPDATE join_codes SET used_at = ? WHERE hash = ? AND used_at IS NULL AND expires_at > ? RETURNING user_id`,
		s.now().Unix(), h, s.now().Unix()).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.JoinResponse{}, ErrUnauthorized
	}
	if err != nil {
		return protocol.JoinResponse{}, fmt.Errorf("claim join code: %w", err)
	}
	release := func() {
		if _, err := s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE join_codes SET used_at = NULL WHERE hash = ?`, h); err != nil {
			log.Printf("release join code: %v", err)
		}
	}
	if s.keys == nil {
		release()
		return protocol.JoinResponse{}, errors.New("服务端没有配置 Tailscale OAuth client")
	}
	key, err := s.keys.CreateAuthKey(ctx, []string{protocol.TagDevice}, AuthKeyExpiry)
	if err != nil {
		release()
		return protocol.JoinResponse{}, fmt.Errorf("签发 tailnet 加入密钥失败：%w", err)
	}
	cred := randomString(32)
	var name string
	if err := s.db.QueryRowContext(ctx, `SELECT name FROM users WHERE id = ?`, userID).Scan(&name); err != nil {
		release()
		return protocol.JoinResponse{}, fmt.Errorf("find user: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO credentials VALUES (?, ?, '', ?)`, hash(cred), userID, s.stamp()); err != nil {
		release()
		return protocol.JoinResponse{}, fmt.Errorf("store credential: %w", err)
	}
	return protocol.JoinResponse{AuthKey: key, DeviceCredential: cred, ServerPubkey: s.Pubkey(), UserID: userID, UserName: name}, nil
}

type caller struct {
	credHash, userID, nodeID string
}

func (s *Server) authenticate(ctx context.Context, cred string) (caller, error) {
	if cred == "" {
		return caller{}, ErrUnauthorized
	}
	c := caller{credHash: hash(cred)}
	err := s.db.QueryRowContext(ctx, `SELECT user_id, node_id FROM credentials WHERE hash = ?`, c.credHash).Scan(&c.userID, &c.nodeID)
	if errors.Is(err, sql.ErrNoRows) {
		return caller{}, ErrUnauthorized
	}
	if err != nil {
		return caller{}, fmt.Errorf("find credential: %w", err)
	}
	return c, nil
}

// Register binds the credential to the device's tailnet node ID.
func (s *Server) Register(ctx context.Context, cred string, r protocol.RegisterDeviceRequest) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	if r.NodeID == "" || strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("%w: node_id and name are required", ErrBadRequest)
	}
	if c.nodeID != "" && c.nodeID != r.NodeID {
		return fmt.Errorf("%w: credential belongs to another device", ErrConflict)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin register: %w", err)
	}
	defer tx.Rollback()
	var owner string
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM devices WHERE node_id = ?`, r.NodeID).Scan(&owner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, `INSERT INTO devices VALUES (?, ?, ?, ?, ?)`, r.NodeID, c.userID, r.Name, r.Platform, s.stamp())
	case err != nil:
	case owner != c.userID:
		return fmt.Errorf("%w: device belongs to another user", ErrConflict)
	default:
		_, err = tx.ExecContext(ctx, `UPDATE devices SET name = ?, platform = ? WHERE node_id = ?`, r.Name, r.Platform, r.NodeID)
	}
	if err != nil {
		return fmt.Errorf("register device: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE credentials SET node_id = ? WHERE hash = ?`, r.NodeID, c.credHash); err != nil {
		return fmt.Errorf("bind credential: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit register: %w", err)
	}
	return nil
}

// Token signs a short-lived identity token bound to the caller's registered device.
func (s *Server) Token(ctx context.Context, cred string) (protocol.TokenResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.TokenResponse{}, err
	}
	if c.nodeID == "" {
		return protocol.TokenResponse{}, ErrNotJoined
	}
	now := s.now()
	exp := now.Add(TokenTTL)
	tok := token.Sign(s.priv, token.Claims{User: c.userID, Device: c.nodeID, IssuedAt: now.Unix(), Expires: exp.Unix()})
	return protocol.TokenResponse{Token: tok, ExpiresAt: exp.UTC().Format(time.RFC3339)}, nil
}

// Devices lists the devices the caller may use; until sharing (M6) that is only their own.
func (s *Server) Devices(ctx context.Context, cred string) ([]protocol.ServerDevice, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT node_id, name, user_id, platform, registered_at FROM devices WHERE user_id = ? ORDER BY registered_at, node_id`, c.userID)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()
	out := []protocol.ServerDevice{}
	for rows.Next() {
		var d protocol.ServerDevice
		if err := rows.Scan(&d.DeviceID, &d.Name, &d.OwnerID, &d.Platform, &d.RegisteredAt); err != nil {
			return nil, fmt.Errorf("scan device: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// JoinCommand issues a join command for another device of the caller's user.
func (s *Server) JoinCommand(ctx context.Context, cred string) (protocol.JoinCommandResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.JoinCommandResponse{}, err
	}
	return s.newJoinCode(ctx, c.userID)
}

// DefaultDownloadURL pins new devices to the server's own release, so they install a compatible riftd.
func DefaultDownloadURL(version string) string {
	const releases = "https://github.com/jinglu99/rift/releases"
	if version == "" || version == "dev" {
		return releases + "/latest/download"
	}
	return releases + "/download/v" + version
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
