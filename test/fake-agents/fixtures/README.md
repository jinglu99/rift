# 假 Agent 回放素材

每个文件是 JSONL，一行一条消息：`{"phase": 阶段, "dir": "in"|"out", "line": 原始消息}`。`in` 是宿主写给 CLI 的，`out` 是 CLI 输出的。入库前必须用 `scripts/sanitize-fixture.py` 去敏。

| 文件 | 来源 | 内容 |
|---|---|---|
| `agy-acp-session.jsonl` | 真实 agy 1.5.30，`prototypes/agy` 录制 | 初始化、新建会话、权限允许、权限拒绝、`session/cancel`、新进程 `session/load` |
| `agy-acp-mcp-only.jsonl` | 真实 agy 1.5.30，`--agent` + `excludeDefaultComponents` | 内置工具关闭后，读文件和执行命令都经 `call_mcp_tool` 走我们的 MCP 工具 |
| `claude-not-logged-in.jsonl` | 真实 Claude Code 2.1.336，未登录 | 每轮都返回认证失败：`assistant.error=authentication_failed`、`result.is_error=true` |
| `claude-protocol-synthetic.jsonl` | **手写**，按官方 headless 文档和 Python SDK 源码 | 审批允许、拒绝、中断、`control_cancel_request`；每行带 `"synthetic": true`，以后用真实 CLI 录制替换 |
