# 0041 提问卡片和计划审批

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：负责人反馈 #20（方案 P，已确认，含计划审批）

## 背景

Claude 用 AskUserQuestion 提问、用 ExitPlanMode 交计划时，riftd 把它们当成普通工具审批：卡片标题是“想使用 AskUserQuestion”，正文是 JSON，批准时把原输入原样回给 Claude，Claude 拿不到回答；“完全放行”下更是自动批准，用户看不到问题。

Claude Code 2.1.336（取自程序本身，stream-json + `--permission-prompt-tool stdio`）收回答的方式：`can_use_tool` 的应答 `{"behavior":"allow","updatedInput":...}` 里，`updatedInput` = 原输入 + `answers`；`answers` 的键是问题原文（`questions[].question`），值是选中选项的 `label`，多选题可以是字符串数组，“其他”就是用户自己写的那段话。可选的 `annotations[问题].unanswered`（`skipped` / `replied_in_chat` / `dismissed`）只有 initialize 里声明了 `ask_user_question_unanswered_v1` 能力才收，否则整个应答被拒。答案里不能改原字段，也不能回答输入里没有的问题。ExitPlanMode 的输入是 `{"plan": "<Markdown>"}`（可能带 `planFilePath`），批准时 `updatedInput` 必须带着 `plan`，否则 Claude 回“The approval arrived without the plan”且不退出计划模式；拒绝时 `message` 就是修改意见，Claude 改完会再调一次 ExitPlanMode。

## 决定

- **策略**：`policy.Decide` 在白名单检查之后、看权限档位之前，对 `AskUserQuestion`、`ExitPlanMode` 一律返回“问用户”。“全部允许”和“自动”下也等用户。
- **协议**（只增不改，不升 `protocol.Version`，`shared/types.ts` 同步）：`PermissionDecisionRequest.answers`（问题 → 字符串或字符串数组）；`permission_resolved` 事件新增 `answers`（批准提问时带上用户的回答），用户拒绝时事件的 `text` 是拒绝说明（原来只在“总是允许”时放前缀）。
- **校验**（`policy.MergeAnswers`，riftd 在把回答交给 Agent 前做）：批准 AskUserQuestion 必须带 `answers`，每个问题都要答，不能答没问过的问题；单选题只能是一个字符串，多选题可以是非空数组；每个回答非空且不超过 2000 字；给别的工具带 `answers` 也是 400。不检查回答是不是选项之一（“其他”是自由文字）。合并时复制原输入再加 `answers`，原字段不动。
- **不发 `annotations`**：riftd 的 initialize 没声明 `ask_user_question_unanswered_v1`，所以“跳过”走拒绝，说明里告诉 Claude 用户没有回答、请它自己判断继续。
- **适配器接口**：`agent.Session.Respond` 增加 `updatedInput` 参数，批准时非空就代替原输入；引擎无关，Claude 专有的格式只在 `policy` 和假 Agent 里。
- **桌面端**：输入框上方按待审工具换卡片。提问卡片（`AskCard.tsx`）：每题显示 `header`、问题、选项和说明，单选点一下选中，多选可勾多个，每题都有“其他”可以自己写；全部答完“提交回答”（⌘↵）才可用；“跳过”拒绝，输入框里有字时附在说明后面。计划卡片（`PlanCard.tsx`）：标题“计划已写好，等你确认”，Markdown 渲染 `plan`，超过 360px 滚动；“批准并开始”（⌘↵）批准，“继续完善”把输入框里的话作为修改意见拒绝（空着时发一句默认意见）。对话里这两步单独成行，不和别的步骤折叠，分别叫“提问”“计划”，右侧显示等你回答 / 已回答 / 已跳过、等你确认 / 已批准 / 已退回修改，展开看问题和回答、计划全文和修改意见，不再显示 JSON。选择和提交条件是 `shared/ask.ts` 的纯函数，手机端以后复用。
- **手机端**：这次不改。手机上仍是通用审批卡片，点“批准”时 riftd 返回 400“Claude 在提问，请在电脑上回答”，不会让 Claude 收到空回答。（手机端已由决策 0059 补上提问和计划卡片。）

## 计划模式入口（调研结论，没有改动）

- Rift 现在没有让 Claude 进入计划模式的入口：权限档位只有每次询问 / 自动 / 完全放行，启动 Claude 时不带 `--permission-mode`，也不发 `set_permission_mode`。
- Claude 自己可以调 `EnterPlanMode` 进入计划模式（它的说明鼓励在较大的实现任务前使用）；这一步在 Claude 侧也要审批（`can_use_tool`，提示 “Enter plan mode?”），riftd 目前按普通工具处理：完全放行下自动批准，其他档位显示通用卡片“想使用 EnterPlanMode”。进入后，计划写好时就会走 ExitPlanMode 和本决策的计划卡片。
- 如果要让用户主动选“先出计划”，Claude Code 支持启动参数 `--permission-mode plan` 和控制请求 `set_permission_mode`；要不要加、加在新建任务还是权限档位里，交负责人决定。

## 影响

- 回答格式只按 Claude Code 程序里的字符串实现，假 Agent `fakeclaude` 的 `[[ask]]`、`[[plan]]` 按同样的规则校验；真实 Claude 没有在测试里验证，需要负责人在实际任务里试一次提问和计划。
- 多个待审请求时卡片仍一次只处理最早的一个，标题里提示还有几个。
