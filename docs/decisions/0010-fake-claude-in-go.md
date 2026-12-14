# 0010 假 Claude Code 用 Go 编写

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：M2 方案

## 背景

testing.md 原定假 Agent 是 shell 脚本。M2 起假 Agent 要说 stream-json：解析 stdin 的 JSON、发出审批请求后等待回复、响应中断，shell 写不可靠。

## 决定

- 假 Claude Code 的源码在 `test/fake-agents/fakeclaude/`（Go，`main` 包，只用标准库）。集成测试和 e2e 先把它编译成名为 `claude` 的可执行文件，放进只给 riftd 用的 PATH 目录。
- 行为由用户消息里的标记决定（标记清单写在包注释里），输出格式以 `test/fake-agents/fixtures/` 的真实录制为准；手写素材里有的字段假 Agent 也要有。
- `test/fake-agents/agy` 仍是 shell 脚本，直到 agy 适配器开发。

## 原因与取舍

回放整份录制做不到按测试场景交互；Go 写的假 Agent 可以按标记走不同分支，和适配器共享对协议的理解但不共享代码（避免同一个错误两边都对）。

## 影响

`docs/design/testing.md`、`test/integration`、`desktop/e2e`、`Makefile`。
