# 分叉对话、上下文用量、消息时间和运行时长

> 更新：2026-12-16
> 状态：已完成（第 0 步真实 Claude 实测和第 4 节人工验收待负责人登录 claude 后补做）
> 里程碑：不属于 milestones.md 的里程碑，独立迭代；来源：负责人 2026-12-16 提出“上下文监控、新建 branch、消息时间、运行时长、分叉出新会话”，并确认 btw 已由侧边追问面板（决策 0043）覆盖、不再做，分叉时可选“留在当前目录”或“新建 worktree”

## 1. 目标与演示场景

本迭代结束时，在桌面端（网页版共用同一套界面）：

1. **消息时间**：每条用户消息、每一轮回答的结尾都能看到发生的时间。
2. **运行时长**：任务运行中，输入框上方实时显示这一轮已经跑了多久；每一轮结束后在回答结尾显示这一轮用了多久。
3. **上下文用量**：输入框旁显示当前对话占用了多少上下文（如 `62%`）。快满时变色提醒，点开能看到总量、上限和按类别（系统提示、工具、消息……）的分布。
4. **分叉对话**：在任意一轮已完成的回答上点“分叉”，得到一个新任务。新任务带着到这一轮为止的全部对话，Agent 也记得这些内容；之后两个任务各走各的，互不影响。分叉时可以选：
   - **留在当前目录**：新任务和原任务改同一份文件；
   - **新建 worktree**：riftd 在项目里建一个新的 git 分支和 worktree 目录，新任务在里面改代码，和原任务互不干扰。默认带上原目录里还没提交的改动。

演示：一个任务跑了三轮，回答结尾显示“14:35 · 用时 3分02秒”，输入框旁显示“上下文 41%”；在第二轮回答上点“分叉 → 新建 worktree”，侧栏同一项目下出现一个带分支名的新任务，里面是前两轮的对话；给它发“刚才第二步你改了哪个文件？”，Agent 能答出来；它改的文件只出现在新 worktree 里，原任务的目录不受影响。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| FC-1 | 消息时间 | F17 / F22 | 用户消息悬停时在气泡下方显示时间；每一轮回答结尾常显“时间 · 用时”。今天显示 `14:32`，昨天显示 `昨天 14:32`，今年更早的显示 `12月14日 14:32`，更早的带年份；悬停显示精确到秒的完整时间。历史任务（本迭代之前的事件）同样显示 |
| FC-2 | 运行时长 | F17 / F22 | 运行中，输入框上方状态条显示“已运行 1分23秒”，每秒刷新，从这一轮开始计时，包括等审批的时间；一轮正常结束、出错或被中断，这一轮最后一项下面都显示“结束时间 · 用时 …”（中断时上方已有“已中断”提示）。插话（steer）、等审批、子 agent 的事件都不重新计时 |
| FC-3 | 上下文用量：数据 | — | 每轮结束后 riftd 向 Claude Code 读一次上下文用量，存到任务上（已用 token、上限）并随任务快照推送；`GET /v1/tasks/{id}/context` 在 Agent 进程活着时实时读，带分类明细；进程已回收时返回上次存的值并标明“不是实时的”。agy 任务、远端 Agent 任务不提供（接口回 409，界面不显示） |
| FC-4 | 上下文用量：界面 | — | 输入框旁显示一个圆环加百分比；≥80% 用提醒色，≥95% 用危险色，并提示“快满了，Claude 会自动压缩较早的对话”；点开弹层显示已用 / 上限、各类别占用；没有数据时不显示 |
| FC-5 | 分叉对话（留在当前目录） | — | 每一轮已完成回答的结尾有“分叉”按钮；任务标题菜单有“从最新一轮分叉”。分叉后立即出现一个空闲的新任务：标题为“原标题（分叉）”，历史是原任务到这一轮为止的全部事件（含附件），末尾一条分隔“从「原标题」第 N 轮分叉”；Agent、模型、推理强度、权限档位、供应商沿用原任务，计划模式关闭。发第一条消息时 Agent 从分叉点恢复会话，原任务的会话不变 |
| FC-6 | 分叉到新 worktree | — | 分叉对话框可选“新建 worktree”，填分支名（默认 `rift/<6 位随机>`），勾选“带上未提交的改动”（默认勾选）。riftd 在 `~/Rift/worktrees/<项目目录名>-<6 位哈希>/<分支名>` 建 worktree 和新分支（不放在原项目目录下），基于原任务目录当前的 HEAD；勾选时把原目录的未提交改动（含未跟踪、不含被忽略的文件）复制过去，原目录不受任何影响。项目有初始化脚本时，第一条消息前在新 worktree 里运行 |
| FC-7 | 侧栏显示 | F22 | worktree 任务归在原项目下，任务行显示分支名；分叉出来的任务在标题旁有分叉标记，悬停显示“从「原标题」分叉” |

### 不做的事

- **btw / 侧边追问**：已有（决策 0043），本迭代不改。
- **手机端**：M4 暂停中，手机端暂不显示这些内容。协议字段一并加上，手机端恢复开发时直接用。
- **agy、远端 Agent（Agent 不在执行设备上）的分叉和上下文用量**：先只做本机 Claude Code。界面上分叉按钮置灰并说明原因，上下文圆环不显示。
- **任意一条消息处分叉**：只能在“一轮结束”处分叉（一轮 = 用户发一条消息到 Agent 回答完）。从中间分叉需要处理半截的工具调用，暂时不值得做。
- **文件回退**：分叉只分叉对话，不把文件恢复到分叉那一轮时的样子；对话框里写明这一点。
- **worktree 的清理和合并**：不提供删除 worktree、删分支、合并回主分支的按钮；归档任务也不删 worktree（避免丢掉改动）。用户在终端面板里自己处理。
- **新建任务时直接开 worktree**：只在分叉时提供；新建任务时要不要也加，用一段时间后再定。
- **手动压缩上下文的按钮**：用户可以发 `/compact`（斜杠命令已支持）。
- **任务列表上显示运行时长、按天汇总用量**：不做。

## 3. 技术方案

### 3.1 整体流程

**消息时间、运行时长（纯客户端）**：每条事件早就带 `ts`。新文件 `shared/turns.ts`：`turnTimes` 从事件算出每一轮的开始（不在一轮中时遇到的第一条 `user_message`、`init_script_start` 或 `status: running`）、结束（`turn_done`，或 `status` 变成 `error` / `interrupted` / `idle`）和用时，以及正在进行的一轮从何时开始；`turnEnds` 把每一轮的结尾挂到它覆盖的最后一个主线块后面。用户消息块的 key 就是事件序号，界面直接查它的 `ts`。不改 `conversation()` 的输出，已有的滚动、搜索跳转都不受影响。运行中的计时由界面每秒刷新，起点同上。不改协议，不改 riftd。

**上下文用量**：

```mermaid
sequenceDiagram
  participant C as Claude Code
  participant R as riftd
  participant D as 桌面端
  C->>R: result（一轮结束）
  R->>R: 写 turn_done 事件
  R->>C: control_request get_context_usage
  C-->>R: total / max / categories
  R->>R: 存 context_tokens / context_max_tokens，推任务快照
  D->>R: GET /v1/tasks/{id}/context（点开弹层）
  R->>C: get_context_usage（进程活着时）
  R-->>D: 用量 + 分类明细（live=true）
```

- `internal/agent` 新增可选接口 `ContextReader`：`ContextUsage(ctx) (protocol.ContextUsage, error)`。Claude 实现发控制请求 `get_context_usage`（`detail: "summary"`），最多等 10 秒。应答字段以开工第 0 步实测为准（程序字符串里有 `totalTokens`、`maxTokens`、`rawMaxTokens`、`percentage`、`categories[{name,tokens}]`）。
- 每轮结束后由任务管理器在后台读一次。读失败只记一行日志（不带内容），保留旧值，不报给用户。
- 不新增事件类型：用量只是任务上的两个数，随任务快照推送（决策 0095 之后事件流只推快照，正好覆盖）。

**分叉**：

```mermaid
sequenceDiagram
  participant D as 桌面端
  participant R as riftd
  participant G as git
  participant C as Claude Code
  D->>R: GET /v1/tasks/{id}/fork-options
  R-->>D: 能否建 worktree、原因、默认分支名、有没有未提交改动
  D->>R: POST /v1/tasks/{id}/fork {at_seq, worktree?}
  opt 新建 worktree
    R->>G: worktree add -b <分支> ~/Rift/worktrees/<项目>-<哈希>/<分支> HEAD
    R->>G: 复制未提交改动（临时 index 快照，不碰原目录）
  end
  R->>R: 新任务入库（空闲），复制原任务 seq≤at_seq 的事件和附件，追加 forked 事件
  R-->>D: 新任务
  D->>R: 发第一条消息
  R->>C: claude --resume <原会话> --fork-session --resume-session-at <分叉点消息 id> --session-id <新会话>
  C-->>R: 在分叉点之后继续，写入新会话
```

- **分叉点**：Claude Code 的 stream-json 里每条 `assistant` 消息带 `uuid`。Claude 适配器记下这一轮最后一条主线（`parent_tool_use_id` 为空）`assistant` 消息的 `uuid`，放进这一轮 `turn_done` 事件的新字段 `agent_msg_id`。分叉时客户端传这一轮 `turn_done` 的 `seq`，riftd 从这条事件取 `agent_msg_id`。本迭代之前的旧轮次没有这个字段，按钮置灰，提示“这一轮早于分叉功能，不能从这里分叉”。
- **恢复参数**：`--resume <原会话> --fork-session --resume-session-at <uuid>`。`--resume-session-at` 是 Claude Code 2.1.336 程序里有、但 `--help` 没列出的参数（取自程序字符串：“resume-session-at <message id>”，需要配合 `--resume`）。新会话 ID 优先用 `--session-id` 预先指定；第 0 步验证发现不能和 `--fork-session` 一起用的话，改为从 Claude 的 `system/init` 消息读出新会话 ID（现有的 `SessionIDProvider` 机制）。
- **新任务先不启动 Agent**：分叉只建任务、复制历史，状态为空闲。等用户发第一条消息时才带上分叉参数启动；启动成功后清掉“待分叉”标记，之后就是普通的 `--resume`。这样分叉本身不花额度；用户分叉了不用，也不会多出一个 Claude 会话。
- **历史复制**：在一个 SQLite 事务里把原任务 `seq ≤ at_seq` 的事件按原序号复制到新任务（改 `task_id`），附件行和文件一起复制（同一文件系统优先硬链接，失败再拷贝）。然后追加一条 `forked` 事件（`text` 为原标题，`forked_from_task_id`、`forked_from_seq` 放在任务上）。新任务的 `last_seq` 从这里接着往下。
- **会话文件和工作目录**：Claude Code 按工作目录分开保存会话记录（`~/.claude/projects/<目录编码>/<会话>.jsonl`）。留在当前目录时没有问题；新建 worktree 时目录变了，`--resume` 能否找到原会话要在第 0 步实测。找不到的兜底：启动前 riftd 把原会话记录文件复制一份到新目录对应的 Claude 项目文件夹（同一系统用户自己的文件，只复制、不改内容、不读凭证）。

**worktree**：

- 条件：执行设备上有 `git`；原任务目录是 git 仓库的根目录（`git rev-parse --show-toplevel` 等于任务目录，或等于原任务的 `worktree_of`）；分叉的人是设备主人；不是对话任务。不满足时 `fork-options` 返回 `worktree_ok: false` 和原因，选项置灰并显示原因。
- 位置：`~/Rift/worktrees/<项目目录名>-<项目路径 SHA-256 前 6 位>/<分支名里的 / 换成 ->`，和对话文件夹的默认位置 `~/Rift/chats/`（决策 0087）并列；哈希避免两个同名项目撞目录。**不放在原项目目录下**（负责人 2026-12-16），原项目目录和仓库配置都不动。不做设置项，以后要换位置再加。原任务本身就在 worktree 里时，新 worktree 仍按原项目（`worktree_of`）放，基于原任务目录的 HEAD。
- 访问范围：worktree 不在白名单里，按对话文件夹的办法处理（决策 0070、0087）。riftd 不把它加进白名单、也不在项目列表里出现；任务的 `worktree_of` 非空时，这个任务（以及它的终端面板、文件面板）可以访问自己的 worktree 目录。`worktree_of` 本身必须仍在白名单里：项目被移出白名单后，它的 worktree 任务不能再发消息。被分享用户的路径判断额外排除 `~/Rift/worktrees/`，和排除对话文件夹一样。
- 分支名：只允许字母、数字、`-`、`_`、`.`、`/`，最长 64，再用 `git check-ref-format --branch` 校验；已存在则报“分支 X 已存在”。
- 带上未提交的改动：用临时 index 文件（`GIT_INDEX_FILE`）在原目录执行 `git add -A` 和 `write-tree`，得到包含当前全部改动的树；新 worktree 建好后 `git read-tree -m -u` 把这棵树检出到工作区，再 `git reset` 让改动保持“未提交”。原目录的 index 和文件都不动。
- 所有 git 命令用 `exec.CommandContext` 逐个传参，不经过 shell，30 秒超时；失败时删掉建了一半的 worktree 和分支，把 git 的错误输出（去掉路径以外的环境信息）返回给用户。

### 3.2 协议和接口变更

`internal/protocol` 新增和修改（同步 `shared/types.ts`）。全部是新增的可选字段和新接口，旧客户端忽略即可，**不升 `protocol.Version`**：

```jsonc
// Task 新增
{
  "forked_from_task_id": "t_ab12…",   // 分叉来源，空表示不是分叉出来的
  "forked_from_seq": 42,
  "worktree_of": "/Users/me/rift",     // 在 worktree 里时，它所属的项目目录（侧栏按它归组）
  "branch": "rift/fix-login",
  "context_tokens": 81234,             // 上次读到的上下文用量，0 表示还没有
  "context_max_tokens": 200000
}
// Event：turn_done 新增 agent_msg_id；新事件类型 "forked"（text = 原任务标题）
{ "type": "turn_done", "agent_msg_id": "5f0c…" }
```

```go
type ContextUsage struct {
    Tokens     int64                  `json:"tokens"`
    MaxTokens  int64                  `json:"max_tokens"`
    Percent    float64                `json:"percent"`
    Categories []ContextUsageCategory `json:"categories,omitempty"` // {name, tokens}
    Live       bool                   `json:"live"`                 // false：进程不在，返回的是上次存的值
}
type ForkOptions struct {
    WorktreeOK     bool   `json:"worktree_ok"`
    WorktreeReason string `json:"worktree_reason,omitempty"`
    DefaultBranch  string `json:"default_branch"`
    Dirty          bool   `json:"dirty"` // 原目录有未提交的改动
}
type ForkTaskRequest struct {
    AtSeq       int64         `json:"at_seq"` // 某一轮 turn_done 的 seq
    Worktree    *ForkWorktree `json:"worktree,omitempty"`
    ClientMsgID string        `json:"client_msg_id"`
}
type ForkWorktree struct {
    Branch       string `json:"branch"`
    CarryChanges bool   `json:"carry_changes"`
}
```

riftd 新接口（都经 `auth.Remote`，经设备转发、网页网关同样可用）：

| 接口 | 说明 | 错误 |
|---|---|---|
| `GET /v1/tasks/{id}/context` | 返回 `ContextUsage` | 404 任务不存在或无权看；409 Agent 不支持（agy、远端 Agent） |
| `GET /v1/tasks/{id}/fork-options` | 返回 `ForkOptions` | 404；409 不能分叉（原因同下） |
| `POST /v1/tasks/{id}/fork` | 建新任务，返回 `Task` | 404；400 `at_seq` 不是带 `agent_msg_id` 的 `turn_done`、分支名不合法、分支已存在；403 分享用户要建 worktree；409 Agent 不支持分叉、`client_msg_id` 重复；500 git 失败（带原因） |

权限：能读原任务、并且能在原任务目录新建任务的人才能分叉（和 `CreateAs` 同一条规则：设备主人，或被分享了这个目录的用户）；新建 worktree 只限设备主人。

### 3.3 数据存储

SQLite 迁移（只增不改）：

```sql
ALTER TABLE tasks ADD COLUMN forked_from_task_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN forked_from_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN worktree_of TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN branch TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN context_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN context_max_tokens INTEGER NOT NULL DEFAULT 0;
-- 待分叉：第一次启动 Agent 时用，成功后清空；不进协议
ALTER TABLE tasks ADD COLUMN fork_session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN fork_at TEXT NOT NULL DEFAULT '';
```

事件存的是整条 JSON，`agent_msg_id` 不用改表。复制历史会让同一段事件存两份，按负责人“记录一直保留”的原则接受这点空间开销。上下文分类明细不落盘，只在接口里实时返回。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | 上面的字段和类型；`sync_test.go` 覆盖 TS 镜像 |
| `internal/agent` | `SessionSpec` 加 `ForkFrom`（原会话 ID）、`ForkAt`（消息 uuid）；新可选接口 `ContextReader` |
| `internal/agent/claude` | `Args` 在 `ForkFrom` 非空时生成 `--resume <ForkFrom> --fork-session --resume-session-at <ForkAt>`（加 `--session-id`，视第 0 步结论）；解析 `assistant.uuid`，在 `turn_done` 上带 `agent_msg_id`；实现 `ContextUsage` |
| `internal/tasks` | 新文件 `fork.go`：`ForkOptions`、`Fork`（校验、建 worktree、复制历史、建任务）；`start` 读待分叉标记；`turn_done` 后读上下文用量；新文件 `worktree.go`：git 操作（只在这里执行 git） |
| `internal/store` | 迁移；`CopyEvents(src, dst, upto)`、附件复制；任务新字段读写 |
| `internal/api` | 三个接口和错误映射 |
| `test/fake-agents/fakeclaude` | `assistant` 消息带 `uuid`；支持 `--fork-session` / `--resume-session-at`（按 uuid 截断回放的历史）；应答 `get_context_usage` |
| `shared/state.ts`、`shared/format.ts` | 用户消息和每轮结尾的时间、用时；时间格式化；侧栏按 `worktree_of` 归组 |
| `desktop/src` | 回答结尾的“时间 · 用时 · 分叉”；运行中计时；上下文圆环和弹层；分叉对话框；任务行的分支名和分叉标记；`preload.ts` / `rift.ts` / `web/webrift.ts` 加三个调用 |

不新建包。

### 3.5 安全

- **凭证**：分叉和上下文用量都只用 Claude Code 自己的控制请求和命令行参数，不设 `ANTHROPIC_BASE_URL`，不碰 OAuth token。兜底方案复制会话记录文件时只读写 `~/.claude/projects/` 下的会话记录，不读其他文件。
- **日志和存储**：上下文用量只存数字；git 的错误输出返回给用户前不附带环境变量；日志里不写对话内容。
- **远程接口**：三个新接口都经 `auth.Remote`，默认拒绝；规则同新建任务。
- **白名单和分享**：只能给白名单里的项目建 worktree；worktree 路径由 riftd 拼在 `~/Rift/worktrees/` 下，不接受客户端给的路径；任务只能访问自己的 worktree（见 3.1“访问范围”），别的任务和被分享用户都访问不到；分支名白名单字符加 `git check-ref-format` 双重校验，防止参数注入（以 `-` 开头的分支名直接拒绝）；分享用户不能建 worktree（git 命令本质上是在设备上执行命令，而分享用户不能运行命令）。
- **对原仓库的改动**：只新增 worktree 登记和分支；不改原目录的文件、index 和仓库配置。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 分叉时原任务正在运行 | 允许：只能选已经结束的轮次，读的是会话记录里已经写好的部分 |
| `at_seq` 那一轮被中断或出错 | 只要这一轮的 `turn_done` 带 `agent_msg_id` 就能分叉；被中断的轮次没有 `turn_done`，没有分叉按钮 |
| 第一次发消息时 Claude 拒绝恢复（会话记录被删、uuid 找不到） | 任务进入出错状态，显示 Claude 的原话；保留“待分叉”标记，用户可以重试；对话历史仍在 |
| 新建 worktree 失败到一半 | 删除建了一半的 worktree 和分支，不建任务，返回原因 |
| 同一个 `client_msg_id` 重复提交 | 409，不会建两个任务、两个 worktree |
| 原任务之后被归档 | 不影响分叉出来的任务；分叉标记里的标题照常显示 |
| 进程已被空闲回收时打开上下文弹层 | 返回上次存的值，弹层写“上次一轮结束时的用量” |
| Claude 自动压缩了上下文 | 下一轮结束后读到的用量自然变小，不需要特殊处理 |
| 跨天的对话 | 时间按 FC-1 的规则显示日期 |
| 本地时钟和 riftd 不一致 | 时间都用事件里 riftd 写的 `ts`；运行中的计时用本地时间减去开始时间，误差可接受 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| FC-1 | `format`：今天、昨天、今年、往年、非法时间；`state`：用户消息和每轮结尾带上 `ts` | — | e2e：回答结尾出现时间 |
| FC-2 | `state`：正常结束、出错、中断、插话不重新计时、多轮各算各的；旧事件同样能算 | — | e2e：运行中出现“已运行”，结束后出现“用时” |
| FC-3 | claude：解析 `get_context_usage` 应答、超时、拒绝；tasks：`turn_done` 后存值并推快照、读失败保留旧值、agy 返回不支持；api：409 / 404 / 越权 | 真实 riftd + fakeclaude：一轮后任务带上用量，`/context` 返回 `live: true`，进程回收后 `live: false` | e2e：圆环显示，点开看到分类 |
| FC-4 | 组件阈值：79 / 80 / 95% 的样式；没有数据时不渲染 | — | e2e 同上 |
| FC-5 | claude `Args`：分叉参数正确，普通 resume 不带；parse：`turn_done` 带最后一条主线 `assistant` 的 uuid，子 agent 的不算；store：复制事件和附件、事务失败不留半截；tasks：没有 `agent_msg_id` 拒绝、agy / 远端 Agent 拒绝、分享用户可分叉同目录、重复 `client_msg_id`、第一次启动失败保留待分叉标记 | fakeclaude：分叉后第一条消息能拿到分叉点之前的历史、拿不到之后的；原任务继续发消息不受影响 | e2e：点“分叉”，新任务出现、历史正确、能发消息 |
| FC-6 | worktree：在临时 git 仓库里建 worktree 和分支、带 / 不带未提交改动（含未跟踪文件，被忽略的不带）、原目录 index 和文件不变、分支名非法 / 已存在 / 以 `-` 开头、不是仓库根目录、不是 git 仓库、建一半失败时回滚、两个同名项目不撞目录；tasks：worktree 任务能访问自己的目录、不能访问别的 worktree，项目移出白名单后不能再发消息，被分享用户访问不到 `~/Rift/worktrees/`；分享用户 403 | 真实 riftd：分叉到 worktree 后任务目录在 worktree 根目录下，初始化脚本在新目录运行 | e2e：分叉对话框选“新建 worktree”，侧栏原项目下出现带分支名的任务 |
| FC-7 | `groupTasks`：worktree 任务归到 `worktree_of` 的项目下 | — | e2e 同上 |

测试不依赖本机安装的 `claude`；需要 git 的单测在没有 `git` 时跳过（CI 的 Linux 和 macOS 都有 git）。

**人工验收（真实 Claude Code，负责人做一次）**：留在当前目录分叉、新建 worktree 分叉各一次，问一个只有分叉点之前才知道的问题和一个之后才知道的问题；看上下文用量和 `/context` 命令显示的是否一致。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | worktree 放在哪 | 重要 | 负责人 2026-12-16：不放在原项目下。自定：放 `~/Rift/worktrees/<项目>-<哈希>/`，和对话文件夹并列，访问范围按对话文件夹的办法（见 3.1） | 0097 |
| 2 | 新建 worktree 默认带上原目录未提交的改动 | 重要（产品行为） | 负责人 2026-12-16 确认。理由：Agent 的工作多数还没提交，不带的话新分支里看不到刚才对话里改的东西，和“Agent 记得这些对话”对不上 | 0097 |
| 3 | 分叉复制历史事件和附件（同一段存两份），而不是让新任务引用原任务的历史 | 重要（数据存储方式） | 负责人 2026-12-16 确认。理由：原任务可能被归档或以后被删，引用方式还要求客户端加载两个任务的历史，和决策 0095 的按需加载冲突 | 0096 |
| 4 | 依赖未公开参数 `--resume-session-at` | 一般 | 自定：用。开工第 0 步用真实 Claude 验证；以后 Claude 去掉它时，退化为只能从最新一轮分叉（只用 `--fork-session`），界面上把旧轮次的分叉按钮置灰 | 0096 |
| 5 | 新 worktree 目录里 `--resume` 能否找到原会话；`--session-id` 能否和 `--fork-session` 一起用 | 一般 | 自定：第 0 步实测；找不到就复制会话记录文件，不能一起用就从 `system/init` 读新 ID（见 3.1） | 0096 |
| 6 | 只能在一轮结束处分叉 | 一般 | 自定：是。从中间分叉要处理半截的工具调用 | 0096 |
| 7 | 运行时长包括等审批的时间 | 一般 | 自定：包括。用户关心的是从发出到答完一共多久 | 0098 |
| 8 | 分享用户能否分叉 | 一般 | 自定：能分叉到同一目录；不能建 worktree（等于在设备上运行 git 命令） | 0096、0097 |
| 9 | 上下文用量用 `get_context_usage` 控制请求，而不是自己用每条消息的 `usage` 推算 | 一般 | 自定：用控制请求。它算上了系统提示、工具定义和自动压缩的预留，和 Claude 自己显示的一致 | 0098 |

## 6. 开发步骤

每一步单独提交、`make check` 通过。

0. **实测真实 Claude Code**（负责人 2026-12-16：本机 claude 没登录，先跳过，按假 Agent 开发，登录后补做）（不提交代码，结论写回本方案第 7 节）：`get_context_usage` 的应答格式；`--resume X --fork-session --resume-session-at <uuid>` 在同一目录、在另一个目录（新 worktree）里能否恢复到分叉点；`--session-id` 能否和 `--fork-session` 一起用；stream-json 里 `assistant.uuid` 和会话记录里的 uuid 是否一致。按结果改 3.1 和第 5 节。
1. **消息时间、运行时长**（FC-1、FC-2）：只改 `shared/` 和 `desktop/`，先写 `state`、`format` 的单测。
2. **协议和存储**：`internal/protocol` 字段和类型、`shared/types.ts`、SQLite 迁移、`store` 的事件和附件复制。
3. **上下文用量**（FC-3、FC-4）：fakeclaude 应答 `get_context_usage` → claude 适配器 → tasks 每轮读取 → `/context` 接口 → 桌面端圆环和弹层。
4. **分叉（同目录）**（FC-5）：fakeclaude 的 uuid 和分叉参数 → claude `Args` 和 `agent_msg_id` → tasks `Fork` 和待分叉启动 → 接口 → 桌面端按钮、对话框、分叉标记。
5. **新建 worktree**（FC-6、FC-7）：`worktree.go` 和单测 → `fork-options` 和 `Fork` 接 worktree → 初始化脚本 → 侧栏归组和分支名。
6. **收尾**：e2e 补上第 4 节的场景，`make e2e-ci` 通过；写决策记录（第 5 节各项）；`requirements.md` 第 7 节加一条“分叉对话（2026-12-16）”；本方案状态改为已完成；负责人按第 4 节做人工验收。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-16 | 初稿 |
| 2026-12-16 | 负责人确认第 5 节：worktree 不放在原项目下，改为 `~/Rift/worktrees/`，不再写 `info/exclude`；第 2、3 项确认 |
| 2026-12-16 | 负责人：本机 claude 没登录，第 0 步先跳过，按假 Agent 开发；第 1 步实现方式改为独立的 `shared/turns.ts`，不改 `conversation()` |
| 2026-12-16 | 开发完成：“从最新一轮分叉”放在标题栏图标按钮（标题栏没有菜单）；对话任务暂不支持分叉；新 worktree 里 `--resume` 找不到原会话时的兜底（复制会话记录）等第 0 步实测后再做；决策 0096–0098 |
