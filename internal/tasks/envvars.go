package tasks

import (
	"context"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/agent"
	"rift/internal/envrun"
	"rift/internal/envvars"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// EnvVars is the account's variables as this device has them (decision 0180).
type EnvVars interface {
	// Values is what this device holds for names; plain lists those that are no secret, missing those it has no value for.
	Values(names []string) (values map[string]string, plain, missing []string, err error)
	// Plain maps the plain variables here to their values: agents start with them.
	Plain() (map[string]string, error)
	Refs(ctx context.Context) ([]protocol.EnvVarRef, error)
	// Known is Refs as last heard, without asking anyone.
	Known() []protocol.EnvVarRef
	// Save keeps value as name on this device, replacing the value name has here.
	Save(ctx context.Context, name, note, value string) error
}

// EnvDeniedError means the task asked for variables nobody approved in it; the agent reads the text.
type EnvDeniedError struct {
	Names []string
	// Saving is set when the task wanted to save them, not use them.
	Saving bool
}

func (e *EnvDeniedError) Error() string {
	if e.Saving {
		return fmt.Sprintf("用户还没有批准保存 %s。请把“… | rift-env --set %s”直接写在要运行的命令里（不要放在脚本、引号或变量里），每次保存都会请用户批准。",
			strings.Join(e.Names, "、"), strings.Join(e.Names, " "))
	}
	return fmt.Sprintf("用户还没有批准这个任务使用 %s。请把“rift-env %s -- 命令”直接写在要运行的命令里（不要放在脚本、引号或变量里），这样会请用户批准。",
		strings.Join(e.Names, "、"), strings.Join(e.Names, " "))
}

// EnvMissingError means a variable has no value on this device; the agent reads the text.
type EnvMissingError struct{ Msg string }

func (e *EnvMissingError) Error() string { return e.Msg }

// envUse is which secrets a command of the task uses, plain variables needing no approval, and the command inside; none
// where the task gets no variables. Caller holds t.mu.
func (m *Manager) envUse(t *task, tool string, input map[string]any) (names []string, inner string) {
	cmd, _ := input["command"].(string)
	if tool != "Bash" || m.opt.EnvVars == nil || !m.ownAgent(t) {
		return nil, cmd
	}
	names, inner, _ = policy.EnvUse(cmd)
	return m.secretsOf(names), inner
}

// secretsOf is names without those of plain variables.
func (m *Manager) secretsOf(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	_, plain, _, err := m.opt.EnvVars.Values(names)
	if err != nil {
		return names
	}
	return without(names, plain)
}

func without(names, plain []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(plain, n) })
}

// envSets is which variables a command of the task saves. Caller holds t.mu.
func (m *Manager) envSets(t *task, tool string, input map[string]any) []string {
	if tool != "Bash" || m.opt.EnvVars == nil || !m.ownAgent(t) {
		return nil
	}
	cmd, _ := input["command"].(string)
	return policy.EnvSets(cmd)
}

// fullAccess is whether the user has the task run without asking. Caller holds t.mu.
func (t *task) fullAccess() bool {
	return t.t.PermissionMode == protocol.PermissionAll && !t.t.PlanMode
}

// envUnapproved is which of names the user has not approved in this task. Caller holds t.mu.
func (m *Manager) envUnapproved(t *task, names []string) []string {
	if t.fullAccess() {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return t.envOK[n] })
}

// decideRequestEnv is what becomes of the agent asking for a variable. The user is asked in every mode, as nobody else
// has the value; one whose value is here already needs no asking. Caller holds t.mu.
func (m *Manager) decideRequestEnv(t *task, input map[string]any) (policy.Outcome, string) {
	if m.opt.EnvVars == nil || !m.ownAgent(t) {
		return policy.Deny, "这个任务不能使用环境变量"
	}
	name, _ := input["name"].(string)
	if err := envvars.CheckName(name); err != nil {
		return policy.Deny, err.Error()
	}
	if m.envHere(name) {
		return policy.Allow, ""
	}
	return policy.Ask, ""
}

func (m *Manager) envHere(name string) bool {
	_, _, missing, err := m.opt.EnvVars.Values([]string{name})
	return err == nil && len(missing) == 0
}

// approveEnv remembers, for this run of riftd, that the user approved names in the task. Caller holds t.mu.
func (t *task) approveEnv(names []string) {
	if t.envOK == nil {
		t.envOK = map[string]bool{}
	}
	for _, n := range names {
		t.envOK[n] = true
	}
}

// approveSaves lets each of names be saved once. Caller holds t.mu.
func (t *task) approveSaves(names []string) {
	if t.envSaveOK == nil {
		t.envSaveOK = map[string]bool{}
	}
	for _, n := range names {
		t.envSaveOK[n] = true
	}
}

// EnvSave saves a credential a command of the token's task found on this device, once per approval.
func (m *Manager) EnvSave(ctx context.Context, token string, req protocol.AgentSaveEnvRequest) error {
	t, err := m.envTask(token)
	if err != nil {
		return err
	}
	ok := t.fullAccess() || t.envSaveOK[req.Name]
	delete(t.envSaveOK, req.Name)
	t.mu.Unlock()
	if !ok {
		return &EnvDeniedError{Names: []string{req.Name}, Saving: true}
	}
	return m.opt.EnvVars.Save(ctx, req.Name, req.Note, req.Value)
}

// envShown is what the approval card says of names. It asks nobody: the task's lock is held.
func (m *Manager) envShown(names []string) []protocol.EnvVarRef {
	if len(names) == 0 {
		return nil
	}
	known := m.opt.EnvVars.Known()
	have, _, _, _ := m.opt.EnvVars.Values(names)
	out := make([]protocol.EnvVarRef, 0, len(names))
	for _, n := range names {
		if i := slices.IndexFunc(known, func(r protocol.EnvVarRef) bool { return r.Name == n }); i >= 0 {
			ref := known[i]
			// The event is kept, and the card does not show it.
			ref.Value = ""
			out = append(out, ref)
			continue
		}
		_, ok := have[n]
		out = append(out, protocol.EnvVarRef{Name: n, HasValue: ok})
	}
	return out
}

// withPlain is plainEnv for the owner's agent on this device and nil for any other. What the startup scripts of the device
// or project set comes after and wins.
func (m *Manager) withPlain(t *task) []string {
	if !m.ownAgent(t) {
		return nil
	}
	return m.plainEnv()
}

// plainEnv is this process's environment with the plain variables; nil when there are none.
func (m *Manager) plainEnv() []string {
	if m.opt.EnvVars == nil {
		return nil
	}
	plain, err := m.opt.EnvVars.Plain()
	if err != nil {
		log.Printf("tasks: an agent starts without the plain variables: %v", err)
	}
	if len(plain) == 0 {
		return nil
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		_, ok := plain[k]
		return ok
	})
	for _, k := range slices.Sorted(maps.Keys(plain)) {
		env = append(env, k+"="+plain[k])
	}
	return env
}

// offerEnv lets the owner's agent find rift-env and rift-env find the task. The token stays in its file: agents print
// their environment freely, and what they print is kept. Caller holds t.mu or owns t.
func (m *Manager) offerEnv(t *task, spec *agent.SessionSpec) {
	if m.opt.EnvVars == nil || spec.ToolsConfig == "" || !m.ownAgent(t) {
		return
	}
	base := spec.BaseEnv
	if base == nil {
		base = os.Environ()
	}
	env, path := make([]string, 0, len(base)+2), ""
	for _, kv := range base {
		switch k, v, _ := strings.Cut(kv, "="); k {
		case "PATH":
			path = v
		case envrun.TaskFileEnv:
		default:
			env = append(env, kv)
		}
	}
	bin := EnvBinDir(m.opt.DataDir)
	if path != "" {
		bin += string(os.PathListSeparator) + path
	}
	spec.BaseEnv = append(env, "PATH="+bin, envrun.TaskFileEnv+"="+spec.ToolsConfig)
	spec.AskCommands, spec.RiftTools = append(spec.AskCommands, envrun.Name), true
}

// EnvBinDir is the folder with rift-env in riftd's data directory; it goes first in the PATH of the owner's agents.
func EnvBinDir(dataDir string) string { return filepath.Join(dataDir, "bin") }

// envTask is the task of token if it may use variables: the owner's own, its agent here and running.
func (m *Manager) envTask(token string) (*task, error) {
	t := m.taskByToken(token)
	if token == "" || t == nil || m.opt.EnvVars == nil {
		return nil, ErrAgentToken
	}
	if err := t.lock(); err != nil {
		return nil, ErrAgentToken
	}
	if !m.ownAgent(t) || t.sess == nil {
		t.mu.Unlock()
		return nil, ErrAgentToken
	}
	return t, nil
}

// EnvValues hands the values of names to a command of the token's task: all of them, or none and why.
func (m *Manager) EnvValues(ctx context.Context, token string, names []string) (protocol.AgentEnvResponse, error) {
	none := protocol.AgentEnvResponse{}
	t, err := m.envTask(token)
	if err != nil {
		return none, err
	}
	// Read once, so that what counts as plain and what is handed out are the same.
	vals, plain, missing, err := m.opt.EnvVars.Values(names)
	denied := m.envUnapproved(t, without(names, plain))
	t.mu.Unlock()
	if len(denied) > 0 {
		return none, &EnvDeniedError{Names: denied}
	}
	if err != nil {
		return none, err
	}
	if len(missing) == 0 {
		return protocol.AgentEnvResponse{Values: maps.Clone(vals), Plain: plain}, nil
	}
	known, _ := m.EnvRefs(ctx, token)
	var why []string
	for _, n := range missing {
		i := slices.IndexFunc(known, func(r protocol.EnvVarRef) bool { return r.Name == n })
		near := slices.IndexFunc(known, func(r protocol.EnvVarRef) bool { return strings.EqualFold(r.Name, n) })
		switch {
		case i < 0 && near >= 0:
			why = append(why, fmt.Sprintf("没有叫 %s 的环境变量，名字要写成 %s（区分大小写）", n, known[near].Name))
		case i < 0:
			why = append(why, fmt.Sprintf("没有叫 %s 的环境变量，用 %s 查看有哪些", n, policy.ListEnvCommand))
		case len(known[i].Devices) > 0:
			why = append(why, fmt.Sprintf("这台设备没有 %s 的值，%s 上有", n, strings.Join(known[i].Devices, "、")))
		default:
			why = append(why, fmt.Sprintf("这台设备没有 %s 的值", n))
		}
	}
	return none, &EnvMissingError{strings.Join(why, "；")}
}

// EnvRefs is what the agent of the token's task is told about the account's variables, never a value.
func (m *Manager) EnvRefs(ctx context.Context, token string) ([]protocol.EnvVarRef, error) {
	t, err := m.envTask(token)
	if err != nil {
		return nil, err
	}
	t.mu.Unlock()
	return m.opt.EnvVars.Refs(ctx)
}
