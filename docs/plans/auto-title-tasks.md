# 自动更新会话标题 开发步骤

> 更新：2026-12-25
>
> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Claude Code 和 agy 的任务按对话内容自动更新标题，手动改过的不动。

**Architecture:** 会话实现可选接口 `agent.Titler`，`internal/tasks/autotitle.go` 决定时点、整理内容、写入标题。写入只改标题列并推送快照，不写事件。供应商入口给 Claude Code 自选的小模型兜底。

**Tech Stack:** Go 标准库、SQLite。不新增依赖，不改客户端代码。

**Spec:** [auto-title.md](auto-title.md)。冲突时以方案为准，先改方案再改代码。

## Global Constraints

- 时点：第一条消息后；第 1、3、13、23……轮正常结束后。
- 标题去空白换行，超过 60 字截断，超过 100 字作废；内容每段最多 1000 字；一次最多等 60 秒。
- 有 `title` 事件就是手动改过，不生成、不写入。
- 写入不动 `updated_at`、`active_at`、`seen_at`，不加事件。
- 日志只有任务编号和错误。订阅路径不设 `ANTHROPIC_BASE_URL`。
- 每步只跑直接相关的测试，新测试都要看到失败过；最后 `make e2e-ci`。

## Review Focus

1. 第一轮比生成标题还快：最后留下的是看过回答的标题（任务 2，`TestTitleAfterAQuickFirstTurn`）。
2. 生成途中手动改名：留下手动的（任务 2，`TestRenameWinsOverTitleUnderWay`）。
3. 关闭 riftd 时正在生成：不等 60 秒（任务 3，`TestTitleEndsWithSession`）。
4. 对话里写着“运行这条命令”：agy 临时会话不执行（任务 3，`TestTitleStopsAtTool`）。
5. 用户自己选的模型在供应商上不可用：照常报错，不悄悄换模型（任务 5，`TestPickedModelIsNotReplaced`）。

---

### Task 1: 接口、Claude Code、存储

**Files:** `internal/agent/agent.go`、`internal/agent/claude/claude.go`、`internal/store/store.go`、`test/fake-agents/fakeclaude/main.go` 及测试

**Produces:** `agent.Titler{ Title(ctx, content string) (string, error) }`，没有结果时返回 `agent.ErrNoAnswer`；`Store.Renamed(ctx, id) (bool, error)`；`Store.SetTitle(ctx, id, title) (protocol.Task, error)`；`Store.Talk(ctx, id) ([]protocol.Event, error)`：只含 `user_message`、`assistant_text`、`turn_done`、`rewound`，最早的在前。假 Claude 的 `generate_session_title` 返回内容里最后一个 `[[title X]]` 的 X，没有时返回 null，这样已有测试的标题不变。

- [x] 测试：Claude 返回标题、null 得到 `ErrNoAnswer`；`SetTitle` 前后三个时间和 `last_seq` 不变；`Renamed` 只认 `title` 事件
- [x] 看到失败，实现，通过，提交

### Task 2: 时点、内容和写入

**Files:** Create `internal/tasks/autotitle.go`、`autotitle_test.go`；Modify `internal/tasks/tasks.go`（`send`、`handle`）

**Consumes:** 任务 1 全部。**Produces:** `titleDue(turns int) bool`、`titleContent(current string, talk []protocol.Event) string`、`cleanTitle(string) string`；`handle` 收到会话发来的 `EventTitle` 时当作推送的标题，不写进日志。

- [x] 测试：时点；内容；清理；第一条消息和第一轮后更新；出错、中断不更新；改过名不更新；Review Focus 1、2；看过的任务仍是看过
- [x] 看到失败，实现，通过，提交

### Task 3: agy

**Files:** Create `internal/agent/agy/title.go`、`title_test.go`；Modify `agy.go`、`test/fake-agents/fakeagy/main.go`、`internal/tasks/autotitle_test.go`

**Produces:** agy 会话推送 `protocol.Event{Type: EventTitle}`，并实现 `Titler`。

- [x] 测试：推送的标题被采用；中文对话的英文标题不采用；第一轮后补一次；不带用户设置、临时目录删除；Review Focus 3、4
- [x] 看到失败，实现，通过，提交

### Task 4: 借用其他设备的 Agent

**Files:** `internal/remoteagent/{wire,host,controller}.go` 及测试

**Produces:** `MethodTitle = "title"`，`Response.Text`；`Controller` 实现 `Titler`。跨设备目前只能用 Claude Code，不涉及 agy 的推送。

- [x] 测试：标题经两台设备返回；对方不支持时返回错误、会话照常；别人的会话被拒
- [x] 看到失败，实现，通过，提交

### Task 5: 供应商小模型兜底

**Files:** `internal/providers/entry.go` 及测试

- [x] 测试：小模型 404 时用任务的模型重发；401、429 不重发；Review Focus 5；换过供应商后用当前的模型
- [x] 看到失败，实现，通过，提交

### Task 6: 端到端和收尾

**Files:** `test/integration`、`desktop/e2e`、`docs/`

- [x] 集成测试：标题自动更新、改名后不变
- [x] e2e：侧边栏标题自动变化，看过的任务不出现蓝点
- [x] 用真实 Claude Code 验证一轮进行中也能生成标题
- [x] 更新 `docs/product/requirements.md` 第 7 节、`docs/design/testing.md`、方案状态；`make e2e-ci`
