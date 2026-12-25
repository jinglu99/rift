package server

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"rift/internal/protocol"
	"rift/internal/providers"
)

var (
	ErrNoProvider       = &Error{http.StatusNotFound, "找不到这个模型供应商"}
	ErrProviderConflict = &Error{http.StatusConflict, "这个模型供应商刚被别的设备改过，请刷新后再改"}
	errNotPerDevice     = &Error{http.StatusConflict, "先把「谁能用」改成自定义，再逐台设置"}
)

// providerID keeps ids to a plain token so they are safe in paths and file keys.
func providerID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// ownComputer reports whether deviceID is one of userID's own, unremoved, non-phone devices.
func (s *Server) ownComputer(ctx context.Context, userID, deviceID string) error {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM devices WHERE id = ? AND user_id = ? AND removed_at IS NULL AND kind != 'phone'`,
		deviceID, userID).Scan(&n); err != nil {
		return fmt.Errorf("find device: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Providers lists the caller's account providers and their explicit per-device routes; keys are never stored here (decision 0071).
func (s *Server) Providers(ctx context.Context, cred string) (protocol.ProvidersResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.ProvidersResponse{}, err
	}
	out := protocol.ProvidersResponse{Providers: []protocol.ProviderConfig{}, Routes: []protocol.ProviderDeviceRoute{}}
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, name, base_url, models_json, key_header, home_device_id, direct_default, sharing, protocols_json, revision, key_revision, key_cleared, updated_at
		FROM account_providers WHERE user_id = ? AND deleted_at IS NULL ORDER BY name, id`, c.userID)
	if err != nil {
		return out, fmt.Errorf("list providers: %w", err)
	}
	for rows.Next() {
		var p protocol.ProviderConfig
		var models, protocols string
		if err := rows.Scan(&p.ID, &p.Kind, &p.Name, &p.BaseURL, &models, &p.KeyHeader, &p.HomeDeviceID, &p.DirectDefault, &p.Sharing, &protocols, &p.Revision, &p.KeyRevision, &p.KeyCleared, &p.UpdatedAt); err != nil {
			rows.Close()
			return out, fmt.Errorf("scan provider: %w", err)
		}
		if err := errors.Join(json.Unmarshal([]byte(models), &p.Models), json.Unmarshal([]byte(protocols), &p.Protocols)); err != nil {
			rows.Close()
			return out, fmt.Errorf("decode provider: %w", err)
		}
		out.Providers = append(out.Providers, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("list providers: %w", err)
	}
	rrows, err := s.db.QueryContext(ctx, `SELECT r.provider_id, r.device_id, r.mode, r.via_device_id, r.updated_at FROM provider_device_routes r
		JOIN account_providers p ON p.user_id = r.user_id AND p.id = r.provider_id
		WHERE r.user_id = ? AND p.deleted_at IS NULL ORDER BY r.provider_id, r.device_id`, c.userID)
	if err != nil {
		return out, fmt.Errorf("list provider routes: %w", err)
	}
	defer rrows.Close()
	for rrows.Next() {
		var r protocol.ProviderDeviceRoute
		if err := rrows.Scan(&r.ProviderID, &r.DeviceID, &r.Mode, &r.ViaDeviceID, &r.UpdatedAt); err != nil {
			return out, fmt.Errorf("scan provider route: %w", err)
		}
		out.Routes = append(out.Routes, r)
	}
	return out, rrows.Err()
}

// PutProvider creates (revision 0) or updates (the revision last read) one provider of the caller's account. An update
// without sharing or protocols comes from a device from before them, or one that leaves them be, and keeps what is stored (decision 0200).
func (s *Server) PutProvider(ctx context.Context, cred, id string, p protocol.ProviderConfig) (protocol.ProviderConfig, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.ProviderConfig{}, err
	}
	if !providerID(id) {
		return protocol.ProviderConfig{}, badRequest("供应商 ID 格式不对")
	}
	if p.KeyRevision < 0 {
		return protocol.ProviderConfig{}, badRequest("密钥版本不对")
	}
	p.ID, p.Name, p.BaseURL = id, strings.TrimSpace(p.Name), strings.TrimSpace(p.BaseURL)
	var stored protocol.ProviderConfig
	if p.Revision != 0 {
		if stored, err = s.storedProvider(ctx, c.userID, id); err != nil {
			return protocol.ProviderConfig{}, err
		}
		p.Sharing = cmp.Or(p.Sharing, stored.Sharing)
		if len(p.Protocols) == 0 {
			p.Protocols = stored.Protocols
		}
	}
	if err := providers.Validate(p); err != nil {
		return protocol.ProviderConfig{}, badRequest(err.Error())
	}
	if err := s.checkStored(ctx, c.userID, stored, p); err != nil {
		return protocol.ProviderConfig{}, err
	}
	models, err := json.Marshal(p.Models)
	if err != nil {
		return protocol.ProviderConfig{}, fmt.Errorf("encode models: %w", err)
	}
	protocols, err := json.Marshal(p.Protocols)
	if err != nil {
		return protocol.ProviderConfig{}, fmt.Errorf("encode protocols: %w", err)
	}
	now := s.stamp()
	if p.Revision == 0 {
		// A deleted id stays taken: some device may still hold the key filed under it.
		res, err := s.db.ExecContext(ctx, `INSERT INTO account_providers (user_id, id, kind, name, base_url, models_json, key_header, home_device_id, direct_default, sharing, protocols_json, revision, key_revision, key_cleared, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, 1, ?, ?, ?) ON CONFLICT DO NOTHING`, c.userID, id, p.Kind, p.Name, p.BaseURL, string(models), p.KeyHeader, p.HomeDeviceID, p.Sharing, string(protocols), p.KeyRevision, p.KeyCleared, now)
		if err != nil {
			return protocol.ProviderConfig{}, fmt.Errorf("create provider: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return protocol.ProviderConfig{}, ErrProviderConflict
		}
		p.Revision, p.UpdatedAt, p.DirectDefault = 1, now, true
		return p, nil
	}
	// Going over to choosing per device starts from how each device reached it until now.
	var inUse []protocol.ProviderDeviceRoute
	if p.Sharing == protocol.SharingCustom && stored.Sharing != protocol.SharingCustom {
		if inUse, err = s.routesInUse(ctx, c.userID, stored); err != nil {
			return protocol.ProviderConfig{}, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.ProviderConfig{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `UPDATE account_providers SET kind = ?, name = ?, base_url = ?, models_json = ?, key_header = ?, home_device_id = ?, sharing = ?, protocols_json = ?,
		key_revision = ?, key_cleared = ?, revision = revision + 1, updated_at = ? WHERE user_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL
		RETURNING direct_default`,
		p.Kind, p.Name, p.BaseURL, string(models), p.KeyHeader, p.HomeDeviceID, p.Sharing, string(protocols), p.KeyRevision, p.KeyCleared, now, c.userID, id, p.Revision).Scan(&p.DirectDefault)
	if errors.Is(err, sql.ErrNoRows) {
		// The database has one connection: release it before asking why.
		_ = tx.Rollback()
		return protocol.ProviderConfig{}, s.providerMiss(ctx, c.userID, id)
	}
	if err != nil {
		return protocol.ProviderConfig{}, fmt.Errorf("update provider: %w", err)
	}
	for _, r := range inUse {
		if err := putRoute(ctx, tx, c.userID, r, now); err != nil {
			return protocol.ProviderConfig{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return protocol.ProviderConfig{}, fmt.Errorf("update provider: %w", err)
	}
	p.Revision, p.UpdatedAt = p.Revision+1, now
	return p, nil
}

// storedProvider is what an update of provider id is compared with, without its name and models; zero when there is none.
func (s *Server) storedProvider(ctx context.Context, userID, id string) (protocol.ProviderConfig, error) {
	var p protocol.ProviderConfig
	protocols := "null"
	err := s.db.QueryRowContext(ctx, `SELECT id, base_url, home_device_id, direct_default, sharing, protocols_json, key_revision, key_cleared
		FROM account_providers WHERE user_id = ? AND id = ? AND deleted_at IS NULL`, userID, id).
		Scan(&p.ID, &p.BaseURL, &p.HomeDeviceID, &p.DirectDefault, &p.Sharing, &protocols, &p.KeyRevision, &p.KeyCleared)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return protocol.ProviderConfig{}, fmt.Errorf("find provider: %w", err)
	}
	if err := json.Unmarshal([]byte(protocols), &p.Protocols); err != nil {
		return protocol.ProviderConfig{}, fmt.Errorf("decode provider: %w", err)
	}
	return p, nil
}

// checkStored compares an update with the stored provider: the home may only stay or move to one of the account's computers
// (an unchanged home may since have been removed), and key_revision never goes back, nor does key_cleared change while it stays (decision 0108).
func (s *Server) checkStored(ctx context.Context, userID string, stored, p protocol.ProviderConfig) error {
	if stored.ID != "" {
		if p.KeyRevision < stored.KeyRevision || p.KeyRevision == stored.KeyRevision && p.KeyCleared != stored.KeyCleared {
			return ErrProviderConflict
		}
		if stored.HomeDeviceID == p.HomeDeviceID {
			return nil
		}
	}
	return s.ownComputer(ctx, userID, p.HomeDeviceID)
}

// routesInUse is how each of the user's computers and servers reaches p now, as routes.
func (s *Server) routesInUse(ctx context.Context, userID string, p protocol.ProviderConfig) ([]protocol.ProviderDeviceRoute, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.id, COALESCE(r.mode, ''), COALESCE(r.via_device_id, '') FROM devices d
		LEFT JOIN provider_device_routes r ON r.user_id = d.user_id AND r.device_id = d.id AND r.provider_id = ?
		WHERE d.user_id = ? AND d.removed_at IS NULL AND d.kind != 'phone'`, p.ID, userID)
	if err != nil {
		return nil, fmt.Errorf("list routes in use: %w", err)
	}
	defer rows.Close()
	var out []protocol.ProviderDeviceRoute
	for rows.Next() {
		r := protocol.ProviderDeviceRoute{ProviderID: p.ID}
		if err := rows.Scan(&r.DeviceID, &r.Mode, &r.ViaDeviceID); err != nil {
			return nil, fmt.Errorf("scan route in use: %w", err)
		}
		var chosen []protocol.ProviderDeviceRoute
		if r.Mode != "" {
			chosen = append(chosen, r)
		}
		st := providers.Resolve(p, chosen, r.DeviceID)
		r.Mode, r.ViaDeviceID = st.Mode, st.ViaDeviceID
		out = append(out, r)
	}
	return out, rows.Err()
}

// putRoute stores one device's route.
func putRoute(ctx context.Context, db interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, userID string, r protocol.ProviderDeviceRoute, at string) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO provider_device_routes (user_id, provider_id, device_id, mode, via_device_id, updated_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(user_id, provider_id, device_id) DO UPDATE SET mode = excluded.mode,
		via_device_id = excluded.via_device_id, updated_at = excluded.updated_at`,
		userID, r.ProviderID, r.DeviceID, r.Mode, r.ViaDeviceID, at); err != nil {
		return fmt.Errorf("store provider route: %w", err)
	}
	return nil
}

// providerMiss explains a write that matched nothing: gone, or changed since it was read.
func (s *Server) providerMiss(ctx context.Context, userID, id string) error {
	var deleted sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT deleted_at FROM account_providers WHERE user_id = ? AND id = ?`, userID, id).Scan(&deleted)
	switch {
	case errors.Is(err, sql.ErrNoRows), err == nil && deleted.Valid:
		return ErrNoProvider
	case err != nil:
		return fmt.Errorf("find provider: %w", err)
	}
	return ErrProviderConflict
}

// DeleteProvider removes a provider at the revision the caller last read, with its routes.
func (s *Server) DeleteProvider(ctx context.Context, cred, id string, revision int64) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE account_providers SET deleted_at = ?, revision = revision + 1, updated_at = ?
		WHERE user_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL`, s.now().Unix(), s.stamp(), c.userID, id, revision)
	if err != nil {
		return fmt.Errorf("delete provider: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// The database has one connection: release it before asking why.
		_ = tx.Rollback()
		return s.providerMiss(ctx, c.userID, id)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_device_routes WHERE user_id = ? AND provider_id = ?`, c.userID, id); err != nil {
		return fmt.Errorf("delete provider routes: %w", err)
	}
	return tx.Commit()
}

// PutProviderRoute sets how one of the caller's devices reaches a provider; an empty mode goes back to the derived default.
func (s *Server) PutProviderRoute(ctx context.Context, cred string, r protocol.ProviderDeviceRoute) (protocol.ProviderDeviceRoute, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.ProviderDeviceRoute{}, err
	}
	if r.Mode != "" && !r.Mode.Valid() {
		return protocol.ProviderDeviceRoute{}, badRequest("不认识的连接方式")
	}
	if r.Mode != protocol.RouteVia {
		r.ViaDeviceID = ""
	}
	if r.Mode == protocol.RouteVia && (r.ViaDeviceID == "" || r.ViaDeviceID == r.DeviceID) {
		return protocol.ProviderDeviceRoute{}, badRequest("要选另一台设备来借用")
	}
	p, err := s.storedProvider(ctx, c.userID, r.ProviderID)
	if err != nil {
		return protocol.ProviderDeviceRoute{}, err
	}
	if p.ID == "" {
		return protocol.ProviderDeviceRoute{}, ErrNoProvider
	}
	if r.Mode != "" && !p.Sharing.PerDevice() {
		return protocol.ProviderDeviceRoute{}, errNotPerDevice
	}
	if err := s.ownComputer(ctx, c.userID, r.DeviceID); err != nil {
		return protocol.ProviderDeviceRoute{}, err
	}
	if r.ViaDeviceID != "" {
		if err := s.ownComputer(ctx, c.userID, r.ViaDeviceID); err != nil {
			return protocol.ProviderDeviceRoute{}, err
		}
	}
	if r.Mode == "" {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM provider_device_routes WHERE user_id = ? AND provider_id = ? AND device_id = ?`,
			c.userID, r.ProviderID, r.DeviceID); err != nil {
			return protocol.ProviderDeviceRoute{}, fmt.Errorf("clear provider route: %w", err)
		}
		return r, nil
	}
	r.UpdatedAt = s.stamp()
	if err := putRoute(ctx, s.db, c.userID, r, r.UpdatedAt); err != nil {
		return protocol.ProviderDeviceRoute{}, err
	}
	return r, nil
}
