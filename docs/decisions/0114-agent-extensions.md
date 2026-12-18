# 0114 技能和 MCP 由 Rift 管理，宿主机上 Agent 自己装的默认不加载

> 日期：2026-12-17 ｜ 状态：生效（第 11 条已被 [0116](0116-one-device-settings.md) 取代；第 4 条“开关按设备”被 [0123](0123-agent-settings-by-agent.md) 改为按 Agent） ｜ 级别：重要（负责人 2026-12-17 确认）｜ 来源：[agent-extensions 方案](../plans/agent-extensions.md)

## 背景

Rift 里跑的 Claude Code 会加载宿主机上装的插件和技能。对话任务的白名单只有它自己的文件夹，插件里的技能让 Agent 去读 `~/.claude/plugins/…`，结果被白名单自动拒绝，对话里出现一串红字。用户希望 Rift 里的 Agent 只看到 Rift 配置的技能和 MCP，宿主机上的默认不用，需要时在设置里打开；并且能扫描本机各 Agent 装的技能和 MCP，一键导入。

## 决定

1. **库在每台设备本机**：`<数据目录>/extensions/`。可以从自己的其他设备手动导入，没有账号级同步。
2. **只管技能和 MCP**，不管插件的其他部分（命令、钩子、代理）。
3. **导入方式**：从本机扫描导入用链接，来源改了库里跟着变，来源没了显示“读不到”；从其他设备导入用复制。
4. **开关按设备，默认关**：关时屏蔽宿主机上 Claude Code 和 agy 自己装的技能和 MCP，只加载库里启用的；开时两者都加载。项目自带的（`.claude/skills`、`.mcp.json`）始终加载。
5. **读取白名单**：注入的技能目录（解析链接后的真实路径）对只读工具放行；开关打开时，宿主机上的技能和插件目录也对只读工具放行。写入一律不放行。
6. **被分享用户**的任务只加载项目自带的：不注入库，也屏蔽宿主机的，开关打开也一样。
7. **从其他设备复制 MCP 时连同 `env`、`headers` 里的密钥一起复制**：只经设备之间的双向 TLS 直连，不经服务端存储；导入弹窗写明会一起复制几个环境变量。接口响应、日志、错误信息、任务事件里只出现键名，不出现值。
8. **`GET /v1/extensions/{id}/export` 只挂在设备的远程监听上**，只给同账号本人的设备（`Owner`、非本地、非代办、不是网页网关）；本地 socket 没有这个接口，设备转发白名单也不放行它。
9. **Claude Code**：`--settings` 里用 `enabledPlugins:{…:false}` 和 `skillOverrides:{…:"off"}` 按名字关掉宿主机的插件和用户技能（不用 `--setting-sources`，它会丢掉 `~/.claude/settings.json` 里的认证环境变量），`--strict-mcp-config` 关掉宿主机的 MCP 并显式传回项目的 `.mcp.json`；库里的技能做成临时插件目录经 `--plugin-dir` 注入，MCP 写成 0600 文件经 `--mcp-config` 传入（不放进命令行参数）。OAuth 路径照旧不设 `ANTHROPIC_BASE_URL`。
10. **agy**：新任务一律用 Rift 自己的 `--gemini-dir`：设备主人一个 `<数据目录>/agents/agy`，每个被分享用户各一个 `<数据目录>/agents/agy-users/<编号>`。登录凭证用链接（不复制），`settings.json` 复制，`config/skills/` 按库链接，开关打开时再把 agy 自己的技能、`plugins`、`mcp_config.json`、`config.json` 链接进去（库里同名的优先）；每次启动只增删有变化的链接。MCP 经 ACP 的 `session/new` / `session/load` 传入。目录记在任务的 `agent_home` 里，续聊沿用；开关上线前开的任务 `agent_home` 为空，续聊照旧用默认目录。没有登录凭证时退回默认目录，开关关着就在任务里提示“这次也加载了宿主机上 agy 自己装的技能和 MCP”。
11. ~~新增最小的 `GET/PUT /v1/device-settings`，只有 `host_extensions` 一个字段；以后 device-settings 方案合入时合并。~~（已被 0116 取代：合成一份，`PUT` 只改发来的字段）

## 原因与取舍

- 按名字关掉宿主机的插件和技能，而不是换配置目录或去掉配置来源，是为了保留用户在 Claude Code 里配好的认证和环境变量。
- 链接让本机导入零维护；复制让其他设备在来源设备离线时也能用。
- 读取放宽只到只读、只到注入的目录，换来技能自带的说明和脚本能被 Agent 读到，又不扩大写入范围。

## 未验证

- agy 在隔离目录里完整回答一轮、令牌刷新后链接是否仍然有效：开发机上 agy 报“User location is not supported”，只验证到会话建立和技能、MCP 的加载列表。agy 若以改名方式写凭证，会把链接换成文件，下次登录后隔离目录的凭证可能过期；发现时改为每次启动前重建链接（已是每次启动都检查）。
- 借用本机 Agent 的托管运行：Claude Code 屏蔽宿主机自己装的插件和技能、不注入库；agy 托管运行仍用默认目录（改目录会让已有托管对话续不上），会加载 agy 自己装的技能。
- Claude Code 版本太旧、不认 `skillOverrides` 时（启动时的 `init` 里仍列出被关掉的技能），任务里提示一次“请升级 Claude Code”。

## 影响

- `docs/design/sharing-and-server.md` 第 5 节、`docs/design/relay-and-connectivity.md` 第 5.1 节、`docs/research/agent-integration.md` 第 7.6 节、`AGENTS.md` 目录表和安全红线。
