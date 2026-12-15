# Agent 主动交付图片、回答里的路径和网址可点击 技术方案

> 更新：2026-12-15
> 状态：已完成
> 里程碑：不属于单独里程碑，接在 [agent-images.md](agent-images.md)（决策 0065）之后；负责人 2026-12-15 要求实现，并参考 Cindy 的做法（只借鉴设计，不拷代码）

## 1. 目标与演示场景

- Agent 生成了一张图（项目里或 Claude Code 的临时目录里），调用 Rift 提供的工具“发给用户”，回答里直接显示这张图；手机以外的任何设备、分享用户自己的任务都能看到。
- Agent 回答里提到 `internal/api/api.go:42`、`docs/`、`[入口](cmd/riftd/main.go)` 或 `` `desktop/src/App.tsx` ``，点击就在右侧栏文件浏览器里打开这个文件或文件夹。
- 回答里的 `http://localhost:5173` 点击在右侧栏内置浏览器打开；其他网址或按住 Cmd 点击，用系统浏览器打开。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| ML-1 | `send_image` 工具 | Claude Code 启动时带上 Rift 的 MCP 工具；调用 `send_image(path)` 后图片存进任务附件，返回 `rift-attachment://<id>` 和使用说明；不需要用户批准 |
| ML-2 | 交付范围 | 和任务的 `Read` 同一套判断：设备主人的任务是工作目录白名单加 Claude Code 临时目录（`/tmp/claude-<uid>` 及系统临时目录下的同名目录）；分享用户的任务只有当前分享给他的目录。其他位置、不是图片（只收 png/jpeg/gif/webp）、超过 5 MiB、符号链接跳出范围的都拒绝，并把原因告诉 Agent |
| ML-3 | 令牌 | 每个任务一个随机令牌，只在内存和 0600 的 MCP 配置文件里；接口只在本地 socket 上，令牌不对或任务不存在返回 404；令牌不进日志、SQLite 和错误信息 |
| ML-4 | 回答里显示交付的图片 | Markdown 图片地址是 `rift-attachment://<id>` 时经附件接口读取显示，点击打开大图预览；不是本任务的附件显示替代文字 |
| ML-5 | 路径识别 | Markdown 链接、行内代码、纯文本三种来源；支持相对路径、项目内绝对路径、`file://`、`:行号`、`:行:列`、`#L行号`、末尾 `/` 的目录；排除网址、`~/`、项目外路径、没有 `/` 又没有扩展名的词 |
| ML-6 | 存在才可点 | 经 riftd 列出父目录确认文件或目录存在才显示成链接；读不到（不是设备主人、离线、不存在）保持普通文字；同一目录只列一次 |
| ML-7 | 点击路径 | 打开右侧栏文件浏览器：文件进入预览并滚到对应行，目录展开到这一层 |
| ML-8 | 点击网址 | 本机任务里的本机网址（`localhost`、`*.localhost`、`127.*`、`[::1]`、`0.0.0.0`）在右侧栏浏览器打开；其他网址、其他设备上的任务、按住 Cmd/Ctrl/Shift 点击用系统浏览器 |

### 不做的事

- 手机端（随附件第二期）。
- 按文件名在项目里搜索（Cindy 会在项目里按路径后缀找文件）：Rift 只认能直接对上的路径，不新增搜索接口。
- 交付视频、音频和其他文件。
- 项目外路径的点击（Cindy 会在 Finder 里显示）。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant T as tasks.Manager
  participant C as claude
  participant S as riftd mcp（子进程）
  participant A as riftd 本地 socket
  T->>T: 生成任务令牌，写 <data-dir>/agent-tools/<task>.json（0600）
  T->>C: 启动，带 --mcp-config <文件>
  C->>S: 启动 MCP 服务（stdio），环境变量带令牌
  C->>S: tools/call send_image {path}
  S->>A: POST /v1/agent/images（Bearer 令牌）{path}
  A->>T: PublishImage：按令牌找任务、检查范围、存附件
  A-->>S: {url: rift-attachment://a_x, attachment}
  S-->>C: 工具结果文字（含地址和用法）
  C-->>T: 回答 ![说明](rift-attachment://a_x)
```

### 3.2 协议和接口变更

- `protocol.PublishImageRequest{path}`、`protocol.PublishImageResponse{url, attachment}`，只增不改，不升 `protocol.Version`；`shared/types.ts` 同步。
- `POST /v1/agent/images`：只挂在本地监听上（`Services.Remote` 为 false 时）；`Authorization: Bearer <令牌>`；200 返回 `PublishImageResponse`，400 路径或文件不合规（中文原因），404 令牌无效，413 图片太大。
- MCP 工具：服务名 `rift`，工具 `send_image`，Claude Code 里的全名 `mcp__rift__send_image`；参数 `path`（绝对路径或相对项目的路径）、`alt`（可选，图片说明）。

### 3.3 数据存储

- 不加迁移；图片复用附件表和 `<data-dir>/attachments/<task_id>/`。
- 新目录 `<data-dir>/agent-tools/`（0700），每个任务一个 MCP 配置文件（0600），启动 Agent 时重写；换账号清空数据时一起删除。令牌只在内存，riftd 重启后旧文件里的令牌失效。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | 两个请求/响应类型 |
| `internal/agenttools`（新） | 最小的 MCP stdio 服务（initialize、tools/list、tools/call、ping），只用标准库；和 Agent 引擎无关，所以不放进 `agent/claude` |
| `cmd/riftd` | `riftd mcp --socket` 子命令，回调本地 socket；`up` 把自己的路径和 socket 交给 tasks |
| `internal/agent` | `SessionSpec.ToolsConfig`（MCP 配置文件路径） |
| `internal/agent/claude` | 有配置时加 `--mcp-config` |
| `internal/tasks` | 任务令牌、写配置文件、`PublishImage`（范围检查、存附件） |
| `internal/api` | 本地专用的 `POST /v1/agent/images` |
| `internal/policy` | `mcp__rift__send_image` 任何模式都直接放行，算受限工具（分享用户可用；范围由 riftd 检查） |
| `test/fake-agents/fakeclaude` | 读 `--mcp-config`，按配置启动 MCP 服务并调用 `send_image` |
| `desktop/src/Markdown.tsx` | `rift-attachment://` 图片；路径链接、行内代码路径、网址点击 |
| `desktop/src/pathlinks.ts`（新） | 纯函数：纯文本里找路径、解析行号、换算项目路径、判断本机网址、remark 插件（不引入新依赖） |
| `desktop/src/panels/*` | 文件浏览器和浏览器面板接收“打开这个路径/网址”的请求 |
| `desktop/src/TaskView.tsx` | 提供上下文：存在性检查、打开路径、打开网址 |

### 3.5 安全

- 凭证：不涉及模型请求；MCP 子进程只拿到任务令牌和 socket 路径。
- 令牌：随机 32 字节，只在内存和 0600 文件；接口只在本地 socket，tailnet 上没有这个路由；日志只记任务 id。
- 分享规则：分享用户的任务只能交付项目目录里的图片，和它能 `Read` 的范围一致；交付出的图片按附件规则只有任务所属的人能看。
- 文件读取：先 `EvalSymlinks` 得到真实路径再检查范围，打开后用 `os.SameFile` 确认没被换掉；只收嗅探出的栅格图片。
- 渲染：图片仍是 `data:` URL，CSP 不变，网络图片不加载；路径点击只经现有的只读文件接口（只给设备主人，0056）。

### 3.6 失败和边界情况

- riftd 重启或令牌失效：工具返回错误文字，Agent 可以告诉用户；不影响任务。
- Agent 没把地址写进回答：图片只在这一步的结果里出现（地址文字），用户看不到图片——靠工具说明引导。
- 父目录列表被截断（超过 500 项）：找不到就当不存在，不显示成链接。
- 路径在回答流式输出中被截断：Markdown 重新渲染时重新识别。
- 浏览器面板只支持本机任务：其他设备上的任务点本机网址走系统浏览器（打开的是这台电脑的地址，和以前一样）。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e |
|---|---|---|---|
| ML-1/2/3 | `agenttools`：协议往返、未知方法、工具出错；tasks：项目内成功、临时目录（主人成功 / 分享用户拒绝）、项目外、符号链接跳出、非图片、过大、错误令牌；policy：放行和受限 | 编译真实 riftd，假 claude 经 MCP 调 `send_image`，回答里的地址能取回字节；tailnet 上没有这个接口 | 回答里显示交付的图片 |
| ML-4 | Markdown：`rift-attachment` 图片 | — | 同上 |
| ML-5 | `pathlinks`：表驱动的识别和换算用例 | — | — |
| ML-6/7 | 存在性加载器：缓存、失败 | — | 点击路径打开文件预览；不存在的路径不可点 |
| ML-8 | 本机网址判断、修饰键 | — | 点击 localhost 打开浏览器面板 |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 交付范围 | 重要（安全） | 负责人确认：项目内 + Claude Code 临时目录；分享用户只限项目内（自定，和 Read 范围一致） | 0066 |
| 2 | 纯文本路径识别 | 一般 | 负责人确认：识别，确认存在才可点 | 0067 |
| 3 | 是否拷贝 Cindy 代码 | 重要（外部代码） | 负责人确认：不拷，参考规则自己写 | 0066、0067 |
| 4 | 新增本地接口和 MCP 子命令 | 重要（新接口、令牌） | 负责人 2026-12-15 要求实现；方案按本文 | 0066 |
| 5 | 新包 `internal/agenttools` | 一般 | 自定：MCP 服务和引擎无关，现有包放不下 | 0066 |

## 6. 对长期文档的影响

- 决策 0066、0067；`docs/design/` 无对应文档需要改。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-15 | 初稿 |
| 2026-12-15 | 实现完成：交付范围按实现写明“与 Read 同一套判断”（主人是白名单而不只是项目目录）；扩展名至少含一个字母；中键点击也走系统浏览器 |
