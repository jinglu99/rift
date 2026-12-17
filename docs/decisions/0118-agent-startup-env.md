# 0118 Agent 启动环境初始化：设备默认 + 项目按 Agent 独立配置

> 日期：2026-12-17 ｜ 状态：生效 ｜ 级别：重要（涉及安全边界与决策 0071 衔接，负责人确认 2026-12-17）｜ 来源：设计文档 `document/agent-startup-env`、画板 `artboard/agent-startup-env`

## 背景

`riftd` 作为后台服务运行（macOS `launchd` / Linux `systemd --user`）时只保留 `PATH`，不会继承终端里的代理（`HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY`）或其他环境变量。现有项目初始化脚本（决策 0040）只在新建任务前独立运行一次，跑完进程即退出，导出的环境变量不会进入 Agent 进程，恢复会话或重启后也不会再跑；且不同项目、不同 Agent（Claude Code / Antigravity `agy`）常常需要各自独立的网络代理与运行环境。

## 决定

1. **配置层级与存储**：在 `~/.rift/config.json`（`0600`）扩展两层向后兼容配置，不升 `protocol.Version`：
   - 设备默认：`agent_startup_env: map[AgentKind]string`，按 Agent 保存设备级默认 Shell 脚本。
   - 项目配置：`projects[path].agent_startup_env: map[AgentKind]{script, no_inherit}`；`PUT /v1/projects` 中该字段缺省（Go 中为 `nil`）时保留原值以兼容旧客户端，显式传入（含 `{}`）则整体替换；移出白名单时级联删除。
2. **合并与执行机制**：每次拉起 Agent 进程前实时执行（不缓存），默认超时 30 秒，超时整组 `SIGKILL`；有效脚本全为空时直接跳过 Shell（零开销）。项目默认继承设备默认（`!no_inherit`），在同一个 POSIX 登录 Shell（`-lc`；非 POSIX Shell 回退 `/bin/sh`）里依次执行 `. <device>` → `. <project>`；脚本写入 `0700` 临时目录下的 `0600` 文件（绝不进入命令行参数），通过 fd 3 的 `EXIT` trap 仅在退出码 0 时输出 `env -0`，彻底隔离 stdout，不污染 `stream-json` 或 ACP 协议流。
3. **作用范围与失败语义**：
   - 作用于本地任务的新建与恢复（`tasks.Manager.spec`，worktree 通过 `WorktreeOf` 匹配原项目，对话仅用设备默认）、斜杠命令列表（`EnvCommandLister` / `CommandsWithEnv`，配置更新时失效 `cmdCache`）、跨机宿主（`remoteagent.Host` 仅用宿主设备默认）以及应用内 Agent 登录终端（`GET /v1/agents/{kind}/login` 用设备默认 + `LoginEnv`）。
   - 不影响项目初始化脚本（决策 0040）、右侧栏终端、`riftd` 自身联网与 `GET /v1/info` 的 `Detect` 探活。
   - 失败/超时即阻断启动且只返回脱敏文案（`Agent 启动环境初始化失败（退出码 N）` / `超时` / `没能启动`），绝不泄露脚本原文、变量值或输出；无项目 `init_script` 的新建任务失败走 `CreateAs` 返回 HTTP 400 并经 `abandon` 释放 `client_msg_id`（不留空任务），已持久化任务置为 `error` 并暂停队列；登录终端在 WebSocket 升级前返回 HTTP 400。
4. **权限、安全与决策 0071 边界**：
   - 新增 `GET/PUT /v1/agent-env` 与 `POST /v1/agent-env/test` 并加入 `internal/devices.forwardable`；`ownerGuard` 严格校验 `Owner && !Delegated`（否则 403）。`GET /v1/info` 绝不携带脚本或变量。
   - 被分享用户在这台设备跑任务时套用设备主人配好的启动环境，但始终不可查看、修改或测试脚本。
   - 保留决策 0071：`claude.Adapter` 将初始化环境作为 `base` 交给 `BuildEnv`，OAuth 订阅模式与登录终端仍硬剥离 `ANTHROPIC_BASE_URL`；模型供应商模式保留代理并让供应商端点与密钥优先生效。
   - 测试接口支持草稿测试，只返回退出状态、变动环境变量**名称**（`added`/`changed`/`removed`，绝不返回值）、`ANTHROPIC_BASE_URL` 提醒与截断至 4 KiB 的 stderr。
5. **界面形态**（画板 `artboard/agent-startup-env` 选定）：
   - 桌面端与网页版共享界面：设备详情并入 Agent 列表行内展开（`layout-accordion`）；项目设置采用继承开关 + 可展开只读设备默认摘要与直达设备页链接（`inherit-preview`）；测试反馈采用紧凑结果卡 + `+ / ~ / -` 差异胶囊标签与隐私锁提示（`test-inline`）。手机端保持协议兼容。

## 原因与取舍

- 选择 Shell 脚本 + fd 3 `env -0` 捕获而非纯 `KEY=VALUE`：一次覆盖 `export`、`unset`、`source` 与动态代理脚本，同时保证 Agent stdio 洁净、PID 直接归 `riftd` 管理。
- 独立 `/v1/agent-env` 而不塞进 `/v1/info` 或 `device-settings.json`：`/v1/info` 对被分享用户可见，且与规划中的 `device-settings.md` 布尔设置隔离，避免敏感脚本外泄与方案冲突。
- 将应用内登录终端纳入设备默认启动环境：登录终端不经 Shell，需要代理的设备否则无法完成 OAuth 登录。

## 影响

- `internal/protocol`、`shared/types.ts`、`internal/workdirs`、`internal/agent`、`internal/agent/claude`、`internal/agent/agy`、`internal/terminal`、`internal/tasks`、`internal/remoteagent`、`internal/api`、`internal/devices`、`cmd/riftd`、`desktop/src`、`test/integration`。
- 设计文档与画板：`docs/artideck/specs/2026-12-17-agent-startup-env-design.md`、总览画板 `design-overview`。
