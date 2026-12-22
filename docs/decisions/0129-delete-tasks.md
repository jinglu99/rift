# 0129 任务和对话可以删除：记录真的抹掉，项目里的文件不碰，离线的客户端也跟得上

> 日期：2026-12-22 ｜ 状态：生效 ｜ 级别：重要（负责人 2026-12-22 批准设计 `document/session-management`）｜ 来源：[会话管理方案](../plans/session-management.md)；修改需求第 7 节“记录保留”，补充 [0055](0055-task-archive.md)、[0070](0070-chat-tasks.md)、[0087](0087-chat-root.md)、[0122](0122-worktree-on-new-task.md)

## 背景

任务和对话只能归档，记录一直留着。负责人 2026-12-22 的设备上没归档的有 68 个，测试 Mac 上已归档的有 96 个，不要的没有办法清掉。

## 决定

1. **接口**：`DELETE /v1/tasks/{id}?delete_worktree=1&keep_dirty=1&stop_background=1`，返回 `DeleteTaskResponse`（`chat_folder`、`worktree` 各是 `deleted`、`kept` 或 `failed`，后两种带原因；没有对应目录、或没要求删 worktree 时省略）。只增不改，`protocol.Version` 不变；旧 riftd 返回 405，客户端提示“这台设备的 Rift 版本太旧，更新后才能用”。
2. **谁能删**：同单个归档，设备主人和创建者；`delete_worktree` 只认设备主人。
3. **什么时候不能删**：运行中、等你处理的返回 409 和原因，不替用户停掉。这一轮已经结束、后台还有命令或子 agent 在跑时，没带 `stop_background=1` 也返回 409，`ErrorResponse.code` 是 `background_running`，客户端据此再问一次。
4. **删什么**：数据库里这个任务的所有行、附件、`agent-tools/<id>.json`；对话的文件夹（没有别的未归档对话或任务在用，也没有被加进项目列表时）；勾选了才删的 worktree（没提交的改动由 riftd 在删的那一刻查，`keep_dirty=1` 时有改动就留下；还有别的未归档任务在用、或不是登记过的 worktree 也留下；只去掉它自己在 git 里的登记，不用 `git worktree prune`，那会把没接上的磁盘上的其他 worktree 也去掉）；agy 存在 Rift 自己文件夹里的那份记录。
5. **不碰什么**：项目里的文件；Claude Code 自己的会话记录（终端里还能接着聊，还没发过消息的分叉也靠它接上）；`agent_home` 为空的老 agy 任务存在 `~/.gemini` 的记录；分叉出来的会话。
6. **先占住再删**：在任务的锁里标成“正在删除”，之后到的写操作一律按任务不存在处理（取任务统一走 `Manager.lock`，新加的写操作也要走它）；关掉终端，结束空闲的 Agent 进程并等它的事件处理完；一个事务删掉所有行；提交之后才删文件；最后推 `removed`。标记之后不随请求断开而中止。
7. **内容真的抹掉**：riftd 的库打开 `secure_delete`，搜索索引打开 FTS5 的 `secure-delete`，删完截断 WAL。不做 VACUUM，文件不会变小。
8. **没找到的目录要说**：目录和它上一级都不在，多半是磁盘没接上，结果写 `kept` 和原因，不动 git 的登记；只有它自己不在才算已经没了。“在用”包括在它里面的子目录、或从它建的 worktree 里工作的任务，归档时也按这个算。
9. **留下的目录要记着**：新表 `kept_dirs(path, maker)`。删任务的事务里先登记它的对话文件夹或 worktree 目录，目录真的没了再去掉。用处有两个：riftd 重启后仍然挡住被分享的用户；最早建文件夹的对话先被删掉以后，最后一个用它的对话还能认出文件夹是 Rift 建的、把它删掉（仍然只删名字是 `<日期>-<任务 ID 前 8 位>` 的）。
10. **事件流**加两种帧：`removed`（`{"id"}`，发给删之前看得到它的人）和 `synced`（每次连上，看得到的快照都发完之后发一次）。客户端收到 `synced` 后，去掉连上之前就有、这次没收到快照的会话。补发历史时任务已经不在了就跳过，不断开整条流。
11. **agy 的记录**：`agent_home` 必须是 Rift 数据目录下的 `agents/agy` 或 `agents/agy-users/<一级>`，会话编号必须是 UUID。删 `conversations/<编号>.db`（连同 `-wal`、`-shm`）、`brain/<编号>/`、`annotations/<编号>.pbtxt`，`conversation_summaries.db` 里它和它的下级会话的行，以及 `jetbox_summaries_proto.pb`（含写了一半留下的 `.tmp`）里它的那一条。找不到、格式变了只记日志，不算删除失败。

## 原因与取舍

- 不用回收站：负责人要的是清理，批量删除前可以点开看，确认框写清会删什么。
- 用 DELETE 而不用 `POST …/delete`：设备之间的转发对 `/v1/tasks/` 只放行 GET、POST、PUT、DELETE，DELETE 已经能过。
- 不用 `agy conversations clean`：它不认 `--gemini-dir`（agy 1.6.2，2026-12-22 试过）。
- `jetbox_summaries_proto.pb` 按 protobuf 的线上格式去掉一条，不引入 protobuf 依赖：它是 `map<string, …>`，每一条的第一个字段就是会话编号。
- 目录没删掉时记录照样删，而归档 worktree 任务是“先删目录，git 失败就不归档”：归档还能重来，删除时用户要的是记录消失，没删掉的目录在结果里写明在哪、为什么。

## 已知限制

- 同一个 agy 文件夹里另一个 agy 正在运行时，它可能把内存里的汇总写回去，那条的标题会再出现在 `jetbox_summaries_proto.pb` 里。
- 打开 `secure_delete` 之前就删掉的内容（撤回的排队消息等）可能还在数据库文件的空闲页里。
- riftd 恰好在提交之后、删文件之前退出，文件会留下；被分享的用户仍然进不去。
- 从搜索索引里真的抹掉文字比较慢，1 MB 对话大约 4 秒，这期间别的请求要等。换账号时清空全部任务是重建索引，不受影响。
- 用户手动删掉对话文件夹、删掉最早的对话、又接着用它的分叉时，重建出来的文件夹在删分叉时会留下，原因写成“不是 Rift 给对话建的”。

## 影响

- `internal/protocol`、`internal/store`（迁移 14、15）、`internal/tasks`（`delete.go`）、`internal/agent/agy`（`records.go`）、`internal/api`；`shared/types.ts`；三个客户端。
- 归档对话也按同样的规则决定文件夹去留：最早的那个对话删掉以后，文件夹照样会随最后一个对话归档删除；加进项目列表的对话文件夹，归档时也留下。
- 以后给任务加新的表或文件，要同时加进 `store.DeleteTask` 或 `Manager.Delete`。
