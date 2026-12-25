# 0099 一键安装 Agent：riftd 执行写死的官方脚本，登录走只跑登录命令的终端

> 日期：2026-12-16 ｜ 状态：生效（安装和登录的入口改到“设置 → 模型供应商”，见 [0201](0201-agent-sign-in-with-providers.md)） ｜ 级别：重要（负责人批准设计 2026-12-16）｜ 来源：负责人需求，设计 `.artideck/artifacts/document/agent-install/doc.xml`

## 背景

新设备上 Agent 显示「未安装」时，用户得登录到机器上手动安装、处理 PATH、再登录。

## 决定

- 设备主人可在「设置 → 设备」和「设置 → Agent 配置」里一键安装 Claude Code 或 agy；被分享用户不能。
- riftd 用 HTTPS 下载写死在代码里的官方脚本（`https://claude.ai/install.sh`、`https://antigravity.google/cli/install.sh`），经 stdin 交给 `bash -s`，以 riftd 的用户身份装到 `~/.local/bin`，不用 sudo；接口只接受 Agent 种类。
- 命令查找在 PATH 之外固定再找 `$HOME/.local/bin`，因为服务注册时固定下来的 PATH 可能没有它。
- 登录用一个不属于任务的终端，只运行 `claude auth login` / `agy login --no-browser`，不开 shell；凭证由 Agent 在设备上自己保存。
- 不做更新、卸载、代理、手机端。

## 原因与取舍

- 官方脚本不依赖 Node.js、不要管理员权限，两个 Agent 都有；写死地址让新接口不等于远程执行任意命令。
- 登录跟着 Agent 自己的交互走，Agent 改了提示也不会坏；代价是界面像命令行。

## 影响

`internal/agent`、`internal/agentinstall`（新）、`internal/terminal`、`internal/api`、`cmd/riftd`、`test/fake-agents`、`shared/`、`desktop/src`；方案 [plans/agent-install.md](../plans/agent-install.md)。
