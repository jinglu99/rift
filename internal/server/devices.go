package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
	"rift/internal/token"
)

type caller struct {
	deviceID, userID, nodeID, kind, pubkey string
	admin                                  bool
	// webSession is the session hash when the gateway acts for a browser (decision 0076).
	webSession string
}

// authenticate accepts a credential only while it is unrevoked, its device unremoved and its account enabled.
func (s *Server) authenticate(ctx context.Context, cred string) (caller, error) {
	if cred == "" {
		if c, ok := webCallerFrom(ctx); ok {
			return c, nil
		}
		return caller{}, ErrUnauthorized
	}
	var c caller
	err := s.db.QueryRowContext(ctx, `SELECT d.id, d.user_id, d.tailnet_node_id, d.kind, d.pubkey, u.is_admin
		FROM credentials c JOIN devices d ON d.id = c.device_id JOIN users u ON u.id = d.user_id
		WHERE c.hash = ? AND c.revoked_at IS NULL AND d.removed_at IS NULL AND u.disabled_at IS NULL`, hash(cred)).
		Scan(&c.deviceID, &c.userID, &c.nodeID, &c.kind, &c.pubkey, &c.admin)
	if errors.Is(err, sql.ErrNoRows) {
		return caller{}, ErrUnauthorized
	}
	if err != nil {
		return caller{}, fmt.Errorf("find credential: %w", err)
	}
	return c, nil
}

func (s *Server) touch(ctx context.Context, deviceID string) {
	if _, err := s.db.ExecContext(ctx, `UPDATE devices SET last_seen_at = ? WHERE id = ?`, s.stamp(), deviceID); err != nil {
		log.Printf("update last seen: %v", err)
	}
}

// Register binds the device to its tailnet node, once tsnet is up; name and platform may change later.
func (s *Server) Register(ctx context.Context, cred string, r protocol.RegisterDeviceRequest) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	if r.NodeID == "" {
		return badRequest("缺少 node_id")
	}
	if c.nodeID != "" && c.nodeID != r.NodeID {
		return ErrNodeTaken
	}
	var other string
	err = s.db.QueryRowContext(ctx, `SELECT id FROM devices WHERE tailnet_node_id = ? AND removed_at IS NULL AND id != ?`, r.NodeID, c.deviceID).Scan(&other)
	if err == nil {
		return ErrNodeTaken
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find node: %w", err)
	}
	q := `UPDATE devices SET tailnet_node_id = ?, last_seen_at = ? WHERE id = ?`
	args := []any{r.NodeID, s.stamp(), c.deviceID}
	if name := strings.TrimSpace(r.Name); name != "" {
		// A name chosen in the device page stays; the hostname only fills the name in until then (decision 0109).
		q = `UPDATE devices SET tailnet_node_id = ?, last_seen_at = ?, name = CASE WHEN name_custom = 0 THEN ? ELSE name END, platform = ? WHERE id = ?`
		args = []any{r.NodeID, s.stamp(), name, r.Platform, c.deviceID}
	}
	if _, err := s.db.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("register device: %w", err)
	}
	return nil
}

// Token signs a 24-hour identity token bound to the caller's device public key (decision 0049).
func (s *Server) Token(ctx context.Context, cred string) (protocol.TokenResponse, error) {
	return s.TokenWithProtocol(ctx, cred, 0)
}

// TokenWithProtocol signs a token and optionally records the caller's reported protocol version.
func (s *Server) TokenWithProtocol(ctx context.Context, cred string, protoVer int) (protocol.TokenResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.TokenResponse{}, err
	}
	pub, err := peerlink.DecodePubkey(c.pubkey)
	if err != nil {
		// Pre-M4.6 device records without a pubkey cannot obtain tokens (relay-and-connectivity.md 9.4).
		return protocol.TokenResponse{}, ErrUnauthorized
	}
	if protoVer > 0 {
		_, _ = s.db.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, protocol = ? WHERE id = ?`, s.stamp(), protoVer, c.deviceID)
	} else {
		s.touch(ctx, c.deviceID)
	}
	now := s.now()
	exp := now.Add(TokenTTL)
	tok := token.Sign(s.priv, token.Claims{
		User:     c.userID,
		Device:   c.deviceID,
		Key:      token.KeyHash(pub),
		Node:     c.nodeID,
		IssuedAt: now.Unix(),
		Expires:  exp.Unix(),
	})
	return protocol.TokenResponse{Token: tok, ExpiresAt: exp.UTC().Format(time.RFC3339)}, nil
}

// TailnetKey issues a single-use auth key for an already logged-in device when the server supports tailnet (decision 0047).
func (s *Server) TailnetKey(ctx context.Context, cred string) (protocol.TailnetKeyResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.TailnetKeyResponse{}, err
	}
	if s.tailnet == nil {
		return protocol.TailnetKeyResponse{}, ErrNoTailnet
	}
	tag := protocol.TagDevice
	if c.kind == protocol.KindPhone {
		tag = protocol.TagClient
	}
	key, err := s.tailnet.CreateAuthKey(ctx, []string{tag}, AuthKeyExpiry)
	if err != nil {
		return protocol.TailnetKeyResponse{}, fmt.Errorf("签发 tailnet 加入密钥失败：%w", err)
	}
	return protocol.TailnetKeyResponse{AuthKey: key}, nil
}

// Trust is the snapshot a device checks remote requests against.
func (s *Server) Trust(ctx context.Context, cred string) (protocol.Trust, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.Trust{}, err
	}
	s.touch(ctx, c.deviceID)
	out := protocol.Trust{OwnerID: c.userID, RemovedDevices: []string{}, DisabledUsers: []string{}}
	if out.Shares, err = s.shares(ctx, c.deviceID); err != nil {
		return protocol.Trust{}, err
	}
	since := s.now().Add(-TokenTTL - time.Hour).Unix()
	if out.RemovedDevices, err = s.strings(ctx, `SELECT id FROM devices WHERE removed_at > ? ORDER BY id`, since); err != nil {
		return protocol.Trust{}, err
	}
	if out.DisabledUsers, err = s.strings(ctx, `SELECT id FROM users WHERE disabled_at IS NOT NULL ORDER BY id`); err != nil {
		return protocol.Trust{}, err
	}
	if out.Delegations, err = s.validDelegations(ctx, c.deviceID); err != nil {
		return protocol.Trust{}, err
	}
	out.IssuedAtMS = s.now().UnixMilli()
	return out, nil
}

func (s *Server) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Devices lists every device logged in to the caller's account, phones included.
func (s *Server) Devices(ctx context.Context, cred string) ([]protocol.AccountDevice, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, platform, tailnet_node_id, created_at, last_seen_at
		FROM devices WHERE user_id = ? AND removed_at IS NULL ORDER BY created_at, rowid`, c.userID)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()
	out := []protocol.AccountDevice{}
	for rows.Next() {
		var d protocol.AccountDevice
		if err := rows.Scan(&d.DeviceID, &d.Name, &d.Kind, &d.Platform, &d.NodeID, &d.CreatedAt, &d.LastSeenAt); err != nil {
			return nil, fmt.Errorf("scan device: %w", err)
		}
		d.Current = d.DeviceID == c.deviceID
		out = append(out, d)
	}
	return out, rows.Err()
}

// RemoveDevice removes any device of the caller's own account, the caller's included (that is logging out).
func (s *Server) RemoveDevice(ctx context.Context, cred, deviceID string) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	var owner string
	err = s.db.QueryRowContext(ctx, `SELECT user_id FROM devices WHERE id = ? AND removed_at IS NULL`, deviceID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) || err == nil && owner != c.userID {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("find device: %w", err)
	}
	return s.removeDevice(ctx, deviceID, false)
}

// maxDeviceNameLen keeps a device name readable where it is picked (decision 0109).
const maxDeviceNameLen = 40

// RenameDevice gives one of the caller's own devices the name it shows everywhere from then on; registering no longer overwrites it.
func (s *Server) RenameDevice(ctx context.Context, cred, deviceID, name string) (protocol.AccountDevice, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.AccountDevice{}, err
	}
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n == 0 || n > maxDeviceNameLen {
		return protocol.AccountDevice{}, badRequest(fmt.Sprintf("设备名要 1–%d 个字符", maxDeviceNameLen))
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return protocol.AccountDevice{}, badRequest("设备名里不能有控制字符")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.AccountDevice{}, fmt.Errorf("begin rename: %w", err)
	}
	defer tx.Rollback()
	var owner string
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM devices WHERE id = ? AND removed_at IS NULL`, deviceID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) || err == nil && owner != c.userID {
		return protocol.AccountDevice{}, ErrNotFound
	}
	if err != nil {
		return protocol.AccountDevice{}, fmt.Errorf("find device: %w", err)
	}
	// Names are unique per account because the new-task picker chooses a device by name.
	var taken int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM devices WHERE user_id = ? AND id != ? AND removed_at IS NULL AND name = ? COLLATE NOCASE`,
		c.userID, deviceID, name).Scan(&taken); err != nil {
		return protocol.AccountDevice{}, fmt.Errorf("find same name: %w", err)
	}
	if taken > 0 {
		return protocol.AccountDevice{}, &Error{http.StatusConflict, "已经有一台设备叫这个名字"}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET name = ?, name_custom = 1 WHERE id = ?`, name, deviceID); err != nil {
		return protocol.AccountDevice{}, fmt.Errorf("rename device: %w", err)
	}
	var d protocol.AccountDevice
	if err := tx.QueryRowContext(ctx, `SELECT id, name, kind, platform, tailnet_node_id, created_at, last_seen_at
		FROM devices WHERE id = ?`, deviceID).Scan(&d.DeviceID, &d.Name, &d.Kind, &d.Platform, &d.NodeID, &d.CreatedAt, &d.LastSeenAt); err != nil {
		return protocol.AccountDevice{}, fmt.Errorf("read device: %w", err)
	}
	d.Current = d.DeviceID == c.deviceID
	return d, tx.Commit()
}

// Logout ends the device's login; the same device logging in to the account again continues its record (decision 0159).
func (s *Server) Logout(ctx context.Context, cred string) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	return s.removeDevice(ctx, c.deviceID, true)
}

// removeDevice revokes the credential at once; kicking the node off the tailnet is retried until it succeeds (decision 0061).
// loggedOut keeps the shares for when the device logs in again; until then they give nobody access.
func (s *Server) removeDevice(ctx context.Context, deviceID string, loggedOut bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin remove: %w", err)
	}
	defer tx.Rollback()
	now := s.now().Unix()
	var node string
	if err := tx.QueryRowContext(ctx, `UPDATE devices SET removed_at = ?, logged_out = ? WHERE id = ? AND removed_at IS NULL RETURNING tailnet_node_id`, now, loggedOut, deviceID).Scan(&node); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("remove device: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE credentials SET revoked_at = ? WHERE device_id = ? AND revoked_at IS NULL`, now, deviceID); err != nil {
		return fmt.Errorf("revoke credential: %w", err)
	}
	if !loggedOut {
		if _, err := tx.ExecContext(ctx, `DELETE FROM shares WHERE device_id = ?`, deviceID); err != nil {
			return fmt.Errorf("drop shares: %w", err)
		}
	}
	// A device that leaves drops its variables, also when it only logs out and comes back as the same one.
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_env_var_devices WHERE device_id = ?`, deviceID); err != nil {
		return fmt.Errorf("drop held env vars: %w", err)
	}
	if node != "" {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO node_deletions (node_id) VALUES (?)`, node); err != nil {
			return fmt.Errorf("queue node deletion: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit remove: %w", err)
	}
	if s.relay != nil {
		s.relay.KickDevice(deviceID)
		s.relay.NotifyTrustChanged()
	}
	if node != "" {
		s.DeleteNodes(context.WithoutCancel(ctx))
	}
	return nil
}

// maxNodeDeletionAttempts stops retrying a node the API keeps refusing; by then it is only logged.
const maxNodeDeletionAttempts = 20

// DeleteNodes asks the Tailscale API to delete every queued node; rift-server calls it every minute too.
func (s *Server) DeleteNodes(ctx context.Context) {
	if s.tailnet == nil {
		return
	}
	nodes, err := s.strings(ctx, `SELECT node_id FROM node_deletions WHERE attempts < ?`, maxNodeDeletionAttempts)
	if err != nil {
		log.Printf("list node deletions: %v", err)
		return
	}
	for _, n := range nodes {
		dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := s.tailnet.DeleteDevice(dctx, n)
		cancel()
		if err == nil {
			_, err = s.db.ExecContext(ctx, `DELETE FROM node_deletions WHERE node_id = ?`, n)
		} else {
			log.Printf("从 tailnet 删除设备 %s 失败，稍后重试：%v", n, err)
			_, err = s.db.ExecContext(ctx, `UPDATE node_deletions SET attempts = attempts + 1, last_error = ? WHERE node_id = ?`, err.Error(), n)
		}
		if err != nil {
			log.Printf("update node deletion: %v", err)
		}
	}
}

// LoginCode issues a 10-minute, single-use code and the install command that carries it.
func (s *Server) LoginCode(ctx context.Context, cred string) (protocol.LoginCodeResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.LoginCodeResponse{}, err
	}
	code := randomString(16)
	exp := s.now().Add(LoginCodeTTL)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO login_codes (hash, user_id, expires_at) VALUES (?, ?, ?)`, hash(code), c.userID, exp.Unix()); err != nil {
		return protocol.LoginCodeResponse{}, fmt.Errorf("store login code: %w", err)
	}
	link := s.publicURL + "#" + code
	return protocol.LoginCodeResponse{
		Command:   fmt.Sprintf("curl -fsSL %s/install.sh | sh -s -- --login %s", s.download, shellQuote(link)),
		Link:      link,
		ExpiresAt: exp.UTC().Format(time.RFC3339),
	}, nil
}

func (s *Server) shares(ctx context.Context, deviceID string) ([]protocol.Share, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.login, u.display_name, s.workdirs, s.created_at
		FROM shares s JOIN users u ON u.id = s.user_id WHERE s.device_id = ? AND u.disabled_at IS NULL ORDER BY u.login`, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list shares: %w", err)
	}
	defer rows.Close()
	out := []protocol.Share{}
	for rows.Next() {
		var sh protocol.Share
		var wd string
		if err := rows.Scan(&sh.UserID, &sh.Login, &sh.DisplayName, &wd, &sh.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan share: %w", err)
		}
		if err := json.Unmarshal([]byte(wd), &sh.Workdirs); err != nil {
			return nil, fmt.Errorf("parse share workdirs: %w", err)
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// ownDevice returns the caller's own computer or server; phones cannot be shared because they cannot run tasks.
func (s *Server) ownDevice(ctx context.Context, cred, deviceID string) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	var owner, kind string
	err = s.db.QueryRowContext(ctx, `SELECT user_id, kind FROM devices WHERE id = ? AND removed_at IS NULL`, deviceID).Scan(&owner, &kind)
	if errors.Is(err, sql.ErrNoRows) || err == nil && owner != c.userID {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("find device: %w", err)
	}
	if kind == protocol.KindPhone {
		return badRequest("手机不能执行任务，不能分享")
	}
	return nil
}

func (s *Server) Shares(ctx context.Context, cred, deviceID string) ([]protocol.Share, error) {
	if err := s.ownDevice(ctx, cred, deviceID); err != nil {
		return nil, err
	}
	return s.shares(ctx, deviceID)
}

const maxShareWorkdirs = 20

// PutShare shares a device with one account, replacing that account's workdirs; ~/Rift/<login> by default.
func (s *Server) PutShare(ctx context.Context, cred, deviceID string, req protocol.PutShareRequest) (protocol.Share, error) {
	if err := s.ownDevice(ctx, cred, deviceID); err != nil {
		return protocol.Share{}, err
	}
	c, _ := s.authenticate(ctx, cred)
	if req.UserID == c.userID {
		return protocol.Share{}, badRequest("不用分享给自己")
	}
	u, err := s.userByID(ctx, req.UserID)
	if err != nil || u.disabled {
		return protocol.Share{}, badRequest("找不到这个用户")
	}
	dirs, err := cleanWorkdirs(req.Workdirs, u.login)
	if err != nil {
		return protocol.Share{}, err
	}
	b, _ := json.Marshal(dirs)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO shares (device_id, user_id, workdirs, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(device_id, user_id) DO UPDATE SET workdirs = excluded.workdirs`, deviceID, u.id, string(b), s.stamp()); err != nil {
		return protocol.Share{}, fmt.Errorf("store share: %w", err)
	}
	list, err := s.shares(ctx, deviceID)
	if err != nil {
		return protocol.Share{}, err
	}
	if s.relay != nil {
		s.relay.NotifyTrustChanged(deviceID)
	}
	for _, sh := range list {
		if sh.UserID == u.id {
			return sh, nil
		}
	}
	return protocol.Share{}, errors.New("share vanished")
}

// cleanWorkdirs keeps "~/..." unexpanded: only the sharing device knows its own home directory.
func cleanWorkdirs(in []string, login string) ([]string, error) {
	if len(in) == 0 {
		return []string{"~/Rift/" + login}, nil
	}
	if len(in) > maxShareWorkdirs {
		return nil, badRequest("目录太多")
	}
	var out []string
	for _, d := range in {
		d = strings.TrimSpace(d)
		rest, home := strings.CutPrefix(d, "~/")
		switch {
		case home && rest != "":
			d = "~/" + strings.TrimPrefix(path.Clean("/"+rest), "/")
		case path.IsAbs(d):
			d = path.Clean(d)
		default:
			return nil, badRequest("目录要写完整路径，或以 ~/ 开头：" + d)
		}
		if d == "/" || d == "~/" {
			return nil, badRequest("不能分享整个系统或整个主目录")
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Server) DeleteShare(ctx context.Context, cred, deviceID, userID string) error {
	if err := s.ownDevice(ctx, cred, deviceID); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM shares WHERE device_id = ? AND user_id = ?`, deviceID, userID); err != nil {
		return fmt.Errorf("delete share: %w", err)
	}
	// Agent devices this user reached through the unshared device must drop those delegations now (decision 0072).
	agents, err := s.agentsDelegatedVia(ctx, userID, deviceID)
	if err != nil {
		return err
	}
	if s.relay != nil {
		s.relay.KickShare(deviceID, userID)
		s.relay.NotifyTrustChanged(append([]string{deviceID}, agents...)...)
	}
	return nil
}

// AccessibleDevices is my computers and servers plus the devices shared with me whose owner is still enabled.
func (s *Server) AccessibleDevices(ctx context.Context, cred string) ([]protocol.AccessibleDevice, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return nil, err
	}
	return s.accessibleDevices(ctx, c)
}

func (s *Server) accessibleDevices(ctx context.Context, c caller) ([]protocol.AccessibleDevice, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.id, d.name, d.kind, d.platform, d.tailnet_node_id, d.pubkey, d.protocol, u.id, u.display_name, d.user_id = ?, COALESCE(s.workdirs, '[]')
		FROM devices d JOIN users u ON u.id = d.user_id LEFT JOIN shares s ON s.device_id = d.id AND s.user_id = ?
		WHERE d.removed_at IS NULL AND d.kind != 'phone' AND u.disabled_at IS NULL AND (d.user_id = ? OR s.user_id IS NOT NULL)
		ORDER BY d.user_id != ?, d.created_at, d.rowid`, c.userID, c.userID, c.userID, c.userID)
	if err != nil {
		return nil, fmt.Errorf("list accessible devices: %w", err)
	}
	defer rows.Close()
	out := []protocol.AccessibleDevice{}
	for rows.Next() {
		var d protocol.AccessibleDevice
		var wd string
		if err := rows.Scan(&d.DeviceID, &d.Name, &d.Kind, &d.Platform, &d.NodeID, &d.Pubkey, &d.Protocol, &d.OwnerID, &d.OwnerName, &d.Mine, &wd); err != nil {
			return nil, fmt.Errorf("scan device: %w", err)
		}
		if err := json.Unmarshal([]byte(wd), &d.Workdirs); err != nil {
			return nil, fmt.Errorf("parse share workdirs: %w", err)
		}
		if s.relay != nil {
			d.RelayOnline = s.relay.IsOnline(d.DeviceID)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Server) authorizeRelayDial(ctx context.Context, c relay.Caller, targetDeviceID string) (string, bool, error) {
	var targetOwner string
	var allowed int
	err := s.db.QueryRowContext(ctx, `SELECT d.user_id,
		CASE WHEN d.user_id = ? OR EXISTS(SELECT 1 FROM shares s WHERE s.device_id = d.id AND s.user_id = ?) THEN 1 ELSE 0 END
		FROM devices d JOIN users u ON u.id = d.user_id
		WHERE d.id = ? AND d.removed_at IS NULL AND d.kind != 'phone' AND u.disabled_at IS NULL`,
		c.UserID, c.UserID, targetDeviceID).Scan(&targetOwner, &allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if allowed == 0 {
		ok, err := s.delegatedDial(ctx, c.DeviceID, targetDeviceID)
		return targetOwner, ok, err
	}
	return targetOwner, true, nil
}

func (s *Server) recordRelayUsage(ctx context.Context, userID string, up, down int64) error {
	day := s.now().UTC().Format("2006-01-02")
	_, err := s.db.ExecContext(ctx, `INSERT INTO relay_usage (day, user_id, bytes_up, bytes_down) VALUES (?, ?, ?, ?)
		ON CONFLICT(day, user_id) DO UPDATE SET bytes_up = bytes_up + excluded.bytes_up, bytes_down = bytes_down + excluded.bytes_down`,
		day, userID, up, down)
	return err
}

// RelayUsage returns the accumulated daily relayed bytes for userID on day (YYYY-MM-DD).
func (s *Server) RelayUsage(ctx context.Context, day, userID string) (up, down int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT bytes_up, bytes_down FROM relay_usage WHERE day = ? AND user_id = ?`, day, userID).Scan(&up, &down)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return up, down, err
}
