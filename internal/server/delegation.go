package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/token"
)

// DelegationGrantTTL is how long a user's consent lets an execution device keep fetching delegation tokens.
const DelegationGrantTTL = 30 * 24 * time.Hour

var ErrNoDelegation = &Error{http.StatusForbidden, "发起人没有授权这台设备代为使用那台 Agent 设备，或者已经不能再使用它"}

// usable returns deviceID if userID may run tasks on it now: their own, or shared with them, with both accounts enabled.
func (s *Server) usable(ctx context.Context, userID, deviceID string) (protocol.AccessibleDevice, bool, error) {
	var d protocol.AccessibleDevice
	var allowed int
	err := s.db.QueryRowContext(ctx, `SELECT d.id, d.name, d.kind, d.platform, d.tailnet_node_id, d.pubkey, d.protocol, u.id, u.display_name,
		CASE WHEN d.user_id = ? OR EXISTS(SELECT 1 FROM shares s WHERE s.device_id = d.id AND s.user_id = ?) THEN 1 ELSE 0 END
		FROM devices d JOIN users u ON u.id = d.user_id
		WHERE d.id = ? AND d.removed_at IS NULL AND d.kind != 'phone' AND u.disabled_at IS NULL
		AND EXISTS(SELECT 1 FROM users me WHERE me.id = ? AND me.disabled_at IS NULL)`,
		userID, userID, deviceID, userID).Scan(&d.DeviceID, &d.Name, &d.Kind, &d.Platform, &d.NodeID, &d.Pubkey, &d.Protocol, &d.OwnerID, &d.OwnerName, &allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.AccessibleDevice{}, false, nil
	}
	if err != nil {
		return protocol.AccessibleDevice{}, false, fmt.Errorf("find device: %w", err)
	}
	d.Mine = d.OwnerID == userID
	return d, allowed == 1, nil
}

// delegationValid is the one rule every delegation check shares: an unexpired consent, and the user may still use both devices.
func (s *Server) delegationValid(ctx context.Context, userID, execID, agentID string) (protocol.AccessibleDevice, bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM delegations WHERE user_id = ? AND exec_device_id = ? AND agent_device_id = ? AND expires_at > ?`,
		userID, execID, agentID, s.now().Unix()).Scan(&n); err != nil {
		return protocol.AccessibleDevice{}, false, fmt.Errorf("find delegation: %w", err)
	}
	if n == 0 {
		return protocol.AccessibleDevice{}, false, nil
	}
	if _, ok, err := s.usable(ctx, userID, execID); err != nil || !ok {
		return protocol.AccessibleDevice{}, false, err
	}
	return s.usable(ctx, userID, agentID)
}

// CreateDelegation records that the caller lets their execution device run agents on their agent device for them (decision 0072).
func (s *Server) CreateDelegation(ctx context.Context, cred string, req protocol.CreateDelegationRequest) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	execID, agentID := strings.TrimSpace(req.ExecDeviceID), strings.TrimSpace(req.AgentDeviceID)
	if execID == "" || agentID == "" || execID == agentID {
		return badRequest("执行设备和 Agent 设备要是两台不同的设备")
	}
	for _, id := range []string{execID, agentID} {
		if _, ok, err := s.usable(ctx, c.userID, id); err != nil {
			return err
		} else if !ok {
			return ErrNotFound
		}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO delegations (user_id, exec_device_id, agent_device_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id, exec_device_id, agent_device_id) DO UPDATE SET expires_at = excluded.expires_at`,
		c.userID, execID, agentID, s.stamp(), s.now().Add(DelegationGrantTTL).Unix()); err != nil {
		return fmt.Errorf("store delegation: %w", err)
	}
	return nil
}

// DelegationToken signs a short-lived token for the calling execution device, re-checking the consent and both shares every time.
func (s *Server) DelegationToken(ctx context.Context, cred string, req protocol.DelegationTokenRequest) (protocol.DelegationTokenResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.DelegationTokenResponse{}, err
	}
	pub, err := peerlink.DecodePubkey(c.pubkey)
	if err != nil {
		return protocol.DelegationTokenResponse{}, ErrUnauthorized
	}
	agentDev, ok, err := s.delegationValid(ctx, req.UserID, c.deviceID, req.AgentDeviceID)
	if err != nil {
		return protocol.DelegationTokenResponse{}, err
	}
	if !ok {
		return protocol.DelegationTokenResponse{}, ErrNoDelegation
	}
	if s.relay != nil {
		agentDev.RelayOnline = s.relay.IsOnline(agentDev.DeviceID)
	}
	now := s.now()
	exp := now.Add(token.DelegationTTL)
	tok := token.SignDelegation(s.priv, token.Delegation{User: req.UserID, Exec: c.deviceID, ExecKey: token.KeyHash(pub), Agent: agentDev.DeviceID,
		IssuedAt: now.Unix(), Expires: exp.Unix(), IssuedAtMS: now.UnixMilli()})
	return protocol.DelegationTokenResponse{Token: tok, ExpiresAt: exp.UTC().Format(time.RFC3339), Agent: agentDev}, nil
}

// validDelegations lists who may currently drive agents on agentID, for that device's trust snapshot.
func (s *Server) validDelegations(ctx context.Context, agentID string) ([]protocol.DelegationGrant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id, exec_device_id FROM delegations WHERE agent_device_id = ? AND expires_at > ? ORDER BY user_id, exec_device_id`,
		agentID, s.now().Unix())
	if err != nil {
		return nil, fmt.Errorf("list delegations: %w", err)
	}
	var all []protocol.DelegationGrant
	for rows.Next() {
		var g protocol.DelegationGrant
		if err := rows.Scan(&g.UserID, &g.ExecDeviceID); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan delegation: %w", err)
		}
		all = append(all, g)
	}
	rows.Close()
	out := []protocol.DelegationGrant{}
	for _, g := range all {
		if _, ok, err := s.delegationValid(ctx, g.UserID, g.ExecDeviceID, agentID); err != nil {
			return nil, err
		} else if ok {
			out = append(out, g)
		}
	}
	return out, nil
}

// delegatedDial reports whether execID may reach agentID over the relay because some user delegated it.
func (s *Server) delegatedDial(ctx context.Context, execID, agentID string) (bool, error) {
	users, err := s.strings(ctx, `SELECT user_id FROM delegations WHERE exec_device_id = ? AND agent_device_id = ? AND expires_at > ?`, execID, agentID, s.now().Unix())
	if err != nil {
		return false, err
	}
	for _, u := range users {
		if _, ok, err := s.delegationValid(ctx, u, execID, agentID); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// agentsDelegatedVia lists agent devices userID delegated through execID, which must re-check trust when that share ends.
func (s *Server) agentsDelegatedVia(ctx context.Context, userID, execID string) ([]string, error) {
	return s.strings(ctx, `SELECT agent_device_id FROM delegations WHERE user_id = ? AND exec_device_id = ?`, userID, execID)
}
