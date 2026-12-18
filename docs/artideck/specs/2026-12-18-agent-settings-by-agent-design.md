# Agent 设置改版

对话时在输入框里直接选 Agent、额度和模型（去掉“Agent 配置”组合），设置里的「Agent 配置」改成每个 Agent 一份：模型、启动环境、技能、MCP。

- Design: `.artideck/artifacts/document/agent-settings-by-agent/doc.xml`
- Read: `adeck get --artifact document/agent-settings-by-agent --detail --project-dir <repo-root>` (through the adeck:artifacts launcher)
- Boards: `artboard/agent-settings`（选定 `layout-split`、`menu-two-col`）
- Approved: 2026-12-18
