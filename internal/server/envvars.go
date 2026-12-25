package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"rift/internal/envvars"
	"rift/internal/protocol"
)

var (
	ErrNoEnvVar       = &Error{http.StatusNotFound, "找不到这个环境变量"}
	ErrEnvVarConflict = &Error{http.StatusConflict, "这个环境变量刚在另一台设备上改过，收到最新内容后请重试"}
)

// EnvVars lists the caller's account variables; values are never stored here (decision 0180).
func (s *Server) EnvVars(ctx context.Context, cred string) (protocol.EnvVarsResponse, error) {
	out := protocol.EnvVarsResponse{Vars: []protocol.EnvVarMeta{}}
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, note, kind, device_ids_json, revision, write_id, updated_at
		FROM account_env_vars WHERE user_id = ? AND deleted_at IS NULL ORDER BY name, id`, c.userID)
	if err != nil {
		return out, fmt.Errorf("list env vars: %w", err)
	}
	defer rows.Close()
	at := map[string]int{}
	for rows.Next() {
		var v protocol.EnvVarMeta
		var ids string
		if err := rows.Scan(&v.ID, &v.Name, &v.Note, &v.Kind, &ids, &v.Revision, &v.WriteID, &v.UpdatedAt); err != nil {
			return out, fmt.Errorf("scan env var: %w", err)
		}
		if err := json.Unmarshal([]byte(ids), &v.DeviceIDs); err != nil {
			return out, fmt.Errorf("decode env var devices: %w", err)
		}
		at[v.ID] = len(out.Vars)
		out.Vars = append(out.Vars, v)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("list env vars: %w", err)
	}
	// The database has one connection: give it back before the next query.
	rows.Close()
	held, err := s.db.QueryContext(ctx, `SELECT h.var_id, h.device_id, h.revision FROM account_env_var_devices h
		JOIN devices d ON d.id = h.device_id WHERE h.user_id = ? AND d.removed_at IS NULL`, c.userID)
	if err != nil {
		return out, fmt.Errorf("list held env vars: %w", err)
	}
	defer held.Close()
	for held.Next() {
		var id, device string
		var rev int64
		if err := held.Scan(&id, &device, &rev); err != nil {
			return out, fmt.Errorf("scan held env var: %w", err)
		}
		i, ok := at[id]
		if !ok {
			continue
		}
		if out.Vars[i].Held == nil {
			out.Vars[i].Held = map[string]int64{}
		}
		out.Vars[i].Held[device] = rev
	}
	return out, held.Err()
}

// PutEnvVar creates (revision 0) or updates (the revision last read) what is known about one variable.
func (s *Server) PutEnvVar(ctx context.Context, cred, id string, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.EnvVarMeta{}, err
	}
	v.ID = id
	if v, err = s.checkedEnvVar(ctx, c.userID, v, id); err != nil {
		return protocol.EnvVarMeta{}, err
	}
	if v.Revision == 0 {
		return s.insertEnvVar(ctx, s.db, c.userID, v)
	}
	ids, err := json.Marshal(v.DeviceIDs)
	if err != nil {
		return protocol.EnvVarMeta{}, fmt.Errorf("encode env var devices: %w", err)
	}
	v.UpdatedAt = s.stamp()
	res, err := s.db.ExecContext(ctx, `UPDATE OR IGNORE account_env_vars SET name = ?, note = ?, device_ids_json = ?, revision = revision + 1,
		write_id = ?, updated_at = ? WHERE user_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL`,
		v.Name, v.Note, string(ids), v.WriteID, v.UpdatedAt, c.userID, id, v.Revision)
	if err != nil {
		return protocol.EnvVarMeta{}, fmt.Errorf("store env var: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.EnvVarMeta{}, ErrEnvVarConflict
	}
	v.Revision++
	return v, nil
}

// checkedEnvVar is v fit to be stored, or why it is not; its name may be that of variable except.
func (s *Server) checkedEnvVar(ctx context.Context, userID string, v protocol.EnvVarMeta, except string) (protocol.EnvVarMeta, error) {
	v.Note, v.Held = envvars.CleanNote(v.Note), nil
	if !providerID(v.ID) || !providerID(v.WriteID) || v.Revision < 0 {
		return v, badRequest("请求格式不对")
	}
	check := envvars.CheckName
	switch v.Kind {
	case protocol.EnvVarPlain:
		check = envvars.CheckPlainName
		if len(v.DeviceIDs) > 0 {
			return v, badRequest("普通变量不用选设备")
		}
		v.DeviceIDs = []string{}
	case "":
		if len(v.DeviceIDs) == 0 {
			return v, badRequest("至少要选一台设备")
		}
	default:
		return v, badRequest("请求格式不对")
	}
	if err := check(v.Name); err != nil {
		return v, badRequest(err.Error())
	}
	for i, d := range v.DeviceIDs {
		if slices.Contains(v.DeviceIDs[:i], d) {
			return v, badRequest("同一台设备选了两次")
		}
	}
	var before []string
	if v.Revision > 0 {
		kind, ids, err := s.envVarNow(ctx, userID, v.ID)
		if err != nil {
			return v, err
		}
		if kind != v.Kind {
			return v, badRequest("不能直接改变量的类型")
		}
		before = ids
	}
	for _, d := range v.DeviceIDs {
		// A device already picked may since have left the account; it goes when the person edits the list.
		if slices.Contains(before, d) {
			continue
		}
		if err := s.ownComputer(ctx, userID, d); err != nil {
			return v, err
		}
	}
	return v, s.envVarNameFree(ctx, userID, except, v.Name)
}

// ReplaceEnvVar deletes variable old at the revision the caller last read and creates v in its place, both or neither.
func (s *Server) ReplaceEnvVar(ctx context.Context, cred, old string, revision int64, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.EnvVarMeta{}, err
	}
	v.Revision = 0
	if v, err = s.checkedEnvVar(ctx, c.userID, v, old); err != nil {
		return protocol.EnvVarMeta{}, err
	}
	if _, _, err := s.envVarNow(ctx, c.userID, old); err != nil {
		return protocol.EnvVarMeta{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.EnvVarMeta{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE account_env_vars SET deleted_at = ?, revision = revision + 1, updated_at = ?
		WHERE user_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL`, s.now().Unix(), s.stamp(), c.userID, old, revision)
	if err != nil {
		return protocol.EnvVarMeta{}, fmt.Errorf("delete replaced env var: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.EnvVarMeta{}, ErrEnvVarConflict
	}
	if v, err = s.insertEnvVar(ctx, tx, c.userID, v); err != nil {
		return protocol.EnvVarMeta{}, err
	}
	if err := tx.Commit(); err != nil {
		return protocol.EnvVarMeta{}, fmt.Errorf("replace env var: %w", err)
	}
	return v, nil
}

// insertEnvVar creates a checked variable. A deleted id stays taken: some device may still hold the value filed under it.
func (s *Server) insertEnvVar(ctx context.Context, db interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, userID string, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	ids, err := json.Marshal(v.DeviceIDs)
	if err != nil {
		return protocol.EnvVarMeta{}, fmt.Errorf("encode env var devices: %w", err)
	}
	v.Revision, v.UpdatedAt = 1, s.stamp()
	res, err := db.ExecContext(ctx, `INSERT INTO account_env_vars (user_id, id, name, note, kind, device_ids_json, revision, write_id, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?) ON CONFLICT DO NOTHING`, userID, v.ID, v.Name, v.Note, v.Kind, string(ids), v.WriteID, v.UpdatedAt)
	if err != nil {
		return protocol.EnvVarMeta{}, fmt.Errorf("store env var: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.EnvVarMeta{}, ErrEnvVarConflict
	}
	return v, nil
}

// envVarNow is the stored kind and device list of a variable; ErrNoEnvVar when it is gone or never was.
func (s *Server) envVarNow(ctx context.Context, userID, id string) (kind protocol.EnvVarKind, devices []string, err error) {
	var ids string
	err = s.db.QueryRowContext(ctx, `SELECT kind, device_ids_json FROM account_env_vars WHERE user_id = ? AND id = ? AND deleted_at IS NULL`, userID, id).Scan(&kind, &ids)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNoEnvVar
	}
	if err != nil {
		return "", nil, fmt.Errorf("find env var: %w", err)
	}
	if err := json.Unmarshal([]byte(ids), &devices); err != nil {
		return "", nil, fmt.Errorf("decode env var devices: %w", err)
	}
	return kind, devices, nil
}

// envVarNameFree refuses a name another variable of the account has, saying on which devices.
func (s *Server) envVarNameFree(ctx context.Context, userID, id, name string) error {
	var ids string
	err := s.db.QueryRowContext(ctx, `SELECT device_ids_json FROM account_env_vars WHERE user_id = ? AND name = ? AND id != ? AND deleted_at IS NULL`,
		userID, name, id).Scan(&ids)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find env var by name: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT d.name FROM json_each(?) j JOIN devices d ON d.id = j.value WHERE d.removed_at IS NULL ORDER BY d.name`, ids)
	if err != nil {
		return fmt.Errorf("name env var devices: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return fmt.Errorf("scan device name: %w", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("name env var devices: %w", err)
	}
	where := ""
	if len(names) > 0 {
		where = "，在这些设备上：" + strings.Join(names, "、")
	}
	return &Error{http.StatusConflict, "已经有叫 " + name + " 的环境变量了" + where}
}

// DeleteEnvVar removes a variable at the revision the caller last read; the devices drop its value when they next look.
func (s *Server) DeleteEnvVar(ctx context.Context, cred, id string, revision int64) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account_env_vars SET deleted_at = ?, revision = revision + 1, updated_at = ?
		WHERE user_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL`, s.now().Unix(), s.stamp(), c.userID, id, revision)
	if err != nil {
		return fmt.Errorf("delete env var: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	if _, _, err := s.envVarNow(ctx, c.userID, id); err != nil {
		return err
	}
	return ErrEnvVarConflict
}

// PutEnvVarHeld records which revisions the calling device holds, for the others to show; nothing is sent on its word.
func (s *Server) PutEnvVarHeld(ctx context.Context, cred string, req protocol.EnvVarHeld) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_env_var_devices WHERE user_id = ? AND device_id = ?`, c.userID, c.deviceID); err != nil {
		return fmt.Errorf("clear held env vars: %w", err)
	}
	for id, rev := range req.Held {
		if _, err := tx.ExecContext(ctx, `INSERT INTO account_env_var_devices (user_id, var_id, device_id, revision)
			SELECT user_id, id, ?, ? FROM account_env_vars WHERE user_id = ? AND id = ? AND deleted_at IS NULL`, c.deviceID, rev, c.userID, id); err != nil {
			return fmt.Errorf("store held env var: %w", err)
		}
	}
	return tx.Commit()
}
