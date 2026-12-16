# 一键安装 Agent 技术方案

> 更新：2026-12-16
> 状态：进行中
> 里程碑：单独功能，不在 milestones.md 的里程碑里（负责人 2026-12-16 批准设计 `.artideck/artifacts/document/agent-install/doc.xml`，决策 0099）

## 1. 目标与演示场景

新加一台 Linux 服务器，在桌面端「设置 → 设备 → 这台服务器」里看到 Claude Code「未安装」，点「安装」，看到正在安装和输出，装好后变成「未登录」并出现「登录」；点「登录」弹出连到这台服务器的终端，打开里面的链接授权、粘回授权码，终端结束后状态变成「已登录」，就能在这台服务器上开任务。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| AI-1 | 命令查找兜底 | PATH 里找不到 `claude` / `agy` 时，找 `$HOME/.local/bin/<命令>`；检测、启动任务、登录都用同一个结果 |
| AI-2 | 安装管理器 | 只认 `claude-code`、`agy`；Linux x86-64 上处理器缺 agy 需要的指令（PCLMUL）时拒绝安装并说明原因（409，决策 0101）；HTTPS 下载写死的官方脚本，经 stdin 交给 `bash -s`；每个 Agent 一份状态 `idle/running/done/failed`；同一 Agent 在装时再点返回当前状态，另一个在装回 409；输出留最后 64 KB；超时 10 分钟；失败原因分三类（下载不了附手动命令、脚本退出码非零、装完仍找不到命令） |
| AI-3 | 安装接口 | `POST /v1/agents/{kind}/install` 开始、`GET` 查状态；只有设备主人，被分享用户 403，未知 kind 400；装完清检测缓存；远程设备经 `/v1/devices/{id}/...` 代理使用 |
| AI-4 | 登录终端 | `GET /v1/agents/{kind}/login`（WebSocket，终端帧格式同任务终端）只运行 `claude auth login` 或 `agy login --no-browser`，不开 shell；Claude Code 登录带 `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`；同一 Agent 同时一个；命令退出后关闭并清检测缓存；只有设备主人；处理器跑不了的 Agent 回 409（决策 0101） |
| AI-5 | 设备详情界面 | Agent 行按状态显示 安装 / 进度+可展开输出 / 失败原因+手动命令+重试 / 登录；被分享设备不显示；网页版只有账号里的设备 |
| AI-6 | Agent 配置列表 | 列表补 Claude Code 未安装 / 未登录、agy 未登录提示和按钮（网页版不放按钮）；新建任务菜单提示写成「未安装，去设置里安装」，Claude Code 仍可选（决策 0082） |

### 不做的事

更新、卸载、代理和镜像、手机端、Windows、被分享用户安装或登录。

## 3. 技术方案

### 3.1 整体流程

见设计文档的时序图：界面 → 目标设备 riftd 下载并执行官方脚本 → 轮询状态 → 装完重新检测 → 打开登录终端 → 用户粘贴授权码 → 命令退出后重新检测。

实测（2026-12-16，临时 HOME、不完成登录）：
- `claude auth login`：输出「If the browser didn't open, visit: <链接>」（链接是 OSC 8 超链接）和「Paste code here if prompted >」，启动要 10 秒以上；有的网络下（Astra，2026-12-16）一直不出链接，带上 `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` 后 0.1 秒就出来（决策 0101）。
- `agy login --no-browser`：输出「Open this URL in a browser to sign in with Google: <链接>」和「Paste the authorization code (or full callback URL) and press Enter:」。

### 3.2 协议和接口变更

```json
{"agent":"claude-code","status":"failed","started_at":"…","ended_at":"…","error":"这台设备下载不了安装脚本","manual_command":"curl -fsSL https://claude.ai/install.sh | bash","output":"…"}
```

`protocol.AgentInstallState`，`shared/types.ts` 同步。只新增接口，不改旧字段，`protocol.Version` 不变。

| 方法 | 路径 | 鉴权 | 响应 / 错误 |
|---|---|---|---|
| POST | `/v1/agents/{kind}/install` | 设备主人 | 200 `AgentInstallState`；400 未知 kind；403 非主人；409 另一个在装 |
| GET | `/v1/agents/{kind}/install` | 设备主人 | 200 `AgentInstallState` |
| GET | `/v1/agents/{kind}/login`（WebSocket） | 设备主人 | 终端帧；400 未知 kind；403 非主人；409 已有登录终端 |

### 3.3 数据存储

不落盘：安装状态和输出只在内存，riftd 重启清空；终端内容和授权码不进日志、不进 SQLite。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/agent` | `LookPath` 兜底；适配器 `ForgetDetect` |
| `internal/agentinstall`（新） | 安装管理器。放不进 `internal/agent`（那里只放引擎接口和各引擎实现）也放不进 `internal/api`（那里只做 HTTP） |
| `internal/terminal` | 按 key 运行固定命令的入口 |
| `internal/api` | 安装和登录接口 |
| `cmd/riftd` | 接上官方脚本地址 |
| `test/fake-agents` | 假 Agent 的登录命令 |
| `shared/`、`desktop/src` | 状态映射、设备详情和 Agent 配置列表界面 |

### 3.5 安全

- 新接口默认拒绝，只放行设备主人；kind 走白名单；脚本地址和登录命令写死在代码里，请求里传不进命令、参数或网址；测试用的脚本地址只能经构造参数注入，生产构建和远程请求改不了。
- 只接受 HTTPS，不跟随跳到别的域名。
- OAuth 订阅路径不变：登录由 Agent 在那台设备上自己完成，凭证留在设备上；不设置 `ANTHROPIC_BASE_URL`，不读取、不转发 OAuth token。授权码只作为终端输入经双向 TLS 通道到达 PTY。
- 安装输出和终端内容不进日志和 SQLite。

### 3.6 失败和边界情况

- 下载失败、脚本失败、装完找不到命令：各自中文原因；下载失败附手动命令。
- 超时 10 分钟杀掉脚本进程组。
- riftd 退出时杀掉安装进程和登录终端；重启后状态回到 idle。
- WebSocket 断开时结束登录命令。
- HOME 没设置时不做兜底查找。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e |
|---|---|---|---|
| AI-1 | 临时 HOME 兜底、HOME 为空 | — | — |
| AI-2 | 成功、下载 404 / 连不上、非零退出、装完找不到、并发、未知 kind、截断、http 被拒 | — | — |
| AI-3 | 主人 200、被分享 403、未知 400、忙 409 | 本地假脚本：未安装 → 安装 → 已安装；下载失败 | 设备详情点安装看到状态变化 |
| AI-4 | 固定命令、同 key 只一个、403 / 400 | 开登录终端、发授权码、变已登录 | 登录终端打开并完成（假 Agent） |
| AI-5 | 状态到按钮映射、路由 | — | 同上；被分享设备没有按钮 |
| AI-6 | 列表提示函数 | — | — |
