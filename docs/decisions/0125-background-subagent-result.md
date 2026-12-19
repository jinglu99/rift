# 0125 后台子 agent 的结果是它的结论，不是启动回执

> 日期：2026-12-19 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：[发版验收修复方案](../plans/acceptance-fixes.md)

## 背景

Claude Code 2.1.327 默认把子 agent 放到后台：`Agent` 工具立刻返回一段写给模型看的回执（“Async agent launched successfully… agentId… do not mention to user…”），子 agent 的结论晚些随 `task_notification` 到。`shared/state.ts` 把工具结果当成子 agent 的结果，右侧栏和手机端的「交回主 agent 的结果」显示的就是这段回执。通知里的结论前面还带着 Claude Code 写给模型的一段 `[harness: …]` 说明。

## 决定

1. 子 agent 的调用收到了 `task_started`（Claude 把它当作一个任务在跑）时，它的工具结果不算结果：先到的回执在 `task_started` 时清掉，后到的回执不存。工具结果是错误时照旧保留。
2. `task_finished` 带文字时，这段文字就是子 agent 的结果；不带文字时结果留空。
3. 没有被当作任务运行的子 agent（同步交回结论）不变。
4. `internal/agent/claude` 解析 `task_notification` 时去掉开头的 `[harness: …]`，只把子 agent 的话发给客户端。
5. 假 Agent 的 `[[longtask agent …]]` 照真实程序发启动回执，结论前面带那段说明。

## 原因与取舍

- 用 `task_started` 判断，不匹配回执的文字：文字会随版本变。
- `task_finished` 之前不显示任何“结果”：回执是内部信息，带着 agentId，Claude Code 自己也说不要给用户看。
- 结果留空时各端本来就不画「交回主 agent 的结果」，卡片状态仍按原来的规则。

## 影响

- `shared/state.ts`；`internal/agent/claude/parse.go`；`test/fake-agents/fakeclaude`。
