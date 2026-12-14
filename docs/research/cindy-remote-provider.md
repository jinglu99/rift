# Cindy 远程 provider（在 A 上使用 B 的 Agent）设计调研

调研对象：github.com/makecindy/cindy（main 分支，2026-12-14 读取）。
标注说明：**[已核实]** 表示读过对应源码；**[推断]** 表示根据命名、调用关系或部分代码推出，没有逐行确认。
文中路径默认相对于 `apps/desktop/src/main/`，以 `packages/` 开头的除外。

---

## 0. 一句话结论

**Agent 进程跑在供应商电脑 B 上，用 B 本机的登录或凭证直接请求模型；文件读写和命令执行通过一个 MCP 服务（`cindy_exec`）反向隧道回到任务电脑 A 上执行。**
模型凭证不离开 B，也不做 HTTP API 级别的订阅代理。Cindy 远程化的是**工具**，不是**模型请求**。

```
        任务电脑 A（controller + executor）                    供应商电脑 B（host）
 ┌──────────────────────────────────────┐            ┌────────────────────────────────────────┐
 │ UI / 会话状态                          │  open/call │ runHost：创建 run、管理 EventLog          │
 │ RemoteAgentRunClient ────────────────────────────▶│                                        │
 │ Poller ◀── poll(runId,cursor) ────────────────────│ EventLog（NDJSON，按字节偏移读取）         │
 │                                      │            │                                        │
 │ Executor（Bash/Read/Write/Edit…）     │◀─ request ─│ tunnel：127.0.0.1 HTTP + 随机 token      │
 │   + gate（审批）                      │── reply ──▶│   /mcp/cindy_exec、/mcp/<A 的其他 MCP>  │
 │ A 本机的其他 MCP server               │            │        ▲                               │
 └──────────────────────────────────────┘            │        │ MCP over HTTP                  │
                                                     │ Claude Code / Codex / ACP 引擎            │
                                                     │   内置的文件和 shell 工具被禁用             │
                                                     │   模型请求用 B 的登录 → Anthropic/OpenAI   │
                                                     └────────────────────────────────────────┘
```

---

## 1. Agent 进程在哪里运行，工具在哪里执行

### 1.1 引擎运行在 B 上 [已核实]
- `remote-agent/host/runHost.ts`：B 收到 `open` 后调用 `startHostedRun(run, {...tunnel, mcpServers, workspace, options})` 启动引擎会话。支持 `claude-code`、`codex`、`pi`，以及插件引擎（ACP）（见 `builtinKindOf`、`REMOTE_AGENT_PLUGIN_ENGINE_KIND`）。
- 引擎读取的 `CLAUDE.md`、`AGENTS.md`、`.claude/settings*.json` 等文件由 A 打包发给 B（`wire.ts` 中 `RemoteAgentOpenPayload` 的 `projectFiles`、`ancestorFiles`、`personal`）。B 在 `shadowDir` / `mirrorRoot` 下建一个**影子工作区**，路径和 A 保持一致（`virtualWorkspace`，`runHost.ts` 约 1743–1810 行）。这样引擎看到的工作目录是 A 的路径，但磁盘上并没有项目文件。

### 1.2 文件和命令在 A 上执行 [已核实]
- `packages/maker-core/src/agents/shared/device-hosted.ts`：
  - `DEVICE_HOSTED_DISALLOWED_CLAUDE_TOOLS = ['Bash','BashOutput','KillShell','Read','Write','Edit','MultiEdit','NotebookEdit','Glob','Grep','LS','PowerShell','EnterWorktree','ExitWorktree']`：Claude Code 的这些内置工具全部禁用（`claude-code/index.ts` 第 1625 行加入 disallowedTools）。
  - 替代品是 MCP server `cindy_exec` 提供的 `mcp__cindy_exec__Bash/Read/Write/Edit/NotebookEdit…`。系统提示里会注入一段说明：“File and shell tools are provided as …”。搜索也改为通过转发的 Bash 执行 `rg`。
  - 对 ACP 插件引擎（即 agy 这一类），提示词写的是：“Your own file and shell tools are turned off … Use the tools of the cindy_exec MCP server”（`deviceHostedPluginEngineNote`）。也就是说，**ACP 引擎同样依靠提示词和工具配置把操作导向 cindy_exec**。
- A 端执行器：`remote-agent/executor/executor.ts`（文件读写、编辑、ripgrep、shell 会话、后台任务、webFetch），`executor/ccMcp.ts` 把它包装成 MCP JSON-RPC 服务（`initialize`、`tools/list`、`tools/call`，支持批量请求），`executor/gate.ts` 负责审批和越权拦截，`executor/workspace.ts` 做路径约束。
- **A 本机的其他 MCP server 也一并转发**：payload 里的 `mcpServers: string[]` 列出名字，B 端的 MCP URL 是 `${tunnelUrl}/mcp/<name>`（`deviceHostedMcpUrl`）。
- 引擎自带的、不涉及文件系统的工具（Agent/Task、TodoWrite、WebSearch、Skill 等）仍在 B 上运行（`DEVICE_HOSTED_GUEST_CLAUDE_TOOLS`）。

### 1.3 隧道 [已核实]
- `remote-agent/host/tunnel.ts`：B 在 127.0.0.1 上开一个 HTTP + WebSocket 服务，用 `randomBytes` 生成 token 并用 `timingSafeEqual` 校验，限制请求体最大 48MB，MCP 保活间隔 15 秒。
- 引擎访问 `http://127.0.0.1:<port>/mcp/cindy_exec` 时，B 端的 `reverseHttp()` 把 HTTP 请求序列化为 `{type:'http', method, path, headers, body(base64)}`，作为一条 `request` 事件写入 EventLog。A 通过轮询拿到后，交给本地的 executor 或 MCP 处理，再用 `reply` 回传结果（`runHost.ts` 约 1650–1700 行）。
- 会追踪 MCP 握手；`cindy_exec` 没有就绪时报错 `[REMOTE_EXEC_MCP_UNREADY]`（`execMcpHandshake.ts`）。

---

## 2. 模型请求的链路

### 2.1 Claude 订阅（OAuth）[已核实]
- `docs/dev-rules/credentials-and-local-storage.md`（红线规则）：“Claude 订阅只经未修改官方 CLI 登录与直连 Anthropic，不设 `ANTHROPIC_BASE_URL` / `CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST`”。
- `claude-code/index.ts` 第 1320 行：`nativeCliAuth = !remoteHostId && effectiveCredentialMode === 'oauth-bearer'`。这种模式下：
  - 不加 guest route header（第 1476 行：`guestProvider && !nativeCliAuth`）。
  - 如果工作区 settings 试图改写模型端点，直接结束会话（第 2000 行 `claude_subscription_workspace_override`）。
- 因此订阅请求的链路是：**B 上未修改的官方 Claude Code → Anthropic**。Token 只在 B 上，A 永远拿不到。

### 2.2 API Key / BYOK / 第三方网关 [已核实 + 部分推断]
- 引擎同样跑在 B 上，模型请求先经过 **B 本机**的兼容代理（`maker-host/anthropicCompatProxyHostCore.ts`、`codex-proxy-host.ts`、`anthropicResponsesBridgeHostCore.ts`），再发往上游。[已核实文件存在，链路细节为推断]
- 当使用者是“guest”（别人分享给你的 provider）时，B 会签发一个 `routeToken`，引擎通过 `ANTHROPIC_CUSTOM_HEADERS: x-cindy-guest-route: <token>` 带上它（`maker-host/guest-provider-route-store.ts`、`claude-code/index.ts` 1476–1489 行）。B 本机的代理据此做模型白名单检查和用量计量。[已核实]
- 结论：**即使是 API Key，也不在 A 和 B 之间做 HTTP 代理**。代理只在 B 本机，凭证同样不离开 B。

### 2.3 Codex（ChatGPT 登录）[推断]
- 同样是“引擎跑在 B 上”的模式（`packages/maker-core/src/agents/codex/device-hosted-guest.ts`、`host/sharedCodexTurnValue.ts`）。从 `codex-proxy-host.ts` 来看，B 本机有代理负责计量和选路，但订阅凭证始终在 B 上。

### 2.4 唯一一处“跨机器使用 BASE_URL”的场景：SSH 远程主机 [已核实]
- `remote-ssh/remoteClaudeEnvCore.ts`：`ANTHROPIC_API_KEY` + `ANTHROPIC_BASE_URL`，而且必须有 apiKey 才会返回配置。
- `claude-code/index.ts` 1494–1505 行：存在 `remoteHostId`（SSH）时，`remoteEnv.ANTHROPIC_BASE_URL = remoteRoute.endpoint`。也就是说，在 SSH 场景下，Claude Code 跑在远程主机上，模型请求通过隧道回到本机的网关。**这个场景只用 API Key 或网关 Key，不用订阅。**

---

## 3. A 和 B 之间的传输协议 [已核实]

### 3.1 底层链路
- `packages/device-link`：同账号设备之间的 envelope 协议，加上 IPC 通道白名单（allowlist）、重连、心跳和配对。
- `packages/device-link-relay`：WebSocket 中转服务，可以自建。
- `packages/agent-net*`：P2P 覆盖网络（LAN/Bonjour、STUN、UDP relay、端口映射），作用相当于 tailnet。
- 所有远程 agent 操作都通过同一个通道 `REMOTE_AGENT_CHANNEL`，调用形式为 `invoke(deviceId, channel, [op])`（`controller/runClient.ts` 第 726 行起）。

### 3.2 操作类型（`controller/runClient.ts`、`controller/poller.ts`）

| op | 方向 | 作用 |
|---|---|---|
| `caps` | A→B | 查询 B 支持的引擎和能力 |
| `upload` | A→B | 分块上传大 payload（`uploadId` + `index`） |
| `open` | A→B | `{runId, agentKind, payload: RemoteAgentOpenPayload}` 创建一个 run |
| `call` | A→B | `{runId, callId, method, payload}`，调用 send、setModel、interrupt 等会话方法；`callId` 用于幂等 |
| `push` | A→B | `{runId, seq, frames}`，递增序号的帧（用于隧道中的 WebSocket 数据等）；失败时按同一个 seq 重试 |
| `reply` | A→B | `{runId, requestId, payload}`，回复 B 发来的反向请求 |
| `poll` | A→B | `{runs:[{runId,cursor}], waitMs, maxBytes}`，长轮询读取 EventLog |
| `close` | A→B | `{runId, mode, reason}` |

### 3.3 事件流（B→A）
- `remote-agent/eventLog.ts`：每个 run 一个**追加写的 NDJSON 日志**，游标是**字节偏移**；未读数据超过上限时拒绝追加（背压）；`done` 表示日志结束。
- A 的 `poller.apply()` 校验 `from`/`cursor` 是否连续，已读过的部分会跳过，因此断线重连后可以从游标处接着读，不丢也不重。
- 事件类型 `t`：`started`、`start-failed`、`event`（引擎消息）、`state`（会话状态）、`request`（反向请求）、`cancel`（撤销反向请求）、`result`、`ws`、`closed`。

### 3.4 反向请求（B 要求 A 做某件事）
`reverse(run, request)` 生成一个 `requestId`，写入 `request` 事件，然后等待 A 的 `reply`。如果请求被中止，会写入 `cancel` 事件。请求类型：
- `http`：隧道里的 MCP 或 HTTP 请求（主要用于 cindy_exec）
- `interaction`：AskUserQuestion、计划审批等需要用户交互的请求，由 A 端的 UI 处理
- `callback`：命名回调，例如 `onInvalidResumeSession`
- `model-access`：guest 场景下询问 A 一侧的分享策略是否允许使用某个模型

### 3.5 权限审批
- 文件和命令类工具的审批在 **A 的 executor gate** 中进行（`executor/gate.ts`、`RemoteExecutorOptions.confirm`），因为真正执行操作的是 A。[已核实]
- 引擎侧的交互（提问、计划审批）通过 `interaction` 反向请求回到 A。[已核实]
- 发送选项里带有 `forceConfirm` 策略（`all` / `channel` / `channel-mutating` / `memory-only`），用于 IM 渠道或 guest 场景强制确认（`wire.ts` 609 行起）。[已核实]

### 3.6 幂等与重连
- `call` 带 `callId`，`push` 带 `seq`，`reply` 带 `requestId`，重试时都沿用原来的标识。[已核实]
- 只有可重试的链路错误才会重试，而且有次数上限（`MAX_PUSH_DELIVER_ATTEMPTS`、`MAX_REPLY_DELIVER_ATTEMPTS`）；轮询长时间失败后才把 run 标记为中断。[已核实]
- `docs/dev-rules/remote-and-mobile-adaptation.md`：发送前如果发现单设备链路需要恢复，会复用单飞（single-flight）的 `link-open` 握手。[已核实]

---

## 4. B 端的授权模型

- **同账号设备（owner）**：根据 `deps.ownerAllowed(controller)` / `isControllerAuthorized` 判断；还要求 B 开启“允许远程控制”（Cindy 的 `request_remote_control` 流程）。[已核实入口；判断细节为推断]
- **分享给别人（guest / provider share）**：`device-link/remoteModelAccessCore.ts` 存了一份 JSON：
  ```json
  { "providers": { "<providerId>": {
      "models": ["..."] | null,                 // null 表示不限制
      "members": { "<memberId>": ["model", ...] },
      "budgets": { "<memberId>": { "enabled": true, "rules": [...] } }
  } } }
  ```
  文件不存在时视为 `{}`；文件损坏时视为 `null`，按拒绝处理（fail-closed）。[已核实]
- 每个 guest 会话在 B 上有独立的 `guest-homes/<digest>` 目录（`host/guestIsolation.ts`、`runHost.ts` 第 865 行）。用量通过 route token 记账（`recordRequestUsage`）。超出预算时返回 `REMOTE_AGENT_MEMBER_BUDGET_PAUSED`。[已核实]
- **撤销**：每次使用都会重新检查 `providerAllowed()` / `isCurrent()`；runHost 中有 `revoke` / `forget` 相关分支，授权被撤销后 run 会被关闭。[推断]

---

## 5. 和 SSH 远程主机方案的区别

| | 远程 provider（device-hosted） | SSH 远程主机（remoteHostId） |
|---|---|---|
| 引擎运行位置 | 供应商电脑 B | 远程主机（Claude Code 跑在远端）；Pi 引擎在本机运行，通过 `remote-agent-file-ops.ts` 用 SSH 执行远端文件操作 |
| 文件和命令 | 通过 cindy_exec 回到任务电脑 A | 就在远程主机上 |
| 模型凭证 | B 本机，支持订阅 | 本机网关 + `ANTHROPIC_BASE_URL`，仅限 API Key |
| 适用场景 | 借用另一台机器的登录或额度 | 在服务器上干活 |

---

## 6. 许可证

**Apache-2.0** [已核实，GitHub license API]。可以复用或参考代码，需要保留 LICENSE 和 NOTICE，并注明修改。我们用 Go 重写，实际只参考设计，不直接复制代码。

---

## 7. 映射到我们的架构（riftd，Go + tsnet + Flutter）

### 7.1 角色
每个 riftd 同时具备两种角色：
- **host 角色**（供应商）：运行引擎（Claude Code CLI 子进程或 `agy acp`），使用本机登录。
- **executor 角色**（任务电脑）：提供 `exec` MCP 服务，在本机执行文件和命令操作。

同一台机器既是执行节点又是供应商节点时，走本地直连，不经过隧道。

### 7.2 riftd 模块
| 模块 | 职责 | 对应 Cindy |
|---|---|---|
| `net` | tsnet 节点，按 `tag:riftd` 发现节点，用对端身份（WhoIs）做鉴权 | agent-net + device-link |
| `rpc` | 一个 HTTP 端点 `POST /v1/remote-agent`，请求体是 `{op, ...}` | REMOTE_AGENT_CHANNEL |
| `host/run` | 管理 run、影子工作区、启动引擎、EventLog | host/runHost.ts |
| `host/tunnel` | 127.0.0.1 HTTP 服务 + token，`/mcp/<name>` → 反向请求 | host/tunnel.ts |
| `host/eventlog` | 每个 run 一个 NDJSON 追加日志，按字节偏移读取，带背压 | eventLog.ts |
| `exec` | 用 Go 实现 Bash（持久 shell 会话）、Read、Write、Edit、NotebookEdit，路径白名单 | executor/* |
| `exec/mcp` | 把 exec 包装成 MCP JSON-RPC（initialize、tools/list、tools/call） | executor/ccMcp.ts |
| `exec/gate` | 审批：需要确认的操作推到手机，等待批准 | executor/gate.ts |
| `engine/claude` | `claude -p --input-format stream-json --output-format stream-json --permission-prompt-tool stdio --disallowedTools Bash,Read,Write,Edit,MultiEdit,NotebookEdit,Glob,Grep,LS --mcp-config <exec 的 HTTP URL + token>`，并在系统提示中追加工具说明 | claude-code/index.ts |
| `engine/acp` | `agy acp`，通过 ACP 的 `session/new` 传入 MCP server 列表，并在提示中声明“使用 exec MCP”；如果 ACP 支持 fs/terminal 能力，直接把能力回调转给 exec | deviceHostedPluginEngineNote |
| `controller` | 运行在 A 上：open、call、poll、处理反向请求（http → exec/mcp；interaction → 手机）、reply | controller/runClient.ts、poller.ts |
| `store` | SQLite：会话、事件游标 | — |

### 7.3 协议（简化版）
```
POST /v1/remote-agent   （只在 tailnet 内可访问，用 WhoIs 校验对端是否为自己的节点）
{op:"caps"}
{op:"open",  runId, engine:"claude"|"agy", model, workspace:{dir, platform, shell, isGit}, projectFiles:[...], mcpServers:["exec"]}
{op:"call",  runId, callId, method:"send"|"interrupt"|"setModel"|"setPermissionMode", payload}
{op:"poll",  runs:[{runId, cursor}], waitMs, maxBytes}  → [{runId, from, cursor, data(NDJSON), done?}]
{op:"reply", runId, requestId, payload}
{op:"close", runId, reason}

EventLog 行：{t:"started"|"event"|"state"|"request"|"cancel"|"result"|"closed", ...}
request：   {type:"http", method, path, headers, body}  |  {type:"interaction", request}
```
- 幂等：`callId` / `requestId` 由调用方生成；B 记住最近处理过的 ID，重复请求直接返回原结果。
- 先用长轮询，不需要处理双向流的重连。以后再考虑改成 WebSocket 推送，并保留游标语义。

### 7.4 可以简化的部分（只给自己用）
- 不做 provider share、members、budgets、guest-homes、route token、用量计量。
- 不需要自建中转或 STUN：tsnet 已经解决 NAT 穿透、鉴权和加密，WhoIs 直接给出对端身份。
- 不做影子工作区的复杂路径映射：直接要求 A 的绝对路径，B 上只建一个空的同名目录作为引擎的 cwd，并同步 `CLAUDE.md` 这类指令文件。
- 不做 Codex 和插件引擎矩阵，第一版只做 Claude Code，agy 走 ACP。
- 引擎自带的 WebSearch、Task 等工具保持原样，在 B 上运行。

### 7.5 风险
- **订阅凭证**：我们和 Cindy 一样，凭证不离开 B，引擎就是 B 上未修改的官方 CLI，不设置 `ANTHROPIC_BASE_URL`，所以不属于“抽出凭证做代理”。不过有一个灰区：**B 的订阅在给 A 的文件干活**。只要 A 和 B 都是你自己的机器，本质上仍是本人使用；不要分享给别人。
- **禁用内置工具后的效果**：模型对 `mcp__exec__Bash` 的使用习惯不如内置工具，Cindy 靠提示词来弥补（见 `deviceHostedClaudeNote`），我们也需要照做。
- **agy 走 ACP 时**，能否可靠地关掉它自己的文件和 shell 工具还没实测。如果关不掉，它会直接改 B 本机的文件。需要在原型阶段验证，必要时 agy 只允许在本机运行，不作为远程 provider。
