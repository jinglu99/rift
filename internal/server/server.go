// Package server implements rift-server: accounts, devices, sharing, tailnet keys and policy, identity tokens.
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
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
	"rift/internal/server/preview"
	"rift/internal/store"
)

const (
	TokenTTL      = 24 * time.Hour
	AuthKeyExpiry = time.Hour
	InviteTTL     = 7 * 24 * time.Hour
	LoginCodeTTL  = 10 * time.Minute
	MaxFailures   = 5
	LockDuration  = 15 * time.Minute
)

// Accounts live in a new database file: the join-code era server.db is deliberately left behind (accounts-and-devices.md 10).
var migrations = []string{
	`CREATE TABLE users (id TEXT PRIMARY KEY, login TEXT NOT NULL UNIQUE COLLATE NOCASE, display_name TEXT NOT NULL,
		password_hash TEXT NOT NULL, must_change_password INTEGER NOT NULL DEFAULT 0, is_admin INTEGER NOT NULL DEFAULT 0,
		disabled_at INTEGER, created_at TEXT NOT NULL);
	CREATE TABLE invites (hash TEXT PRIMARY KEY, display_name TEXT NOT NULL, created_by TEXT NOT NULL REFERENCES users(id),
		expires_at INTEGER NOT NULL, used_at INTEGER);
	CREATE TABLE login_codes (hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
		expires_at INTEGER NOT NULL, used_at INTEGER);
	CREATE TABLE devices (id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id), name TEXT NOT NULL,
		kind TEXT NOT NULL, platform TEXT NOT NULL, tailnet_node_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL,
		last_seen_at TEXT NOT NULL, removed_at INTEGER);
	CREATE INDEX devices_user ON devices(user_id);
	CREATE TABLE credentials (hash TEXT PRIMARY KEY, device_id TEXT NOT NULL REFERENCES devices(id),
		created_at TEXT NOT NULL, revoked_at INTEGER);
	CREATE TABLE shares (device_id TEXT NOT NULL REFERENCES devices(id), user_id TEXT NOT NULL REFERENCES users(id),
		workdirs TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY (device_id, user_id));
	CREATE TABLE login_failures (login TEXT PRIMARY KEY COLLATE NOCASE, failed_count INTEGER NOT NULL, locked_until INTEGER NOT NULL);
	CREATE TABLE node_deletions (node_id TEXT PRIMARY KEY, attempts INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '');`,
	`ALTER TABLE devices ADD COLUMN pubkey TEXT NOT NULL DEFAULT '';
	ALTER TABLE devices ADD COLUMN protocol INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE relay_usage (day TEXT NOT NULL, user_id TEXT NOT NULL, bytes_up INTEGER NOT NULL DEFAULT 0, bytes_down INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (day, user_id));`,
	`CREATE TABLE delegations (user_id TEXT NOT NULL REFERENCES users(id), exec_device_id TEXT NOT NULL REFERENCES devices(id),
		agent_device_id TEXT NOT NULL REFERENCES devices(id), created_at TEXT NOT NULL, expires_at INTEGER NOT NULL,
		PRIMARY KEY (user_id, exec_device_id, agent_device_id));
	CREATE INDEX delegations_agent ON delegations(agent_device_id);`,
	`CREATE TABLE account_providers (user_id TEXT NOT NULL REFERENCES users(id), id TEXT NOT NULL, kind TEXT NOT NULL, name TEXT NOT NULL,
		base_url TEXT NOT NULL, models_json TEXT NOT NULL, home_device_id TEXT NOT NULL, revision INTEGER NOT NULL, updated_at TEXT NOT NULL,
		deleted_at INTEGER, PRIMARY KEY (user_id, id));
	CREATE TABLE provider_device_routes (user_id TEXT NOT NULL REFERENCES users(id), provider_id TEXT NOT NULL, device_id TEXT NOT NULL,
		mode TEXT NOT NULL, via_device_id TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL, PRIMARY KEY (user_id, provider_id, device_id));`,
	`CREATE TABLE web_sessions (hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id),
		created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL);
	CREATE INDEX web_sessions_user ON web_sessions(user_id);`,
	`CREATE TABLE account_agent_profiles (user_id TEXT NOT NULL REFERENCES users(id), id TEXT NOT NULL, name TEXT NOT NULL,
		agent TEXT NOT NULL, provider_id TEXT NOT NULL, model TEXT NOT NULL, effort TEXT NOT NULL, revision INTEGER NOT NULL,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL, deleted_at INTEGER, PRIMARY KEY (user_id, id));`,
	`ALTER TABLE devices ADD COLUMN name_custom INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE account_providers ADD COLUMN key_revision INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE account_providers ADD COLUMN key_cleared INTEGER NOT NULL DEFAULT 0;`,
	`CREATE TABLE account_agent_prefs (user_id TEXT NOT NULL REFERENCES users(id), agent TEXT NOT NULL, default_provider_id TEXT NOT NULL,
		default_model TEXT NOT NULL, default_effort TEXT NOT NULL, hidden_models_json TEXT NOT NULL, revision INTEGER NOT NULL,
		updated_at TEXT NOT NULL, PRIMARY KEY (user_id, agent));`,
	`DROP TABLE account_agent_profiles;`,
	`ALTER TABLE devices ADD COLUMN logged_out INTEGER NOT NULL DEFAULT 0;`,
	`CREATE TABLE account_env_vars (user_id TEXT NOT NULL REFERENCES users(id), id TEXT NOT NULL, name TEXT NOT NULL COLLATE NOCASE,
		note TEXT NOT NULL, device_ids_json TEXT NOT NULL, revision INTEGER NOT NULL, write_id TEXT NOT NULL, updated_at TEXT NOT NULL,
		deleted_at INTEGER, PRIMARY KEY (user_id, id));
	CREATE UNIQUE INDEX account_env_vars_name ON account_env_vars(user_id, name) WHERE deleted_at IS NULL;
	CREATE TABLE account_env_var_devices (user_id TEXT NOT NULL REFERENCES users(id), var_id TEXT NOT NULL, device_id TEXT NOT NULL,
		revision INTEGER NOT NULL, PRIMARY KEY (user_id, var_id, device_id));`,
	`ALTER TABLE account_env_vars ADD COLUMN kind TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE account_providers ADD COLUMN key_header TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE account_providers ADD COLUMN direct_default INTEGER NOT NULL DEFAULT 0;`,
	`ALTER TABLE account_providers ADD COLUMN sharing TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE account_providers ADD COLUMN protocols_json TEXT NOT NULL DEFAULT 'null';`,
}

// Tailnet issues auth keys and deletes nodes: the Tailscale API client in production, a fake in tests.
type Tailnet interface {
	CreateAuthKey(ctx context.Context, tags []string, expiry time.Duration) (string, error)
	DeleteDevice(ctx context.Context, nodeID string) error
}

type Options struct {
	DataDir string
	// PublicURL is how devices and browsers reach this server; it goes into invite links and install commands.
	PublicURL string
	// DownloadURL is the release directory install.sh and riftd are fetched from; see DefaultDownloadURL.
	DownloadURL string
	Tailnet     Tailnet
	Now         func() time.Time
	// PasswordIterations overrides PasswordIterations; only tests lower it.
	PasswordIterations int
	// RelayDisabled turns off rift-server's WebSocket relay (default false = relay enabled, decision 0052).
	RelayDisabled bool
	// RelayOptions customizes relay hub limits or timeouts (tests only).
	RelayOptions func(*relay.HubOptions)
	// WebDisabled turns off the web app and its gateway (decision 0076).
	WebDisabled bool
	// PreviewDisabled turns off showing pages served on devices through this server (decision 0168).
	PreviewDisabled bool
}

type Server struct {
	db        *sql.DB
	priv      ed25519.PrivateKey
	pub       ed25519.PublicKey
	publicURL string
	download  string
	tailnet   Tailnet
	relay     *relay.Hub
	gateway   *gateway
	web       bool
	previews  *preview.Manager
	stopGW    context.CancelFunc
	now       func() time.Time
	iter      int
	// dummyHash is checked when a login does not exist, so that answer takes as long as a wrong password.
	dummyHash string
	// checkPass is checkPassword; tests wrap it to see that every login attempt derives a key.
	checkPass func(hash, password string) bool
}

// Error is a failure with the status and the user-facing message the HTTP layer sends; it never carries a secret.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

var (
	ErrUnauthorized = &Error{http.StatusUnauthorized, "这台设备的登录已失效，请重新登录"}
	ErrBadLogin     = &Error{http.StatusUnauthorized, "登录名或密码不对"}
	ErrBadCode      = &Error{http.StatusUnauthorized, "登录码无效或已过期，请重新生成"}
	ErrBadInvite    = &Error{http.StatusUnauthorized, "邀请链接无效或已过期，请找管理员重新邀请"}
	ErrDisabled     = &Error{http.StatusForbidden, "这个账号已被停用，请联系管理员"}
	ErrForbidden    = &Error{http.StatusForbidden, "没有权限做这个操作"}
	ErrWrongPass    = &Error{http.StatusForbidden, "原密码不对"}
	ErrNotFound     = &Error{http.StatusNotFound, "找不到这台设备"}
	ErrLoginTaken   = &Error{http.StatusConflict, "这个登录名已经有人用了"}
	ErrOtherAccount = &Error{http.StatusConflict, "这是另一个账号的登录"}
	ErrNodeTaken    = &Error{http.StatusConflict, "这台设备已经属于别的登录"}
	ErrNotJoined    = &Error{http.StatusConflict, "设备还没有接入 tailnet"}
	ErrNoTailnet    = &Error{http.StatusServiceUnavailable, "服务端没有配置 Tailscale OAuth client"}
	ErrNoTransport  = &Error{http.StatusServiceUnavailable, "服务端既没有启用中转也没有配置 Tailscale，无法登录设备"}
)

func badRequest(msg string) error { return &Error{http.StatusBadRequest, msg} }

func Open(ctx context.Context, o Options) (*Server, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.DownloadURL == "" {
		o.DownloadURL = DefaultDownloadURL("")
	}
	if o.PasswordIterations == 0 {
		o.PasswordIterations = PasswordIterations
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	priv, err := loadKey(filepath.Join(o.DataDir, "signing.key"))
	if err != nil {
		return nil, err
	}
	dummy, err := hashPassword(randomString(12), o.PasswordIterations)
	if err != nil {
		return nil, err
	}
	db, err := store.OpenSQLite(ctx, filepath.Join(o.DataDir, "accounts.db"), migrations, "rift-server")
	if err != nil {
		return nil, err
	}
	s := &Server{db: db, priv: priv, pub: priv.Public().(ed25519.PublicKey),
		publicURL: strings.TrimRight(o.PublicURL, "/"), download: strings.TrimRight(o.DownloadURL, "/"),
		tailnet: o.Tailnet, now: o.Now, iter: o.PasswordIterations, dummyHash: dummy, checkPass: checkPassword}
	if !o.RelayDisabled {
		ropt := relay.HubOptions{
			Authenticate: func(ctx context.Context, cred string) (relay.Caller, error) {
				c, err := s.authenticate(ctx, cred)
				if errors.Is(err, ErrUnauthorized) {
					return relay.Caller{}, relay.ErrUnauthorized
				}
				if err != nil {
					return relay.Caller{}, err
				}
				return relay.Caller{DeviceID: c.deviceID, UserID: c.userID, Kind: c.kind}, nil
			},
			AuthorizeDial: s.authorizeRelayDial,
			RecordUsage: func(userID string, up, down int64) {
				_ = s.recordRelayUsage(context.Background(), userID, up, down)
			},
			Now: o.Now,
		}
		if o.RelayOptions != nil {
			o.RelayOptions(&ropt)
		}
		s.relay = relay.NewHub(ropt)
	}
	s.web = !o.WebDisabled
	if s.web || !o.PreviewDisabled {
		gw, err := newGateway(s)
		if err != nil {
			db.Close()
			return nil, err
		}
		gctx, cancel := context.WithCancel(context.Background())
		s.gateway, s.stopGW = gw, cancel
		go gw.run(gctx)
		if !o.PreviewDisabled {
			s.previews = preview.New(o.Now)
			go s.previews.Run(gctx)
		}
	}
	return s, nil
}

func (s *Server) Close() error {
	if s.gateway != nil {
		s.stopGW()
		if s.previews != nil {
			s.previews.Close()
		}
		s.gateway.close()
	}
	if s.relay != nil {
		s.relay.Close()
	}
	return s.db.Close()
}

// ServerInfo reports which transports this rift-server supports (decision 0047).
func (s *Server) ServerInfo() protocol.ServerInfo {
	return protocol.ServerInfo{
		Protocol: protocol.Version,
		Tailnet:  s.tailnet != nil,
		Relay:    s.relay != nil,
	}
}

// RelayHub exposes the relay hub for tests.
func (s *Server) RelayHub() *relay.Hub { return s.relay }

// verifyDevicePubkey validates that pub is a base64url Ed25519 public key.
func verifyDevicePubkey(pub string) (ed25519.PublicKey, error) {
	k, err := peerlink.DecodePubkey(pub)
	if err != nil {
		return nil, badRequest("缺少有效的设备公钥")
	}
	return k, nil
}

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

var loginPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

func validLogin(login string) error {
	if !loginPattern.MatchString(login) {
		return badRequest("登录名要 3–32 位，只能用字母、数字、下划线和连字符")
	}
	return nil
}

// Init creates the admin account; it refuses once any admin exists.
func (s *Server) Init(ctx context.Context, login, password string) error {
	login = strings.TrimSpace(login)
	var existing string
	err := s.db.QueryRowContext(ctx, `SELECT login FROM users WHERE is_admin = 1 LIMIT 1`).Scan(&existing)
	if err == nil {
		return fmt.Errorf("服务端已经初始化过，管理员是 %s", existing)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find admin: %w", err)
	}
	if err := errors.Join(validLogin(login), validPassword(password)); err != nil {
		return err
	}
	_, err = s.createUser(ctx, login, login, password, true)
	return err
}

func (s *Server) createUser(ctx context.Context, login, displayName, password string, admin bool) (string, error) {
	ph, err := hashPassword(password, s.iter)
	if err != nil {
		return "", err
	}
	id := "u_" + randomString(9)
	_, err = s.db.ExecContext(ctx, `INSERT INTO users (id, login, display_name, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, login, displayName, ph, admin, s.stamp())
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return "", ErrLoginTaken
	}
	if err != nil {
		return "", fmt.Errorf("create user: %w", err)
	}
	return id, nil
}

// DefaultDownloadURL pins new devices to the release the server was built for, so they install a compatible riftd.
func DefaultDownloadURL(tag string) string {
	const releases = "https://github.com/jinglu99/rift/releases"
	if tag == "" {
		return releases + "/latest/download"
	}
	return releases + "/download/" + tag
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
