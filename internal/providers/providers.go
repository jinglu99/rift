// Package providers holds user-configured model providers: validation, per-device routing, the local key file and launch env (decision 0071).
package providers

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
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

var (
	errKeyHeader = invalid("不认识的密钥发送方式")
	errProtocol  = invalid("不认识的接口协议")
)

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
	case !c.KeyHeader.Valid():
		return errKeyHeader
	}
	if err := validateURL(c.Kind, c.BaseURL); err != nil {
		return err
	}
	if !c.Sharing.Valid() {
		return invalid("不认识的使用范围")
	}
	if c.Sharing == protocol.SharingShared && onLoopback(c.BaseURL) {
		return invalid("服务地址是本机地址，其他设备连不上，不能选「共享」，可以选「转发」")
	}
	for i, p := range c.Protocols {
		if !p.Valid() || slices.Contains(c.Protocols[:i], p) {
			return errProtocol
		}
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

func onLoopback(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	return err == nil && IsLoopback(u.Hostname())
}

// Resolve derives how deviceID reaches p. The home device goes direct and p.Sharing says what the others do (decision 0200);
// explicit routes only count where devices are set one by one, and win there. For a provider from before Sharing, other
// devices go direct with DirectDefault, except when its address is the home's own loopback; else they go via the home.
func Resolve(p protocol.ProviderConfig, routes []protocol.ProviderDeviceRoute, deviceID string) protocol.ProviderDeviceState {
	for _, r := range routes {
		if p.Sharing.PerDevice() && r.ProviderID == p.ID && r.DeviceID == deviceID {
			st := protocol.ProviderDeviceState{DeviceID: deviceID, Mode: r.Mode, Explicit: true}
			if r.Mode == protocol.RouteVia {
				st.ViaDeviceID = r.ViaDeviceID
			}
			return st
		}
	}
	switch {
	case deviceID == p.HomeDeviceID, p.Sharing == protocol.SharingShared,
		p.Sharing == protocol.SharingUnset && p.DirectDefault && !onLoopback(p.BaseURL):
		return protocol.ProviderDeviceState{DeviceID: deviceID, Mode: protocol.RouteDirect}
	case p.Sharing == protocol.SharingPrivate, p.Sharing == protocol.SharingCustom:
		return protocol.ProviderDeviceState{DeviceID: deviceID, Mode: protocol.RouteOff}
	}
	return protocol.ProviderDeviceState{DeviceID: deviceID, Mode: protocol.RouteVia, ViaDeviceID: p.HomeDeviceID}
}

// getsKey says whether p's key is carried to deviceID: a provider from before Sharing goes everywhere (decision 0108),
// any other only to the devices that reach it themselves.
func getsKey(p protocol.ProviderConfig, routes []protocol.ProviderDeviceRoute, deviceID string) bool {
	return p.Sharing == protocol.SharingUnset || Resolve(p, routes, deviceID).Mode == protocol.RouteDirect
}

var ErrNoKey = errors.New("这台设备还没有填写这个供应商的密钥")
