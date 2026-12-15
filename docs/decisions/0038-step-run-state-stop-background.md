# 0038 命令和子 agent 的运行状态、单独终止和转到后台

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：负责人反馈 #16（方案 L，已确认）

## 背景

对话里的步骤和子 agent 卡片只看“有没有收到结果”：Claude Code 把命令或子 agent 转到后台时会立刻回一条“已在后台运行”的结果，于是被显示成已完成，实际还在跑；状态也只有一个转圈。riftd 只有整轮停止，没有单独终止某一步、转到后台（Claude Code 里的 Ctrl+B）的接口。

Claude Code（取自 2.1.336 程序本身，stream-json 模式）提供：控制请求 `stop_task {task_id}`、`background_tasks {tool_use_id}`（应答 `backgrounded`），以及 system 消息 `task_started`（`task_id`、`tool_use_id`、`is_backgrounded` 等）和 `task_notification`（`task_id`、`tool_use_id`、`status`、`summary`、`output_file`）。

## 决定

- **事件**：`task_started` → 新事件 `task_started`（`tool_use_id`、`agent_task_id`、`background`）；`task_notification` → 新事件 `task_finished`（`tool_use_id`、`agent_task_id`、`step_status`：`completed` / `failed` / `stopped`，`text` 为摘要）。`killed`、`cancelled` 归为 `stopped`，其他不认识的状态归为 `failed`。`output_file` 是 Claude 所在设备的本机路径，不读、不转发。`task_progress`、`task_updated` 丢弃。`internal/protocol` 只新增事件类型和字段（`Event.agent_task_id`、`background`、`step_status`），同步 `shared/types.ts`，不升 `protocol.Version`；旧客户端忽略不认识的事件。
- **接口**：`POST /v1/tasks/{id}/steps/{tool_use_id}/stop` 和 `.../background`，成功 200 `{}`。riftd 记着每个 tool_use_id 对应的 task_id 和它是否在后台、是否结束；发控制请求后等 Claude 应答，最多 10 秒。任务不存在、这一步不存在 404；这一步已结束、Agent 进程已退出 409；已经在后台再转后台、没有 task_id 的步骤单独终止、Agent 不支持（agy、测试桩）400；Claude 回 `error` 或 `backgrounded:false`、超时 502，错误信息原样带 Claude 的原因。远程走 `auth.Remote`，和整轮停止同一条规则（目前只有设备主人）；经 `/v1/devices/{id}` 转发同样可用。
- **转到后台成功**后 riftd 自己再追加一条 `task_started`（`background: true`），客户端据此更新状态，不依赖 Claude 是否另外推送。
- **适配器接口**：`agent.StepController`（`StopTask`、`BackgroundTask`）作为可选接口，Claude 会话实现；会话没实现时返回“这个 Agent 不支持单独终止或转到后台”。Claude 适配器开始解析 `control_response`，按 request_id 交给等待中的请求；`interrupt`、`initialize` 仍不等应答。
- **状态推导**（`shared/state.ts` 的 `conversation`）：步骤和子 agent 卡片的 `state` 改为 `running` / `background` / `done` / `error` / `stopped`（运行中 / 后台运行中 / 已完成 / 出错 / 已终止），顺序是：有 `task_finished` 按它的状态；在后台就是后台运行中（后台的“结果”不算完成）；有结果按是否出错；被拒绝算已完成（界面显示拒绝原因而不是状态）；所属子 agent 已经结束而它没有结果算已终止；整轮结束（`turn_done`、中断、出错）时没有结果算已终止，但在后台的步骤、以及后台子 agent 里的步骤不受整轮结束影响。原来 `Step.done` 去掉，整轮中断时子 agent 卡片从“已停止”改称“已终止”。
- **进程生命周期**：任务空闲回收不回收还有后台步骤在跑的进程（否则后台任务会被一起杀掉，界面却一直显示后台运行中），到点后重新计时；进程退出时，仍在后台的步骤由 riftd 补一条 `task_finished`（`stopped`，“Claude Code 已退出，后台任务随之结束”）。
- **桌面端**：每个步骤行、子 agent 卡片、抽屉顶部显示状态文字（运行中 / 后台运行中带转圈，已完成打勾，后台、出错、已终止用对应颜色）；运行中的命令（Bash）和子 agent 右侧有“终止”“转到后台”，已在后台的只有“终止”；折叠的步骤组有运行中的步骤时标题右侧显示“N 个运行中”（取代原来的“第 N 步”）；失败时窗口底部提示“没能终止：原因” / “没能转到后台：原因”。子 agent 卡片从一个按钮改成卡片里放打开按钮和操作按钮。整轮停止按钮不变。

## 原因与取舍

- 用 tool_use_id 作为接口路径：客户端只认识 tool_use_id；task_id 只在 riftd 和 Claude 之间用，`agent_task_id` 写进事件只为排查。
- 不等 Claude 推 `task_updated` 判断是否转到后台：它的格式没有在测试里验证过，控制请求的应答是确定的。
- 不做乐观更新：状态只在 riftd 事件到达后变，失败时界面不会闪回。

## 影响

- 这些控制请求、system 消息的格式只按 Claude Code 程序里的字符串实现，假 Agent `fakeclaude` 的 `[[longtask ...]]` 场景照此模拟；真实 Claude 未在测试里验证，需要负责人在实际任务里点一次确认（特别是前台命令有没有 `task_started`、终止后是否推 `task_notification`、后台任务结束后 Claude 是否自己开始新的一轮）。
- 手机端的状态和按钮和反馈 #5 一起做；手机端目前只用 `feed`，不受 `Step` 字段变化影响。
- riftd 重启时不会给上次仍在后台的步骤补 `task_finished`（进程随 riftd 退出时已经补过；只有 riftd 被强杀才会留下“后台运行中”）。
