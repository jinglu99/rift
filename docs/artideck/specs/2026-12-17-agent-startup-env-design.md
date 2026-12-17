# Agent 启动环境初始化

在每次启动 Agent 进程（含新建/恢复任务、跨机宿主、斜杠命令、应用内登录终端）前按「设备默认 × 项目 × Agent」两层串联执行 Shell 初始化脚本，并将导出的环境变量安全注入 Agent 进程，同时在桌面端与网页版设置页提供配置与脱敏测试能力。

- Design: `.artideck/artifacts/document/agent-startup-env/doc.xml`
- Read: `adeck get --artifact document/agent-startup-env --detail --project-dir <repo-root>` (through the adeck:artifacts launcher)
- Boards: `artboard/agent-startup-env`（选定 `layout-accordion`、`inherit-preview`、`test-inline`）
- Approved: 2026-12-17
