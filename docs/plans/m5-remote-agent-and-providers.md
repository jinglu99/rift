# M5 跨机本地 Agent 与统一模型供应商 技术方案

> 更新：2026-12-15
> 状态：M5-A 已实现（2026-12-15）；M5-B 已实现（2026-12-15），待验收
> 里程碑：[milestones.md](../product/milestones.md) 中的 M5（拆分为 M5-A 与 M5-B）
> 决策依据：[0071-model-providers-and-cross-machine-agent.md](../decisions/0071-model-providers-and-cross-machine-agent.md)、[cindy-remote-provider.md](../research/cindy-remote-provider.md)、[accounts-and-devices.md](../design/accounts-and-devices.md) §4.6

## 1. 目标与演示场景

在 M4.6（服务端中转与双向 TLS 1.3 `peerlink`）底座之上，分两阶段交付“跨机使用本地 Agent”与“统一配置和共享模型供应商”：

- **M5-A（跨机本地 Agent）演示场景**：在 Mac（A）的本地项目新建任务，Agent 选择 Linux 服务器（B）上的 Claude Code → Agent 进程在 B 上运行（使用 B 本机登录与额度），通过反向 `exec` MCP 隧道读写 A 的文件并在 A 弹出命令审批；同时支持本机 `agy` ACP 任务及任务进行中切换模型。
- **M5-B（统一模型供应商与跨机自动 `via` 借用）演示场景**：在 Mac（A）设置页新增一个 Anthropic Messages 兼容的第三方 API 供应商（或本地 Ollama）→ 另一台同账号电脑（B）与手机自动看到该供应商，且未填密钥的 B 默认以 `via A` 模式直接可用；A 离线或用户希望 B 直连时，可在 B 补充本机密钥切为 `direct`。

## 2. 功能点

### M5-A：跨机本地 Agent（执行设备 × Agent 设备任意组合 + `agy` 本机接入）

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| M5A-1 | Agent 真实登录态、可用模型探活与运行中切模型 | F4、F7、F8 | `claude` 通过 `initialize` 探测真实 `logged_in` 与模型清单并支持 `set_model`；`PUT /v1/tasks/{id}/model` 可在任务中切模型并同步事件 |
| M5A-2 | `agy` ACP 正式适配器（本机执行） | F8 | `internal/agent/agy` 走 `agy acp` 支持启动、流式输出、`session/request_permission`（含 riftd 本地“总是允许”前缀匹配）、`session/cancel`、`session/load` 恢复 |
| M5A-3 | 远程 Agent 宿主与反向隧道（`internal/remoteagent/host`） | F11、F12 | `POST /v1/remote-agent`（过 `auth.Remote`）实现 `caps/open/call/poll/reply/close`；维护追加写 NDJSON `eventlog`（按字节偏移续读）、极简影子工作区（仅同步 `CLAUDE.md`/`AGENTS.md`）、`127.0.0.1` 随机 token 隧道 `/mcp/rift_exec`；启动 Claude Code 时禁用内置文件/Shell 工具并挂载 `--mcp-config` |
| M5A-4 | 执行端 `exec` MCP 工具与控制器（`internal/remoteagent/{exec,controller}`） | F12、F13 | 执行设备 A 以 Go 实现 `Read/Write/Edit/Glob/Grep/LS/Bash` MCP JSON-RPC 服务，复用 `internal/policy` 白名单、审批与被分享用户 `policy.Confined`（禁 Bash）；`controller` 实现 `agent.Session` 接口无缝接入 `tasks.Manager`，断线重连后工具调用不重复执行 |
| M5A-5 | 桌面端与手机端新建任务选择执行设备 × Agent 设备 / 引擎 / 模型 | F10、F20、F24 | 桌面与手机新建任务均可在“我能用的设备”中分别选执行设备与 Agent 设备、选择引擎（Claude Code / agy）与模型；对话内可切模型 |

### M5-B：统一模型供应商管理与跨机自动 `via` 借用

| 编号 | 功能点 | 对应需求 / 决策 | 验收标准 |
|---|---|---|---|
| M5B-1 | 本机自定义供应商与独立密钥存储（`internal/providers`） | 0071 | 支持 3 类供应商：`native_cli`（自动探测订阅）、`api_anthropic`（Anthropic Messages 兼容端点 + API Key）、`local_model`（绑定 `home_device_id` 的 loopback Ollama 等）；密钥仅存 `~/.rift/provider-secrets.json`（0600，不进 SQLite/日志）；单测硬校验 OAuth 订阅路径绝不注入 `ANTHROPIC_BASE_URL` |
| M5B-2 | `rift-server` 非敏感供应商元数据与「供应商 × 设备」路由表同步 | 0071 | 服务端新增 `account_providers` 与 `provider_device_routes` 表（带 `revision` 乐观锁，绝不存密钥）；同账号未配密钥设备默认推导 `via <源设备>`，`local_model` 在非宿主设备默认 `via <home_device_id>` |
| M5B-3 | `riftd` 供应商路由执行与状态上报 | 0071 | `direct` 在本机以对应端点/密钥启动引擎（非订阅路径）；`via` 自动委托给 M5-A 的 `remoteagent/controller` 在源设备跑 Agent；`GET /v1/providers` 返回合并后的供应商与每设备就绪状态 |
| M5B-4 | 桌面端「模型供应商」设置页与手机端只读状态展示 | 0071 | 桌面设置页可增删改第三方 API / 本地模型供应商、为各设备切换 `direct / via / off`；手机端新建任务可直接选择已同步供应商模型 |

### 不做的事（留到 M5.5 / V1.1）

- 不在 Go 中实现 OpenAI Chat / Responses ↔ Anthropic 协议翻译代理（决策 0071 #3）；
- 不做服务端加密托管 API Key；同账号设备间端到端加密点对点一键传 Key（复用 `peerlink` + 6 位确认码）留到 M5.5；
- 不做跨用户按成员模型白名单与每日用量上限（决策 0071 #5）；
- `agy` 跨机借用额度（`--agent rift` + `excludeDefaultComponents: true`）留到 V1.1 复测确认后再开放；
- 不做 Cindy 式的复杂多源智能模型组自动换源，留到后续按需演进。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant UI as 桌面端 / 手机端
  participant A as riftd A（执行设备）
  participant B as riftd B（Agent / 供应商设备）
  UI->>A: POST /v1/tasks {workdir, agent_device_id:B, provider_id, model}
  A->>B: peerlink(TLS 1.3) POST /v1/remote-agent {op:"open", projectFiles, mcpServers:["rift_exec"]}
  B->>B: 启动官方 CLI（禁用内置文件/Shell，挂 127.0.0.1/mcp/rift_exec）
  loop 轮询事件流
    A->>B: POST /v1/remote-agent {op:"poll", cursor}
    B-->>A: EventLog 增量（输出事件 + 反向 http/interaction 请求）
    A->>A: policy 白名单/审批（被分享用户 policy.Confined 禁 Bash）→ exec 本地执行
    A->>B: POST /v1/remote-agent {op:"reply", requestId, payload}
  end
```

### 3.2 协议和接口变更

- `internal/protocol` & `shared/types.ts`：
  - `AgentInfo` 新增 `models?: ModelInfo[]`；
  - `Task` & `CreateTaskRequest` 新增 `agent_device_id?: string`、`provider_id?: string`；
  - 新增 `SetModelRequest`（`PUT /v1/tasks/{id}/model`）；
  - 新增 `ProviderConfig`（`id, kind, name, base_url, models, home_device_id, revision, updated_at`）、`ProviderDeviceRoute`（`provider_id, device_id, mode, via_device_id, updated_at`）、`ProviderView`；
  - 新增 `RemoteAgentRequest` / `RemoteAgentResponse`（仅 Go 间协议，不暴露给前端，定义在 `internal/remoteagent/wire.go`，只在两台 riftd 之间使用）；
  - `Event` 新增 `model` 类型（运行中切模型的记录）；`Device` 新增 `owner_id`；`Trust` 新增 `delegations`、`issued_at_ms`；新增 `CreateDelegationRequest`、`DelegationTokenRequest`、`DelegationTokenResponse`（决策 0072）。
- `POST /v1/remote-agent` 的操作：`caps`（宿主能托管的引擎）、`open`（按 `run_id` 幂等）、`call`（`send` / `interrupt` / `set_model` / `set_plan_mode` / `respond_permission`，按 `call_id` 幂等，重试会等待并复用第一次的结果）、`poll`（按字节偏移长轮询 NDJSON 事件日志，最长 25 秒）、`reply`（回填反向 MCP 请求，按 `request_id` 幂等）、`close`。B→A 方向的反向 MCP 请求作为事件日志里的 `mcp_request` 条目随 `poll` 下发，因此不需要单独的 `push` 操作。
- `rift-server` 新增接口（M5-A，决策 0072）：
  - `POST /v1/delegations`：发起人的设备登记“允许执行设备代我使用 Agent 设备”；
  - `POST /v1/delegation-token`：执行设备领取 5 分钟委托令牌，每次重新校验登记与分享，并返回 Agent 设备的公钥和拨号信息。
- `rift-server` 新增接口（M5-B，需设备凭证、按账号隔离）：
  - `GET/PUT/DELETE /v1/providers`
  - `GET/PUT /v1/provider-routes`
- `riftd` 接口：
  - 远程接口（过 `auth.Remote`）：`POST /v1/remote-agent`
  - 本地接口：`GET /v1/providers`、`PUT/DELETE /v1/providers/{id}`、`PUT /v1/providers/{id}/route`、`PUT /v1/tasks/{id}/model`

### 3.3 数据存储

- **`rift-server` SQLite（M5-A）**：`delegations(user_id, exec_device_id, agent_device_id, created_at, expires_at, PRIMARY KEY(user_id, exec_device_id, agent_device_id))`，登记有效 30 天，不存任何令牌。
- **`rift-server` SQLite（M5-B）**：
  - `account_providers(user_id, id, kind, name, base_url, models_json, home_device_id, revision, updated_at, deleted_at, PRIMARY KEY(user_id, id))`
  - `provider_device_routes(user_id, provider_id, device_id, mode, via_device_id, updated_at, PRIMARY KEY(user_id, provider_id, device_id))`
  - 严禁存储任何 API Key、自定义鉴权头或 OAuth 令牌。
- **`riftd` 本地存储**：
  - SQLite `tasks` 表新增 `agent_device_id TEXT NOT NULL DEFAULT ''`、`provider_id TEXT NOT NULL DEFAULT ''`；
  - `~/.rift/provider-secrets.json`（权限 `0600`，退出登录或换账号时按策略清理，绝不入 SQLite/日志）；
  - B 端被他人借用时的隔离会话目录：`~/Rift/<用户 ID>/.agent/<会话 ID>/`（用不会变的用户 ID，不用可改的登录名）；同账号设备用 `~/.rift/remote-runs/owner/<会话 ID>/`。影子目录按会话 ID 固定，`--resume` 才能找回同一会话；
  - 每次托管运行的事件日志 `~/.rift/remote-runs/logs/<run_id>.ndjson` 与 MCP 配置 `<run_id>.mcp.json`（均 0600，放在影子工作区之外，Agent 读不到；运行结束即删除）。隧道令牌写在 0600 文件里、只把路径传给 `--mcp-config`，避免出现在 B 的进程参数里被其他本机用户看到。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/agent/claude` | `initialize` 探活登录态与模型、`SetModel`、`SessionSpec` 支持禁用内置工具与 `--mcp-config`、区分订阅与第三方 API 环境变量构造 |
| `internal/agent/agy` | 实现 ACP 正式适配器（基于 `prototypes/agy` 结论） |
| `internal/remoteagent/{host,controller,exec}`（新建） | 跨机本地 Agent 宿主、反向 `exec` MCP 工具执行器与 `agent.Session` 控制器 |
| `internal/providers`（新建） | 本地自定义供应商管理、`0600` 密钥读写、`direct/via/off` 路由解析 |
| `internal/server`、`internal/serverclient` | 非敏感供应商与路由表存储与同步 |
| `internal/tasks`、`internal/api` | 接入 `agent_device_id`、`provider_id`、`SetModel` 与 `POST /v1/remote-agent` |
| `desktop/`、`mobile/`、`shared/` | 新建任务与对话模型切换、桌面「模型供应商」设置页 |

### 3.5 安全边界

1. **OAuth 订阅红线**：订阅任务构造 `exec.Cmd` 时显式校验未设置 `ANTHROPIC_BASE_URL` / `ANTHROPIC_API_KEY`，且用单测硬校验防止回归（决策 0071 #1）。
2. **零服务端密钥**：`rift-server` 接口拒绝携带密钥字段，URL 校验禁止内嵌 `userinfo`（`user:pass@host`）。
3. **跨人组合的身份委托（决策 0072）**：执行设备代被分享用户使用其 Agent 设备时，必须携带 rift-server 签发、绑定发起人 / 执行设备公钥 / Agent 设备的 5 分钟委托令牌；Agent 设备只在 `POST /v1/remote-agent` 上接受委托，按真实发起人判断权限与隔离目录，撤销随信任快照推送立即失效。
4. **跨机与分享隔离**：`POST /v1/remote-agent` 必须经过双向 TLS 1.3 + `auth.Remote`；执行设备 A 的 `exec` 工具一律经 `internal/policy` 校验，被分享用户严格遵循 `policy.Confined` 拒绝 Bash 与越界路径；撤销分享或停用账号时 B 端立即终止在途 run。
5. **本地模型边界**：`local_model` 仅允许 loopback 地址（`127.0.0.1` / `localhost` / `::1`），防止通过无认证模式 SSRF 访问内网其他服务。

### 3.6 失败和边界情况

- `callId` / `requestId` 幂等：断线重连后不会重复执行 Bash 或文件写入；
- B 离线或 run 空闲超时回收：A 端任务收到清晰错误并可重试或切换回本机；
- 乐观锁冲突（`revision` 不一致）：客户端拉取最新文档合并重试；
- `rift_exec` 隧道握手超时或未就绪：直接失败返回明确提示，不降级到 B 本地工具。
- 宿主运行已不存在（B 重启、空闲回收）：A 的 `poll` 收到 404 后立即结束并报“Agent 设备上的会话已结束”，下一条消息重新 `open` 并以 `--resume` 接上原会话。
- 委托领取失败（未登记、分享已收回、设备已移除、账号已停用）：新建任务或恢复会话直接失败，提示发起人没有授权或已经不能使用那台设备。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| M5A-1/2 | `claude` 登录探活、订阅不设 `ANTHROPIC_BASE_URL` 硬断言、`SetModel`；`agy` ACP 回放审批/恢复/取消 | 假 `claude` 与假 `agy` 端到端任务 | 真实 CLI 人工冒烟 |
| M5A-3/4 | `eventlog` 游标与背压、`tunnel` token 校验、`exec` 白名单与 `policy.Confined` 拒绝、`callId` 幂等 | A+B 双机经 `peerlink`（含纯中转）跑通跨机任务、审批、断线续传、越权拒绝、撤销中断 | 桌面 e2e 跨机新建任务 |
| M5B-1/2/3 | 密钥 `0600` 权限校验、URL 禁内嵌凭据、loopback 校验、乐观锁冲突、`direct/via/off` 推导 | A 配供应商 → B 自动同步并 `via A` 跑任务 → A 撤销/删除同步生效 | 桌面设置页 e2e |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 第三方 API / 本地模型是否允许在宿主机设 `ANTHROPIC_BASE_URL` | 重要 | 负责人确认：仅 OAuth 订阅禁止，API Key / 本地模型允许本机配置 | [0071](../decisions/0071-model-providers-and-cross-machine-agent.md) |
| 2 | API Key 多机共享方式 | 重要 | 负责人确认：服务端不存密钥，默认 `via` 借用，后续补点对点加密 6 位确认码 | [0071](../decisions/0071-model-providers-and-cross-machine-agent.md) |
| 3 | 第三方供应商首版协议 | 重要 | 负责人确认：仅 Anthropic Messages 兼容端点 + `agy`，不做 Go 翻译代理 | [0071](../decisions/0071-model-providers-and-cross-machine-agent.md) |
| 4 | 排期顺序 | 重要 | 负责人确认：M4.6 → M5-A → M5-B | [0071](../decisions/0071-model-providers-and-cross-machine-agent.md) |
| 5 | 跨人分享设备首版边界 | 重要 | 负责人确认：沿用 `accounts-and-devices.md` §4.6 与 `policy.Confined`，白名单/用量留 V1.1 | [0071](../decisions/0071-model-providers-and-cross-machine-agent.md) |

## 6. 对长期文档的影响

M5 完成后更新 `docs/product/milestones.md`、`docs/product/requirements.md`（F8/F10–F14a 状态与第 7 节）以及 `docs/design/accounts-and-devices.md`。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-15 | 按负责人已拍板的 5 项决策（0071）落盘初版方案 |
| 2026-12-15 | M5-A 实现：补充跨人组合的身份委托（决策 0072，负责人否决“被分享用户只能用执行设备本机 Agent”的收窄方案）；补充 `remote-agent` 各操作的幂等约定、事件日志与 MCP 配置的存放位置；说明不需要单独的 `push` 操作 |
| 2026-12-15 | M5-B 实现：订阅不入库、`api_anthropic` 也带 `home_device_id` 用于推导默认路由、供应商只支持 Claude Code 且只给设备主人、`base_url` 禁 userinfo 与查询参数、手机端只在新建任务里展示供应商（决策 [0073](../decisions/0073-model-provider-implementation.md)） |
| 2026-12-16 | 供应商自动获取模型列表与测试连接，见 [provider-models-and-test.md](provider-models-and-test.md)（决策 [0081](../decisions/0081-provider-probe.md)） |
