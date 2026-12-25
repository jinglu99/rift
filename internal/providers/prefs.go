package providers

import (
	"strings"

	"rift/internal/protocol"
)

const (
	maxPrefsModel  = 200
	maxHiddenModel = 500
)

// CheckAgentPrefs normalizes one agent's settings and checks what does not depend on the account.
func CheckAgentPrefs(agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error) {
	p := protocol.AgentPrefs{Agent: agent, DefaultProviderID: strings.TrimSpace(req.DefaultProviderID),
		DefaultModel: strings.TrimSpace(req.DefaultModel), DefaultEffort: req.DefaultEffort, HiddenModels: []protocol.ModelRef{}, Revision: req.Revision}
	switch {
	case agent != protocol.AgentClaudeCode && agent != protocol.AgentAntigravity:
		return p, invalid("不认识的 Agent")
	case len(p.DefaultModel) > maxPrefsModel:
		return p, invalid("模型名称太长")
	case !p.DefaultEffort.Valid():
		return p, invalid("不认识的推理强度")
	case agent == protocol.AgentAntigravity && p.DefaultEffort != "":
		return p, invalid("agy 暂不支持设置推理强度")
	case agent == protocol.AgentAntigravity && p.DefaultProviderID != "":
		return p, invalid("模型供应商目前只支持 Claude Code")
	case len(req.HiddenModels) > maxHiddenModel:
		return p, invalid("隐藏的模型太多")
	}
	for _, m := range req.HiddenModels {
		m.ProviderID, m.Model = strings.TrimSpace(m.ProviderID), strings.TrimSpace(m.Model)
		if len(m.Model) > maxPrefsModel || len(m.ProviderID) > maxPrefsModel {
			return p, invalid("模型名称太长")
		}
		p.HiddenModels = append(p.HiddenModels, m)
	}
	return p, nil
}
