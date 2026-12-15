# 0064 输入框支持图片和文件附件（第一期：后端与桌面端）

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：重要（提前实施原定 V1.1 的 F27，及新增任务附件目录只读例外，负责人 2026-12-15 确认）｜ 补充需求 F27、决策 0062

## 背景

需求 F27（给任务发附件）原排在 V1.1；日常使用中向 Agent 粘贴截图或传日志文件是高频刚需，因此分两期提前落地：第一期做完后端底座（协议、存储、接口、转发、Claude 适配）和桌面端，第二期补齐手机端。

## 决定

- **两步式上传、只增不改协议**（不升 `protocol.Version`，`shared/types.ts` 同步）：
  - `POST /v1/attachments`：新建任务前上传到执行设备暂存区，返回轻量 `AttachmentRef`（`id`、`name`、`mime`、`size`、`kind`）；建任务时经 `CreateTaskRequest.attachment_ids` 校验归属后原子移入任务目录。
  - `POST /v1/tasks/{id}/attachments`：已有任务上传；发消息时经 `SendMessageRequest.attachment_ids` 关联。
  - `GET /v1/tasks/{id}/attachments/{aid}`：按需返回原始字节，带 `Content-Type`、`X-Content-Type-Options: nosniff` 和 `Content-Security-Policy: default-src 'none'; sandbox`。
  - 事件流（`Event.attachments`）和排队记录（`QueuedMessage.attachments`）只存轻量元数据，不把二进制或 base64 写进事件表和 SSE；跨设备走现有 `/v1/devices/{id}/...` 转发，上传路由独立限流（不放宽 JSON `decode()` 的 1 MiB 限制），写转发响应头超时提高到 2 分钟。
- **体积、数量与生命周期**：
  - 单张图片上限 5 MiB，普通文件上限 20 MiB，单条消息最多 5 个附件，拒绝空文件；支持仅发附件不写文字（新建任务兜底标题取「图片：/附件：+ 文件名」）。
  - 落盘位置为执行设备 `<data-dir>/attachments/<task_id>/<att_id>-<safe_name>`（目录 0700、文件 0600），不写入项目工作目录，不污染 git 状态；新建前暂存目录 `<data-dir>/attachments/_staging/<owner_key>/` 30 分钟 TTL 自动清理；撤回排队消息时清理未被事件引用的附件；换账号 `Purge` 清空整个 `attachments/` 目录。
- **安全与分享隔离**：
  - 文件名剥离路径和危险字符，读写经 `os.Root` 与 `EvalSymlinks` 校验防穿越。
  - 任务级上传和读取走 `canRead(p, t)`：分享用户只能访问自己任务的附件，设备主人也不可读分享用户任务的附件；暂存区按上传者归属校验，不可跨用户认领。
  - 权限策略仅对 `Read` 工具开放一条极窄的只读例外：允许读取**当前任务自己**的 `<data-dir>/attachments/<task_id>/` 目录下的直接普通文件；`Write`/`Edit`/跨任务/符号链接跳出/`~/.rift` 凭证文件一律拒绝。
- **Agent 双轨透传**（`agent.Session.Send` 改接 `agent.UserInput`）：
  - Claude Code：真实 PNG / JPEG / GIF / WebP 且 ≤ 5 MiB 直接编码为 Anthropic `stream-json` 的 `image` base64 content block 写入 stdin；其余文件（PDF、日志、代码、配置、超大或其他格式图片等）在 `text` block 中附带 `[附带文件]` 绝对路径清单，由 Agent 按需调用 `Read` 读取。
- **桌面端**：新建任务和任务对话输入框支持点击回形针选文件（主进程 `dialog.showOpenDialog`，渲染进程不接触任意本地路径）、剪贴板粘贴图片/文件、拖拽文件入输入框；提供待发送预览条、消息气泡图片缩略图 + 灯箱预览、文件胶囊 + 文本预览；全部图片继续使用 `data:` URL，不放宽渲染进程 CSP（`img-src 'self' data:`）。

## 影响

`internal/protocol`、`internal/store`（迁移 7）、`internal/tasks`、`internal/api`、`internal/devices`、`internal/agent`、`internal/agent/claude`、`cmd/riftd`、`test/fake-agents/fakeclaude`、`shared/`、`desktop/`；手机端在第二期复用同一套后端接口与 `shared/` 类型。
