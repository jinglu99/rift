# 0144 回退对话和代码

> 日期：2026-12-23 ｜ 状态：生效 ｜ 级别：一般（负责人 2026-12-23 提出需求并确认三种回退都做）｜ 补充 [0096](0096-fork-conversation.md)

## 背景

负责人要一个像 Claude Code `/rewind` 那样的回退：回到之前某条消息，对话、代码或两者一起恢复到那时。Claude Code 2.1.336 在 stream-json 下支持 `rewind_files` 控制请求（需环境变量 `CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING`），文件快照按用户消息的 uuid 存进会话记录；对话可以用分叉已经在用的 `--resume-session-at` 从某一轮结尾接着跑。

## 决定

1. **只能回退到开启一轮的消息**（不能回到插话、一轮中间），三种方式：对话和代码、只对话、只代码。只有任务发起人能回退，只在任务空闲时；只支持在这台设备上运行的 Claude Code。
2. **消息 id 由 riftd 生成**：每条发给 Claude 的用户消息带 riftd 生成的 uuid，存在 `user_message` 事件的 `agent_msg_id` 上。riftd 启动 Claude Code 时总是打开文件快照。
3. **回退代码由 Claude Code 自己做**（`rewind_files`），只恢复它用编辑、写文件工具改过的文件；预览用 `dry_run` 列出文件。进程不在时 riftd 先不带消息启动它。
4. **回退对话不新建任务**：复用分叉的“待续”标记（`fork_session_id`、`fork_at`），下一条消息从上一轮结尾分叉出新会话；回到第一轮时开全新会话。进程活着就关掉。
5. **记录不删**：追加 `rewound` 事件（`rewind.to_seq` 到它之间的事件在客户端隐藏），界面折叠成一行，点开能看；回退掉的轮次不能再回退或分叉。分叉找会话时先看待续标记。
6. 只新增字段、事件和接口，`protocol.Version` 不变；手机端只跟着折叠，不加入口。

## 原因与取舍

- 不新建任务：回退的本意是“这一段不要了”，新建任务会让列表里多出一堆半截的任务；需要保留两条路时用分叉。
- 复用分叉的启动方式：会话链实测接得上（fork 出的会话保留原 uuid 和全部文件快照），不用自己改 Claude 的会话记录文件。
- 不自己备份文件：Claude Code 已经在改文件前备份；riftd 再做一份会和它的结果对不上。代价是 Agent 用终端命令改的文件恢复不了，和 Claude Code 一样。
- 快照真有文件时，备份在新会话里能否找到还没在真实 Claude 上验证（本机未登录），留作人工验收。

## 影响

- `internal/protocol`、`internal/agent`、`internal/agent/claude`、`internal/tasks`、`internal/store`、`internal/api`、`test/fake-agents/fakeclaude`、`shared/`、`desktop/src`、`mobile/src`（只折叠）。方案 [rewind.md](../plans/rewind.md)。
