// Package devicesettings keeps this device's own settings in device-settings.json (decision 0116).
package devicesettings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"rift/internal/netproxy"
	"rift/internal/protocol"
)

const (
	maxRelaySwitches = 200
	maxSwitchIDLen   = 64
	maxMemoryDevices = 100
	maxProxies       = 200
	maxOwnTools      = 50
	maxToolName      = 40
	maxToolNote      = 200
)

// ValidationError is a user-facing reason a change was refused.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Store holds whether tasks load what the agents installed here, whether this device forwards model requests for the
// account's other devices per provider, and whether they may open terminals here. Only what differs from the default
// is written down.
type Store struct {
	path string
	mu   sync.Mutex
	cur  protocol.DeviceSettings
	// Changed runs after a change was saved; nil means nobody listens.
	Changed func()
	// CanKeepAwake says this device can be kept from sleeping; without it the switch is neither shown nor taken.
	CanKeepAwake bool
}

// Open reads the settings at path; a missing file means the defaults.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read device settings: %w", err)
	}
	if err := json.Unmarshal(b, &s.cur); err != nil {
		return nil, errors.New("device-settings.json 读不出来，请删除这个文件后重新启动 Rift")
	}
	// Before decision 0123 one switch served every agent.
	if s.cur.HostExtensionsAgents == nil && s.cur.HostExtensions != nil && *s.cur.HostExtensions {
		s.cur.HostExtensionsAgents = allOn(true)
	}
	return s, nil
}

// Get is the settings with HostExtensions spelled out; a provider missing from RelayProviders and a nil RemoteTerminal,
// RemotePorts, AutoUpdate or Memory mean on.
func (s *Store) Get() protocol.DeviceSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view()
}

// hostAgents are the agents with a host switch, in the order the window lists them.
var hostAgents = []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity}

func allOn(on bool) map[protocol.AgentKind]bool {
	m := map[protocol.AgentKind]bool{}
	for _, a := range hostAgents {
		m[a] = on
	}
	return m
}

func (s *Store) view() protocol.DeviceSettings {
	d := s.cur
	d.HostExtensionsAgents = allOn(false)
	host := false
	for a, on := range s.cur.HostExtensionsAgents {
		d.HostExtensionsAgents[a] = on
		host = host || on
	}
	d.HostExtensions = &host
	d.KeepAwake = nil
	if s.CanKeepAwake {
		awake := s.cur.KeepAwake != nil && *s.cur.KeepAwake
		d.KeepAwake = &awake
	}
	d.RelayProviders = maps.Clone(d.RelayProviders)
	d.Proxies = map[string]protocol.ProxySetting{}
	for source, p := range s.cur.Proxies {
		d.Proxies[source] = shown(p)
	}
	return d
}

// Update applies change: a missing field stays as it is, and RelayProviders changes only the providers it names.
func (s *Store) Update(change protocol.DeviceSettings) (protocol.DeviceSettings, error) {
	next, err := s.update(change)
	// Out of the lock: whoever listens may read the settings.
	if err == nil && s.Changed != nil {
		s.Changed()
	}
	return next, err
}

func (s *Store) update(change protocol.DeviceSettings) (protocol.DeviceSettings, error) {
	if len(change.RelayProviders) > maxRelaySwitches {
		return protocol.DeviceSettings{}, &ValidationError{Msg: fmt.Sprintf("要关闭转发的供应商太多，最多 %d 个", maxRelaySwitches)}
	}
	for id := range change.RelayProviders {
		if len(id) > maxSwitchIDLen {
			return protocol.DeviceSettings{}, &ValidationError{Msg: "供应商 ID 太长"}
		}
	}
	for a := range change.HostExtensionsAgents {
		if a != protocol.AgentClaudeCode && a != protocol.AgentAntigravity {
			return protocol.DeviceSettings{}, &ValidationError{Msg: "不认识的 Agent"}
		}
	}
	if change.KeepAwake != nil && !s.CanKeepAwake {
		return protocol.DeviceSettings{}, &ValidationError{Msg: "这台设备不支持保持唤醒，目前只支持 Mac"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	proxies, err := s.mergeProxies(change.Proxies)
	if err != nil {
		return protocol.DeviceSettings{}, err
	}
	next := protocol.DeviceSettings{Proxies: proxies, RemoteTerminal: s.cur.RemoteTerminal, RemotePorts: s.cur.RemotePorts, AutoUpdate: s.cur.AutoUpdate, KeepAwake: s.cur.KeepAwake, Memory: s.cur.Memory, MemoryDevices: s.cur.MemoryDevices, Tools: s.cur.Tools}
	host := map[protocol.AgentKind]bool{}
	if change.HostExtensions != nil {
		host = allOn(*change.HostExtensions)
	} else {
		maps.Copy(host, s.cur.HostExtensionsAgents)
	}
	maps.Copy(host, change.HostExtensionsAgents)
	for _, on := range host {
		if on {
			next.HostExtensionsAgents = host
			// An older riftd reading this file sees the switch on when any agent has it.
			next.HostExtensions = ptrTrue()
			break
		}
	}
	if change.RemoteTerminal != nil {
		next.RemoteTerminal = change.RemoteTerminal
	}
	if next.RemoteTerminal != nil && *next.RemoteTerminal {
		next.RemoteTerminal = nil
	}
	if change.RemotePorts != nil {
		next.RemotePorts = change.RemotePorts
	}
	if next.RemotePorts != nil && *next.RemotePorts {
		next.RemotePorts = nil
	}
	if change.AutoUpdate != nil {
		next.AutoUpdate = change.AutoUpdate
	}
	if next.AutoUpdate != nil && *next.AutoUpdate {
		next.AutoUpdate = nil
	}
	if change.KeepAwake != nil {
		next.KeepAwake = change.KeepAwake
	}
	if next.KeepAwake != nil && !*next.KeepAwake {
		next.KeepAwake = nil
	}
	if change.Memory != nil {
		next.Memory = change.Memory
	}
	if next.Memory != nil && *next.Memory {
		next.Memory = nil
	}
	if ids := change.MemoryDevices; ids != nil {
		if len(*ids) > maxMemoryDevices || slices.ContainsFunc(*ids, func(id string) bool { return id == "" || len(id) > maxSwitchIDLen }) {
			return protocol.DeviceSettings{}, &ValidationError{Msg: "选的设备太多，或者设备编号不对"}
		}
		next.MemoryDevices = nil
		if len(*ids) > 0 {
			picked := slices.Clone(*ids)
			next.MemoryDevices = &picked
		}
	}
	if change.Tools != nil {
		if next.Tools, err = ownTools(*change.Tools); err != nil {
			return protocol.DeviceSettings{}, err
		}
	}
	off := maps.Clone(s.cur.RelayProviders)
	if off == nil {
		off = map[string]bool{}
	}
	for id, on := range change.RelayProviders {
		if on {
			delete(off, id)
		} else {
			off[id] = false
		}
	}
	if len(off) > maxRelaySwitches {
		return protocol.DeviceSettings{}, &ValidationError{Msg: fmt.Sprintf("要关闭转发的供应商太多，最多 %d 个", maxRelaySwitches)}
	}
	if len(off) > 0 {
		next.RelayProviders = off
	}
	if err := s.write(next); err != nil {
		return protocol.DeviceSettings{}, err
	}
	s.cur = next
	return s.view(), nil
}

// ownTools checks what the user says the device has; nil when that is nothing.
func ownTools(in []protocol.OwnTool) (*[]protocol.OwnTool, error) {
	out := []protocol.OwnTool{}
	for _, t := range in {
		t.Name, t.Note = strings.Join(strings.Fields(t.Name), " "), strings.TrimSpace(t.Note)
		switch {
		case t.Name == "" || utf8.RuneCountInString(t.Name) > maxToolName:
			return nil, &ValidationError{Msg: fmt.Sprintf("工具的名字要写 1 到 %d 个字", maxToolName)}
		case utf8.RuneCountInString(t.Note) > maxToolNote:
			return nil, &ValidationError{Msg: fmt.Sprintf("说明最多 %d 个字", maxToolNote)}
		case slices.ContainsFunc(out, func(o protocol.OwnTool) bool { return strings.EqualFold(o.Name, t.Name) }):
			return nil, &ValidationError{Msg: "已经有“" + t.Name + "”了"}
		}
		out = append(out, t)
	}
	switch {
	case len(out) > maxOwnTools:
		return nil, &ValidationError{Msg: fmt.Sprintf("最多写 %d 个", maxOwnTools)}
	case len(out) == 0:
		return nil, nil
	}
	return &out, nil
}

// OwnTools is what the user says this device has.
func (s *Store) OwnTools() []protocol.OwnTool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur.Tools == nil {
		return nil
	}
	return slices.Clone(*s.cur.Tools)
}

func (s *Store) write(d protocol.DeviceSettings) error {
	// The file only says what differs from the defaults.
	b, err := json.Marshal(struct {
		protocol.DeviceSettings
		Proxies map[string]protocol.ProxySetting `json:"proxies,omitempty"`
	}{d, d.Proxies})
	if err != nil {
		return fmt.Errorf("encode device settings: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("device settings dir: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write device settings: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace device settings: %w", err)
	}
	return nil
}

// HostAllowed says whether tasks of kind also load the skills, plugins and MCP servers that agent installed here.
func (s *Store) HostAllowed(kind protocol.AgentKind) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.HostExtensionsAgents[kind]
}

func ptrTrue() *bool { t := true; return &t }

// RelayAllowed says whether this device forwards model requests of provider id for the other devices.
func (s *Store) RelayAllowed(providerID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	on, listed := s.cur.RelayProviders[providerID]
	return !listed || on
}

// RemoteTerminal says whether the account's other devices and the web may open terminals here; the owner on this
// device always can.
func (s *Store) RemoteTerminal() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.RemoteTerminal == nil || *s.cur.RemoteTerminal
}

// Memory says whether the owner's agents here remember with Rift's tools.
func (s *Store) Memory() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.Memory == nil || *s.cur.Memory
}

// MemoryDevices are the other devices a new project shares its memories with.
func (s *Store) MemoryDevices() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur.MemoryDevices == nil {
		return nil
	}
	return slices.Clone(*s.cur.MemoryDevices)
}

// RemotePorts says whether other devices and the web may open pages served on this device.
func (s *Store) RemotePorts() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.RemotePorts == nil || *s.cur.RemotePorts
}

// AutoUpdate says whether riftd installs a new version by itself once the device has nothing to do.
func (s *Store) AutoUpdate() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.AutoUpdate == nil || *s.cur.AutoUpdate
}

// KeepAwake says whether this device stays awake while it is plugged in.
func (s *Store) KeepAwake() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.CanKeepAwake && s.cur.KeepAwake != nil && *s.cur.KeepAwake
}

// shown is p as it may be read: without its password.
func shown(p protocol.ProxySetting) protocol.ProxySetting {
	if u, err := netproxy.Parse(p.URL); p.Mode == protocol.ProxyCustom && err == nil {
		p.URL, p.HasPassword = netproxy.Bare(u)
	}
	return p
}

var providerID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}\z`)

func validSource(source string) bool {
	if kind, ok := strings.CutPrefix(source, protocol.ProxyAgentPrefix); ok {
		return slices.Contains(hostAgents, protocol.AgentKind(kind))
	}
	return providerID.MatchString(source)
}

// filled is p as written for source, with the password kept here when it names the same address without one.
// Caller holds s.mu.
func (s *Store) filled(source string, p protocol.ProxySetting) (protocol.ProxySetting, error) {
	switch p.Mode {
	case protocol.ProxyFollow, protocol.ProxyNone:
		return protocol.ProxySetting{Mode: p.Mode}, nil
	case protocol.ProxyCustom:
	default:
		return protocol.ProxySetting{}, &ValidationError{Msg: "不认识的代理设置"}
	}
	u, err := netproxy.Parse(p.URL)
	if err != nil {
		return protocol.ProxySetting{}, &ValidationError{Msg: err.Error()}
	}
	next := protocol.ProxySetting{Mode: p.Mode, URL: u.String()}
	if _, typed := u.User.Password(); !typed {
		if old := s.cur.Proxies[source]; shown(old).URL == next.URL {
			next.URL = old.URL
		}
	}
	return next, nil
}

func (s *Store) mergeProxies(change map[string]protocol.ProxySetting) (map[string]protocol.ProxySetting, error) {
	next := maps.Clone(s.cur.Proxies)
	for source, p := range change {
		if !validSource(source) {
			return nil, &ValidationError{Msg: "不认识的供应商或 Agent"}
		}
		p, err := s.filled(source, p)
		if err != nil {
			return nil, err
		}
		if p.Mode == protocol.ProxyFollow {
			delete(next, source)
			continue
		}
		if next == nil {
			next = map[string]protocol.ProxySetting{}
		}
		next[source] = p
	}
	if len(next) > maxProxies {
		return nil, &ValidationError{Msg: fmt.Sprintf("单独设了代理的太多，最多 %d 个", maxProxies)}
	}
	return next, nil
}

// Proxy is how this device reaches source, with the password: for sending requests, not for showing.
func (s *Store) Proxy(source string) protocol.ProxySetting {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.Proxies[source]
}

// DraftProxy is p as it would be saved for source, for trying it first.
func (s *Store) DraftProxy(source string, p protocol.ProxySetting) (protocol.ProxySetting, error) {
	if !validSource(source) {
		return protocol.ProxySetting{}, &ValidationError{Msg: "不认识的供应商或 Agent"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.filled(source, p)
}

// MoveProxy keeps the proxy of a provider that is gone from being left behind: to names what it is now, "" drops it.
func (s *Store) MoveProxy(from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.cur.Proxies[from]
	if !ok || from == to {
		return nil
	}
	next := s.cur
	next.Proxies = maps.Clone(s.cur.Proxies)
	delete(next.Proxies, from)
	if to != "" {
		next.Proxies[to] = p
	}
	if err := s.write(next); err != nil {
		return err
	}
	s.cur = next
	return nil
}
