# 0123 对话时直接选 Agent 和模型，设置按 Agent 归拢

> 日期：2026-12-18 ｜ 状态：生效 ｜ 级别：重要（推翻 0090、删除服务端数据，负责人 2026-12-18 在设计文档里确认）｜ 来源：设计 `.artideck/artifacts/document/agent-settings-by-agent/doc.xml`（指针 `docs/artideck/specs/2026-12-18-agent-settings-by-agent-design.md`），画板 `artboard/agent-settings`（取代 0090；部分取代 0082 的“Agent 设备”按钮、0114 第 4 条和 0116 的 `host_extensions`） ｜ 第 3 条的“换额度要新开任务”被 [0137](0137-unified-model-entry.md) 修改，“换 Agent 要新开任务”被 [0267](0267-another-agent-goes-on.md) 取代

## 背景

0090 让输入框只能从“Agent + 额度 + 模型 + 推理强度”的组合里选。写到一半想换个模型，要先去设置里建一条组合；组合数随 Agent × 额度 × 模型膨胀。启动环境、技能、MCP 这些属于某个 Agent 的设置又散在设备详情里。

## 决定

1. **去掉组合**。输入框里一个“Agent · 模型”按钮，两栏菜单：左栏 Agent，右栏按额度分组的模型（执行设备上登录的账号、其他设备上登录的账号〔默认折叠，agy 没有〕、每个模型供应商〔只对 Claude Code〕），底部推理强度（agy 没有）和“管理 Agent 配置…”。原来的“Agent：设备名”按钮并进额度分组。
2. **新建页默认选中**这台电脑上次选的；用不了时退回该 Agent 的默认模型并明确提示；默认也用不了就不自动挑，不能开始。
3. **任务页**同 Agent 同额度直接换模型和推理强度；其他的照样列出但灰掉，提供“用它新开任务”，带上输入框里的文字和附件，是普通新任务。
4. **「设置 → Agent 配置」按 Agent**：左右分栏，左边 Agent 列表，右边页头带设备切换。区块：模型（跟账号走）、启动环境（设备默认，项目覆盖仍在项目设置）、技能、MCP（所选设备上的库）。设备详情里原来的启动环境和技能区块改成链接。
5. **账号的模型设置**存 rift-server 表 `account_agent_prefs`（每账号每 Agent 一行：默认额度和模型、默认推理强度、隐藏的模型，乐观锁），`GET /v1/agent-prefs`、`PUT /v1/agent-prefs/{agent}`，经账号转发访问。没有密钥。
6. **技能和 MCP 仍是每台设备一个共用库，启用按 Agent**：`Extension.enabled_agents`；旧库的“启用”迁移成对所有能用的 Agent 启用；旧客户端只发 `enabled` 时作用于所有 Agent。0114 的其余规则（被分享用户、托管运行）不变。
7. **宿主机开关按 Agent**：`DeviceSettings.host_extensions_agents`，没有时由旧的 `host_extensions` 补齐；写旧字段作用于所有 Agent。
8. **组合这一版就删**：服务端 `account_agent_profiles` 表删除，`/v1/agent-profiles` 回 410“请升级桌面端”；协议去掉组合类型和任务的 `profile_id`（riftd SQLite 列保留、不再写入）。

## 原因与取舍

- 额度和模型放在同一个菜单里按额度分组，保留了 0090 想要的“不会选出额度下不存在的模型”，又不需要提前建组合。
- 环境、技能、MCP 有密钥或脚本，不能经服务端，所以仍按设备存，页面上切换设备；只有没有密钥的模型设置跟账号走。
- 这一版就删组合：负责人选择不留过渡版本。代价是没升级的桌面端连新服务端时开不了任务，桌面端要和服务端一起升级。

## 影响

`internal/protocol`、`internal/server`、`internal/extensions`、`internal/devicesettings`、`internal/agent`、`shared/`、`desktop/src`、`desktop/e2e`；方案 [plans/agent-settings.md](../plans/agent-settings.md)。
