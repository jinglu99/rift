# 技能和 MCP：Rift 自己管理 Agent 加载的技能和 MCP 技术方案

> 更新：2026-12-17
> 状态：开发中（追加 EX-12 至 EX-14），待合入
> 界面稿：`.artideck/artifacts/artboard/agent-extensions/`（样式沿用 `settings-redesign` 第 2 轮的单台设备页）
> 里程碑：单独功能，不在 milestones.md 的里程碑里（负责人 2026-12-17 定：作为单独功能插队，先写方案）

## 1. 目标与演示场景

Rift 启动的 Agent 默认只加载 **Rift 为这台设备配置的技能和 MCP**，加上项目目录里自带的（如 `.claude/skills`、`.mcp.json`）；宿主机上 Agent 自己全局安装的技能、插件、MCP 默认不加载，可在设备设置里打开。设置里能扫描这台设备上各个 Agent 全局装好的技能和 MCP，一键导入 Rift；也能从自己的其他设备复制过来。

起因：对话任务里，宿主机 Claude Code 装的插件技能让 Agent 去读 `~/.claude/plugins/...` 下的参考文件，被工作目录白名单拒绝（红字超长的那次）。Agent 看到哪些技能不受 Rift 控制，行为在不同设备上也不一致。

演示：
1. Mac 上打开「设置 → 设备 → 本机 → 技能和 MCP」，点「扫描本机」，列出 Claude Code 的 `~/.claude/skills`、已启用插件里的技能、`~/.claude.json` 的 MCP，agy 的 `~/.gemini/config/skills`、插件技能、`mcp_config.json`，以及多个 Agent 共用的 `~/.agents/skills`；勾选 `bytedance-feishu` 和一个 MCP，点「导入」。
2. 新开一个对话，让 Claude Code 列出可用技能：只有导入的 `bytedance-feishu`（显示为 `rift:bytedance-feishu`）、Claude Code 内置技能、项目自带技能；superpowers、adeck 等宿主机插件不在。Agent 读这个技能目录下的参考文件不被拒绝。
3. 同样用 agy 开任务，看到同一个技能，宿主机的 adeck 插件技能不在。
4. 打开 gpu-box 的设备页「技能和 MCP」，点「从其他设备导入」，选 Mac 上的 `bytedance-feishu`，复制到 gpu-box；在 gpu-box 上开任务能用。
5. 在 Mac 设备页打开「也使用这台设备上 Agent 自己装的技能和 MCP」，新开任务，superpowers 等又出现了；gpu-box 不受影响。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| EX-1 | 扫描本机 | `GET /v1/extensions/scan` 返回这台设备上每个 Agent 全局装的技能和 MCP：来源 Agent、类别（技能 / MCP）、名称、说明（技能取 `SKILL.md` frontmatter 的 `description`）、来源路径、是否已导入；Agent 没装或目录不存在时该来源为空，不报错；格式坏的条目单独标“无法读取”和原因，不影响其他条目 |
| EX-2 | 链接导入 | `POST /v1/extensions/import` 按扫描结果的条目 id 导入；技能在 Rift 库里建指向来源目录的链接，MCP 记下来源文件和名称，任务启动时再从来源读；来源被删或改坏时库里显示“来源已不存在 / 无法读取”，任务启动跳过这一项并在任务里记一条说明，不让任务失败；重名时 409「已有同名技能」 |
| EX-3 | 从其他设备复制 | `POST /v1/extensions/import-from-device`：本机 riftd 经设备直连从目标设备 `GET /v1/extensions/{id}/export` 取内容并复制成本地条目（来源记“复制自 <设备名>”）；链接条目导出的是来源目录的当前内容；只有设备主人能调用两端接口；单个技能不超过 20 MB、500 个文件，超过 413；符号链接指向技能目录外的不导出 |
| EX-4 | 库管理 | `GET /v1/extensions` 列出库里的条目、类别、来源、状态、每个 Agent 能不能用；`PATCH /v1/extensions/{id}` 只改 `enabled`；`DELETE /v1/extensions/{id}` 从库里移除，链接条目只删链接，**不动来源文件** |
| EX-5 | 屏蔽宿主机的（Claude Code） | 设备开关关闭时，Claude Code 启动参数的 `--settings` 里把宿主机已启用的插件逐个设为 `false`（`enabledPlugins`），把 `~/.claude/skills` 下的技能逐个设为 `"off"`（`skillOverrides`），并加 `--strict-mcp-config` 不读 `~/.claude.json` 的 MCP；用户设置里的 `env`、登录配置不受影响；Claude Code 内置技能、项目自带技能和 MCP 照常 |
| EX-6 | 注入 Rift 的（Claude Code） | 库里启用的技能组成一个插件目录，经 `--plugin-dir` 加载（技能显示为 `rift:<名称>`）；库里启用的 MCP 写成一个 0600 临时配置文件，追加到 `--mcp-config`；输入框“/”菜单的命令列表（`Commands`）用同一套参数，看到的和任务里一致 |
| EX-7 | 屏蔽和注入（agy） | 设备开关关闭时，`agy acp` 加 `--gemini-dir <数据目录>/agents/agy`，这个目录只链接登录凭证，`config/skills` 下放库里启用技能的链接；库里的 MCP 经 `session/new` 的 `mcpServers` 传入；开关打开时用 agy 默认目录，库里的技能和 MCP 照样追加 |
| EX-8 | 设备开关 | 设备设置新增 `host_extensions`（默认关），在设备页「技能和 MCP」里切换，本机和自己的其他设备都能改（沿用 device-settings.md 的 `GET/PUT /v1/device-settings`）；改动从下一次启动 Agent 进程起生效，已在运行的不重启 |
| EX-9 | 读取白名单 | 文件工具读取 Rift 为本任务注入的技能目录（解析链接后的真实路径）一律放行；开关打开时，宿主机对应 Agent 的技能和插件目录也只读放行；写入和这些目录外的路径照旧按白名单拒绝 |
| EX-10 | 被分享的用户 | 被分享用户的任务既不注入库里的内容，也不加载宿主机的，只有项目自带的；库和扫描接口对他们 403 |
| EX-11 | 设置界面 | 设备页新增「技能和 MCP」区块：开关、库列表（启用开关、来源、状态、哪些 Agent 能用、移除）、「扫描本机」（列表勾选导入，已导入的置灰）、「从其他设备导入」（选设备再勾选条目）；离线设备只读；被分享的设备不显示这个区块 |
| EX-12 | 对话不检查白名单 | 设备主人的对话里，文件工具读写任何路径都不按工作目录白名单拒绝，是否弹审批只看权限模式；被分享用户开不了对话，项目任务不受影响；借用其他设备的 Agent 时（`agent_device_id` 不为空）EX-12、EX-13 都不适用，照旧按白名单拒绝 |
| EX-13 | 项目任务读白名单外的路径 | 设备主人的项目任务用只读工具（Read、Glob、Grep、LS、NotebookRead）读白名单外的路径时弹审批（任何权限档位），事件带 `suggested_read_dir`；批准时带 `always_read_dir` 就把目录记进这台设备的只读目录，之后设备主人的任务读这个目录不再问；写入照旧拒绝；被分享用户照旧拒绝。设备页「只读目录」列出这些目录，可移除（`GET/DELETE /v1/read-dirs`，只有设备主人） |
| EX-14 | agy 的技能用复制 | Rift 的 agy 目录里 `config/skills/<名称>` 是库里技能的复制，不是链接；来源没变时不重复复制，变了先复制到旁边再替换 |

### 不做的事

- 斜杠命令、子 Agent、hooks、全局 `CLAUDE.md` / `GEMINI.md` 的管理：宿主机的全局 `CLAUDE.md` 照常加载；hooks 会在本机执行命令，以后单独设计。
- 跟账号同步库：库只存在每台设备本机（负责人定），跨设备靠手动“从其他设备导入”。
- 复制来的条目跟随原设备更新：复制就是快照，要更新再导入一次。
- 在 Rift 里编辑技能内容、新建技能、从网上市场安装。
- 手机端界面（协议和 `shared/` 备好，界面以后做）。
- codex 等尚未接入的 Agent：只把扫描和注入做成每个 Agent 一个适配，接入新 Agent 时补上。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant UI as 桌面端
  participant D as riftd（本机）
  participant O as riftd（其他设备）
  participant A as Agent 进程
  UI->>D: GET /v1/extensions/scan
  D-->>UI: 各 Agent 的全局技能和 MCP
  UI->>D: POST /v1/extensions/import {ids}
  D->>D: 库里建链接 / 记 MCP 来源
  UI->>D: POST /v1/extensions/import-from-device {device_id, ids}
  D->>O: GET /v1/extensions/{id}/export（双向 TLS，设备主人）
  O-->>D: 技能文件 / MCP 配置
  D->>D: 复制成本地条目
  Note over D,A: 新建任务
  D->>D: 读设备开关、库里启用的条目
  D->>A: Claude：--settings 关宿主机插件和技能、--plugin-dir、--mcp-config、--strict-mcp-config<br/>agy：--gemini-dir 隔离目录、session/new.mcpServers
```

每个 Agent 一个适配（`internal/extensions` 里的接口，Claude Code、agy 各一个实现）：

```go
// Source scans what an agent has installed globally on this device.
type Source interface {
	Agent() string
	Scan(ctx context.Context) ([]Found, error)
}
```

注入放在各 Agent 的 `Start` 里：`agent.SessionSpec` 新增 `Extensions`（启用的技能目录列表、MCP 配置、是否屏蔽宿主机的），由 `internal/tasks` 在启动 Agent 前从库里算好，Agent 适配按自己的方式落到启动参数上。

扫描来源（实测 Claude Code 2.1.336、agy 1.5.32）：

| Agent | 技能 | MCP |
|---|---|---|
| Claude Code | `~/.claude/skills/*`；`enabledPlugins` 为 true 的插件（按 `~/.claude/plugins/installed_plugins.json` 找到安装目录）下的 `skills/*` | `~/.claude.json` 的 `mcpServers`；已启用插件的 `.mcp.json` |
| agy | `~/.gemini/config/skills/*`；`agy plugin list` 里已启用插件的技能 | `~/.gemini/config/mcp_config.json` |
| 共用 | `~/.agents/skills/*`（多个 Agent 共用的目录，agy 会加载） | — |

插件只导入其中的技能和 MCP，不导入它的 hooks 和命令。

### 3.2 协议和接口变更

`internal/protocol` 新增（只增不改，`protocol.Version` 不变，`shared/types.ts` 同步）：

```json
// Extension：库里的一条
{
  "id": "x_9f2c",
  "kind": "skill",               // skill | mcp
  "name": "bytedance-feishu",
  "description": "飞书文档、日历……",
  "origin": "link",              // link | copy
  "source": {"agent": "claude", "path": "/Users/me/.claude/skills/bytedance-feishu"},
  "copied_from": "",             // 复制时为来源设备名
  "enabled": true,
  "status": "ok",                // ok | missing | invalid
  "status_text": "",
  "agents": {"claude": true, "agy": true}   // 每个 Agent 能不能用，不能用时 agents_text 写原因
}
```

```json
// FoundExtension：扫描结果的一条
{"id": "claude:skill:/Users/me/.claude/skills/bytedance-feishu", "agent": "claude", "kind": "skill",
 "name": "bytedance-feishu", "description": "…", "path": "…", "plugin": "", "imported": false,
 "status": "ok", "status_text": ""}
```

MCP 条目在接口里只返回名称、类型（stdio / http / sse）和命令名，**不返回 `env`、`headers` 的值**，只返回键名。

| 接口 | 请求 / 响应 | 错误 | 鉴权 |
|---|---|---|---|
| `GET /v1/extensions/scan` | → `{"found": [FoundExtension]}` | — | 本地 socket 或 `Owner && !Delegated` |
| `POST /v1/extensions/import` | `{"ids": ["…"]}` → `{"items": [Extension]}` | 400 id 不在本次扫描结果里；409 重名 | 同上 |
| `POST /v1/extensions/import-from-device` | `{"device_id": "…", "ids": ["x_…"]}` → `{"items": [Extension]}` | 404 设备或条目不存在；409 重名；413 太大；502 设备连不上 | 同上；目标设备必须是同账号自己的设备 |
| `GET /v1/extensions/{id}/export` | → 技能：tar 流；MCP：完整配置 JSON（含 `env`） | 404；413 | **只在设备直连上挂**，只放行同账号本人的设备（`Owner && !Delegated`），网页网关和本地 socket 都不开放 |
| `GET /v1/extensions` | → `{"items": [Extension]}` | — | 本地 socket 或 `Owner && !Delegated` |
| `PATCH /v1/extensions/{id}` | `{"enabled": false}` | 400 其他字段；404 | 同上 |
| `DELETE /v1/extensions/{id}` | — | 404 | 同上 |
| `GET/PUT /v1/device-settings` | 新增字段 `host_extensions`（布尔，缺省 false） | 沿用 | 沿用 device-settings.md |
| `GET /v1/read-dirs` | → `{"dirs": ["…"]}` | — | 本地 socket 或 `Owner && !Delegated` |
| `DELETE /v1/read-dirs?path=…` | → `{"dirs": ["…"]}` | — | 同上 |
| 权限请求事件 | 新增 `suggested_read_dir`；`PermissionDecisionRequest` 新增 `always_read_dir`（必须等于该请求建议的目录，且只能随“允许”一起发） | 400 不匹配 | 沿用 |

设备转发白名单（`internal/devices` 的 `forwardable`）加上除 `export` 以外的这几条，桌面端可以管理自己其他设备的库。

### 3.3 数据存储

- 库：`<数据目录>/extensions/`（0700）
  - `index.json`（0600）：条目列表（上面的 `Extension` 去掉 `status`，状态每次读取时算）。
  - `skills/<名称>`：链接条目是指向来源的符号链接；复制条目是真实目录。
  - `mcp/<id>.json`（0600）：复制来的 MCP 完整配置（可能含密钥）；链接条目不存配置，启动时从来源文件读。
- 每个任务启动时生成：
  - Claude：`<数据目录>/extensions/run/<任务 id>/plugin/`（`.claude-plugin/plugin.json` + `skills/` 下指向库里条目的链接）、`mcp.json`（0600）；任务结束删除。
  - agy：`<数据目录>/agents/agy/`（长期保留，agy 的对话记录也存在这里，续聊要用同一个目录）：`antigravity-cli/antigravity-oauth-token` 链接到 `~/.gemini/antigravity-cli/` 下的凭证，`antigravity-cli/settings.json` 复制一份，`config/skills/` 按库重建链接。
- SQLite：`tasks` 表加 `agent_home`（agy 任务开始时用的 gemini 目录，空 = 默认），续聊时沿用，开关后来变了也不换目录，否则找不到之前的对话。
- 日志、错误信息、接口响应里不出现 MCP 的 `env` / `headers` 值。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `Extension`、`FoundExtension`、请求类型；`DeviceSettings.HostExtensions` |
| `internal/extensions`（新） | 库的读写、扫描接口和 Claude Code / agy / 共用目录三个来源、导出和导入（tar 打包、大小限制、拒绝指向目录外的链接）、为任务算出要注入的内容。现有包里没有管“Agent 的全局配置”的地方，`agent` 包只管进程和会话，单独新建 |
| `internal/agent` | `SessionSpec.Extensions`；`claude` 按 EX-5、EX-6 加参数，`Commands` 的探测走同一套参数；`agy` 按 EX-7 加 `--gemini-dir` 和 `mcpServers` |
| `internal/tasks` | 启动 Agent 前从库里取内容；被分享用户的任务不注入；`agent_home` 记录和沿用；文件读取白名单加注入目录和（开关打开时）宿主机目录，只读 |
| `internal/policy` | `Decide` 的 `allowed` 区分读和写：读取工具多查一组只读目录 |
| `internal/api` | 上表接口；`export` 只挂在远程监听上 |
| `internal/devices` | `forwardable` 加库接口；新增“从某台设备取导出内容”的调用 |
| `internal/store` | `tasks.agent_home` 迁移（加列，可空） |
| `desktop/src/` | 设备页「技能和 MCP」区块、扫描导入弹窗、从其他设备导入弹窗 |
| `shared/` | 类型、状态和来源文案、“哪些 Agent 能用”的文案 |
| `test/fake-agents` | 假 Claude 把收到的 `--settings`、`--plugin-dir`、`--mcp-config`、`--strict-mcp-config` 写进回放；假 agy 记录 `--gemini-dir` 和 `mcpServers` |

### 3.5 安全

- **凭证**：屏蔽宿主机内容不碰用户设置里的 `env` 和登录方式，不设置 `ANTHROPIC_BASE_URL`，不转发 OAuth token。agy 的隔离目录只链接凭证文件，不复制、不读取内容。
- **MCP 里的密钥**：只存在设备本机（0600）。接口、日志、错误信息只出现键名。从其他设备复制时，密钥随导出内容经双向 TLS 1.3 设备直连传到自己的另一台设备，不经 rift-server 存储；`export` 不对网页网关开放，网页版不能导出。
- **远程接口**：全部经 `auth.Remote`，只放行同账号本人的设备；被分享用户和代办请求 403。
- **白名单**：只放宽读取，范围限定在注入的技能目录（解析链接后的真实路径）和开关打开时宿主机 Agent 的技能、插件目录；写入不变。导入只建链接，不改来源文件；移除只删库里的链接。
- **复制来的技能**：tar 解包时拒绝绝对路径、`..`、指向目录外的链接，限制总大小和文件数。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 链接的来源被删或 `SKILL.md` 坏了 | 库里显示“来源已不存在 / 无法读取”；任务启动跳过它，任务里记一条说明“技能 X 读不到，本次没有加载”，任务照常开始 |
| 链接的 MCP 来源文件里删了这一项 | 同上 |
| 宿主机插件在任务运行期间新装或卸载 | 下次启动 Agent 进程时按新的情况屏蔽 |
| Claude Code 版本太旧，不认 `skillOverrides` | 用户技能挡不住，任务照常开始；库里显示“这台设备的 Claude Code 版本太旧，宿主机自己的技能可能仍会加载”（探测启动时的 `init` 事件判断） |
| agy 的登录凭证换了文件名或位置 | 隔离目录里登录失败时，这次任务退回默认目录启动，并提示“agy 无法隔离宿主机的技能，本次加载了宿主机的” |
| 两个来源有同名技能 | 扫描列表都显示，导入第二个时 409，提示先移除或换一个 |
| 从其他设备导入时对方离线或版本太旧 | 502 / 404，弹窗里显示原因，不留下半成品 |
| 设备开关在任务运行中切换 | 已在运行的 Agent 进程不变；空闲后重新启动时按新设置 |
| agy 旧任务（开关上线前开的） | `agent_home` 为空，续聊沿用默认目录 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| EX-1 | 用临时 HOME 放 Claude、agy、`~/.agents` 的样例：正常扫描；目录不存在为空；`SKILL.md` 缺 frontmatter 标无法读取；插件未启用不列出 | — | — |
| EX-2 | 链接导入建链接；来源删除后状态为 missing；重名 409；未知 id 400 | 真实 riftd 导入后经 API 读到 | 人工：真实 Claude 列出导入的技能 |
| EX-3 | 导出 tar 内容；超限 413；拒绝 `..`、绝对路径、目录外链接；MCP 导出带 env | 两个 riftd（假 tailnet）之间复制成功；被分享用户调 `export` 403；网页网关调 `export` 404 | — |
| EX-4 | 停用后不注入；移除链接条目来源文件仍在 | — | — |
| EX-5、EX-6 | Claude 启动参数：开关关闭时 `--settings` 含 `enabledPlugins` / `skillOverrides`、有 `--strict-mcp-config`；开关打开时没有；永远不出现 `ANTHROPIC_BASE_URL`；`Commands` 用同一套参数 | 假 Claude 回放收到的参数 | 人工：真实 Claude 的 `init` 事件里宿主机插件不在 |
| EX-7 | agy 参数和 `mcpServers`；`agent_home` 沿用 | 假 agy 记录 `--gemini-dir` | 人工：真实 agy 列出的命令里宿主机插件技能不在，能正常回答一轮 |
| EX-8 | 设备设置读写、缺省 false | 远程修改另一台设备的开关 | — |
| EX-9 | `policy`：注入目录读取放行、写入拒绝；开关关闭时宿主机插件目录读取拒绝，打开时放行；链接指向白名单外的真实路径按真实路径判断 | — | — |
| EX-10 | 被分享用户的任务 `SessionSpec.Extensions` 为空；库接口 403 | 被分享用户调库接口 403 | — |
| EX-11 | `shared/` 文案和状态归约 | — | e2e：扫描、导入、停用、移除、开关；从其他设备导入（假 tailnet 两台） |
| EX-12 | 对话里读写白名单外的路径按权限模式；被分享用户的项目任务照旧拒绝 | — | — |
| EX-13 | `policy` 读白名单外弹审批（全部允许档也问）、写入拒绝；建议目录的取法（凭证目录不建议、`Library` 和 `.config` 取文件所在目录，见 [决策 0126](../decisions/0126-credential-folders-not-remembered.md)）；`always_read_dir` 不匹配 400、拒绝时不能带；记住后读取放行、被分享用户不放行；只读目录不能用来建项目 | 真实 riftd：批准并记住后 `GET /v1/read-dirs` 有这个目录，`DELETE` 后没有 | e2e：审批卡片“以后都允许读” |
| EX-14 | agy 目录里技能是普通目录；来源不变不重复复制；来源改了重新复制 | — | 人工：真实 agy 读库里技能的 `SKILL.md` 成功（2026-12-17 已对照实测复制可读、链接被拒） |

每个测试先在旧代码或故意改坏的代码上看到失败。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 库放在哪 | 重要 | 负责人确认：每台设备本机，可手动从其他设备导入 | [0114](../decisions/0114-agent-extensions.md) |
| 2 | 管理范围 | 一般 | 负责人确认：只做技能和 MCP | 同上 |
| 3 | 导入方式 | 一般 | 负责人确认：本机导入用链接，从其他设备导入用复制 | 同上 |
| 4 | 宿主机内容开关的范围 | 一般 | 负责人确认：按设备，默认关 | 同上 |
| 5 | 读取白名单放宽 | 重要（安全红线） | 负责人确认：注入的技能目录只读放行；开关打开时宿主机对应目录只读放行；写入不放行 | 同上 |
| 6 | 被分享用户 | 重要（分享规则） | 负责人确认：只有项目自带的 | 同上 |
| 7 | 排期 | 重要 | 负责人确认：单独功能插队，先写方案 | 同上 |
| 8 | 从其他设备复制 MCP 时连同 `env` 里的密钥一起复制 | 重要（凭证） | 负责人确认：一起复制，只经设备直连、不经服务端存储，导入弹窗里写明“这个 MCP 的配置里有 N 个环境变量，会一起复制到 gpu-box” | 同上 |
| 9 | 界面放在设备页的区块里，还是设置里单独一个「技能和 MCP」分类（顶部选设备） | 一般 | 负责人确认：放设备页，和开关在一起；界面稿在 `agent-extensions` 画板 | 同上 |
| 10 | agy 用隔离的 `--gemini-dir`，登录凭证用链接 | 一般 | 自定，前提是开工第一步实测：真实 agy 在隔离目录里能完整回答一轮、令牌刷新后默认目录和隔离目录仍一致（agy 若用改名方式写凭证会把链接换成文件）。不成立时 agy 第一版只做扫描和导入，任务里照旧加载宿主机的，库里标“agy 暂不支持只用 Rift 的” | — |
| 11 | 依赖 device-settings.md 的 `GET/PUT /v1/device-settings` | 一般 | 自定：它先合入就加字段；还没合入时本方案先建这个接口的最小版本，只有 `host_extensions` 一个字段，合并时并到一起 | — |
| 12 | 对话不检查白名单；项目任务读白名单外的路径时问、可记住为只读目录 | 重要（安全红线） | 负责人 2026-12-17 确认：对话读写都不限；项目任务弹审批、记住的目录按设备保存、设备页可移除 | [0115](../decisions/0115-owner-reads-outside-allowlist.md) |
| 13 | agy 的技能用复制代替链接 | 一般 | 自定：agy 拒绝读真实路径在 home 下隐藏目录的文件，实测复制可读 | 同上 |

## 6. 对长期文档的影响

- `docs/decisions/`：新写一条“技能和 MCP 由 Rift 管理，宿主机的默认不加载”，含第 5 节的确认项。
- `docs/design/sharing-and-server.md`：被分享用户的任务只加载项目自带的技能和 MCP。
- `docs/design/device-discovery.md`：远程接口里加 `export`，只对本人的设备开放。
- `AGENTS.md` 的目录表：加 `internal/extensions`；安全红线里的“白名单”一条补上“Rift 注入的技能目录只读放行”。
- `docs/research/agent-integration.md`：补 Claude Code `skillOverrides` / `enabledPlugins` 覆盖、agy `--gemini-dir` 隔离和 `--include-default-customizations` 不起作用的实测结论。
- 总览画板 `design-overview`：设备页「技能和 MCP」区块。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-17 | 初稿：Claude Code 2.1.336、agy 1.5.32 实测屏蔽和注入方式 |
| 2026-12-17 | 负责人确认第 8、9 项；画界面稿 |
| 2026-12-17 | 负责人确认整份方案和界面稿 |
| 2026-12-17 | 开发完成：决策 0114；agy 隔离目录完整回答一轮和令牌刷新未能在开发机验证（地区不可用），按第 10 项保留隔离、没有凭证时退回默认目录并提示；离线设备整块不显示（和 Agent、项目区块一致） |
| 2026-12-17 | 终审修正：agy 每个用户单独目录、开关打开也用隔离目录并链接 agy 自己的配置；借用 Agent 时 Claude 屏蔽宿主机；斜杠菜单按用户缓存、库变化时清空；MCP 地址只返回 scheme 和域名；“版本太旧”改为在任务里提示 |
| 2026-12-17 | 追加 EX-12 至 EX-14（决策 0115）：技能要读的资料目录被白名单拒绝，agy 读不到链接进来的技能 |
