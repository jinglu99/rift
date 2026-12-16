package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"rift/internal/protocol"
)

var (
	ErrNoProfile       = &Error{http.StatusNotFound, "找不到这条 Agent 配置"}
	ErrProfileConflict = &Error{http.StatusConflict, "这条 Agent 配置刚在别处改过，请刷新后再改"}
)

const (
	maxProfileName  = 40
	maxProfileModel = 200
	maxProfiles     = 100
)

// checkProfile normalizes and validates a profile against the caller's account.
func (s *Server) checkProfile(ctx context.Context, userID string, req protocol.SaveAgentProfileRequest) (protocol.AgentProfile, error) {
	p := protocol.AgentProfile{Name: strings.TrimSpace(req.Name), Agent: req.Agent, ProviderID: strings.TrimSpace(req.ProviderID),
		Model: strings.TrimSpace(req.Model), Effort: req.Effort, Revision: req.Revision}
	switch {
	case p.Agent != protocol.AgentClaudeCode && p.Agent != protocol.AgentAntigravity:
		return p, badRequest("请选择 Agent")
	case utf8.RuneCountInString(p.Name) > maxProfileName:
		return p, badRequest(fmt.Sprintf("名称最长 %d 个字", maxProfileName))
	case len(p.Model) > maxProfileModel:
		return p, badRequest("模型名称太长")
	case !p.Effort.Valid():
		return p, badRequest("不认识的推理强度")
	case p.Agent == protocol.AgentAntigravity && p.Effort != "":
		return p, badRequest("agy 暂不支持设置推理强度")
	case p.Agent == protocol.AgentAntigravity && p.ProviderID != "":
		return p, badRequest("模型供应商目前只支持 Claude Code")
	}
	if p.ProviderID != "" {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM account_providers WHERE user_id = ? AND id = ? AND deleted_at IS NULL`,
			userID, p.ProviderID).Scan(&n); err != nil {
			return p, fmt.Errorf("find provider: %w", err)
		}
		if n == 0 {
			return p, ErrNoProvider
		}
	}
	return p, nil
}

// AgentProfiles lists the caller's account profiles in the order they were added.
func (s *Server) AgentProfiles(ctx context.Context, cred string) (protocol.AgentProfilesResponse, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.AgentProfilesResponse{}, err
	}
	out := protocol.AgentProfilesResponse{Profiles: []protocol.AgentProfile{}}
	// created_at has one-second resolution; rowid keeps the order added within a second.
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, agent, provider_id, model, effort, revision, updated_at
		FROM account_agent_profiles WHERE user_id = ? AND deleted_at IS NULL ORDER BY created_at, rowid`, c.userID)
	if err != nil {
		return out, fmt.Errorf("list agent profiles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p protocol.AgentProfile
		if err := rows.Scan(&p.ID, &p.Name, &p.Agent, &p.ProviderID, &p.Model, &p.Effort, &p.Revision, &p.UpdatedAt); err != nil {
			return out, fmt.Errorf("scan agent profile: %w", err)
		}
		out.Profiles = append(out.Profiles, p)
	}
	return out, rows.Err()
}

// CreateAgentProfile adds a profile to the caller's account under a new id.
func (s *Server) CreateAgentProfile(ctx context.Context, cred string, req protocol.SaveAgentProfileRequest) (protocol.AgentProfile, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.AgentProfile{}, err
	}
	p, err := s.checkProfile(ctx, c.userID, req)
	if err != nil {
		return protocol.AgentProfile{}, err
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM account_agent_profiles WHERE user_id = ? AND deleted_at IS NULL`, c.userID).Scan(&n); err != nil {
		return protocol.AgentProfile{}, fmt.Errorf("count agent profiles: %w", err)
	}
	if n >= maxProfiles {
		return protocol.AgentProfile{}, badRequest(fmt.Sprintf("最多保存 %d 条 Agent 配置", maxProfiles))
	}
	p.ID, p.Revision, p.UpdatedAt = "ap_"+randomString(9), 1, s.stamp()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO account_agent_profiles (user_id, id, name, agent, provider_id, model, effort, revision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`, c.userID, p.ID, p.Name, p.Agent, p.ProviderID, p.Model, p.Effort, p.UpdatedAt, p.UpdatedAt); err != nil {
		return protocol.AgentProfile{}, fmt.Errorf("create agent profile: %w", err)
	}
	return p, nil
}

// UpdateAgentProfile changes one profile at the revision the caller last read.
func (s *Server) UpdateAgentProfile(ctx context.Context, cred, id string, req protocol.SaveAgentProfileRequest) (protocol.AgentProfile, error) {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return protocol.AgentProfile{}, err
	}
	p, err := s.checkProfile(ctx, c.userID, req)
	if err != nil {
		return protocol.AgentProfile{}, err
	}
	p.ID, p.UpdatedAt = id, s.stamp()
	res, err := s.db.ExecContext(ctx, `UPDATE account_agent_profiles SET name = ?, agent = ?, provider_id = ?, model = ?, effort = ?,
		revision = revision + 1, updated_at = ? WHERE user_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL`,
		p.Name, p.Agent, p.ProviderID, p.Model, p.Effort, p.UpdatedAt, c.userID, id, p.Revision)
	if err != nil {
		return protocol.AgentProfile{}, fmt.Errorf("update agent profile: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.AgentProfile{}, s.profileMiss(ctx, c.userID, id)
	}
	p.Revision++
	return p, nil
}

// DeleteAgentProfile removes one profile at the revision the caller last read; tasks keep what they were started with.
func (s *Server) DeleteAgentProfile(ctx context.Context, cred, id string, revision int64) error {
	c, err := s.authenticate(ctx, cred)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account_agent_profiles SET deleted_at = ?, revision = revision + 1, updated_at = ?
		WHERE user_id = ? AND id = ? AND revision = ? AND deleted_at IS NULL`, s.now().Unix(), s.stamp(), c.userID, id, revision)
	if err != nil {
		return fmt.Errorf("delete agent profile: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.profileMiss(ctx, c.userID, id)
	}
	return nil
}

// profileMiss explains a write that matched nothing: gone, or changed since it was read.
func (s *Server) profileMiss(ctx context.Context, userID, id string) error {
	var deleted sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT deleted_at FROM account_agent_profiles WHERE user_id = ? AND id = ?`, userID, id).Scan(&deleted)
	switch {
	case errors.Is(err, sql.ErrNoRows), err == nil && deleted.Valid:
		return ErrNoProfile
	case err != nil:
		return fmt.Errorf("find agent profile: %w", err)
	}
	return ErrProfileConflict
}
