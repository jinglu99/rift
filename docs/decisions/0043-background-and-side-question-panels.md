# 0043 后台任务面板和侧边追问面板

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：负责人反馈 #19 第 2 批（方案 O，已确认）

## 背景

决策 0039 的右侧栏里，“后台任务”和“新建侧边追问”两个面板一直置灰。决策 0038 已经能显示每一步是否在后台、能单独终止，但看不到后台命令的输出；也没有办法在不打断主任务的情况下问一个和它有关的问题。

Claude Code（取自 2.1.336 程序本身，stream-json 模式）提供两个控制请求：

- `get_task_output {task_id}`：应答 `{output, total_bytes, truncated}`，`output` 是命令写出的最后 8 KiB（UTF-8，可能带终端转义序列）。只读，不触发模型轮次；运行中可以反复读，结束后还能读。只认命令（shell）和 Monitor 任务；子 agent 和不认识的 id 都回 `get_task_output: no shell or Monitor task with that task_id in this session`，连接不支持时回 `get_task_output is not available on this connection`。
- `side_question {question, history?: [{question, response}]}`：应答 `{response: string|null, synthetic: bool, ...}`，不流式，期间推 `system/control_request_progress`。Claude 用同一账号另起一次没有工具、只答一轮的模型请求，从主对话当前的上下文出发；不写进主对话、不打断正在进行的一轮。print 模式下 Claude 不记追问历史，调用方要自己带 `history`。

## 决定

- **读后台输出**：新增 `GET /v1/tasks/{id}/steps/{tool_use_id}/output`，riftd 用这一步的 task_id 发 `get_task_output`，最多等 10 秒，应答原样转成 `protocol.StepOutput`（`output`、`total_bytes`、`truncated`）。任务或这一步不存在 404；Claude Code 进程已退出 409；这一步没有 task_id、Agent 不支持 400；Claude 拒绝或超时 502，错误信息带 Claude 的原文。`task_finished` 里的 `output_file` 仍然不读——riftd 不按 Claude 给的路径读本机文件。
- **侧边追问用查询接口，不用事件**：`POST /v1/tasks/{id}/side-questions {question}` 立即回 202 和一条 `pending` 记录，riftd 在后台发 `side_question`（最多等 5 分钟），回答或失败写回记录；`GET /v1/tasks/{id}/side-questions` 返回这个任务全部追问，最早的在前。客户端在有 `pending` 时轮询。原因：经 `/v1/devices/{id}` 转发时等应答头最多 30 秒，回答常常更久；用查询接口也不往任务事件日志里写任何东西，主对话完全不受影响。
- **追问的规则**：每个任务同时只能有一个没答完的追问（409）；每次带上最近 10 条已回答的追问作为 `history`；`response` 为空、`synthetic: true` 都算没有回答。Claude Code 进程没在跑（任务空闲被回收、riftd 重启后）时回 409“任务空闲时无法追问”，不自动拉起进程——这样最简单，也不会改动主任务的状态；用户给任务发一条消息让它继续后再问。有追问在答时空闲回收不杀进程。riftd 启动时把上次没答完的追问标为失败。
- **存储**：SQLite 迁移 3 新增 `side_questions` 表（`id`、`task_id`、`question`、`answer`、`status`：`pending` / `answered` / `failed`、`error`、`created_at`、`answered_at`），`task_id` 外键 `ON DELETE CASCADE`，以后删任务时一起删。迁移只增不改。
- **`control_request_progress`**：Claude 推的这条 system 消息被当作静默消息丢弃，不进事件日志。
- **鉴权**：三个接口都经 `auth.Remote`，和其他任务接口同一条规则（目前只有设备主人）；经转发同样可用。
- **协议**：`internal/protocol` 只新增 `StepOutput`、`SideQuestion`、`SideQuestionStatus`、`AskSideQuestionRequest`，同步 `shared/types.ts`，不升 `protocol.Version`。没有新事件类型。
- **桌面端**：
  - “后台任务”面板列出本任务（包括子 agent 里）转到后台或在后台启动过的命令和子 agent：说明、运行状态（`RunStatus`）、开始时间（`tool_call` 事件的时间），运行中的有“终止”（决策 0038 的接口）。点命令进去看输出，按纯文本显示，被截断时说明只显示最后 8 KB；运行中每 2 秒读一次，窗口看不见时不读，结束后再读一次；读不到时显示“读不到输出：原因”。点子 agent 跳到子 agent 面板看它的对话（`get_task_output` 读不了子 agent）。标签上的数字是条数。
  - 输入框上方列出**正在运行**的后台任务（2026-12-23 负责人要求）：每个一行，有说明、开始时间和“终止”，点开在右侧看它的输出（子 agent 看它的对话）；最多 3 行，其余收成“还有 N 个”，点开看全部；结束的不显示。
  - “侧边追问”面板：问答列表加输入框；没答完时显示“思考中”、输入框不能再提问，面板打开时每 1.5 秒查一次；失败显示“没有回答：原因”；不能提问的原因显示在输入框下方，输入的问题保留。标签不显示数字。添加面板页里的名称从“新建侧边追问”改为“侧边追问”，和标签一致。
  - `shared/state.ts` 的 `Step`、`AgentCard` 新增 `background`（在后台跑过）和 `startedAt`，只在后台跑过时设置。

## 原因与取舍

- 只经 Claude 读输出而不读 `output_file`：路径来自 Agent，按它读文件等于让 Agent 指定 riftd 读本机任意文件；Claude 给出的最后 8 KiB 对“看看后台跑到哪了”已经够用。
- 不把追问做成事件：事件日志是主对话的唯一来源，手机端和旧客户端都会按它渲染；追问写进去就要所有客户端学会跳过它。
- 进程没在跑时不拉起：拉起要恢复会话、占用 Agent 进程、改任务状态，和“不影响主任务”冲突。

## 影响

- 这两个控制请求的格式只按 Claude Code 程序里的字符串实现，假 Agent `fakeclaude` 照此模拟；真实 Claude 未在测试里验证，需要负责人在实际任务里试一次（特别是 print 模式下追问是否真的不进主对话、主任务正在一轮中时追问是否正常、`synthetic` 何时为 true）。
- 侧边追问是同一账号的另一次模型请求，会用掉额度，但不计入任务的用量。
- 手机端暂不提供这两个面板。
