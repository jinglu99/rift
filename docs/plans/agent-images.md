# 对话页显示 Agent 返回的图片 技术方案

> 更新：2026-12-15
> 状态：已完成
> 里程碑：不属于单独里程碑，是附件功能（F27，决策 0064）的补充；负责人 2026-12-15 选定范围“本地图片 + 工具结果图片”

## 1. 目标与演示场景

对话页里，用户上传的图片已经能显示（决策 0064）。本次让 Agent 返回的图片也能看到：

- Agent 用 `Read` 读了一张图，或者工具（如浏览器截图类 MCP）返回了图片：展开这一步就能看到缩略图，点开看大图。
- Agent 的回答里写了 `![效果图](./out/shot.png)` 或项目内的绝对路径：回答里直接显示这张图。
- 回答里的网络图片（`https://...`）仍不加载，只显示替代文字。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| IMG-1 | 工具结果里的图片落盘 | F27 | Claude Code 的 `tool_result` 里有 `image` 块（base64，png/jpeg/gif/webp，≤ 5 MiB）时，riftd 把它存进任务附件目录，这条 `tool_result` 事件的 `attachments` 带上引用；事件表和 SSE 里没有 base64 |
| IMG-2 | 步骤里显示工具结果图片 | F27 | 桌面端展开这一步，结果文字上方显示缩略图，点击打开现有的大图预览 |
| IMG-3 | 回答里的本地图片 | F27 | Markdown 图片地址是相对路径、项目内的绝对路径或 `file://` 项目内路径时，经文件浏览器接口读取并显示；读不到（不在项目内、不是图片、太大、不是设备主人、设备离线）时显示替代文字 |
| IMG-4 | 网络图片仍不加载 | — | `http(s)://`、`data:` 等地址只显示替代文字，渲染进程不发任何网络请求 |

### 不做的事

- 手机端（随附件第二期一起做）。
- 网络图片的“点击加载”。
- 回答里引用任务附件目录（`~/.rift/.../attachments/...`）的图片：路径不在项目内，按 IMG-3 规则显示替代文字。
- agy 引擎（还不支持）。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant C as claude（stdout）
  participant P as claude 适配器 parse
  participant M as tasks.Manager
  participant D as 桌面端
  C->>P: user 消息，tool_result.content 含 image 块
  P->>M: Event{tool_result, Text, Images(仅内存)}
  M->>M: 解码、校验、写入 attachments/<task>/，登记 SQLite
  M->>D: Event{tool_result, Text, attachments:[ref]}（存库并推送）
  D->>M: GET /v1/tasks/{id}/attachments/{aid}（已有接口）
```

回答里的本地图片：桌面端 Markdown 的 `img` 渲染器把地址换算成相对项目根的路径，经已有的 `GET /v1/tasks/{id}/files/content?path=` 读取（返回 base64），用 `data:` URL 显示。

### 3.2 协议和接口变更

- `protocol.Event.attachments` 现有字段，语义扩展为“也出现在 `tool_result` 事件上”。只增不改，不升 `protocol.Version`；`shared/types.ts` 只改注释。
- `protocol.Event` 加 `Images []InlineImage` `json:"-"`：适配器交给任务管理器的内存数据，不序列化、不进存储、不出现在任何接口里。`InlineImage{MIME string; Data []byte}`。
- 不新增 HTTP 接口：工具结果图片走已有的附件读取接口（分享用户可读自己任务的附件）；回答里的本地图片走已有的文件内容接口（只给设备主人）。

### 3.3 数据存储

- 不加迁移：复用 `attachments` 表和 `<data-dir>/attachments/<task_id>/` 目录（目录 0700、文件 0600）。`owner_key` 记任务创建者。
- 文件名 `image-<n>.<ext>`（n 为这条结果内的序号）。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `InlineImage` 类型、`Event.Images`（`json:"-"`） |
| `internal/agent/claude` | `parse.go` 从 `tool_result.content` 里取 `image` 块（base64 解码失败的丢弃），放进 `Event.Images` |
| `internal/tasks` | `handle` 处理 `tool_result` 时调用新函数 `saveResultImages`：嗅探真实格式只收 png/jpeg/gif/webp，单张 ≤ 5 MiB，每条结果最多 5 张；经 `saveAttachment` 写盘；清空 `Images` 后再 `emit` |
| `test/fake-agents/fakeclaude` | 增加一个返回图片工具结果的场景 |
| `shared/state.ts` | `conversation` 和 `feed` 的工具步骤带 `attachments` |
| `desktop/src/TaskView.tsx` | 步骤展开后显示工具结果图片（复用 `MessageAttachments` 和灯箱） |
| `desktop/src/Markdown.tsx` | `img` 渲染器：本地路径经上下文提供的读取函数显示，其他地址保持替代文字 |
| `desktop/src/mdimage.ts` | 纯函数：把图片地址换算成相对项目根的路径，不在项目内返回空 |

### 3.5 安全

- 凭证和模型请求不受影响。日志和错误信息里不打印图片内容。
- 远程访问仍经 `auth.Remote`；工具结果图片的读取用 `canRead(p, t)`，分享用户只能看自己任务的图片；回答里的本地图片走只给设备主人的文件接口，分享用户看到替代文字。
- 路径换算只在桌面端做“项目内”判断，真正的边界仍是 riftd 的 `openInProject`（`os.Root` + 符号链接检查）。换算结果含 `..` 跳出项目根的一律不请求。
- 渲染进程 CSP 不变（`img-src 'self' data:`）；图片都是 `data:` URL，网络图片不加载。只接受嗅探出的栅格格式，SVG 不从工具结果落盘。

### 3.6 失败和边界情况

- base64 坏掉、格式不支持、超过 5 MiB、超过 5 张：跳过这张图，文字结果照常记录；跳过的张数不报错（Agent 已经拿到了原图）。
- 写盘或登记失败：记日志，事件照常发出、不带这张图的引用，不中断任务。
- 回答流式输出中，图片地址还没写完：`react-markdown` 只在语法完整后产出 `img`；同一地址的读取结果按任务缓存，重复渲染不重复请求。
- 读取失败（设备离线、不是主人、文件太大、不是图片）：显示替代文字，不弹错误。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| IMG-1 | parse：图片块取出、坏 base64 丢弃、纯文字结果不受影响；tasks：落盘并带引用、Images 不进存储、非栅格 / 超大 / 超数量跳过、读取接口能取回 | 假 claude 返回图片结果，经 API 取事件和附件字节；分享用户读别人任务的结果图片被拒 | — |
| IMG-2 | `conversation` 的步骤带 attachments | — | e2e：展开步骤看到缩略图、点开灯箱 |
| IMG-3 | `mdimage`：相对路径、项目内绝对路径、`file://`、跳出项目、网络地址、空地址 | — | e2e：回答里的项目图片显示出来 |
| IMG-4 | `mdimage` 对网络地址返回空 | — | e2e：网络图片只显示替代文字 |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 修改决策 0031 中“图片只显示替代文字”，回答里的本地图片改为显示 | 重要 | 负责人确认：2026-12-15 选方案 2 | 0065 |
| 2 | 工具结果图片落盘到附件目录，`tool_result` 事件带 `attachments` | 重要（协议语义扩展） | 负责人确认：同上 | 0065 |
| 3 | 内存字段放在 `protocol.Event` 上用 `json:"-"`，而不是改 `Session.Events()` 的类型 | 一般 | 自定：改动最小，字段不出现在任何线上格式里 | 0065 |
| 4 | 每条结果最多 5 张、单张 5 MiB | 一般 | 自定：和上传上限一致 | 0065 |

## 6. 对长期文档的影响

- 新增决策 0065，部分取代 0031（Markdown 图片一条）。
- `docs/decisions/0064-input-attachments.md` 不改；0065 里写明是它的补充。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-15 | 初稿；实现完成，分享用户的拒绝用例放在 `internal/api/attachments_test.go` |
