# Agent 设置改版 技术方案

> 更新：2026-12-18
> 状态：进行中
> 里程碑：单独功能，不在 milestones.md 的里程碑里（接 0090 的 Agent 配置，决策 0123）
> 设计：`.artideck/artifacts/document/agent-settings-by-agent/doc.xml`（指针 `docs/artideck/specs/2026-12-18-agent-settings-by-agent-design.md`），画板 `artboard/agent-settings`

## 1. 目标与演示场景

写到一半想换 Sonnet：点输入框的“Claude Code · Opus”，右栏点 Sonnet，下一轮就用 Sonnet，不用去设置。打开「设置 → Agent 配置」，左边选 Claude Code，右边设默认模型、隐藏不用的模型、写启动脚本、只给 Claude Code 打开某个技能；切到 Astra 能改 Astra 上的这些。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| AS-1 | 账号模型设置 | `GET /v1/agent-prefs`、`PUT /v1/agent-prefs/{agent}`：revision 0 新建，冲突 409；未知 agent / effort / 字段 400；agy 带 effort 400；别的账号读不到；网页会话可用；经账号转发可达 |
| AS-2 | 技能和 MCP 按 Agent 启用 | `Extension.enabled_agents`；旧库迁移成对所有能用的 Agent 启用；`PATCH` 接受 `enabled_agents`，只发 `enabled` 时作用于所有 Agent；Claude Code 只注入对它启用的，agy 同理 |
| AS-3 | 宿主机开关按 Agent | `DeviceSettings.host_extensions_agents`；没有时由 `host_extensions` 补齐；写旧字段作用于所有 Agent；Claude Code 和 agy 各看自己的 |
| AS-4 | 输入框菜单 | 新建页和任务页一个“Agent · 模型”两栏菜单；没有配置选择器和“Agent：设备”按钮；默认上次 → Agent 默认（提示）→ 不能开始；任务页跨额度灰掉 + “用它新开任务” |
| AS-5 | Agent 配置页 | 左右分栏、设备切换；模型 / 启动环境 / 技能 / MCP；设备详情改为链接；网页版同 |
| AS-6 | 删除组合 | `/v1/agent-profiles` 回 410；表删除；协议和界面不再有组合和 `profile_id` |

### 不做的事

- 任务中跨 Agent / 跨额度不丢上下文的切换；手机端界面；技能、MCP、启动环境跨设备同步。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant UI as 桌面端 / 网页
  participant D as riftd
  participant S as rift-server
  UI->>D: GET /v1/account/server/agent-prefs
  D->>S: GET /v1/agent-prefs
  UI->>D: GET /v1/info（各 Agent 的模型）+ 供应商列表
  Note over UI: shared/agentpick.ts 算出菜单分组、默认选中
  UI->>D: POST /v1/tasks {agent, provider_id, model, effort, agent_device_id?}
```

### 3.2 协议和接口变更

`internal/protocol/agentprefs.go`（`shared/types.ts` 同步）：

```json
{ "agent": "claude-code", "default_provider_id": "", "default_model": "claude-sonnet-4-6",
  "default_effort": "high", "hidden_models": [{"provider_id": "p_1", "model": "m-old"}],
  "revision": 2, "updated_at": "2026-12-18T10:00:00Z" }
```

- `AgentPrefsResponse{prefs}`；`SaveAgentPrefsRequest`：`default_provider_id`、`default_model`、`default_effort`、`hidden_models`、`revision`。
- `Extension.enabled_agents`、`ExtensionPatch.enabled_agents`；`DeviceSettings.host_extensions_agents`。
- 删除 `AgentProfile*`、`CreateTaskRequest.profile_id`、`Task.profile_id`。
- 设备之间都是新增可选字段，`protocol.Version` 不变。

### 3.3 数据存储

- rift-server：新迁移 `CREATE TABLE account_agent_prefs (user_id, agent, default_provider_id, default_model, default_effort, hidden_models_json, revision, updated_at, PRIMARY KEY(user_id, agent))`；再一条 `DROP TABLE account_agent_profiles`。
- riftd：`library.json` 读入时补 `enabled_agents`；`device-settings.json` 读入时补 `host_extensions_agents`；`tasks.profile_id` 列保留不写。
- 浏览器存储：上次选的 Agent / 额度 / 模型 / 推理强度；最后一份 agent-prefs。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `agentprefs.go`；`forward.go` 白名单；`extensions.go`、`server.go` 新字段；删 `profile.go` 的组合类型（`Effort` 留下） |
| `internal/server` | `agentprefs.go`、迁移、路由；`profiles.go` 改成 410 |
| `internal/extensions` | `enabled_agents`、迁移、按 Agent 过滤 |
| `internal/devicesettings` | `host_extensions_agents` |
| `internal/agent/claude`、`agy`、`internal/tasks` | 按 Agent 取开关和启用项 |
| `shared/agentpick.ts` | 菜单分组、可用性、默认选中、任务页可切范围（取代 `shared/profiles.ts`） |
| `desktop/src` | `AgentModelPicker.tsx`、`AgentSettings.tsx`；删 `AgentProfiles.tsx`、`ProfilePicker.tsx`、`profilestore.ts`；`DeviceDetail.tsx`、`Extensions.tsx`、`NewTask.tsx`、`TaskView.tsx`、`server-routes.ts`、`rift.ts` / `preload.ts` / `main.ts` / `web/` |

### 3.5 安全

- agent-prefs 只有供应商 ID、模型名、档位，严格解析；服务端仍不存密钥。
- 按 Agent 启用不改变 0114 的被分享用户和托管运行规则；OAuth 路径仍不设 `ANTHROPIC_BASE_URL`。
- 启动脚本、MCP 密钥仍只在设备本地，经已有的设备主人接口读写。

### 3.6 失败和边界情况

- 服务端没有 agent-prefs（旧服务端 404）：菜单照常可用，配置页模型区块提示升级服务端。
- 旧桌面端连新服务端：`/v1/agent-profiles` 回 410，开不了任务，发版说明写明一起升级。
- 409：提示刚在别处改过并重读。
- 上次选的 / 默认模型用不了：见功能点 AS-4。
- 设备离线：配置页按设备存的区块不能改。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e |
|---|---|---|---|
| AS-1 | `internal/server/agentprefs_test.go`；`forward_test.go`；`server-routes.test.ts` | — | 配置页改默认模型 |
| AS-2 | `internal/extensions` 迁移和按 Agent 过滤 | — | 配置页只对一个 Agent 打开技能 |
| AS-3 | `internal/devicesettings` | — | — |
| AS-4 | `agentpick.test.ts`、`AgentModelPicker.test.tsx` | 建任务不带 `profile_id` | 菜单新建任务、任务页换模型、跨额度新开任务 |
| AS-5 | `AgentSettings.test.tsx`、`settingsnav.test.ts` | — | 设备详情链接到配置页 |
| AS-6 | 服务端 410、迁移后表不存在 | — | — |
