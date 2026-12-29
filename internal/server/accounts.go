package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"rift/internal/protocol"
)

type user struct {
	id, login, displayName, passwordHash string
	mustChange, admin, disabled          bool
}

const userColumns = `id, login, display_name, password_hash, must_change_password, is_admin, disabled_at IS NOT NULL`

func scanUser(row interface{ Scan(...any) error }) (user, error) {
	var u user
	err := row.Scan(&u.id, &u.login, &u.displayName, &u.passwordHash, &u.mustChange, &u.admin, &u.disabled)
	return u, err
}

func (u user) account() protocol.Account {
	return protocol.Account{UserID: u.id, Login: u.login, DisplayName: u.displayName, IsAdmin: u.admin, MustChangePassword: u.mustChange}
}

func (s *Server) userByID(ctx context.Context, id string) (user, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err != nil {
		return user{}, fmt.Errorf("find user: %w", err)
	}
	return u, nil
}

// Login turns a login and password, or a one-time login code, into a logged-in device.
func (s *Server) Login(ctx context.Context, req protocol.LoginRequest) (protocol.LoginResponse, error) {
	if err := validDevice(req.Device); err != nil {
		return protocol.LoginResponse{}, err
	}
	if req.Code != "" {
		return s.loginWithCode(ctx, req)
	}
	u, err := s.checkLogin(ctx, strings.TrimSpace(req.Login), req.Password)
	if err != nil {
		return protocol.LoginResponse{}, err
	}
	if req.RequireUser != "" && u.id != req.RequireUser {
		return protocol.LoginResponse{}, ErrOtherAccount
	}
	return s.newDevice(ctx, u, req.Device)
}

// checkLogin answers every failure the same way and always derives one key, so neither timing nor wording reveals whether a login exists.
func (s *Server) checkLogin(ctx context.Context, login, password string) (user, error) {
	now := s.now().Unix()
	allowed, err := s.reserveAttempt(ctx, login, now)
	if err != nil {
		return user{}, err
	}
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE login = ?`, login))
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return user{}, fmt.Errorf("find user: %w", err)
	}
	ph := s.dummyHash
	if found {
		ph = u.passwordHash
	}
	ok := s.checkPass(ph, password) && found
	if !allowed || !ok {
		return user{}, ErrBadLogin
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_failures WHERE login = ?`, login); err != nil {
		return user{}, fmt.Errorf("clear login failures: %w", err)
	}
	if u.disabled {
		return user{}, ErrDisabled
	}
	return u, nil
}

// reserveAttempt counts an attempt as failed before its password is checked, so parallel guesses cannot all slip in
// before the lock; a successful login clears the count. Attempts past MaxFailures while locked are refused.
func (s *Server) reserveAttempt(ctx context.Context, login string, now int64) (bool, error) {
	if login == "" {
		return true, nil
	}
	lock := now + int64(LockDuration/time.Second)
	var count int
	err := s.db.QueryRowContext(ctx, `INSERT INTO login_failures (login, failed_count, locked_until) VALUES (?, 1, CASE WHEN 1 >= ? THEN ? ELSE 0 END)
		ON CONFLICT(login) DO UPDATE SET
			failed_count = CASE WHEN locked_until > 0 AND locked_until <= ? THEN 1 ELSE failed_count + 1 END,
			locked_until = CASE
				WHEN locked_until > 0 AND locked_until <= ? THEN 0
				WHEN locked_until = 0 AND failed_count + 1 >= ? THEN ?
				ELSE locked_until END
		RETURNING failed_count`,
		login, MaxFailures, lock, now, now, MaxFailures, lock).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("record login attempt: %w", err)
	}
	return count <= MaxFailures, nil
}

func (s *Server) loginWithCode(ctx context.Context, req protocol.LoginRequest) (protocol.LoginResponse, error) {
	h := hash(req.Code)
	now := s.now().Unix()
	var userID string
	err := s.db.QueryRowContext(ctx,
		`UPDATE login_codes SET used_at = ? WHERE hash = ? AND used_at IS NULL AND expires_at > ? AND (? = '' OR user_id = ?) RETURNING user_id`,
		now, h, now, req.RequireUser, req.RequireUser).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) && req.RequireUser != "" {
		var other int
		if s.db.QueryRowContext(ctx, `SELECT 1 FROM login_codes WHERE hash = ? AND used_at IS NULL AND expires_at > ?`, h, now).Scan(&other) == nil {
			return protocol.LoginResponse{}, ErrOtherAccount
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.LoginResponse{}, ErrBadCode
	}
	if err != nil {
		return protocol.LoginResponse{}, fmt.Errorf("claim login code: %w", err)
	}
	u, err := s.userByID(ctx, userID)
	if err == nil && u.disabled {
		err = ErrDisabled
	}
	if err != nil {
		return protocol.LoginResponse{}, err
	}
	// A login code exists to add a headless server, whatever the client says.
	req.Device.Kind = protocol.KindServer
	resp, err := s.newDevice(ctx, u, req.Device)
	if err != nil {
		if _, rerr := s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE login_codes SET used_at = NULL WHERE hash = ?`, h); rerr != nil {
			log.Printf("release login code: %v", rerr)
		}
	}
	return resp, err
}

func validDevice(d protocol.LoginDevice) error {
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 128 {
		return badRequest("缺少设备名")
	}
	switch d.Kind {
	case protocol.KindComputer, protocol.KindServer, protocol.KindPhone:
	default:
		return badRequest("设备类型不对")
	}
	if _, err := verifyDevicePubkey(d.Pubkey); err != nil {
		return err
	}
	return nil
}

// newDevice issues a credential, for the record the same device has in the account or else for a new one, and a tailnet
// key when Tailscale is configured; otherwise devices connect through the relay (decision 0047).
func (s *Server) newDevice(ctx context.Context, u user, d protocol.LoginDevice) (protocol.LoginResponse, error) {
	if s.tailnet == nil && s.relay == nil {
		return protocol.LoginResponse{}, ErrNoTransport
	}
	var key string
	if s.tailnet != nil {
		tag := protocol.TagDevice
		if d.Kind == protocol.KindPhone {
			tag = protocol.TagClient
		}
		var err error
		key, err = s.tailnet.CreateAuthKey(ctx, []string{tag}, AuthKeyExpiry)
		if err != nil {
			return protocol.LoginResponse{}, fmt.Errorf("签发 tailnet 加入密钥失败：%w", err)
		}
	}
	id, err := s.endedRecord(ctx, u.id, d.Pubkey)
	if err != nil {
		return protocol.LoginResponse{}, err
	}
	cred := randomString(32)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.LoginResponse{}, fmt.Errorf("begin login: %w", err)
	}
	defer tx.Rollback()
	resumed, err := s.resumeDevice(ctx, tx, id, u.id, d)
	if err != nil {
		return protocol.LoginResponse{}, err
	}
	// The protocol stays 0 until the device reports its own with its first token; this server's may be another one.
	if !resumed {
		id = "d_" + randomString(9)
		if _, err := tx.ExecContext(ctx, `INSERT INTO devices (id, user_id, name, kind, platform, pubkey, protocol, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			id, u.id, strings.TrimSpace(d.Name), d.Kind, d.Platform, d.Pubkey, s.stamp(), s.stamp()); err != nil {
			return protocol.LoginResponse{}, fmt.Errorf("store device: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO credentials (hash, device_id, created_at) VALUES (?, ?, ?)`, hash(cred), id, s.stamp()); err != nil {
		return protocol.LoginResponse{}, fmt.Errorf("store credential: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return protocol.LoginResponse{}, fmt.Errorf("commit login: %w", err)
	}
	if resumed && s.relay != nil {
		// Devices that remember this one as removed refuse its tokens until they read the trust snapshot again.
		s.relay.NotifyTrustChanged()
	}
	return protocol.LoginResponse{DeviceID: id, DeviceCredential: cred, AuthKey: key, ServerPubkey: s.Pubkey(), Account: u.account()}, nil
}

// endedRecord finds the account's record of the device that has pubkey, logged out by the time it returns; "" if there is
// none. A record still logged in is one whose logout never reached the server. A device its owner removed starts afresh.
func (s *Server) endedRecord(ctx context.Context, userID, pubkey string) (string, error) {
	var id string
	var active bool
	err := s.db.QueryRowContext(ctx, `SELECT id, removed_at IS NULL FROM devices WHERE user_id = ? AND pubkey = ?
		AND (removed_at IS NULL OR logged_out = 1) ORDER BY removed_at IS NULL DESC, removed_at DESC LIMIT 1`, userID, pubkey).Scan(&id, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find device record: %w", err)
	}
	if active {
		if err := s.removeDevice(ctx, id, true); err != nil {
			return "", err
		}
	}
	return id, nil
}

// resumeDevice makes the logged-out record id current again, unless something else ended it meanwhile. A chosen name
// stays unless another device took it (decision 0109).
func (s *Server) resumeDevice(ctx context.Context, tx *sql.Tx, id, userID string, d protocol.LoginDevice) (bool, error) {
	if id == "" {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET name_custom = 0 WHERE id = ? AND EXISTS (SELECT 1 FROM devices o
		WHERE o.user_id = ? AND o.id != devices.id AND o.removed_at IS NULL AND o.name = devices.name COLLATE NOCASE)`, id, userID); err != nil {
		return false, fmt.Errorf("check device name: %w", err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE devices SET removed_at = NULL, logged_out = 0, tailnet_node_id = '', kind = ?, platform = ?, protocol = 0,
		last_seen_at = ?, name = CASE WHEN name_custom = 0 THEN ? ELSE name END WHERE id = ? AND logged_out = 1`,
		d.Kind, d.Platform, s.stamp(), strings.TrimSpace(d.Name), id)
	if err != nil {
		return false, fmt.Errorf("resume device: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// InviteLink is where an invite is opened: the server's own web page, also accepted by the Rift login screen.
func (s *Server) inviteLink(code string) string { return s.publicURL + "/invite/" + code }

// CreateInvite lets an admin invite someone by display name; the link works once, for 7 days.
func (s *Server) CreateInvite(ctx context.Context, cred string, req protocol.CreateInviteRequest) (protocol.InviteResponse, error) {
	c, err := s.admin(ctx, cred)
	if err != nil {
		return protocol.InviteResponse{}, err
	}
	name := strings.TrimSpace(req.DisplayName)
	if name == "" || len([]rune(name)) > 64 {
		return protocol.InviteResponse{}, badRequest("请填对方的名字（最多 64 个字）")
	}
	code := randomString(18)
	exp := s.now().Add(InviteTTL)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO invites (hash, display_name, created_by, expires_at) VALUES (?, ?, ?, ?)`,
		hash(code), name, c.userID, exp.Unix()); err != nil {
		return protocol.InviteResponse{}, fmt.Errorf("store invite: %w", err)
	}
	return protocol.InviteResponse{Link: s.inviteLink(code), ExpiresAt: exp.UTC().Format(time.RFC3339)}, nil
}

// InviteName returns who an unused, unexpired invite is for, for the web page.
func (s *Server) InviteName(ctx context.Context, code string) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT display_name FROM invites WHERE hash = ? AND used_at IS NULL AND expires_at > ?`,
		hash(code), s.now().Unix()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBadInvite
	}
	if err != nil {
		return "", fmt.Errorf("find invite: %w", err)
	}
	return name, nil
}

// AcceptInvite creates the account and, when the request names a device, logs it in; the invite is spent only on success.
func (s *Server) AcceptInvite(ctx context.Context, code string, req protocol.AcceptInviteRequest) (protocol.AcceptInviteResponse, error) {
	login := strings.TrimSpace(req.Login)
	if err := errors.Join(validLogin(login), validPassword(req.Password)); err != nil {
		return protocol.AcceptInviteResponse{}, err
	}
	if req.Device != nil {
		if err := validDevice(*req.Device); err != nil {
			return protocol.AcceptInviteResponse{}, err
		}
	}
	h := hash(code)
	now := s.now().Unix()
	var name string
	err := s.db.QueryRowContext(ctx,
		`UPDATE invites SET used_at = ? WHERE hash = ? AND used_at IS NULL AND expires_at > ? RETURNING display_name`,
		now, h, now).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.AcceptInviteResponse{}, ErrBadInvite
	}
	if err != nil {
		return protocol.AcceptInviteResponse{}, fmt.Errorf("claim invite: %w", err)
	}
	id, err := s.createUser(ctx, login, name, req.Password, false)
	if err != nil {
		if _, rerr := s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE invites SET used_at = NULL WHERE hash = ?`, h); rerr != nil {
			log.Printf("release invite: %v", rerr)
		}
		return protocol.AcceptInviteResponse{}, err
	}
	u, err := s.userByID(ctx, id)
	if err != nil {
		return protocol.AcceptInviteResponse{}, err
	}
	out := protocol.AcceptInviteResponse{Account: u.account()}
	if req.Device != nil {
		// The account exists now; if the device step fails the user can still log in normally.
		resp, err := s.newDevice(ctx, u, *req.Device)
		if err != nil {
			return out, err
		}
		out.Login = &resp
	}
	return out, nil
}

func (s *Server) Account(ctx context.Context, cred string) (protocol.Account, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.Account{}, err
	}
	u, err := s.userByID(ctx, c.userID)
	return u.account(), err
}

// ChangePassword needs the old password; devices already logged in stay logged in.
func (s *Server) ChangePassword(ctx context.Context, cred string, req protocol.ChangePasswordRequest) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	if err := validPassword(req.NewPassword); err != nil {
		return err
	}
	u, err := s.userByID(ctx, c.userID)
	if err != nil {
		return err
	}
	if !checkPassword(u.passwordHash, req.OldPassword) {
		return ErrWrongPass
	}
	if err := s.setPassword(ctx, u.id, req.NewPassword, false); err != nil {
		return err
	}
	return s.dropWebSessions(ctx, u.id, c.webSession)
}

func (s *Server) setPassword(ctx context.Context, userID, password string, mustChange bool) error {
	ph, err := hashPassword(password, s.iter)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = ? WHERE id = ?`, ph, mustChange, userID); err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	return nil
}

// Users lists the other active accounts, for choosing whom to share with.
func (s *Server) Users(ctx context.Context, cred string) ([]protocol.UserSummary, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, login, display_name FROM users WHERE disabled_at IS NULL AND id != ? ORDER BY login`, c.userID)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()
	out := []protocol.UserSummary{}
	for rows.Next() {
		var u protocol.UserSummary
		if err := rows.Scan(&u.UserID, &u.Login, &u.DisplayName); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Server) admin(ctx context.Context, cred string) (caller, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return caller{}, err
	}
	if !c.admin {
		return caller{}, ErrForbidden
	}
	return c, nil
}

func (s *Server) AdminUsers(ctx context.Context, cred string) ([]protocol.AdminUser, error) {
	if _, err := s.admin(ctx, cred); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.login, u.display_name, u.is_admin, u.disabled_at IS NOT NULL, u.must_change_password, u.created_at,
		(SELECT COUNT(*) FROM devices d WHERE d.user_id = u.id AND d.removed_at IS NULL)
		FROM users u ORDER BY u.created_at, u.login`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()
	out := []protocol.AdminUser{}
	for rows.Next() {
		var u protocol.AdminUser
		if err := rows.Scan(&u.UserID, &u.Login, &u.DisplayName, &u.IsAdmin, &u.Disabled, &u.MustChangePassword, &u.CreatedAt, &u.Devices); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetDisabled stops or restores an account; stopping it also removes all its devices, so it must log in again after restore.
func (s *Server) SetDisabled(ctx context.Context, cred, userID string, disabled bool) error {
	c, err := s.admin(ctx, cred)
	if err != nil {
		return err
	}
	if userID == c.userID {
		return badRequest("不能停用自己")
	}
	if _, err := s.userByID(ctx, userID); err != nil {
		return &Error{404, "找不到这个用户"}
	}
	if !disabled {
		_, err := s.db.ExecContext(ctx, `UPDATE users SET disabled_at = NULL WHERE id = ?`, userID)
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET disabled_at = ? WHERE id = ? AND disabled_at IS NULL`, s.now().Unix(), userID); err != nil {
		return fmt.Errorf("disable user: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM devices WHERE user_id = ? AND removed_at IS NULL`, userID)
	if err != nil {
		return fmt.Errorf("list devices: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("scan device: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.removeDevice(ctx, id, false); err != nil {
			return err
		}
	}
	// Devices that had logged out before are gone for good too, with the shares kept for them.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM shares WHERE device_id IN (SELECT id FROM devices WHERE user_id = ? AND logged_out = 1)`, userID); err != nil {
		return fmt.Errorf("drop shares of logged-out devices: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE devices SET logged_out = 0 WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("forget logged-out devices: %w", err)
	}
	if err := s.dropWebSessions(ctx, userID, ""); err != nil {
		return err
	}
	if s.relay != nil {
		s.relay.KickUser(userID)
		s.relay.NotifyTrustChanged()
	}
	return nil
}

// ResetPassword gives the account a temporary password it must change after the next login.
func (s *Server) ResetPassword(ctx context.Context, cred, userID string) (protocol.ResetPasswordResponse, error) {
	if _, err := s.admin(ctx, cred); err != nil {
		return protocol.ResetPasswordResponse{}, err
	}
	if _, err := s.userByID(ctx, userID); err != nil {
		return protocol.ResetPasswordResponse{}, &Error{404, "找不到这个用户"}
	}
	tmp := randomString(9)
	if err := s.setPassword(ctx, userID, tmp, true); err != nil {
		return protocol.ResetPasswordResponse{}, err
	}
	if err := s.dropWebSessions(ctx, userID, ""); err != nil {
		return protocol.ResetPasswordResponse{}, err
	}
	// A reset also lifts a lock, otherwise the admin's help would not work for 15 minutes.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_failures WHERE login = (SELECT login FROM users WHERE id = ?)`, userID); err != nil {
		return protocol.ResetPasswordResponse{}, fmt.Errorf("clear login failures: %w", err)
	}
	return protocol.ResetPasswordResponse{TemporaryPassword: tmp}, nil
}
