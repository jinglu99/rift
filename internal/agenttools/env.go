package agenttools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"rift/internal/protocol"
)

// EnvToolName lists the names of the account's variables; agents get their values through rift-env (decision 0160).
const EnvToolName = "list_env"

const (
	// maxGuide keeps clear of where Claude Code cuts a server's instructions off, near 4000 characters.
	maxGuide = 3500
	// guideTimeout bounds what the agent's start waits for the list.
	guideTimeout = 3 * time.Second
)

// EnvRefs is what the agent may know of the account's variables.
type EnvRefs func(ctx context.Context) ([]protocol.EnvVarRef, error)

const guide = `Rift 环境变量：用户把凭证存在 Rift 里，你只知道名字。命令需要某个凭证时在前面加 rift-env，只有这条命令拿得到值：
  rift-env 变量名 -- 命令 参数
要在命令行里直接引用变量，用单引号：
  rift-env TOKEN -- sh -c 'curl -H "Authorization: $TOKEN" 网址'
- 第一次用某个变量时会请用户批准。把 rift-env 直接写在要运行的命令里，不要藏进脚本。
- 不要把凭证的值写进记忆、文件或回复，写变量名。命令输出里的值会显示成 [变量名]。
- 用户直接发来凭证的值时，建议用户存到 Rift 设置的“环境变量”里。`

// FormatEnv is one line per variable: its name, whether it can be used on this device, and its note.
func FormatEnv(refs []protocol.EnvVarRef) string {
	if len(refs) == 0 {
		return "没有环境变量。用户可以在 Rift 的设置里添加。\n"
	}
	var b strings.Builder
	for _, v := range refs {
		where := "可以使用"
		if !v.HasValue {
			where = away(v)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\n", v.Name, where, v.Note)
	}
	return b.String()
}

func away(v protocol.EnvVarRef) string {
	if len(v.Devices) == 0 {
		return "这台设备没有值"
	}
	return "这台设备没有值，" + strings.Join(v.Devices, "、") + " 上有"
}

// envGuide says how to use the variables and names as many as fit; "" when there are none.
func envGuide(refs []protocol.EnvVarRef) string {
	if len(refs) == 0 {
		return ""
	}
	text := guide + "\n\n现有变量："
	n := len([]rune(text))
	for i, v := range refs {
		line := "\n- " + v.Name
		if v.Note != "" {
			line += "：" + v.Note
		}
		if !v.HasValue {
			line += "（" + away(v) + "）"
		}
		more := fmt.Sprintf("\n还有 %d 个，用 %s 工具查看。", len(refs)-i, EnvToolName)
		if n += len([]rune(line)); n+len([]rune(more)) > maxGuide {
			return text + more
		}
		text += line
	}
	return text
}

// guideNow is envGuide of the variables as they are now; an agent must start without them too.
func (t Tools) guideNow(ctx context.Context) string {
	if t.EnvRefs == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, guideTimeout)
	defer cancel()
	refs, err := t.EnvRefs(ctx)
	if err != nil {
		return ""
	}
	return envGuide(refs)
}

func (t Tools) callListEnv(ctx context.Context) map[string]any {
	refs, err := t.EnvRefs(ctx)
	if err != nil {
		return textResult("没能读取环境变量："+err.Error(), true)
	}
	return textResult(FormatEnv(refs)+"\n"+guide, false)
}

// SocketEnvRefs asks riftd over its local socket with the task's token.
func SocketEnvRefs(socket, token string) EnvRefs {
	client := socketClient(socket)
	return func(ctx context.Context) ([]protocol.EnvVarRef, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://riftd/v1/agent/env", nil)
		if err != nil {
			return nil, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			return nil, errors.New("连不上 riftd")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("riftd 返回 %d", resp.StatusCode)
		}
		var l protocol.AgentEnvList
		if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&l); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}
		return l.Vars, nil
	}
}
