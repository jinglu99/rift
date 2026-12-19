# 0124 审批请求不带 input 时，用前面那次工具调用的 input 补上

> 日期：2026-12-19 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：[发版验收修复方案](../plans/acceptance-fixes.md)

## 背景

真实的 Claude Code 2.1.327 请求批准 `ExitPlanMode` 时，`can_use_tool` 里没有 `input`，计划正文只在它前面那条带 `tool_use` 的 assistant 消息里。桌面端和手机端用 `req.input.plan` 画计划卡片，所以卡片只显示「（计划是空的）」。假 Agent 一直在请求里带 `input`，单测、集成测试和 e2e 全过，2026-12-19 用真实程序验收才看到。

## 决定

1. `internal/agent/claude` 读输出的循环记住最近 32 次工具调用的 `input`（按 `tool_use_id`）；审批请求没有 `input` 时补上，再交给 `internal/tasks`。请求自带 `input` 时不改。
2. 允许时的回复照旧把请求的 `input` 作为 `updatedInput` 带回去，所以计划审批也会带回计划正文。
3. 假 Agent 的 `ExitPlanMode` 审批请求同样不带 `input`，和真实程序一致。

## 原因与取舍

- 补在适配器而不是各端：桌面端、网页版、手机端和 `internal/policy` 读的是同一个事件，改一处就够，协议不用变。
- 只记最近 32 次：审批请求紧跟着它的工具调用，不需要记住整个会话，`Write` 这类调用的 `input` 还可能很大。
- 找不到对应的调用时保持为空，不猜。

## 影响

- `internal/agent/claude/parse.go`、`claude.go`；`test/fake-agents/fakeclaude`。
