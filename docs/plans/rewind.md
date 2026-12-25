# 回退对话和代码

> 更新：2026-12-25（加上“编辑后重试”，决策 0186）
> 状态：已完成（3.1 第 5 条和真实 Claude Code 的人工验收待负责人登录 claude 后补做）
> 里程碑：不属于 milestones.md 的里程碑，独立迭代；来源：负责人 2026-12-23 提出“做一个像 Claude Code `/rewind` 那样的对话回退功能”，并确认对话、代码、两者一起三种都做

## 1. 目标与演示场景

在桌面端（网页版共用同一套界面），任务里任意一条开启一轮的消息都可以“回退到这里”：

- **对话和代码一起回退**：对话回到这条消息发出之前，Claude 改过的文件恢复到那时的样子。
- **只回退对话**：文件不动。
- **只回退代码**：对话不动，只把 Claude 改过的文件恢复到这条消息发出之前。

回退对话后，这条消息的原文（连同附件）放回输入框，可以改了再发；Agent 从上一轮结尾接着跑，不记得回退掉的内容。回退掉的几轮不从记录里删除，界面上折叠成一行“已回退 3 轮”，点开还能看。

演示：任务跑了三轮，第二轮让 Claude 改了 `a.txt`、第三轮改了 `b.txt`。鼠标移到第二条消息上点“回退到这里”，对话框列出“会恢复 2 个文件：a.txt、b.txt（+3 −5）”，选“对话和代码”确认；两个文件恢复成第一轮结束时的样子，对话里第二、三轮折叠成“已回退 2 轮”，第二条消息的原文回到输入框；改一下发出，问 Claude“刚才第三轮你改了哪个文件”，它不知道有第三轮。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| RW-1 | 记下每条消息在 Claude 里的 id | riftd 给发给 Claude Code 的每条用户消息生成一个 uuid，随 stream-json 的 `user` 消息发出，并存在这条 `user_message` 事件的 `agent_msg_id` 上；Claude Code 按它保存文件快照。之前的旧消息没有这个字段 |
| RW-2 | 打开文件快照 | riftd 启动 Claude Code 时设 `CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING=1`（订阅和供应商任务都设，不是凭证），Claude 用编辑、写文件工具改文件前会自己备份 |
| RW-3 | 回退前预览 | `GET /v1/tasks/{id}/rewind-options?at_seq=N` 返回能不能回退对话、能不能回退代码（不能时带原因），以及回退代码会恢复哪些文件、增删多少行（Claude Code `rewind_files` 的 `dry_run`）。Agent 进程不在时 riftd 先把它启动起来（不发消息，不花额度） |
| RW-4 | 回退代码 | 对目标消息的 uuid 调 `rewind_files`；Claude 报错时把原因返回给用户，什么都不改。只能恢复 Claude 用编辑、写文件工具改过的文件，在终端里跑命令改出的东西恢复不了，对话框里写明 |
| RW-5 | 回退对话 | 任务不变、不新建任务。riftd 把任务标成“待续”：下一条消息启动 Claude 时用 `--resume <当前会话> --fork-session --resume-session-at <上一轮结尾的消息 id> --session-id <新会话>`，和分叉第一次启动相同；目标是第一轮时直接开一个全新会话。进程活着时先关掉。追加一条 `rewound` 事件 |
| RW-6 | 历史里折叠 | 客户端按 `rewound` 事件隐藏 `[rewind.to_seq, 这条事件的 seq)` 之间的事件，换成一行“已回退 N 轮 · 显示”，点开就地展开，展开的部分不能再回退或分叉。只回退代码时不隐藏，只加一行“已把文件恢复到「…」发出之前（2 个文件）” |
| RW-7 | 入口和对话框 | 开启一轮的消息的气泡下方一直显示“时间 · 编辑 · 回退”（插话、回退掉的、早于本功能的消息没有或置灰并说明原因）；对话框三个选项，默认选“对话和代码”（没有要恢复的文件时默认“只回退对话”，另两项置灰），列出要恢复的文件；确认后回退对话时原文和附件放回输入框 |
| RW-8 | 编辑后重试 | 桌面端点气泡下方的“编辑”，气泡原地变成输入框（附件和粘贴的长文本原样带上，不能改）；有 Claude 改过的文件时列出来，“同时恢复文件”默认勾选。发送 = 先回退对话（和勾选的文件）到这条消息之前，再把改好的内容发出去，不动输入框里的草稿；Esc 或“取消”不做任何事。手机端在长按菜单里加“编辑后重试”，打开同样内容的弹窗 |

### 不做的事

- **手机端界面**：M4 暂停中，不加回退按钮；但手机端也按 `rewound` 事件折叠回退掉的内容（共用 `shared/` 的归约），协议字段一并加上。
- **agy、远端 Agent（Agent 不在执行设备上）**：按钮置灰，接口返回 409，和分叉一样。
- **从一轮中间回退、回退到插话的消息**：只能回退到开启一轮的消息（一轮 = 用户发一条消息到 Agent 回答完）。
- **“总结到这里”**（Claude Code 回退菜单里的 summarize）：不做。
- **恢复终端命令改动的文件、恢复 git 提交**：Claude Code 自己也不做，不做。
- **搜索结果里回退掉的消息**：照常能搜到，点了跳到折叠行，不单独处理。
- **斜杠命令 `/rewind`**：Claude Code 的 `/rewind` 在 stream-json 下不可用，不做替代。

## 3. 技术方案

### 3.1 第 0 步实测（Claude Code 2.1.336，2026-12-23，本机未登录，模型没真正改文件）

1. 用户消息里带 `"uuid": "<我们生成的>"`，会话记录里这条 `user` 的 `uuid` 就是它，并且有 `file-history-snapshot`（`messageId` 等于它）。
2. 进程退出后 `--resume` 同一会话，对旧消息的 uuid 调 `rewind_files`（`dry_run`）得到 `canRewind: true`：快照跟着会话记录保存，不依赖进程一直活着。
3. `--resume S --fork-session --resume-session-at <A1> --session-id S2` 之后，S2 里消息的 uuid 和 S 里相同，全部 `file-history-snapshot` 也复制过来，对 U1 调 `rewind_files` 仍然可以：连续回退多次能接得上。
4. 没设 `CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING` 时回 `File rewinding is not enabled.`；找不到这条消息时回 `No file checkpoint found for this message.`。
5. **没验证**：快照里真有文件改动时，备份文件在 fork 出的新会话里能不能找到（`~/.claude/file-history/<会话>/`）。留到负责人登录 claude 后人工验收（第 4 节）。

控制请求（取自程序）：`{"subtype":"rewind_files","user_message_id":"<uuid>","dry_run":true}`，应答 `{"canRewind":bool,"error"?:string,"filesChanged"?:[string],"insertions"?:int,"deletions"?:int}`；不是 `dry_run` 且不能回退时回错误应答。

### 3.2 整体流程

```mermaid
sequenceDiagram
  participant D as 桌面端
  participant R as riftd
  participant C as Claude Code
  D->>R: GET /v1/tasks/{id}/rewind-options?at_seq=N
  opt 进程不在
    R->>C: claude --resume <会话>（不发消息）
  end
  R->>C: rewind_files {user_message_id, dry_run:true}
  C-->>R: filesChanged / insertions / deletions
  R-->>D: RewindOptions
  D->>R: POST /v1/tasks/{id}/rewind {at_seq, conversation, code}
  opt code
    R->>C: rewind_files {user_message_id}
  end
  opt conversation
    R->>R: 标成待续（会话、上一轮结尾的消息 id），换新会话 id，关掉进程
  end
  R->>R: 追加 rewound 事件
  R-->>D: Task
  D->>D: 原文和附件放回输入框
  D->>R: 发消息
  R->>C: claude --resume <会话> --fork-session --resume-session-at <A> --session-id <新>
```

**目标消息的判定**（riftd 和客户端同一规则）：先按 `rewound` 事件去掉回退掉的事件；目标必须是主线（无 `parent_tool_use_id`）的 `user_message`，并且它和前一条主线 `turn_done` 之间没有别的 `user_message`（否则它是一轮中间的插话，或者前一轮没有正常结束）。

- **能不能回退对话**：目标前面没有 `turn_done`（它是第一轮）→ 可以，开全新会话；前一条 `turn_done` 带 `agent_msg_id` → 可以；否则不行，原因“前一轮早于回退功能，不能回退对话”。
- **能不能回退代码**：目标带 `agent_msg_id` → 交给 Claude `dry_run` 判断；否则不行，原因“这条消息早于回退功能，不能回退代码”。

**会话选哪个**：任务有“待续”标记（刚分叉或刚回退过，还没发消息）时用标记里的会话，否则用任务自己的会话。实测第 3 条保证这两个会话里都有所有没回退掉的轮次。分叉（`Fork`）找分叉点所在会话时同样先看“待续”标记，否则回退过还没发消息的任务分叉会找不到会话。

**回退对话的进程处理**：进程活着时先从任务上摘下来（`t.sess = nil`），解锁后再关；下一条消息因此一定会按“待续”标记重新启动。`pump` 对已经不是当前进程的会话不再处理事件，但仍然归还它借的东西（`release`）。

**只在空闲时**：任务状态不是运行中或等你处理、初始化脚本不在跑或等着、没有后台命令在跑、没有侧边追问在答。否则 409“任务正在运行，等这一轮结束再回退”等。

### 3.3 协议和接口

`internal/protocol` 新增（同步 `shared/types.ts`），都是可选字段和新接口，**不升 `protocol.Version`**：

```go
// user_message 上的 AgentMsgID：这条消息在 Agent 里的 id（Claude Code 按它存文件快照）
const EventRewound EventType = "rewound"

type RewindInfo struct {
    ToSeq        int64    `json:"to_seq"`                 // 回退到的那条 user_message
    Conversation bool     `json:"conversation,omitempty"` // 回退了对话：[to_seq, 这条事件) 之间的事件隐藏
    Code         bool     `json:"code,omitempty"`
    Turns        int      `json:"turns,omitempty"`        // 回退掉几轮
    Files        []string `json:"files,omitempty"`        // 恢复了哪些文件（工作目录里的写相对路径）
}
// Event 新增 Rewind *RewindInfo `json:"rewind,omitempty"`；Text 是目标消息的原文

type RewindOptions struct {
    ConversationOK     bool     `json:"conversation_ok"`
    ConversationReason string   `json:"conversation_reason,omitempty"`
    CodeOK             bool     `json:"code_ok"`
    CodeReason         string   `json:"code_reason,omitempty"`
    Files              []string `json:"files,omitempty"`
    Insertions         int      `json:"insertions,omitempty"`
    Deletions          int      `json:"deletions,omitempty"`
}
type RewindRequest struct {
    AtSeq        int64 `json:"at_seq"`
    Conversation bool  `json:"conversation"`
    Code         bool  `json:"code"`
}
```

riftd 新接口（经 `auth.Remote`，设备转发、网页网关同样可用，同分叉）：

| 接口 | 说明 | 错误 |
|---|---|---|
| `GET /v1/tasks/{id}/rewind-options?at_seq=N` | 返回 `RewindOptions` | 400 `at_seq` 不是能回退到的消息；404 任务不存在或不是发起人；409 Agent 不支持、任务在忙 |
| `POST /v1/tasks/{id}/rewind` | 回退，返回 `Task` | 400 同上、两项都没选、选了的那项不能做；404；409 同上；502 Claude 拒绝 `rewind_files`（带原因） |

权限：只有任务发起人能回退（同侧边追问、计划模式）。被分享的用户回退代码时，要恢复的每个文件都必须在分享给他的目录或任务自己的 worktree 里，否则不能回退代码，原因列出第一个不在范围里的文件。

`agent` 包：`UserInput` 加 `ID`；新可选接口 `FileRewinder`：`RewindFiles(ctx, userMsgID string, dryRun bool) (agent.FileRewind, error)`。

### 3.4 数据存储

不加表和列。“待续”复用分叉的 `fork_session_id`、`fork_at`（新函数 `SetPendingFork`）；回退到第一轮时清空它们并换新的 `agent_session_id`。`rewound` 事件照常存进 `events`。回退掉的事件不删（记录一直保留）。

### 3.5 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | 上面的类型；`sync_test.go` 覆盖 TS 镜像 |
| `internal/agent` | `UserInput.ID`、`FileRewinder` |
| `internal/agent/claude` | `Send` 带 `uuid`；`Start` 设环境变量；实现 `RewindFiles` |
| `internal/tasks` | 新文件 `rewind.go`：`RewindOptions`、`Rewind`、目标判定、可见事件；`send` 生成 uuid；`pump` 不处理已摘下的进程；`sessionAt` 先看待续标记；`Fork` 拒绝回退掉的轮次 |
| `internal/store` | `SetPendingFork` |
| `internal/api` | 两个接口和错误映射 |
| `test/fake-agents/fakeclaude` | `[[edit <path> <text>]]` 直接写文件；按用户消息的 `uuid` 存文件快照（随会话保存，`--fork-session` 复制）；应答 `rewind_files`（含 `dry_run`、未开启、找不到） |
| `shared/rewind.ts`（新）、`shared/state.ts`、`shared/turns.ts` | 去掉回退掉的事件（可指定展开哪些）、`rewound` 块、能回退的消息 |
| `desktop/src` | 消息上的“回退”按钮、`RewindDialog.tsx`、折叠行、原文放回输入框；`preload.ts` / `rift.ts` / `routes.ts` / `main.ts` / `web/webrift.ts` 加两个调用 |
| `mobile/src` | 只是 `conversation()` / `turnTimes()` 自动按 `rewound` 折叠，不加界面 |

### 3.6 安全

- **凭证**：只加一个开关环境变量和一个控制请求，不设 `ANTHROPIC_BASE_URL`，不碰 OAuth token；`BuildEnv` 的硬校验不变。
- **日志和存储**：`rewound` 事件只存消息原文（本来就在事件里）和文件路径；日志不写对话内容。
- **远程接口**：两个新接口都经 `auth.Remote`，默认拒绝，只给任务发起人。
- **白名单和分享**：恢复文件由 Claude Code 自己执行，只会恢复它在这个任务里改过的文件；被分享用户额外按 3.3 逐个检查路径。

### 3.7 失败和边界情况

- **预览时启动进程失败**：`code_ok=false`，原因是启动失败的原因；回退对话不受影响。
- **回退代码失败**：返回 502 和 Claude 的原因，对话也不回退（先做代码，失败就停）。
- **回退代码成功、回退对话失败（存库失败）**：返回 500，文件已经恢复，事件里记下只恢复了代码，提示用户重试只回退对话。
- **编辑后重试时回退失败**：什么都不发，编辑框留着并显示原因。
- **编辑后重试时回退成功、发送失败**：改好的内容和附件放回输入框并显示原因，不会丢。
- **连续回退**：第二次回退的目标只能是没被第一次回退掉的消息；实测第 3 条保证会话接得上。
- **回退后分叉**：分叉点在回退掉的轮次里时 400“这一轮已经回退掉了，不能从这里分叉”；其余照常，分叉找会话时先看待续标记。
- **回退后马上再回退代码**（还没发消息）：用待续标记里的会话启动，实测第 3 条保证快照都在。
- **排队的消息**：留着不动；暂停的照旧暂停。
- **riftd 重启**：待续标记在库里，重启后下一条消息照样按它启动。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| RW-1/2 | `Send` 写出 `uuid`；`Start` 的环境里有开关、OAuth 路径仍然没有 `ANTHROPIC_BASE_URL` | 消息事件带 `agent_msg_id` | — |
| RW-3/4 | 假 claude：预览列出文件和行数、未开启、找不到、拒绝；进程不在时自动启动 | 写两轮文件后预览、回退代码、文件内容恢复；被分享用户恢复范围外的文件被拒 | 桌面端 e2e：对话框列出文件、回退后文件内容恢复 |
| RW-5 | 目标判定（插话、前一轮没结束、早于本功能、第一轮、回退掉的）；忙时 409；非发起人 404；agy 409 | 回退后发 `[[history]]`，只剩回退点之前的消息；回退到第一轮开全新会话；连续回退两次；回退后分叉 | e2e：回退后原文回到输入框，再发一条，Agent 不记得回退掉的内容 |
| RW-6 | `shared/rewind.ts`：隐藏范围、嵌套回退、展开、只回退代码不隐藏；`turnTimes` 不数回退掉的轮次 | — | e2e：折叠行显示“已回退 N 轮”，点开能看 |
| RW-7 | — | — | e2e：插话的消息没有回退按钮；人工验收：真实 Claude Code 登录后改两个文件，回退代码和对话，文件恢复（含 3.1 第 5 条） |
| RW-8 | `retryFrom`：回退失败不发送、发送失败报出来；手机端 jest：正常、不恢复文件、回退被拒、发送失败放回输入框、运行中置灰 | — | 桌面端 e2e：按钮在气泡下方且不用移上鼠标；Esc 取消；改完发送后文件恢复、Agent 不记得后面的内容、草稿还在 |
