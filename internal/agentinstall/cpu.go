package agentinstall

import (
	"cmp"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// CPUNeeds are the x86-64 features an agent's official build stops on without (agy: "compiled with pclmul enabled").
var CPUNeeds = map[protocol.AgentKind][]string{
	protocol.AgentAntigravity: {"pclmulqdq"},
}

// cpuNames are the features as users may know them, for the message.
var cpuNames = map[string]string{"pclmulqdq": "PCLMUL"}

// UnsupportedError refuses an agent this device's processor cannot run.
type UnsupportedError struct{ Msg string }

func (e *UnsupportedError) Error() string { return e.Msg }

// MissingCPU lists the features of need that a /proc/cpuinfo text lacks; without a flags line it claims nothing.
func MissingCPU(cpuinfo string, need []string) []string {
	var flags []string
	found := false
	for line := range strings.Lines(cpuinfo) {
		key, val, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != "flags" {
			continue
		}
		found = true
		flags = strings.Fields(val)
		break
	}
	if !found {
		return nil
	}
	var out []string
	for _, f := range need {
		if !slices.Contains(flags, f) {
			out = append(out, f)
		}
	}
	return out
}

// CPUProblem says why this device's processor cannot run kind; "" when it can, or when it cannot tell (only Linux x86-64 is checked).
func CPUProblem(kind protocol.AgentKind) string {
	need := CPUNeeds[kind]
	if len(need) == 0 || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return ""
	}
	info, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	return cpuMessage(kind, MissingCPU(string(info), need))
}

func cpuMessage(kind protocol.AgentKind, missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	names := make([]string, len(missing))
	for i, f := range missing {
		names[i] = cmp.Or(cpuNames[f], f)
	}
	return fmt.Sprintf("这台设备的处理器不支持 %s（缺少 %s 指令）。如果是虚拟机，把 CPU 类型改成直通宿主机（host）后再试", Names[kind], strings.Join(names, "、"))
}
