# 0036 输入框斜杠命令

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：负责人反馈“对话输入框不支持斜杠命令”（方案 J）

## 背景

riftd 把输入原样交给 Claude Code，`/cost` 这类命令本来就能执行；缺的是输入框这一侧不知道有哪些命令。Claude Code 的 `initialize` 控制请求会在回复里带上 `commands`（名称、说明、参数提示），而 stream-json 的 `init` 消息因为列出本机 skill、插件和 MCP 服务，被 `internal/agent/claude/parse.go` 的 `quietSystem` 故意丢掉，这一点保持不变。

## 决定

- **接口**：riftd 新增 `GET /v1/commands?agent=<引擎>&workdir=<目录>`，返回 `[protocol.SlashCommand]`（`name` 不带斜杠、`description`、`argument_hint`，同步 `shared/types.ts`）。新增类型和接口只增不改，不升 `protocol.Version`。
- **取法放进 Adapter**：`agent.Adapter` 增加 `Commands(ctx, workdir)`。Claude Code 在该目录启动一个只带 `-p --input-format stream-json --output-format stream-json --verbose` 的短暂进程，只写一条 `initialize`，收到对应 `request_id` 的 `control_response` 后立即杀掉进程；不带 `--session-id`，不发用户消息，不调用模型。Antigravity 返回 `agent.ErrNotImplemented`，接口对它返回 `[]`。
- **缓存和超时**：`tasks.Manager.Commands` 按“引擎 + 目录”在内存里缓存 5 分钟，不写 SQLite；每次取最多等 10 秒。出错不缓存，下次输入 `/` 会重新取。
- **错误**：目录不是绝对路径、不存在或不在白名单 → 400；引擎不认识 → 400；Claude 没装、拒绝 `initialize`、超时 → 502，响应只有“没能取到命令列表”，不带进程输出。
- **权限**：接口和任务接口挂在一起，tailnet 上同样经过 `auth.Remote`，目前只有设备主人能通过；经本机 riftd 转发的 `/v1/devices/{id}/v1/commands` 已加入转发白名单，目录按执行设备自己的白名单检查。命令列表会暴露本机装了哪些 skill 和插件，M6 做分享时被分享用户默认不能拿，要放开另行决定。
- **桌面端**：新建任务和已有任务的输入框，文字是 `/` 加不含空白的名字时弹出列表；第一次输入 `/` 时才按所选执行设备、引擎和目录去取（经 preload 的 `rift.commands`，主进程转给本地 riftd）。过滤不区分大小写：名称前缀匹配在前，名称或说明包含输入的在后，同组保持 Claude 返回的顺序。↑↓ 选择（循环），回车或 Tab 补全成 `/名称 ` 留在输入框，Esc 关闭（直到文字不再以 `/` 开头）；带修饰键的回车（⌘↵ 批准、⇧↵ 换行）不归列表管。取不到时不弹、不提示，原样发送。
- **不过滤命令**：列表以 Claude 返回为准；只能在交互界面里用的命令执行不了时由 Claude 自己的回复说明。

## 原因与取舍

- 按需取而不是打开页面就取：每次取都要起一个 Claude 进程，只有用户真的输入 `/` 才值得；riftd 的 5 分钟缓存让同一目录后续几乎是即时的。
- “模糊匹配”用的是包含而不是子序列：两三个字母的子序列几乎能匹配所有说明，列表反而没法用。
- 不从 `init` 消息里取：那条消息每轮都会出现，且附带更多本机信息；`initialize` 是一问一答，取完就关。

## 影响

- 以后接入新引擎时要实现 `Commands`；不支持就返回 `agent.ErrNotImplemented`。
- 手机端输入框的斜杠命令另做（反馈 #5、#10），用同一个接口。
