# M2 本机任务 技术方案

> 更新：2026-12-14
> 状态：已完成（用真实 Claude Code 跑任务待负责人登录后人工补验，见第 5 节第 4 项）
> 里程碑：[milestones.md](../product/milestones.md) 中的 M2

## 1. 目标与演示场景

只在一台 Mac 上，把一个 Claude Code 任务的完整生命周期做扎实。

演示：在桌面端选本机工作目录新建任务 → 中间栏看到流式输出 → 输入框上方弹出命令审批，⌘↵ 批准 → 再发一条长任务并中断 → 追加一条消息继续 → 重启 riftd → 桌面端自动重连，任务列表和完整记录都还在，追加消息后 Agent 记得上文（`--resume`）。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| M2-1 | 协议类型：任务、事件、请求体 | F5、F6 | `internal/protocol` 定义 `Task`、`Event`、`CreateTaskRequest` 等；`desktop/src/types.ts` 同步；类型一致性检查能发现两边字段不一致（见 M2-13） |
| M2-2 | 工作目录白名单 | F3 | 白名单存在 `~/.rift/config.json`；本地 API 可查看、添加、删除；新建任务的目录必须在白名单内（解析符号链接后比较），否则 400；Agent 的文件类工具调用越出白名单一律拒绝，任何权限档位都一样 |
| M2-3 | Claude Code 适配器 | F6、F7 | 按 agent-integration.md 第 2 节和第 7.2 节启动 `claude`；把 stream-json 映射成统一事件；`can_use_tool` → 权限请求，回复 allow / deny；`interrupt` 控制请求；`control_cancel_request` 撤销未处理的审批；进程异常退出、未登录（`is_error` + `authentication_failed`）转为出错事件；未知消息类型原样保留在事件的 `raw` 里 |
| M2-4 | 权限模式 | F9 | 每次询问：所有工具都问；自动：Read/Glob/Grep/LS 等只读工具和白名单内的 Write/Edit 自动通过，Bash、WebFetch 等仍问；完全放行：全部通过（白名单检查仍生效）。“本任务内总是允许”按 Bash 命令前缀匹配（取命令的前两个词），只在内存中、只对当前任务有效。桌面端新建任务默认“自动” |
| M2-5 | 任务管理与持久化 | F5 | 任务、事件写入 SQLite；事件按任务递增 `seq`；riftd 重启后任务列表和记录完整；重启前在运行或等审批的任务标为“已中断”（追加一条事件），未处理的审批作废；下一条消息用 `--resume` 继续同一个会话 |
| M2-6 | 本地 API | F5、F6、F23 | 第 3.2 节的接口；审批幂等：同一请求第二次处理返回 409 和已生效的结果；发消息带 `client_msg_id`，重复提交不会发两次 |
| M2-7 | 事件流与补拉 | F21（为 M4 打底） | `GET /v1/tasks/{id}/events?since=N` 返回 seq > N 的事件；`GET /v1/events?since=...` 用 SSE 推送所有任务的新事件；断线重连后按 seq 补拉，不重复、不遗漏 |
| M2-8 | 假 Claude Code | — | `test/fake-agents/` 里的 `claude` 改为 Go 编写的假 CLI，按消息里的标记模拟：普通回复、流式长回复（可被中断）、请求审批、审批被撤销、异常退出、未登录；输出格式以真实录制和 `claude-protocol-synthetic.jsonl` 为准 |
| M2-9 | 桌面端三栏布局 | F22 | 左：任务按状态分组（等你处理 / 运行中 / 出错 / 今天完成 / 更早）；中：对话流（文字流式、工具调用折叠）；右：改动面板默认收起，点标题栏“改动”展开，列出本任务 Edit/Write 改过的文件和改动内容；界面以画板 `d-main` 为准 |
| M2-10 | 权限确认 | F23 | 审批贴在输入框正上方，显示命令或文件；⌘↵ 批准；“本任务内总是允许 <前缀>”；“拒绝并说明…”把输入框内容作为拒绝理由 |
| M2-11 | 新建任务 | F24 | 输入框下方一排字段：执行设备（只有本机）/ Agent 额度（只有本机）/ 引擎（Claude Code）/ 工作目录（从白名单选，可添加）/ 权限；按画板 `d-new` |
| M2-12 | riftd 未运行提示 | F26 | 连不上本机 riftd 时显示启动方式（`riftd up`），不自动拉起；riftd 恢复后自动重连并补拉 |
| M2-13 | Go 与 TS 协议类型一致性检查 | M0 遗留 | Go 测试读取 `desktop/src/types.ts`，对 `internal/protocol` 中每个导出结构体比较 JSON 字段名集合；补上缺失的 `Load` |
| M2-14 | Agent 版本检测测试偶发超时 | M0 遗留 | 找到原因并修复，`go test -count=50 ./internal/agent/` 全部通过 |
| M2-15 | `internal/agent/claude`、`agy`、`cmd/rift-server` 补测试 | M0 遗留 | claude 适配器有解析和状态机单测；agy 的 Detect 有单测；rift-server 入口由集成测试覆盖 |
| M2-16 | 桌面端内容安全策略 | M0 遗留 | 渲染页 `index.html` 有 CSP：只允许自身脚本和样式，禁止远程脚本和 `eval` |
| M2-17 | 手机端 lint 和格式检查 | M0 遗留 | 手机端加 oxlint / oxfmt，纳入 `make mobile-check` 和 `make fmt` |
| M2-18 | 固定 Node 版本 | M0 遗留 | 仓库根目录 `.nvmrc`，CI 读取它；两端 `package.json` 写 `engines.node` |
| M2-19 | 版本号统一来源 | M0 遗留 | 仓库根目录 `VERSION`；`make build` 把它注入 riftd、rift-server；检查脚本校验桌面端、手机端版本与它一致 |

### 不做的事

- agy 适配器（F8）：不在 M2 范围；`agy` 仍只做检测。注意 F8 目前没有排进任何里程碑（见第 5 节第 5 项）。
- 远程设备、tailnet、身份令牌（M3）；借用额度（M5）。
- 搜索任务（F5 后半），放到 M4 手机端任务列表时一起做；归档已在桌面端做了（决策 0055）。
- Token 过期提醒（F7 后半、F25），放到 M3 设备管理页。
- 进程空闲回收以外的资源限制。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant UI as 桌面端渲染进程
  participant M as 桌面端主进程
  participant R as riftd
  participant C as claude 子进程
  UI->>M: IPC createTask
  M->>R: POST /v1/tasks（本地 socket）
  R->>C: 启动 claude --session-id <uuid>
  R->>C: initialize、user 消息
  C-->>R: stream_event / assistant ...
  R-->>M: SSE 事件（seq 递增，先写库再推送）
  M-->>UI: IPC rift:event
  C-->>R: control_request can_use_tool
  R-->>M: permission_request 事件，任务状态 waiting
  UI->>M: approve
  M->>R: POST /v1/tasks/{id}/permissions/{rid}
  R->>C: control_response allow
```

- 每个任务最多一个 `claude` 进程。任务结束一轮后进程保留，空闲 30 分钟回收；下一条消息到来时如果进程不在，用 `--resume <session_id>` 重新启动。
- 事件先写 SQLite 再广播，保证推送出去的事件都能补拉到。
- 流式文字增量（`text_delta`）也作为事件存储，便于补拉时得到和实时一致的结果；一轮结束时再写一条完整的 `assistant_text`，客户端用它覆盖本轮增量。

### 3.2 协议和接口变更

`protocol.Version` 保持 1（此前没有任务相关的协议，不算不兼容改动）。

```jsonc
// Task
{"id":"t_01J...","title":"修复断线重连","agent":"claude-code","workdir":"/Users/me/code/rift",
 "permission_mode":"ask","status":"waiting","agent_session_id":"<uuid>","model":"",
 "created_at":"2026-12-14T12:00:00Z","updated_at":"...","last_seq":42,"last_error":"",
 "archived":false,"plan_mode":false} // archived 决策 0055 追加：已归档的任务默认不在列表里显示；plan_mode 决策 0046 追加：Claude 是否在计划模式
// status: running | waiting（等审批）| idle（本轮结束，等你发消息）| error | interrupted

// Event
{"task_id":"t_01J...","seq":42,"ts":"...","type":"permission_request",
 "request_id":"perm_3","tool":"Bash","input":{"command":"go test ./..."},
 "suggested_prefix":"go test"}
```

事件类型：`user_message`、`text_delta`、`assistant_text`、`tool_call`、`tool_result`、`permission_request`、`permission_resolved`（带 `decision`、`by`、`reason`：`user` / `auto` / `cancelled` / `expired`；批准提问时带 `answers`，用户拒绝时 `text` 为拒绝说明，决策 0041 追加）、`turn_done`（带 `is_error`、费用）、`status`（任务状态变化）、`error`、`raw`（不认识的消息，原样保留；`/v1/events` 不发，只在 `GET /v1/tasks/{id}/events` 里返回，决策 0093）、`title`（任务改名，`text` 为新标题；决策 0033 追加，客户端不认识的类型一律忽略）、`queue`（排队消息有变化，`queue` 为当前完整队列、空队列省略，`queue_paused` 为是否暂停；决策 0037 追加）、`task_started`（某个工具调用作为 Agent 任务运行：`tool_use_id`、`agent_task_id`、`background`；转到后台后再发一次带 `background: true`；决策 0038 追加）、`task_finished`（`tool_use_id`、`agent_task_id`、`step_status`：`completed` / `failed` / `stopped`，`text` 为摘要；决策 0038 追加）、`init_script_start`（`text` 为要交给 Agent 的第一条消息）、`init_script_output`（`text` 为一段输出）、`init_script_done`（`is_error`、`text` 为失败原因）（后三个决策 0040 追加）、`plan_mode`（Claude 进入或离开计划模式，`plan_mode` 为当前是否在计划中；决策 0046 追加）。侧边追问和后台输出不产生事件（决策 0043）；Claude 推的 `control_request_progress` 当作静默消息丢弃。

本地接口（只在本地 socket 和 `--dev-listen` 上提供；tailnet 接口仍全部经 `auth.Remote` 拒绝，新路径加进 `TestRemoteDeniesWithoutTrust`）：

| 方法 | 路径 | 请求 | 响应 | 错误 |
|---|---|---|---|---|
| GET | `/v1/workdirs` | — | `["/Users/me/code"]` | |
| POST | `/v1/workdirs` | `{"path":"..."}` | 更新后的列表 | 400 不是已存在的绝对目录 |
| DELETE | `/v1/workdirs` | `{"path":"..."}` | 更新后的列表 | |
| GET | `/v1/projects` | — | `[Project]`（`path`、`name`、`default_name`、`init_script`、`last_used_at?`；只给设备主人） | 403 不是设备主人（决策 0040 追加） |
| PUT | `/v1/projects` | `{"path","name","init_script"}` | `Project` | 400 名称只有空白、超过 40 字；403 不是设备主人；404 路径不在白名单（`name` 为空 = 恢复默认；决策 0040 追加） |
| GET | `/v1/tasks` | — | `[Task]`（按更新时间倒序） | |
| POST | `/v1/tasks` | `{"workdir","agent","permission_mode","prompt","model?","client_msg_id","skip_init_script?","plan?"}`（项目有初始化脚本时先跑脚本再启动 Agent，决策 0040；`plan` 为先出计划，决策 0046） | `Task` | 400 目录不在白名单、引擎不支持、未安装；409 同一 `client_msg_id` 已建过任务 |
| GET | `/v1/tasks/search?q=&workdir=&limit=` | — | `[TaskSearchHit]`：`task`、`title_match`、`seq`（第一处命中的消息，只命中标题为 0）、`snippet`、`matches`；按更新时间倒序，默认 50 条、最多 100；不是设备主人返回 `[]` | 400 关键词为空或超过 200 字、limit 不在 1–100（决策 0054 追加） |
| GET | `/v1/tasks/{id}` | — | `Task` | 404 |
| GET | `/v1/tasks/{id}/events?since=N&limit=M` | — | `[Event]` | 404 |
| POST | `/v1/tasks/{id}/messages` | `{"text","client_msg_id","mode?"}`；`mode` 为 `queue` / `steer`，空值同 `steer`（决策 0037 追加） | 202；排队时 `{"queued":{"id","text","created_at"}}` | 400 mode 不认识；404；409 正在等审批（排队不受限）；初始化脚本正在运行或第一条消息还没交给 Agent 时插话 409、排队照常（决策 0040） |
| PUT | `/v1/tasks/{id}/queue/{qid}` | `{"text"}` | 200（追加 `queue` 事件） | 400 空文本；404 任务不存在；409 已发出或撤回（决策 0037 追加） |
| DELETE | `/v1/tasks/{id}/queue/{qid}` | — | 200 | 404；409 已发出或撤回（决策 0037 追加） |
| POST | `/v1/tasks/{id}/queue/{qid}/steer` | — | 202（立刻交给 Agent，Agent 收下后才从队列取出） | 404；409 正在等审批、已发出或撤回、初始化脚本正在运行或第一条消息还没交给 Agent（决策 0037 追加，0040 补充） |
| POST | `/v1/tasks/{id}/queue/resume` | — | 202（继续暂停的队列，没在跑时立刻发出队首） | 404；409 初始化脚本正在运行或第一条消息还没交给 Agent（决策 0037 追加，0040 补充） |
| POST | `/v1/tasks/{id}/permissions/{rid}` | `{"decision":"allow"\|"deny","always_prefix?","message?","answers?"}`；`answers` 只用于批准 AskUserQuestion：问题原文 → 选项文字或自己写的话，多选题可以是数组（决策 0041 追加） | `{"decision":...}` | 400 批准提问没带 `answers`、回答了没问过的问题、漏答、单选题给了数组、回答为空或超过 2000 字、给非提问带 `answers`；404；409 已处理（响应体带已生效的决定） |
| POST | `/v1/tasks/{id}/interrupt` | — | 202 | 404；409 不在运行 |
| POST | `/v1/tasks/{id}/steps/{tool_use_id}/stop` | — | `{}`（Claude 应答后返回，最多等 10 秒） | 400 Agent 不支持、这一步没有 task_id；404 任务或这一步不存在；409 这一步已结束；502 Claude 拒绝或超时，带 Claude 的原因（决策 0038 追加） |
| POST | `/v1/tasks/{id}/steps/{tool_use_id}/background` | — | `{}`（同时追加 `task_started`，`background: true`） | 400 Agent 不支持、已经在后台；404；409；502 同上（决策 0038 追加） |
| POST | `/v1/tasks/{id}/init-script/retry` | — | 202（重跑当前的初始化脚本，成功后把第一条消息交给 Agent） | 403 不是设备主人；404；409 脚本正在运行、第一条消息已交给 Agent（决策 0040 追加） |
| GET | `/v1/tasks/{id}/steps/{tool_use_id}/output` | — | `StepOutput`：`{"output","total_bytes","truncated"}`，命令最后 8 KiB 的输出（经 Claude 的 `get_task_output`，最多等 10 秒；不读 `output_file`） | 400 Agent 不支持、这一步没有 task_id；404 任务或这一步不存在；409 Claude Code 已退出；502 Claude 拒绝（如子 agent）或超时（决策 0043 追加） |
| GET | `/v1/tasks/{id}/side-questions` | — | `[SideQuestion]`（`id`、`question`、`answer`、`status`：`pending` / `answered` / `failed`、`error`、`created_at`、`answered_at`，最早的在前） | 404（决策 0043 追加） |
| POST | `/v1/tasks/{id}/side-questions` | `{"question"}` | 202 `SideQuestion`（`pending`；riftd 在后台发 `side_question`，最多等 5 分钟，结果写回记录） | 400 空问题、Agent 不支持；404；409 Claude Code 没在运行、上一个追问还没答完（决策 0043 追加） |
| GET | `/v1/tasks/{id}/files?path=<相对路径>` | — | `DirListing`：`{"path","entries":[{"name","kind":"dir/file/other","size"}],"truncated"}`，任务所在项目里的一个文件夹，文件夹在前，最多 500 项，不列 `.git` | 400 不是文件夹；403 不是设备主人、绝对路径或含 `..` / `.` / 空段、链接跳出项目；404 任务、文件不存在、在 `.git` 里、项目已移出白名单（决策 0056 追加） |
| GET | `/v1/tasks/{id}/files/content?path=<相对路径>` | — | `FileContent`：`{"path","size","kind":"text/image/binary/too_large","text","mime","data"}`；文本超过 1 MiB、图片超过 5 MiB 回 `too_large` 不读内容，图片 `data` 是 base64 | 400 空路径、是文件夹、不是普通文件；403、404 同上（决策 0056 追加） |
| POST | `/v1/tasks/{id}/plan` | `{"plan"}` | `Task`（模式变化时追加 `plan_mode` 事件；Claude 没在运行时只记下，下次启动带上） | 400 Agent 不支持计划模式、请求体不对；404（决策 0046 追加） |
| PUT | `/v1/tasks/{id}/permission_mode` | `{"permission_mode"}` | `Task` | 400 |
| PUT | `/v1/tasks/{id}/title` | `{"title"}` | `Task`（同时追加 `title` 事件） | 400 去掉首尾空白后为空、超过 100 字；404（决策 0033 追加） |
| POST | `/v1/tasks/{id}/archive` | — | `Task`（`archived: true`；不改 `updated_at`，不产生事件，只广播任务快照） | 404；409 任务正在运行或等你处理（决策 0055 追加） |
| POST | `/v1/tasks/{id}/unarchive` | — | `Task`（`archived: false`） | 404（决策 0055 追加） |
| POST | `/v1/tasks/archive` | `{"workdir"}` | `{"task_ids":[...]}`：这次归档的任务，只动这个项目里已结束（`idle` / `error` / `interrupted`）且未归档的 | 400 `workdir` 为空（决策 0055 追加） |
| GET | `/v1/commands?agent=claude-code&workdir=<目录>` | — | `[SlashCommand]`（`name` 不带斜杠、`description`、`argument_hint`；不支持的引擎返回 `[]`） | 400 目录不在白名单、不是绝对路径、引擎不认识；502 取不到（没装、没登录、10 秒超时）（决策 0036 追加） |
| GET | `/v1/events?since=<task_id:seq,...>` | — | SSE：先推每个任务的 `event: task` 快照和 seq 之后的 `event: event`，再推实时事件；没列出的任务从头补发；每 15 秒 `: ping` | 400 since 格式不对 |

错误统一为 `{"error":"中文说明"}`，不含路径以外的内部信息和任何令牌。

### 3.3 数据存储

`~/.rift/riftd.db`（SQLite，WAL 模式，`PRAGMA user_version` 做迁移版本号，迁移只追加不改旧语句）：

```sql
CREATE TABLE tasks (id TEXT PRIMARY KEY, title TEXT, agent TEXT, workdir TEXT, permission_mode TEXT,
  status TEXT, agent_session_id TEXT, model TEXT, created_at TEXT, updated_at TEXT,
  last_seq INTEGER NOT NULL DEFAULT 0, last_error TEXT);
CREATE TABLE events (task_id TEXT, seq INTEGER, ts TEXT, type TEXT, data TEXT,
  PRIMARY KEY (task_id, seq));
CREATE TABLE client_msgs (task_id TEXT, client_msg_id TEXT, PRIMARY KEY (task_id, client_msg_id));
-- 迁移 2（决策 0037）：排队消息，发出或撤回时删除
CREATE TABLE queued_msgs (seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE,
  task_id TEXT NOT NULL, text TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE INDEX queued_msgs_task ON queued_msgs (task_id, seq);
-- 迁移 3（决策 0043）：侧边追问，随任务删除
CREATE TABLE side_questions (seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE,
  task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE, question TEXT NOT NULL,
  answer TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL, answered_at TEXT NOT NULL DEFAULT '');
CREATE INDEX side_questions_task ON side_questions (task_id, seq);
-- 迁移 4（决策 0055）：任务归档标记，老任务都是未归档
ALTER TABLE tasks ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
-- 迁移 5（决策 0054）：搜索任务用的对话文字索引，从已有 events 补齐（只取主对话里的用户消息和回复）
CREATE VIRTUAL TABLE event_text USING fts5(text, task_id UNINDEXED, seq UNINDEXED, tokenize='trigram');
-- 迁移 6（决策 0046）：任务是否在计划模式
ALTER TABLE tasks ADD COLUMN plan_mode INTEGER NOT NULL DEFAULT 0;
-- 迁移 7（决策 0062）：任务的创建者，空 = 设备主人，否则是被分享的用户
ALTER TABLE tasks ADD COLUMN created_by TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN created_by_name TEXT NOT NULL DEFAULT '';
```

不落盘：任何令牌、环境变量；“总是允许”的前缀只在内存。工作目录白名单在 `~/.rift/config.json`（权限 0600）。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | 任务、事件、请求类型；类型一致性测试 |
| `internal/agent` | `Session` 接口按原型结论调整：事件改用 `protocol.Event` 的载荷；增加 `CancelledPermission` |
| `internal/agent/claude` | stream-json 适配器（从 `prototypes/claude` 抄过来并补测试） |
| `internal/workdirs`（新） | 白名单读写和路径检查；放不进 `auth`（那里管“谁”，这里管“哪些目录”），也不属于 `store`（不是 SQLite） |
| `internal/policy`（新） | 权限档位、只读工具清单、命令前缀匹配：纯函数，单独成包便于 M5 执行设备复用 |
| `internal/store` | SQLite、迁移、任务和事件读写 |
| `internal/tasks`（新） | 任务管理：会话生命周期、事件写库加广播、审批状态机、重启恢复。现有包都不合适：`agent` 只管单个 CLI，`api` 只管 HTTP |
| `internal/api` | 第 3.2 节接口和 SSE |
| `cmd/riftd` | 组装上面的依赖 |
| `test/fake-agents/fakeclaude` | Go 写的假 Claude Code，测试时编译成 `claude` |
| `desktop/src` | 主进程 riftd 客户端（REST + SSE 订阅、断线重连补拉）、状态归约、三栏界面、审批、新建任务 |

### 3.5 安全

- 凭证不离开设备：riftd 不设置、不修改 `ANTHROPIC_*` 和 `CLAUDE_CODE_*` 环境变量，子进程继承 riftd 自身环境；不读取、不记录 OAuth token。
- 日志和存储：事件只存 CLI 输出的消息；`raw` 事件会原样存储，CLI 的消息里不会有令牌（录制素材已检查），但 `system/init` 等含本机配置清单的消息只保留类型，不存全文。
- 远程接口：本迭代新增的所有路径都只挂在本地 handler；tailnet handler 仍是 `auth.Remote` 全部拒绝，测试覆盖新路径。
- 白名单：新建任务检查目录；文件类工具（Read、Write、Edit、MultiEdit、NotebookEdit、Glob、Grep、LS）的路径参数解析符号链接后必须在白名单内，否则直接 deny，不进入审批，任何权限档位都一样。Bash 命令无法静态限制目录，只靠审批（“完全放行”档除外，这是用户自己的选择）。
- 本地 socket 保持 0600。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| `claude` 未安装 | 新建任务 400 “本机没有安装 Claude Code” |
| 未登录 / 认证失败 | 本轮 `turn_done(is_error)` + `error` 事件，任务状态 error，`last_error` 写“Claude Code 未登录，请在终端运行 claude 登录” |
| 进程异常退出 | 未完成的审批作废（`permission_resolved` reason=expired），任务状态 error；下一条消息用 `--resume` 重启 |
| riftd 重启 | 启动时把 running / waiting 的任务改为 interrupted 并写事件；进程随 riftd 退出 |
| 手机和桌面同时审批 | 任务管理器加锁，第一个生效，第二个 409 带已生效的结果；所有客户端收到 `permission_resolved` 后移除审批卡片 |
| CLI 撤销审批（`control_cancel_request`） | 写 `permission_resolved` reason=cancelled，之后的回复 409 |
| 等审批时发消息 | 409，提示先处理审批（中断会自动拒绝未处理的审批） |
| 中断 | 发 `interrupt` 控制请求；有未处理的审批先以 deny 回复；5 秒内没有 `result` 则结束进程，任务状态 interrupted |
| SSE 断线 | 客户端带每个任务已知的最后 seq 重连，服务端先补发再推实时事件 |
| 重复发消息 | 同一 `client_msg_id` 第二次返回 202，不再转发 |
| 消息没被 Agent 收下 | Agent 没能重新启动（400，原因即 Agent 的错误）、对话文件夹建不出来（500）、写给 Agent 失败时，释放这次占用的 `client_msg_id`，同一个 id 可以重发；任务记一条 `error` 事件，状态 error（决策 0078 追加） |
| 排队的消息（决策 0037） | 这一轮正常结束才发队首一条；等审批时不发；中断、出错、进程退出后队列暂停，`queue/resume` 才继续；riftd 重启后队列还在且保持暂停 |
| 排队的消息没被 Agent 收下 | 一轮结束后自动发出、`queue/resume`、改为立即插话时，都是 Agent 收下后才从队列取出；没收下的留在原来的位置，队列暂停等 `queue/resume`（决策 0078 追加） |
| 初始化脚本退出码非 0 / 超过 10 分钟 | 任务 error，`last_error` 为“初始化脚本失败（退出码 N）”/“初始化脚本超时”，不启动 Agent；重跑接口读当前脚本再跑（决策 0040） |
| 初始化脚本运行中点中断 / riftd 重启 | 整个进程组被杀，任务 interrupted；第一条消息留在 `init_script_start` 里，重跑后照常交给 Agent |
| 侧边追问（决策 0043） | Claude Code 没在运行时 409，不自动拉起；同一任务同时只有一个没答完的追问；有追问在答时不做空闲回收；riftd 重启时把没答完的追问标为失败 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| M2-2 | 白名单内、外、符号链接逃逸、`..` 逃逸、不存在的目录 | 白名单外建任务 400 | |
| M2-3 | 用 fixtures 回放：文字增量、工具调用、审批请求、撤销、`result` 出错、未登录、未知类型；中断和审批回复写出的 JSON | | 真实 CLI 在登录后人工过一遍（发版清单） |
| M2-4 | 三档 × 只读 / 写白名单内 / 写白名单外 / Bash；前缀匹配（含 `go test` 不匹配 `go testx`、管道和 `&&` 不匹配） | | |
| M2-5 | store：迁移、seq 递增、按 since 查询、重启后状态修正 | 杀掉 riftd 再启动，任务和事件还在，下一条消息带 `--resume` | |
| M2-6 | 审批 409、重复 client_msg_id、等审批时发消息 409、404 | 完整生命周期：建任务 → 审批 → 完成 → 中断 → 追加消息 | |
| M2-7 | 补拉不重复不遗漏；先写库再推送 | SSE 断开重连后补齐 | |
| M2-9～12 | 渲染进程状态归约（事件 → 任务视图）、分组 | | e2e：新建任务 → 审批 → 完成；riftd 未运行提示；人工对照画板 |
| M2-13 | 故意删 TS 一个字段，测试失败 | | |
| M2-14 | `-count=50` 稳定 | | |
| M2-16～19 | 配置类，不加新测试；检查脚本纳入 `make check` | | |

假 Agent：`test/fake-agents/fakeclaude`（Go），集成测试和 e2e 编译成名为 `claude` 的可执行文件放进 PATH。标记约定写在它的包注释里。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | SQLite 驱动：`modernc.org/sqlite`（纯 Go，不需要 cgo，方便交叉编译到 Linux / Windows，依赖较大）还是 `github.com/mattn/go-sqlite3`（cgo） | 重要（新增重量级依赖） | 负责人确认：modernc.org/sqlite | 0008 |
| 2 | 事件流用 SSE 而不是需求文档架构表写的 WebSocket：Go 标准库就能实现、单向推送够用（操作走 REST）、天然经 HTTP 代理和 tsnet；WebSocket 需要额外依赖 | 重要（改动已写进需求文档的架构） | 负责人确认：SSE | 0009 |
| 3 | 假 Claude Code 改用 Go 编写（testing.md 原写 shell 脚本）：需要解析 JSON、等待审批回复，shell 写不可靠 | 一般 | 自定：Go 编写，测试时编译 | 0010 |
| 4 | 审批 / 中断 / `--resume` 没有真实 CLI 录制（负责人暂不登录） | 一般 | 自定：按文档和 SDK 源码手写素材开发；发版清单“桌面端用真实 Claude Code 跑一个任务”一项在登录后补 | — |
| 5 | F8（agy 接入）没有排进任何里程碑 | 重要（里程碑范围） | 不在 M2 处理，在回复里提醒负责人 | — |
| 6 | 协议类型一致性检查用 Go 测试解析 types.ts，而不是代码生成 | 一般 | 自定：解析字段名比较，零依赖；以后类型多了再考虑生成 | 0011 |
| 7 | 版本号统一来源用根目录 `VERSION` | 一般 | 自定 | 0012 |

## 6. 对长期文档的影响

- `docs/design/testing.md`：假 Agent 改为 Go；e2e 用例更新
- `docs/product/requirements.md` 第 2 节：通信方式改为 SSE + REST（已改）
- `docs/research/agent-integration.md`：真实 CLI 与手写素材的差异（登录后）
- `docs/decisions/`：0008–0012

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-14 | 初稿 |
| 2026-12-14 | 负责人确认 SQLite 驱动用 modernc、事件流用 SSE |
| 2026-12-14 | 实现中细化：按档位自动放行或拒绝的请求也记 `permission_request` + `permission_resolved(reason=auto)`，便于事后查看；一轮以 `is_error` 结束但没有错误文字时，`last_error` 写“这一轮没有正常结束”；SSE 订阅者跟不上时断开，由客户端带 seq 重连；`riftd up` 增加 `--data-dir`（默认 `~/.rift`）；新建任务重复 `client_msg_id` 返回 409 |
| 2026-12-14 | 完成：CSP 只在打包时由 Vite 插件写入 `index.html`（开发服务器需要内联脚本做热更新）；手机端 lint 用 oxlint / oxfmt；Node 版本由 `.nvmrc` 固定为 26；`VERSION` 定为 0.1.0，rift-server 增加 `rift-server version`。改动面板的真实 Edit 数据只有单测覆盖，假 Claude 不改文件，界面待登录后人工看 |
| 2026-12-15 | 反馈 #16（决策 0038）：新增 `task_started` / `task_finished` 事件和单步终止、转到后台两个接口；有后台步骤在跑时不做空闲回收，进程退出时给后台步骤补 `task_finished` |
| 2026-12-15 | 反馈 #19 第 2 批（决策 0043）：新增读后台输出、侧边追问两组接口和 `side_questions` 表；没有新事件类型 |
| 2026-12-15 | 反馈 #25（决策 0054）：新增 `GET /v1/tasks/search` 和 FTS5 表 `event_text`；没有新事件类型 |
| 2026-12-15 | 反馈 #27（决策 0046）：新建任务和输入框可以先出计划；新增 `Task.plan_mode`、`CreateTaskRequest.plan`、`plan_mode` 事件、`POST /v1/tasks/{id}/plan`，`tasks` 表加 `plan_mode` 列；计划中按每次询问处理 |
| 2026-12-16 | 决策 0078：消息没被 Agent 收下时释放 `client_msg_id`；排队的消息 Agent 收下后才出队，没收下留在队列并暂停 |
