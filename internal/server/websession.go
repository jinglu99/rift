package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"rift/internal/protocol"
)

const (
	// GatewayDeviceID is the device ID the web gateway presents to riftd; it is not a row in devices (decision 0076).
	GatewayDeviceID = protocol.WebGatewayDeviceID
	WebSessionTTL   = 30 * 24 * time.Hour
	kindWeb         = "web"
)

var ErrWebSession = &Error{401, "网页登录已失效，请重新登录"}

type webCallerKey struct{}

// withWebCaller lets the gateway run the device-credential handlers as the session's user; nothing outside the gateway sets it.
func withWebCaller(ctx context.Context, c caller) context.Context {
	return context.WithValue(ctx, webCallerKey{}, c)
}

func webCallerFrom(ctx context.Context) (caller, bool) {
	c, ok := ctx.Value(webCallerKey{}).(caller)
	return c, ok
}

// WebLogin checks the password like a device login and opens a browser session; the returned secret goes only into the cookie.
func (s *Server) WebLogin(ctx context.Context, login, password string) (string, error) {
	u, err := s.checkLogin(ctx, strings.TrimSpace(login), password)
	if err != nil {
		return "", err
	}
	secret := randomString(32)
	now := s.now()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO web_sessions (hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		hash(secret), u.id, now.Unix(), now.Add(WebSessionTTL).Unix()); err != nil {
		return "", fmt.Errorf("create web session: %w", err)
	}
	return secret, nil
}

// webSession resolves a live session and slides its expiry; the caller acts as the gateway device of that user.
func (s *Server) webSession(ctx context.Context, secret string) (caller, error) {
	if secret == "" {
		return caller{}, ErrWebSession
	}
	now := s.now()
	c := caller{deviceID: GatewayDeviceID, kind: kindWeb, webSession: hash(secret)}
	var exp int64
	err := s.db.QueryRowContext(ctx, `SELECT w.user_id, w.expires_at, u.is_admin FROM web_sessions w JOIN users u ON u.id = w.user_id
		WHERE w.hash = ? AND w.expires_at > ? AND u.disabled_at IS NULL`, c.webSession, now.Unix()).Scan(&c.userID, &exp, &c.admin)
	if errors.Is(err, sql.ErrNoRows) {
		return caller{}, ErrWebSession
	}
	if err != nil {
		return caller{}, fmt.Errorf("find web session: %w", err)
	}
	// Writing on every request would serialize reads behind SQLite's lock; once an hour is enough for a 30-day window.
	if next := now.Add(WebSessionTTL).Unix(); next-exp > int64(time.Hour/time.Second) {
		if _, err := s.db.ExecContext(ctx, `UPDATE web_sessions SET expires_at = ? WHERE hash = ?`, next, c.webSession); err != nil {
			return caller{}, fmt.Errorf("extend web session: %w", err)
		}
	}
	return c, nil
}

// webSessionLives fails once the session with this hash ended; asking does not extend it.
func (s *Server) webSessionLives(ctx context.Context, hash string) error {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM web_sessions w JOIN users u ON u.id = w.user_id
		WHERE w.hash = ? AND w.expires_at > ? AND u.disabled_at IS NULL`, hash, s.now().Unix()).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWebSession
	}
	return err
}

// WebLogout ends one browser session.
func (s *Server) WebLogout(ctx context.Context, secret string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM web_sessions WHERE hash = ?`, hash(secret)); err != nil {
		return fmt.Errorf("delete web session: %w", err)
	}
	return nil
}

// dropWebSessions ends a user's browser sessions except keepHash, and closes the gateway's connections when none remain.
func (s *Server) dropWebSessions(ctx context.Context, userID, keepHash string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id = ? AND hash != ?`, userID, keepHash); err != nil {
		return fmt.Errorf("drop web sessions: %w", err)
	}
	if keepHash == "" && s.gateway != nil {
		s.gateway.release(userID)
	}
	return nil
}
