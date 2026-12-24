# 0066 Agent 经 MCP 工具把图片交付给用户

> 日期：2026-12-15 ｜ 状态：生效（格式限制被 [0079](0079-mentioned-image-previews.md) 放宽，另收 SVG） ｜ 级别：重要（新增本地接口、任务令牌和 MCP 子命令；交付范围涉及安全，负责人 2026-12-15 确认） ｜ 补充决策 0064、0065 ｜ 方案：[plans/agent-media-links.md](../plans/agent-media-links.md)

## 背景

决策 0065 只能显示工具结果里的图片和回答里项目内的图片。Agent 在临时目录生成的图、分享用户的任务里的图都显示不了。Cindy 的做法是给 Agent 一个“交付图片”的工具，宿主保管图片，回答里只写受管地址。负责人要求照这个思路做，只借鉴设计、不拷 Cindy 的代码。

## 决定

- **工具**：riftd 自带一个最小的 MCP stdio 服务（`riftd mcp --socket <路径>`，实现在新包 `internal/agenttools`，只用标准库），服务名 `rift`，工具 `send_image(path, alt?)`。tasks 在启动 Agent 前为任务写 `<data-dir>/agent-tools/<task>.json`（目录 0700、文件 0600），claude 适配器加 `--mcp-config <文件>`；不加 `--strict-mcp-config`，用户自己的 MCP 服务照常可用。
- **回调**：MCP 子进程经本地 socket 调 `POST /v1/agent/images`（`Authorization: Bearer <任务令牌>`）。令牌每个任务一个、随机 32 字节、只在 riftd 内存和这个 0600 文件里；接口只挂在本地监听上，tailnet 上不存在；令牌无效回 404。
- **范围**：路径相对项目解析，`EvalSymlinks` 后检查，和这个任务的 `Read` 用同一套判断（`tasks.taskAllows`）：设备主人的任务是工作目录白名单，再加 Claude Code 的临时目录（`/tmp/claude-<uid>`、系统临时目录下的 `claude-<uid>`）；分享用户的任务只有当前分享给他的目录，取消分享后立即失效，不含临时目录。设备主人的对话按 [0115](0115-owner-reads-outside-allowlist.md) 不检查白名单；借用其他设备的 Agent 时，对话在上述范围之外只多放行自己的文件夹（2026-12-24 补上，之前漏了对话，对话文件夹里的图片发不出去）。只收嗅探出的 png / jpeg / gif / webp，最多 5 MiB；打开后用 `os.SameFile` 确认文件没被换掉。
- **存储和显示**：存成任务附件（复用 0064 的 `saveAttachment`），返回 `rift-attachment://<附件 id>`。桌面端 Markdown 图片遇到这种地址经附件接口读取、用 `data:` URL 显示，点击打开大图预览；权限沿用附件规则，跨设备照常转发。
- **权限策略**：`mcp__rift__send_image` 在任何权限模式下直接放行，并算作受限工具（分享用户可用），范围检查由 riftd 负责。
- **工具说明**：告诉 Agent 发图要调用这个工具，自己看图不等于发给用户，回答里用返回的地址嵌入一次，不要只说“已发送”或只给本机路径。
- **换账号**：`Purge` 删除 `agent-tools/` 并作废所有令牌；riftd 重启后旧文件里的令牌也失效，下次启动 Agent 时重写。

## 原因与取舍

- 用 MCP 而不是解析回答里的路径：Agent 明确表达“这张图要给用户看”，临时目录的图也能交付，不用扩大文件浏览接口的范围。
- 回调本地 socket + 任务令牌：MCP 子进程不能直接写 riftd 的 SQLite；本地 socket 本身代表设备主人，必须用令牌把调用限定到它所在的任务，否则分享用户的 Agent 能冒充主人。
- 配置写文件而不是放进命令行参数：令牌不出现在进程列表里。
- 地址指向附件而不是内容哈希：Cindy 的 `cindy-media://` 只要知道哈希就能读，Rift 让读取继续经过任务级的 `canRead`，跨设备和分享规则不用另做。
- 不拷 Cindy 代码：负责人选择只参考规则，避免引入第三方版权声明。

## 影响

`internal/protocol`、`internal/agenttools`（新）、`cmd/riftd`、`internal/agent`、`internal/agent/claude`、`internal/tasks`、`internal/api`、`internal/policy`、`test/fake-agents/fakeclaude`、`shared/types.ts`、`desktop/src/Markdown.tsx`。
