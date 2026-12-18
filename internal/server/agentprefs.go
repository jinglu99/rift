package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"rift/internal/protocol"
)

var ErrAgentPrefsConflict = &Error{http.StatusConflict, "这个 Agent 的模型设置刚在别处改过，请刷新后再改"}

const (
	maxPrefsModel  = 200
	maxHiddenModel = 500
)

// checkAgentPrefs normalizes and validates one agent's settings against the caller's account.
func (s *Server) checkAgentPrefs(ctx context.Context, userID string, agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error) {
	p := protocol.AgentPrefs{Agent: agent, DefaultProviderID: strings.TrimSpace(req.DefaultProviderID),
		DefaultModel: strings.TrimSpace(req.DefaultModel), DefaultEffort: req.DefaultEffort, HiddenModels: []protocol.ModelRef{}, Revision: req.Revision}
	switch {
	case agent != protocol.AgentClaudeCode && agent != protocol.AgentAntigravity:
		return p, badRequest("不认识的 Agent")
	case len(p.DefaultModel) > maxPrefsModel:
		return p, badRequest("模型名称太长")
	case !p.DefaultEffort.Valid():
		return p, badRequest("不认识的推理强度")
	case agent == protocol.AgentAntigravity && p.DefaultEffort != "":
		return p, badRequest("agy 暂不支持设置推理强度")
	case agent == protocol.AgentAntigravity && p.DefaultProviderID != "":
		return p, badRequest("模型供应商目前只支持 Claude Code")
	case len(req.HiddenModels) > maxHiddenModel:
		return p, badRequest("隐藏的模型太多")
	}
	for _, m := range req.HiddenModels {
		m.ProviderID, m.Model = strings.TrimSpace(m.ProviderID), strings.TrimSpace(m.Model)
		if len(m.Model) > maxPrefsModel || len(m.ProviderID) > maxPrefsModel {
			return p, badRequest("模型名称太长")
		}
		p.HiddenModels = append(p.HiddenModels, m)
	}
	if p.DefaultProviderID != "" {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM account_providers WHERE user_id = ? AND id = ? AND deleted_at IS NULL`,
			userID, p.DefaultProviderID).Scan(&n); err != nil {
			return p, fmt.Errorf("find provider: %w", err)
		}
		if n == 0 {
			return p, ErrNoProvider
		}
	}
	return p, nil
}

// AgentPrefs lists the caller's account settings for every agent that was ever saved.
func (s *Server) AgentPrefs(ctx context.Context, cred string) (protocol.AgentPrefsResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.AgentPrefsResponse{}, err
	}
	out := protocol.AgentPrefsResponse{Prefs: []protocol.AgentPrefs{}}
	rows, err := s.db.QueryContext(ctx, `SELECT agent, default_provider_id, default_model, default_effort, hidden_models_json, revision, updated_at
		FROM account_agent_prefs WHERE user_id = ? ORDER BY agent`, c.userID)
	if err != nil {
		return out, fmt.Errorf("list agent prefs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p protocol.AgentPrefs
		var hidden string
		if err := rows.Scan(&p.Agent, &p.DefaultProviderID, &p.DefaultModel, &p.DefaultEffort, &hidden, &p.Revision, &p.UpdatedAt); err != nil {
			return out, fmt.Errorf("scan agent prefs: %w", err)
		}
		if err := json.Unmarshal([]byte(hidden), &p.HiddenModels); err != nil {
			return out, fmt.Errorf("decode hidden models: %w", err)
		}
		out.Prefs = append(out.Prefs, p)
	}
	return out, rows.Err()
}

// PutAgentPrefs saves one agent's settings at the revision the caller last read, 0 for the first save.
func (s *Server) PutAgentPrefs(ctx context.Context, cred string, agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.AgentPrefs{}, err
	}
	p, err := s.checkAgentPrefs(ctx, c.userID, agent, req)
	if err != nil {
		return protocol.AgentPrefs{}, err
	}
	hidden, err := json.Marshal(p.HiddenModels)
	if err != nil {
		return protocol.AgentPrefs{}, fmt.Errorf("encode hidden models: %w", err)
	}
	p.UpdatedAt = s.stamp()
	var res sql.Result
	if p.Revision == 0 {
		res, err = s.db.ExecContext(ctx, `INSERT INTO account_agent_prefs (user_id, agent, default_provider_id, default_model, default_effort,
			hidden_models_json, revision, updated_at) VALUES (?, ?, ?, ?, ?, ?, 1, ?) ON CONFLICT DO NOTHING`,
			c.userID, agent, p.DefaultProviderID, p.DefaultModel, p.DefaultEffort, string(hidden), p.UpdatedAt)
	} else {
		res, err = s.db.ExecContext(ctx, `UPDATE account_agent_prefs SET default_provider_id = ?, default_model = ?, default_effort = ?,
			hidden_models_json = ?, revision = revision + 1, updated_at = ? WHERE user_id = ? AND agent = ? AND revision = ?`,
			p.DefaultProviderID, p.DefaultModel, p.DefaultEffort, string(hidden), p.UpdatedAt, c.userID, agent, p.Revision)
	}
	if err != nil {
		return protocol.AgentPrefs{}, fmt.Errorf("save agent prefs: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.AgentPrefs{}, ErrAgentPrefsConflict
	}
	p.Revision++
	return p, nil
}
