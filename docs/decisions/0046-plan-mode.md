# 0046 先出计划：新建任务和输入框可以让 Claude 进入计划模式，EnterPlanMode 有专门的确认卡片

> 日期：2026-12-15 ｜ 状态：生效（输入框里的入口已按 [0080](0080-composer-one-line.md) 挪进权限菜单；新建任务的勾选框按 [0082](0082-new-task-composer.md) 同样挪进权限菜单；输入框工具栏“仅 Claude Code”的开关限制被 [0120](0120-agy-plan-toggle.md) 取代）｜ 级别：重要（负责人已确认）｜ 来源：负责人反馈 #27（方案 R，见 `docs/feedback/2026-12-15-desktop-trial.md`）

## 背景

决策 0041 只处理了计划写好之后（ExitPlanMode）的审批，Rift 没有让用户主动“先出计划”的入口；Claude 自己调 EnterPlanMode 时，Claude 不问权限，用户事先不知道它要进计划模式。实测 Claude Code 2.1.336（方案 R）：

- `--permission-mode plan` 启动和 `set_permission_mode {"mode":"plan"}` 效果相同，可以在一轮中间切换；计划模式随会话保存，`--resume` 后仍在计划中。
- 计划写好后走 ExitPlanMode 的 `can_use_tool`；批准后 Claude 推送 `system/status`，`permissionMode` 回到 `default`。
- EnterPlanMode 本身不走 `can_use_tool`；在 initialize 里给它注册 PreToolUse hook，回 `permissionDecision:"ask"`，它就会变成一次 `can_use_tool`。
- 设置 `useAutoModeDuringPlan` 默认打开，计划中 Claude 会自行放行命令，绕过 Rift 审批；已由提交 81974ef 用 `--settings '{"useAutoModeDuringPlan":false}'` 关掉。

## 决定

- **Claude 只在 `default` 和 `plan` 两种模式下运行**：每次启动（含 `--resume`）都按任务记下的 `plan_mode` 传 `--permission-mode plan|default`，以 riftd 存的为准；每次询问 / 自动 / 全部允许仍是 Rift 自己对 `can_use_tool` 的处理。
- **叠加规则**：计划中，自动和全部允许都按“每次询问”处理（任务的档位不变，计划结束后照旧）；ExitPlanMode 仍按决策 0041 永远问用户。EnterPlanMode 按普通档位处理：每次询问和自动显示确认卡片，全部允许自动批准。
- **模式来源**：Claude 推送的 `system/init`、`system/status` 里的 `permissionMode` 变成 `plan_mode` 事件，riftd 去重后存进任务；批准计划后回到 `default`，任务回到原来的档位。
- **协议**（只增不改，不升 `protocol.Version`，`shared/types.ts` 同步）：`CreateTaskRequest.plan`、`Task.plan_mode`、事件 `plan_mode`（带 `plan_mode`）、`POST /v1/tasks/{id}/plan`（`{"plan": bool}`，返回 `Task`；Agent 不支持时 400，任务不存在 404；Claude 没在运行时只记下，下次启动时带上）。数据库 `tasks` 加一列 `plan_mode`（迁移 6）。
- **适配器接口**：`agent.SessionSpec.Plan`，可选接口 `agent.PlanController`（`SetPlanMode`）；Claude 用 `set_permission_mode` 实现。
- **桌面端**：新建任务加勾选“先出计划，确认后再动手”；输入框工具栏（仅 Claude Code）加“先出计划 / 计划中”开关，随时切换。EnterPlanMode 显示“Claude 想先出计划”卡片：“好，先出计划”（⌘↵）批准，“不用，直接做”拒绝并把输入框里的话一起带上（空着时发一句默认说明）；对话里这一步单独成行，叫“进入计划模式”。
- **手机端**：这次不改，跟反馈 #5 一起做。

## 影响

- 计划中的命令即使在全部允许下也要逐个确认，这是有意的：计划阶段不该改东西。
- 真实 Claude 只在方案 R 的探针里验证过，没有经过 Rift 整条链路跑一遍；假 Agent `fakeclaude` 按探针结果实现 `--permission-mode`、`set_permission_mode`、EnterPlanMode hook 和 `[[enterplan]]`。
