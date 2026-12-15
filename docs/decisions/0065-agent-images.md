# 0065 对话页显示 Agent 返回的图片

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：重要（修改 0031 的 Markdown 图片规则、扩展 `tool_result` 事件语义，负责人 2026-12-15 确认范围） ｜ 补充决策 0064，部分取代 0031 ｜ 方案：[plans/agent-images.md](../plans/agent-images.md)

## 背景

决策 0064 之后，用户上传的图片能在对话里显示，Agent 返回的图片仍看不到：工具结果里的图片在 claude 适配器解析时只取文字就丢了；回答里的 Markdown 图片按 0031 只显示替代文字。

## 决定

- **工具结果图片**：
  - claude 适配器从 `tool_result.content` 里取出 `image` 块（`source.type = base64`），解码后放在 `protocol.Event.Images`。这个字段是 `json:"-"`，只在适配器和任务管理器之间的内存里传，不进存储、不出现在任何接口里。
  - 任务管理器发出事件前把图片写进任务附件目录（复用 0064 的 `saveAttachment`、`attachments` 表和 `<data-dir>/attachments/<task_id>/`），文件名 `image-<n>.<ext>`，`owner_key` 记任务创建者；事件改带 `attachments` 引用。`Event.attachments` 字段本来就有，只是多了一种出现的位置，所以不升 `protocol.Version`。
  - 只收嗅探出的 png / jpeg / gif / webp；单张最多 5 MiB，每条结果最多 5 张；不合规的跳过，文字结果照常记录。写盘失败只记日志、不中断任务。
  - 读取走已有的 `GET /v1/tasks/{id}/attachments/{aid}`，权限和上传的附件一样（`canRead`）。
  - 桌面端在展开的步骤里、结果文字上方显示缩略图，点击用 0064 的大图预览。
- **回答里的图片**（取代 0031 中“图片只显示替代文字”一条）：
  - 地址是相对路径（相对项目根）、项目内的绝对路径或指向项目内的 `file://` 时，桌面端换算成相对项目根的路径，经已有的 `GET /v1/tasks/{id}/files/content` 读取，用 `data:` URL 显示。这个接口只给设备主人，分享用户和读取失败时都显示替代文字。
  - `http(s)://`、`data:` 等其他地址仍只显示替代文字，渲染进程不发网络请求；CSP 不变。
  - 换算结果跳出项目根的不请求；真正的边界仍是 riftd 的 `openInProject`。
- 手机端随附件第二期再做。

## 原因与取舍

- 工具结果图片落盘而不是直接放进事件：和 0064 一样，事件表和 SSE 只放轻量引用，回放和多设备转发不会被几 MB 的 base64 拖慢。
- 内存字段放在 `protocol.Event` 上，而不是改 `Session.Events()` 的元素类型：改动最小，所有适配器和测试的事件通道不用动；`json:"-"` 保证它不出现在线上格式里。
- 回答里的本地图片不另开接口：文件浏览器的读文件接口已经做了项目边界、符号链接、大小和图片格式的检查（0056），复用它最稳妥。代价是分享用户看不到这类图片，和他们不能浏览项目文件的规则一致。
- 网络图片继续不加载：自动加载会让渲染进程按 Agent 输出的地址联网，泄露访问记录，也可能被用来追踪。

## 影响

`internal/protocol`、`internal/agent/claude`、`internal/tasks`、`test/fake-agents/fakeclaude`、`shared/state.ts`、`shared/types.ts`（注释）、`desktop/src/Markdown.tsx`、`desktop/src/TaskView.tsx`。
