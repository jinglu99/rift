package agenttools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"rift/internal/protocol"
)

// EnvToolName lists the names of the account's variables; agents get their values through rift-env (decision 0180).
const EnvToolName = "list_env"

// RequestEnvName asks the user for a variable: the agent gives its name and purpose, the user types the value into Rift.
const RequestEnvName = "request_env"

// EnvTools is Only for an agent that gets the tools about variables and nothing else.
const EnvTools = EnvToolName + "," + RequestEnvName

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
- 把这台设备上已有的凭证存进来，用管道直接传：
  gh auth token | rift-env --set GITHUB_TOKEN --note "推代码"
  cat 文件 | rift-env --set 变量名 --note "用途"
  不要先查看、打印或检查这个文件或命令的输出，你看到的内容都会留在对话里。只需要文件里的一部分时，用 jq、sed、cut 在管道里取。每次保存都会请用户批准。
- 需要的凭证还没有时，用 request_env 工具申请，写清名字和用途，用户会在 Rift 里填值。不要让用户把值发到对话里。`

const plainGuide = `

标着“=值”的是普通变量，不保密：Agent 启动时已经在环境里，命令中直接写 $变量名，不用 rift-env，也不用批准。刚添加或刚改过值的，在这次对话里要写成 rift-env 变量名 -- 命令，才是最新的值。`

// maxShown is the longest plain value written out; a longer one would crowd out the rest.
const maxShown = 200

// shown is the value of a plain variable as agents read it; ok is false for one that is better taken from the environment.
func shown(v protocol.EnvVarRef) (value string, ok bool) {
	value = v.Value
	if v.Behind {
		value += "（可能是旧的，正在等最新的值）"
	}
	return value, len([]rune(v.Value)) <= maxShown && !strings.ContainsFunc(v.Value, unicode.IsControl)
}

// FormatEnv is one line per variable: its name, whether it can be used on this device, and its note.
func FormatEnv(refs []protocol.EnvVarRef) string {
	if len(refs) == 0 {
		return "没有环境变量。用户可以在 Rift 的设置里添加。\n"
	}
	var b strings.Builder
	for _, v := range refs {
		where := "可以使用"
		switch value, ok := shown(v); {
		case !v.HasValue:
			where = away(v)
		case v.Kind == protocol.EnvVarPlain && ok:
			where = "普通，值是 " + value
		case v.Kind == protocol.EnvVarPlain:
			where = "普通，值较长，用 $" + v.Name + " 取"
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

func howTo(refs []protocol.EnvVarRef) string {
	if slices.ContainsFunc(refs, func(v protocol.EnvVarRef) bool { return v.Kind == protocol.EnvVarPlain }) {
		return guide + plainGuide
	}
	return guide
}

// envGuide says how to use the variables and names as many as fit; "" when there are none.
func envGuide(refs []protocol.EnvVarRef) string {
	if len(refs) == 0 {
		return ""
	}
	text := howTo(refs) + "\n\n现有变量："
	n := len([]rune(text))
	for i, v := range refs {
		line := "\n- " + v.Name
		if v.Kind == protocol.EnvVarPlain && v.HasValue {
			if value, ok := shown(v); ok {
				line += "=" + value
			} else {
				line += "（值较长，用 $" + v.Name + " 取）"
			}
		}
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
	return textResult(FormatEnv(refs)+"\n"+howTo(refs), false)
}

const requestEnvDescription = "Ask the user to add a credential to Rift that a command needs and list_env does not show. " +
	"Give its name (letters, digits, underscores, like GITHUB_TOKEN) and what it is for; the user types the value into Rift, where you do not see it. " +
	"Never ask for a credential in the conversation."

var requestEnvTool = map[string]any{
	"name":        RequestEnvName,
	"description": requestEnvDescription,
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{"type": "string", "description": "Name of the variable, such as GITHUB_TOKEN"},
			"note": map[string]any{"type": "string", "description": "What it is for and where to get it, in the user's language; never a value"},
		},
		"required": []string{"name", "note"},
	},
}

// callRequestEnv runs once the user has answered: the asking itself is the tool's approval, so all that is left is to say
// whether the value is there.
func (t Tools) callRequestEnv(ctx context.Context, name string) map[string]any {
	refs, err := t.EnvRefs(ctx)
	if err != nil {
		return textResult("没能读取环境变量："+err.Error(), true)
	}
	for _, v := range refs {
		if v.Name == name && v.HasValue {
			return textResult(fmt.Sprintf("用户已保存 %s。这样使用：rift-env %s -- 命令", name, name), false)
		}
	}
	return textResult("用户还没有填写这个变量的值。请告诉用户可以在 Rift 设置的“环境变量”里添加，不要让用户把值发到对话里。", true)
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
