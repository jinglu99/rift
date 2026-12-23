# 0140 Claude 自己转到后台的命令也算后台运行

> 日期：2026-12-23 ｜ 状态：生效 ｜ 级别：一般（负责人 2026-12-23 反馈并要求修复）｜ 补充 [0038](0038-step-run-state-stop-background.md)

## 背景

命令跑过 Bash 的超时（默认 2 分钟）时，Claude Code 会自己把它转到后台，立刻回一条“Command did not complete within its 120s timeout and was moved to the background”的结果。这时它不会再发一条带 `is_backgrounded: true` 的 `task_started`，只发 `system/background_tasks_changed`：当前所有后台任务的完整列表，每项只有 `task_id`（以及 `run_id`、`task_type`、`description`），没有 `tool_use_id`；后台全部结束时发空列表。riftd 不认识这条消息，按 `raw` 存下，于是这一步被显示成已完成，后台任务面板里也没有它。证据来自负责人 2026-12-23 一个任务的事件记录（Claude Code 2.1.336）：同一任务里用 `run_in_background` 启动的命令都有 `task_started`（后台），超时转后台的那条只有前台的 `task_started` 和 `background_tasks_changed`。

## 决定

- Claude 适配器把 `background_tasks_changed` 列表里的每个任务转成一条 `task_started`（`agent_task_id`、`background: true`，`tool_use_id` 为空）；空列表不产生事件。不新增事件类型，不改协议。
- 任务管理按 `agent_task_id` 找到对应的步骤：步骤还没进后台、也没结束时，标记为后台运行并补上 `tool_use_id` 发给客户端；已经在后台（`run_in_background` 启动、用户点了“转到后台”）、已结束或找不到的不发，避免重复。标记后这一步和手动转后台一样：可以单独终止，任务空闲回收时不回收进程。
- 不靠列表变短判断结束：结束仍以 `task_notification` 为准。
- `task_updated` 仍丢弃：没有证据表明它在这种情况下会发、格式也没核对过。

## 影响

- 假 Agent `fakeclaude` 在任务进出后台时都发 `background_tasks_changed`；`[[longtask bash <ms> autobg]]` 在 200 毫秒后像超时那样自己转到后台。
- 客户端不用改：`shared/state.ts` 已经按后到的 `task_started`（后台）把步骤改成后台运行中。
