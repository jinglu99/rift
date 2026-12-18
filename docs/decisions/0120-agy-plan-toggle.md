# 0120 任务页的“先出计划”开关对 agy 也显示，并同步 agy 自己的计划模式变化

> 日期：2026-12-18 ｜ 状态：生效 ｜ 级别：一般（自定） ｜ 来源：agy 任务选了“完全放行”仍要审批的排查

## 背景

新建任务一直对所有 Agent 提供“先出计划”，agy 也会用 ACP 的 `session/set_mode` 进入计划模式（`plan`）。但任务页权限菜单只在 `agent === 'claude-code'` 时显示“先出计划”开关：agy 任务一旦带着计划模式创建，用户在任务页看不到也关不掉它；计划中按决策 0046 一律逐个询问，即使任务的权限档位是完全放行，表现为“权限控制对 agy 无效，开了完全放行还要我审批”。

另外，agy 的模式可以由 agy 自己改变（ACP `session/update` 的 `current_mode_update`），原先适配器忽略这条更新，riftd 里的 `plan_mode` 就不会跟着回到默认，任务会一直停在“计划中”。

实测一个本地 agy 任务：`permission_mode=all`、`plan_mode=1`，全部工具请求都停下来等用户批准；agy 的 ACP 日志显示启动时 `session/set_mode` 把模式设成了 `plan`，之后没有新的模式变化。

## 决定

1. 任务页权限菜单对 Claude Code 和 agy 都显示“先出计划”开关（悬停提示不再写死 Claude），用户可以随时打开或关掉；新建任务继续对所有 Agent 提供（决策 0082）。
2. agy 适配器处理 ACP 的 `current_mode_update`：收到后产生 `plan_mode` 事件，`currentModeId == "plan"` 为计划中，其他模式为不在计划中。
3. 计划中的审批规则不变（决策 0046）：完全放行不会自动关掉计划，要么用户在权限菜单里关掉“先出计划”，要么 Agent 自己退出计划模式后回到任务的权限档位。

## 原因与取舍

- 保留“计划中一律询问”的安全规则，只把 agy 缺失的控制入口和状态同步补上，不按权限档位悄悄改写计划状态。
- 没有让 agy 启动时传 `--dangerously-skip-permissions`：这会绕过 riftd 的路径白名单和分享规则，安全红线不允许。
- 没有把“先出计划”从新建任务里拿掉：决策 0082 明确对所有 Agent 提供，而且 agy 确实支持计划模式。

## 影响

- `desktop/src/TaskView.tsx`：计划开关不再限定 Claude Code，悬停提示改为通用的“先写计划，你确认后再动手”。
- `internal/agent/agy`：处理 `current_mode_update`；假 agy 增加 `[[exitplan]]` 并补单测。
- 桌面端 e2e 增加 agy 任务在完全放行下从权限菜单关掉计划的用例；`make e2e` 同时把假 agy 编译到 `bin/fakes/agy`。
