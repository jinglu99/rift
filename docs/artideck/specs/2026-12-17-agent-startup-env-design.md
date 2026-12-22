# Agent 启动环境初始化

在每次启动 Agent 进程（含新建/恢复任务、跨机宿主、斜杠命令、应用内登录终端）前按「设备默认 × 项目 × Agent」两层串联执行 Shell 初始化脚本，并将导出的环境变量安全注入 Agent 进程，同时在桌面端与网页版设置页提供配置与脱敏测试能力。

- Design: `design/document/agent-startup-env/`（Open Artifacts 文档）
- Read: Open Artifacts 文档的 `read` 或 `export`（Markdown）；这个 worktree 没登记过就先 `Artifact {action: "adopt", folder: "design/document/agent-startup-env"}`
- Boards: `artboard/agent-startup-env`（选定 `layout-accordion`、`inherit-preview`、`test-inline`）
- Approved: 2026-12-17
