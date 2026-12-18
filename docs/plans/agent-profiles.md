# Agent 配置 技术方案

> 更新：2026-12-16
> 状态：已被取代（决策 0123，见 [agent-settings.md](agent-settings.md)）
> 里程碑：单独功能，不在 milestones.md 的里程碑里（负责人 2026-12-16 定，作为单独功能插队，决策 0090）
> 设计：`.artideck/artifacts/document/agent-profiles/doc.xml`（指针 `docs/artideck/specs/2026-12-16-agent-profiles-design.md`）

## 1. 目标与演示场景

用户在「设置 → Agent 配置」里把常用的“Agent + 额度 + 模型 + 默认推理强度”存成一条条配置；新建任务和任务页的输入框里只有一个配置选择器，不再分开选额度、Agent 和模型。

演示：设置里添加「Claude Code · Opus · 高」→ 新建任务，选择器默认选中它，开始任务，Claude Code 以 `--effort high` 启动 → 在任务页把推理强度改成「低」，对话不中断，下一轮按低强度回答 → 换一台同账号的电脑打开桌面端，配置已经在。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| AP-1 | 服务端存取 | rift-server `GET /v1/agent-profiles` 列出本账号配置；`PUT /v1/agent-profiles/{id}` 以 `revision` 0 新建、以读到的 `revision` 修改，冲突回 409；`DELETE /v1/agent-profiles/{id}?revision=N`；`agent`、`effort` 不认识的值、名字过长、未知字段一律 400；别的账号读不到、改不了；网页会话同样可用 |
| AP-2 | 读写通道 | 桌面端经 riftd 已有的账号转发 `/v1/account/server/agent-profiles…`（只在本地 socket、只有设备主人），网页版经 `/web/api/v1/account/server/agent-profiles…`（网页会话）；两边共用 `protocol.AccountForwardAllowed` 白名单。服务端连不上时界面用本地保存的最后一份（显示“服务端连不上，显示的是上次的配置”），写入失败时提示服务端连不上 |
| AP-3 | 任务推理强度 | `CreateTaskRequest.effort` 透传给 Claude Code `--effort`；agy 任务带 `effort` 回 400；`PUT /v1/tasks/{id}/effort` 运行中经 `apply_flag_settings` 修改并记 `effort` 事件；跨机 Agent 时随启动参数和 `set_effort` 传到 Agent 设备；任务记录 `effort`、`profile_id` |
| AP-4 | 设置页 | 导航新增「Agent 配置」（在「模型供应商」前）；列表显示名字、Agent、额度、模型、推理强度和本机不可用原因；空状态有说明和「添加配置」；编辑页名称、Agent、额度、模型、推理强度（agy 灰掉“agy 暂不支持”），换 Agent 或额度时模型回到默认；删除二次确认；409 时提示“配置已在别处修改”并重新读取 |
| AP-5 | 输入框选择器 | 新建页和任务页只有一个配置按钮；菜单列出全部配置，不可用的写原因；底部「推理强度」一组（agy 不显示）和「管理 Agent 配置…」；新建页默认上次用过的配置；任务页只能切到 Agent 和额度相同的配置；没有配置时按钮为「添加 Agent 配置」、开始不可用 |

### 不做的事

- 运行中跨 Agent / 跨额度切换（要做到不丢上下文，后续单独设计）。
- 配置拖拽排序、导入导出；手机端界面（协议和 `shared/` 已备好）。
- 按配置限制被分享的用户能用什么。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant UI as 桌面端 / 网页
  participant D as riftd（本地 socket）
  participant S as rift-server
  UI->>D: GET /v1/account/server/agent-profiles
  D->>S: GET /v1/agent-profiles（设备令牌，账号转发）
  S-->>D: 配置列表
  D-->>UI: {profiles}
  Note over UI: 网页版走 /web/api/v1/account/server/agent-profiles（网页会话）
  UI->>D: POST /v1/tasks {agent, provider_id, model, effort, profile_id}
  D->>D: 启动 claude --effort <档位>
  UI->>D: PUT /v1/tasks/{id}/effort
  D->>D: control_request apply_flag_settings {effortLevel}
```

配置只在界面里展开成任务字段，riftd 建任务时不读配置；之后改或删配置不影响已有任务。

### 3.2 协议和接口变更

`internal/protocol/profile.go`（`shared/types.ts` 同步）：

```json
{ "id": "ap_x1", "name": "日常", "agent": "claude-code", "provider_id": "", "model": "claude-opus-5-5",
  "effort": "high", "revision": 3, "updated_at": "2026-12-16T10:00:00Z" }
```

- `Effort`：`""`（默认，不传参数）、`low`、`medium`、`high`、`xhigh`、`max`。
- `AgentProfilesResponse`：`{profiles: [...]}`。
- `SaveAgentProfileRequest`：`name`、`agent`、`provider_id`、`model`、`effort`、`revision`。
- `CreateTaskRequest`、`Task` 新增可选 `effort`、`profile_id`；新增 `SetEffortRequest{effort}`、事件 `effort`。
- 全部是新增的可选字段和新接口，`protocol.Version` 不变。

rift-server：`GET /v1/agent-profiles`、`POST /v1/agent-profiles`（服务端生成 `ap_` 开头的 ID）、`PUT /v1/agent-profiles/{id}`、`DELETE /v1/agent-profiles/{id}?revision=N`，设备令牌或网页会话鉴权，请求体严格解析（拒绝未知字段）。`protocol.AccountForwardAllowed` 和桌面端 `server-routes.ts` 加入这几条，桌面端和网页都经账号转发到达，riftd 不新增配置接口。

### 3.3 数据存储

- rift-server：`account_agent_profiles (user_id, id, name, agent, provider_id, model, effort, revision, updated_at, deleted_at, PRIMARY KEY (user_id, id))`，新迁移一条，只增不改。
- riftd：`tasks` 表加 `effort`、`profile_id` 两列（默认空串）；riftd 不存配置。
- 桌面端 / 网页：浏览器存储里留最后一次读到的配置，只在服务端连不上时用来显示和选择。
- 配置里没有任何密钥或令牌。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `profile.go`；`task.go` 新字段、`SetEffortRequest`、`EventEffort` |
| `internal/server` | `profiles.go`、迁移、`http.go` 和 `webapi.go` 路由 |
| `internal/protocol/forward.go` | 账号转发白名单加入配置路由 |
| `internal/api` | `/v1/tasks/{id}/effort` |
| `internal/tasks`、`internal/store` | 任务的 `effort`、`profile_id`，`SetEffort` |
| `internal/agent`、`claude/`、`agy/` | `SessionSpec.Effort`、`EffortController`；Claude `--effort` 与 `apply_flag_settings`；agy 拒绝 |
| `internal/remoteagent` | 启动参数带 `effort`，新增 `set_effort` |
| `shared/profiles.ts` | 显示名、可用性、默认选中、任务页可切范围 |
| `desktop/src` | `AgentProfiles.tsx` 设置页、配置选择器、`rift.ts` / `preload.ts` / `main.ts` / `routes.ts` / `web/webrift.ts` |

### 3.5 安全

- OAuth 订阅路径：推理强度只是 CLI 参数，不改环境；已有单测继续硬校验不设 `ANTHROPIC_BASE_URL`。
- 服务端不存密钥：配置只有名字、Agent、供应商 ID、模型和档位；严格解析拒绝塞入其他字段。
- 远程请求：账号转发只挂在本地 socket，远程监听上没有；`/v1/tasks/{id}/effort` 和 `/model` 一样走任务权限检查。
- 日志和错误信息里不出现令牌。

### 3.6 失败和边界情况

- 服务端连不上：界面用本地保存的最后一份并提示，写入失败；从没读到过时列表为空并提示服务端连不上。
- 两台设备同时改：后写的 409，编辑页提示“刚在别处改过”并换成最新内容，让用户重新修改。
- 别的设备改了配置：桌面端离开设置、服务端恢复连接、每次新建任务时重新读取。
- 新建页选中的配置在当前执行设备上用不了（如关掉了供应商）：不自动换成别的配置（会悄悄改用别的额度），开始时提示“「X」现在用不了：原因”；只有选中的配置被删了才退回第一条可用的。
- 任务页在一条配置都没有时仍显示任务在用的 Agent 和模型，推理强度照样能改。
- 服务端版本太旧（没有配置接口，回 404）：选择器提示“服务端版本太旧，请先升级 rift-server”，不能开始任务。发版时先升级 rift-server，再升级桌面端。
- 配置指向的供应商被删：列表标“供应商已删除”，选择器里不可选。
- 模型不在当前列表：照样能选，由 Agent 报错。
- 非法 `effort`：riftd 和服务端都拒绝（Claude Code 对非法值静默接受，不能靠它）。
- agy 任务带 `effort`：riftd 拒绝。
- 运行中改推理强度时 Agent 拒绝：回错误，任务记录不变。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| AP-1 | `internal/server/profiles_test.go`：增删改查、409、跨账号、非法值、未知字段、网页会话 | — | — |
| AP-2 | 网页会话经转发读写（`internal/server`）；`server-routes.ts` 白名单；桌面端离线副本 | — | — |
| AP-3 | Claude 参数含 `--effort`、`apply_flag_settings` 请求；agy 拒绝；`tasks` 的 `SetEffort` 与事件；`remoteagent` 透传 | 经本地 socket 建带 `effort` 的任务并修改 | 真实 CLI 已人工验证 `apply_flag_settings` 生效 |
| AP-4 | `routes`、网页实现的单测 | — | e2e：添加、编辑、删除配置 |
| AP-5 | `shared/profiles.ts` 表驱动 | — | e2e：用配置新建任务、任务页切推理强度、无配置时开始不可用 |
