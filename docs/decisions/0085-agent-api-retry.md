# 0085 模型接口重试显示进度，密钥或登录被拒绝时立即结束这一轮

> 日期：2026-12-16 ｜ 状态：生效 ｜ 级别：一般（负责人提出需求，事件形状和判定规则自定） ｜ 来源：第三方供应商试用反馈

## 背景

用户配了第三方模型供应商（智谱 glm）后建任务，页面 3 分钟没有任何反应，最后才报错。Claude Code 调模型接口失败时会自己重试（最多 10 次、指数退避），每次重试在 stream-json 里输出一条 `{"type":"system","subtype":"api_retry","attempt":N,"max_retries":M,"retry_delay_ms":D,"error_status":S|null,"error":"<类别>"}`（Claude Code 2.1.336 的 `SDKAPIRetryMessage`；`error_status` 为 null 表示连接失败、没有响应，`error` 是 `rate_limit`、`server_error`、`authentication_failed` 这类类别）。riftd 原先把它放在 `quietSystem` 里静默丢掉。密钥错了时（401）Claude Code 也照样重试 10 次，白等几分钟。

## 决定

- **新事件 `api_retry`**（`internal/protocol` 的 `EventAPIRetry`，`shared/types.ts` 同步）：只带数字，`retry_attempt`（第几次）、`retry_max`（共几次）、`retry_delay_ms`（下次间隔）、`http_status`（0 或省略表示没有响应）；子 agent 发出的照常带 `parent_tool_use_id`。**不带错误原文，也不带 Claude 的错误类别**：供应商的错误信息里可能回显部分密钥，界面只按状态码说明。
- 事件和其他事件一样写进任务日志，重放时同样能算出提示。
- **显示**（`shared/state.ts` 的 `retryNotice`）：任务在运行中、且最新的 `api_retry` 之后还没有这一轮的其他输出时，显示「模型服务暂时出错（请求太频繁，429），正在第 3/10 次重试…」。状态码说明：没有响应 →「连不上模型服务」，429 →「请求太频繁」，529 →「模型服务太忙」，408 →「请求超时」，401/403 →「密钥或登录被拒绝」，其他 5xx →「模型服务出错」，其余写「状态码 N」。`queue`、`title`、`model`、`plan_mode`、`raw` 不算输出，其余任何事件（文字、工具、错误、回合结束、状态）都让提示消失。桌面端（含网页版）在对话区上方用和“连不上”相同的横条显示，手机端显示在任务状态行下面。
- **密钥或登录被拒绝立即结束**（`internal/agent/claude` 的 `session.screen`）：收到状态码 401 或 403 的 `api_retry` 时——
  - 第三方供应商（`SessionSpec.CustomProvider`）第一次就判失败；订阅登录连续第二次才判失败，因为 Claude Code 遇到第一次 401 会刷新 OAuth 令牌再试，那一次可能成功。中间夹着别的状态码的重试就重新计数。
  - riftd 发一条错误事件，文案和 `assistant.error=authentication_failed` 相同：供应商为「模型服务拒绝了这个密钥，请检查模型供应商设置里的密钥」，订阅为「Claude Code 未登录，请在终端运行 claude 登录后重试」。这条重试本身不再作为 `api_retry` 发出。
  - 像中断按钮那样给 Claude 发 `interrupt`；之后 Claude 再输出的一切（包括它对被中断请求的报错和这一轮的 `result`）都丢掉，不会出现第二条错误。这一轮结束后关掉进程；Claude 不理会中断时，过 `Adapter.AbortGrace`（默认 5 秒）直接关掉。任务管理器看到进程结束、这一轮有错误，把任务置为出错，`last_error` 就是上面那条文案。
  - 下一条消息照常用 `--resume` 启动新进程，用的是那时的密钥（供应商设置改过后立即生效）或登录状态。
- 协议改动只是新增可选的事件类型和字段，旧客户端忽略不认识的事件，`protocol.Version` 不变。
- agy 的 ACP `session/update` 没有重试类的通知，只做 Claude Code。

## 原因与取舍

- 不把错误原文转给界面：Claude 的 `error` 字段目前是固定类别，但不保证以后不变，供应商的报错也可能带密钥片段；状态码已经够解释给不懂技术的用户。
- 判失败后关掉进程而不是保留：供应商密钥在启动时经环境变量交给进程（决策 0083），进程活着就一直用旧密钥。先发 `interrupt` 再关，是为了让 Claude 正常写完对话记录，下次 `--resume` 能接上。
- 不转发这一轮的 `turn_done`、改由进程结束收尾：若先发 `turn_done` 再关进程，用户在两者之间发的消息会送进正在关闭的进程而失败。
- 判失败放在 Claude 适配器而不是任务管理器：401 的含义（OAuth 刷新、`apiKeyHelper`）是 Claude Code 的行为。
- 订阅路径不设置 `ANTHROPIC_BASE_URL`、不转发 OAuth 令牌的约束不受影响（决策 0071）。

## 影响

`internal/protocol/task.go`、`shared/types.ts`、`internal/agent/claude/parse.go`、`internal/agent/claude/claude.go`、`shared/state.ts`、`desktop/src/TaskView.tsx`、`mobile/src/components/task-detail.tsx`；假 Claude 新增 `[[retry <状态码> <次数> [毫秒] [deaf]]]`（`docs/design/testing.md` 已同步）。
