// Package providers holds user-configured model providers: validation, per-device routing, the local key file and launch env (decision 0064).
package providers

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"rift/internal/protocol"
)

// localPlaceholderKey is sent to keyless local models so Claude Code never falls back to its OAuth login against the endpoint.
const localPlaceholderKey = "rift-local"

const (
	maxNameLen = 40
	maxModels  = 50
)

// ValidationError is a user-facing reason a provider config was refused; it never contains the config itself.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(msg string) error { return &ValidationError{msg} }

// Validate checks the non-secret config every device and the server agree on.
func Validate(c protocol.ProviderConfig) error {
	name := strings.TrimSpace(c.Name)
	switch {
	case name == "":
		return invalid("请填写供应商名称")
	case len([]rune(name)) > maxNameLen:
		return invalid(fmt.Sprintf("供应商名称不能超过 %d 个字", maxNameLen))
	case !c.Kind.Valid():
		return invalid("不认识的供应商类型")
	case strings.TrimSpace(c.HomeDeviceID) == "":
		return invalid("缺少配置这个供应商的设备")
	}
	if err := validateURL(c.Kind, c.BaseURL); err != nil {
		return err
	}
	if len(c.Models) == 0 {
		return invalid("至少填写一个模型")
	}
	if len(c.Models) > maxModels {
		return invalid(fmt.Sprintf("模型不能超过 %d 个", maxModels))
	}
	seen := map[string]bool{}
	for _, m := range c.Models {
		id := strings.TrimSpace(m.ID)
		if id == "" || id != m.ID || strings.ContainsAny(id, " \t\n,") {
			return invalid("模型名称不能为空，也不能带空格或逗号")
		}
		if seen[id] {
			return invalid("模型名称重复：" + id)
		}
		seen[id] = true
	}
	return nil
}

// validateURL keeps keys out of the address (the server stores it) and local models on loopback (no SSRF into the LAN).
func validateURL(kind protocol.ProviderKind, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return invalid("服务地址格式不对")
	}
	switch {
	case u.Scheme != "http" && u.Scheme != "https":
		return invalid("服务地址要以 https:// 或 http:// 开头")
	case u.User != nil, u.RawQuery != "", u.ForceQuery:
		return invalid("服务地址里不能带用户名、密码或查询参数，密钥请填在密钥一栏")
	case u.Fragment != "", u.Hostname() == "", u.Opaque != "":
		return invalid("服务地址格式不对")
	}
	loopback := IsLoopback(u.Hostname())
	if kind == protocol.ProviderLocal && !loopback {
		return invalid("本地模型只能用本机地址（127.0.0.1 或 localhost）")
	}
	if u.Scheme == "http" && !loopback {
		return invalid("第三方服务地址要用 https://，只有本机地址可以用 http://")
	}
	return nil
}

// IsLoopback reports whether host can only reach this machine.
func IsLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Resolve derives how deviceID reaches p: an explicit route wins, then the home device goes direct and every other device via it.
func Resolve(p protocol.ProviderConfig, routes []protocol.ProviderDeviceRoute, deviceID string) protocol.ProviderDeviceState {
	for _, r := range routes {
		if r.ProviderID == p.ID && r.DeviceID == deviceID {
			st := protocol.ProviderDeviceState{DeviceID: deviceID, Mode: r.Mode, Explicit: true}
			if r.Mode == protocol.RouteVia {
				st.ViaDeviceID = r.ViaDeviceID
			}
			return st
		}
	}
	if deviceID == p.HomeDeviceID {
		return protocol.ProviderDeviceState{DeviceID: deviceID, Mode: protocol.RouteDirect}
	}
	return protocol.ProviderDeviceState{DeviceID: deviceID, Mode: protocol.RouteVia, ViaDeviceID: p.HomeDeviceID}
}

var ErrNoKey = errors.New("这台设备还没有填写这个供应商的密钥")

// Env is the extra environment for Claude Code to talk to p directly from this device; only ever for non-OAuth runs.
func Env(p protocol.ProviderConfig, key string) ([]string, error) {
	if key == "" {
		if p.Kind != protocol.ProviderLocal {
			return nil, ErrNoKey
		}
		key = localPlaceholderKey
	}
	return []string{"ANTHROPIC_BASE_URL=" + strings.TrimSpace(p.BaseURL), "ANTHROPIC_API_KEY=" + key}, nil
}
