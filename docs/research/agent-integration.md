# 接入可行性调研报告

调研日期：2026-12-14
本机版本：Claude Code 2.1.336、agy 1.5.30（均在 `~/.local/bin`）
标注：**[已核实]** = 官方文档、官方源码或本机 `--help` 输出可直接证实；**[推断]** = 来自社区项目或综合判断，需要动手验证。

---

## 1. Antigravity（agy）

### 1.1 可编程接口

| 能力 | 结论 | 来源 |
|---|---|---|
| CLI | 有，`agy` | [已核实] 本机 `agy --help` |
| Headless 模式 | `agy -p`，支持 `--output-format text/json/stream-json`、`--input-format stream-json`（每行一条 NDJSON 消息，每条触发一轮，要求同时使用 stream-json 输出） | [已核实] 本机 `--help`；[CLI reference](https://antigravity.google/docs/cli/reference/) |
| ACP | 内置 `agy acp`，stdio JSON-RPC；带 `--process-per-session`、`--login`、`--dangerously-skip-permissions`、`--sandbox` 等参数 | [已核实] 本机 `agy acp --help`；[ACP 页](https://antigravity.google/docs/cli/acp) |
| 恢复会话 | `--conversation <ID>` / `-r`、`--continue`；`agy conversations list/clean/compact` | [已核实] 本机 `--help` |
| 执行模式 | `--mode accept-edits / auto / plan`；`auto` 需要终端沙箱，企业账号不可用 | [已核实] CLI reference |
| SDK | 未发现官方 SDK | [推断] |
| 其他 | 自带 `agy remote-control`（连接 Google 自家的 Web / 移动端远程控制） | [已核实] 本机 `--help` |

### 1.2 流式事件与权限拦截

- **`-p` 模式无法交给宿主审批**：v1.5.7 起 `agy -p` 默认使用 auto 模式；需要审批的动作会被直接拒绝，只在 stderr 输出提示，进程仍然以 0 退出。文档没有提到类似 Claude Code `can_use_tool` 的宿主回调。[已核实，来源：搜索结果中对 CLI 文档的引用及 [replicas.dev](https://replicas.dev/resources/antigravity-cli)]；stream-json 的消息格式文档没有公开 [已核实]。
- **ACP 才是能做权限审批的通道**：ACP 协议本身定义了 `session/request_permission`（由 Agent 向客户端请求批准）、`session/update` 流式更新、`session/cancel`、`session/load`。agy 实现了 ACP，并且 Zed、JetBrains 能在 IDE 里弹出审批，因此 agy 大概率实现了 `request_permission`。[推断：agy 官方 ACP 页没有列出方法清单，完整指南在 `/docs/ide/extensions/acp`，本次未能读取]
- 社区已有基于 stream-json 的 ACP 桥接：[sibbl/google-antigravity-acp](https://github.com/sibbl/google-antigravity-acp)、[agy-agent-acp](https://npm.io/package/agy-agent-acp)，可以作为解析 stream-json 的参考。

### 1.3 Linux 无界面服务器

- `--mode auto` 文档写明支持 “macOS and Linux” → CLI 有 Linux 版本。[已核实，来源同上]
- 认证方式：
  - `agy login --no-browser`：打印登录 URL，在别的设备上完成授权后把授权码粘贴回来 [已核实，CLI reference]
  - `agy acp --login`：交互式 Google 登录后退出 [已核实，本机 `--help`]
  - `GEMINI_API_KEY` + 设置 `"modelProvider": "gemini"`：直接调用 Gemini API [已核实，CLI reference]
  - Google Cloud 项目登录（`gcp` 设置）[已核实]
- 实际在服务器上跑通的情况未验证。[推断：可行]

### 1.4 使用条款风险

- 较早的论坛帖子引用 FAQ：消费者订阅**不支持**把 agy 包装进第三方应用 [来源：[Google AI 论坛](https://discuss.ai.google.dev/t/clarifying-headless-agy-cli-usage-with-gemini-subs-not-api/203835)]
- 更新的资料（2026-12 上旬）称条款已修订：允许第三方通过 ACP、子 Agent、`agy -p` 等**官方支持的接口**调用未修改的 agy，但不能复用它的 token [来源：[sharkly.ai](https://sharkly.ai/blog/antigravity-third-party-tools-policy/)]
- [推断] 自用、走 ACP 属于被允许的用法，但应以官方条款原文为准。

### 1.5 PTY 包装

ACP 已经可用，没必要使用 PTY。PTY 的难点在于：TUI 输出需要解析 ANSI 转义序列、审批提示没有结构化格式、版本更新就可能失效。**不建议采用。**

### 1.6 结论

- **Mac**：通过 `agy acp` 接入（riftd 实现一个 ACP 客户端）。权限审批走 `session/request_permission`，恢复会话走 `session/load`。
- **服务器**：大概率可行。用 `agy acp --login` 或 `agy login --no-browser` 完成一次登录，也可以用 `GEMINI_API_KEY`。需要实际验证。
- **待验证**：agy ACP 是否实际实现了 `request_permission` 和 `session/load`；`--process-per-session` 是否适合多任务并发。

---

## 2. Claude Code CLI 接入（Go 子进程）

### 2.1 推荐方式：stream-json + 控制协议（也就是官方 SDK 的方式）

官方 Python/TS SDK 本质上就是启动 CLI 子进程并通过 stdin/stdout 交换 NDJSON。Go 可以完全复刻这套协议。

启动参数 [已核实，来源：[claude-agent-sdk-python `subprocess_cli.py`](https://github.com/anthropics/claude-agent-sdk-python/blob/main/src/claude_agent_sdk/_internal/transport/subprocess_cli.py)、`types.py:2584-2600`]：

```
claude --output-format stream-json --verbose \
       --input-format stream-json \
       --permission-prompt-tool stdio \
       [--include-partial-messages] [--resume <id> | --session-id <uuid>] \
       [--model ...] [--permission-mode ...]
```

`--permission-prompt-tool stdio` 是关键：权限请求不再经过 MCP，而是以 `control_request` 的形式直接从 stdout 发给宿主。

**输出事件**（每行一个 JSON）[已核实，[headless 文档](https://code.claude.com/docs/en/headless)]：
- `system/init`：模型、工具、MCP、`capabilities`（例如 `interrupt_receipt_v1`，可用于检测功能是否支持）
- `assistant` / `user`：消息，`parent_tool_use_id` 用于区分子 Agent 的消息
- `stream_event`：逐 token 增量（需要 `--include-partial-messages`）
- `system/api_retry`、`system/permission_denied` 等
- `result`：每轮结束一条，带 `session_id`、费用、`permission_denials`

**控制协议** [已核实，来源：[`query.py`](https://github.com/anthropics/claude-agent-sdk-python/blob/main/src/claude_agent_sdk/_internal/query.py)]：
- 宿主 → CLI：`{"type":"control_request","request_id":"req_1_xxxx","request":{"subtype":"initialize" | "interrupt" | "set_permission_mode" | "set_model" ...}}`
- CLI → 宿主（权限请求）：`control_request`，`request.subtype = "can_use_tool"`，字段包括 `tool_name`、`input`、`permission_suggestions`、`blocked_path`、`tool_use_id`
- 宿主回复：
  ```json
  {"type":"control_response","response":{"subtype":"success","request_id":"...",
    "response":{"behavior":"allow","updatedInput":{...}}}}
  ```
  拒绝时是 `{"behavior":"deny","message":"...","interrupt":false}`；出错时 `subtype:"error"`
- CLI 可以发送 `control_cancel_request` 撤销一个未回复的请求，此时宿主不应再回复 [已核实]
- 用户消息（stdin）：`{"type":"user","message":{"role":"user","content":"..."}}` [推断：按 SDK 的写法，未逐字核对]

**多轮对话**：同一个进程持续向 stdin 写 user 消息即可。[已核实]
**中断**：发 `interrupt` 控制请求，结束当前这一轮但保留会话；SIGINT 也能结束当前轮；SIGTERM 会让进程退出（退出码 143），未完成的那一轮没有结果。[已核实，headless 文档]

### 2.2 `--permission-prompt-tool <mcp工具>` 方式（备选）

- 工具输入：`{tool_name, input}`；输出为**一个 text 块**，内容是 JSON 字符串：允许 `{"behavior":"allow","updatedInput":{...}}`，拒绝 `{"behavior":"deny","message":"..."}`；不要返回 structuredContent。[推断，来源是社区实测：[issue #1175](https://github.com/anthropics/claude-code/issues/1175)、[pendnt.dev](http://pendnt.dev/guides/permission-prompt-tool)、[claude-code-mcp-permission](https://github.com/UnknownJoe796/claude-code-mcp-permission)]
- 缺点：需要额外运行一个 MCP server，并通过 `--mcp-config` 注入；协议细节官方没有文档。用 stdio 控制协议就能做到同样的事，所以**不需要**这种方式。

### 2.3 会话恢复

- `--resume <session_id>`：可以跨目录按 ID 找到会话，也可以直接传 `.jsonl` 文件的绝对路径 [已核实，headless 文档]
- `--session-id <uuid>`：新建会话时由宿主指定 ID，方便 riftd 先在本地落库 [已核实，本机 `--help`]
- `--fork-session`：恢复时分叉出新 ID [已核实]
- `CLAUDE_CODE_RESUME_INTERRUPTED_TURN=1`：恢复时继续上次被打断的那一轮 [已核实]

### 2.4 服务器认证

- `claude setup-token`：在有浏览器的机器上生成有效期 1 年的 token（以 `sk-ant-oat01-` 开头），**不会自动续期**；在服务器上设置 `CLAUDE_CODE_OAUTH_TOKEN`。需要 Pro/Max/Team/Enterprise 订阅。[已核实，本机 `--help` 有 `setup-token`；细节来源：[kenimoto.dev](https://kenimoto.dev/blog/claude-code-two-layer-auth-setup-token/)、[useagent.org](https://useagent.org/blog/claude-code-headless-server-login-expires)]
- `ANTHROPIC_API_KEY`：按量计费；优先级高于 OAuth token。[已核实]
- 注意：`--bare` 模式**不读** `CLAUDE_CODE_OAUTH_TOKEN`。[已核实，headless 文档]
- 注意：`-p` 模式不加 `--bare` 时，会执行项目里 `.claude/settings.json` 的 hooks 和 `.mcp.json`，**不会弹出信任确认**。riftd 只对白名单目录开放，可以降低这个风险。[已核实]

### 2.5 Go SDK

- **没有官方 Go SDK**（官方只有 TS 和 Python）。[已核实]
- 社区实现很多：[spacingmind](https://pkg.go.dev/github.com/spacingmind/claude-agent-sdk-go)（声称按 Python SDK 校验过协议）、[shaharia-lab](https://pkg.go.dev/github.com/shaharia-lab/claude-agent-sdk-go/claude)、[Flohs v3](https://pkg.go.dev/github.com/Flohs/claude-agent-sdk-go/v3)（跟进 Python SDK 的 PR）、[roasbeef](https://pkg.go.dev/github.com/roasbeef/claude-agent-sdk-go)、[panbanda](https://pkg.go.dev/github.com/panbanda/claude-agent-sdk-go/claude)、[ethpandaops](https://pkg.go.dev/github.com/ethpandaops/claude-agent-sdk-go)
- 对比：
  - 直接使用社区 SDK：上手快，但 CLI 更新很频繁（几乎每天发版），社区 SDK 可能跟不上，并且有停止维护的风险
  - **自己实现（推荐）**：需要的协议面很小（启动、NDJSON 收发、`can_use_tool`、`interrupt`、`initialize`），几百行代码；未知字段原样透传给手机端，对 CLI 升级的容忍度更高。可以参考上面的社区实现和 Python SDK 源码。

---

## 3. 手机 App 内嵌 tsnet

### 3.1 能否在用户态运行、不需要 VPN 或 Network Extension

- **Android**：**成熟可行**。[已核实：有多个公开项目]
  - [jacobtabak/tsnet-android](https://github.com/jacobtabak/tsnet-android)：预编译 AAR，在 App 进程内运行 tsnet，不需要 VPN；处理了 Android 上的几个坑（无法访问 netlink 导致 `net.Interfaces` 失败、没有 `/etc/resolv.conf`、需要 ProGuard 规则防止 R8 删掉 gomobile 生成的类）
  - [megumiss/tsnet-forwarder](https://github.com/megumiss/tsnet-forwarder)：gomobile AAR，需要调用 `SetAndroidNetworkInterfaces` 传入网卡信息
  - [protol](https://github.com/GilangPambudi/protol)、[deepseek-api-ui PR #2](https://github.com/TTStick/deepseek-api-ui/pull/2)：常见做法是 tsnet 在本机 127.0.0.1 开一个端口，转发到 tailnet 上的目标
- **iOS**：**前台可行**。[推断，有实际案例但没有找到通过 App Store 审核的公开证据]
  - [autobutler-org/quark #3637](https://github.com/autobutler-org/quark/issues/3637)：Flutter + dart:ffi，Go 编译为 `c-archive`（GOOS=ios），再用 clang 重新链接为 dylib；**只在前台运行**，明确不做后台
  - 只有需要后台常驻或整机路由时才需要 Network Extension；只在 App 内使用的 userspace tsnet 不需要
  - 能否通过 App Store 审核：[quark #1881](https://github.com/autobutler-org/quark/issues/1881)、[noli-mobile #6](https://github.com/MelonSmasher/noli-mobile/issues/6) 都把它列为待验证项。**自用的话可以通过 TestFlight 或开发者签名安装，绕开审核问题**
  - 包体积增加约 8–12 MB（quark 的估计）

### 3.2 iOS 退到后台后

- App 被挂起后，socket 会失效（TN2277）；不管用 Flutter 还是 RN，都无法改变这一点。[已核实，来源：[t3code PR #26540](https://github.com/pingdotgg/t3code/pull/26540)]
- 对策：
  1. 退到后台时调用 `beginBackgroundTask`，争取约 30 秒的宽限时间
  2. 回到前台时重新检查 tsnet 状态；如果连接断了，就重新 `Up`（state 目录保留，所以不需要重新登录），然后重连 WebSocket，并按游标补拉漏掉的事件
  3. 后台通知不依赖 tailnet：以后接 APNs/FCM，或者 ntfy/Bark（这次需求里暂时不做推送）
- [推断] riftd 必须支持“断线续传”：事件带递增序号，客户端按 `since=seq` 补拉。

### 3.3 首次登录

tsnet 认证优先级：`AuthKey` → OAuth client secret（`TS_CLIENT_SECRET`）→ workload identity → 交互式登录 URL。[已核实，来源：[tsnet.go](https://github.com/tailscale/tailscale/blob/main/tsnet/tsnet.go)、[tsnet.Server 文档](https://tailscale.com/docs/reference/tsnet-server-api)]

- **手机端推荐交互式登录**：`Up()` 会一直阻塞到连接成功，而且不会返回登录 URL；需要轮询 `LocalClient().StatusWithoutPeers()` 拿到 `AuthURL` 和 `BackendState`，然后在系统浏览器中打开 URL 让用户登录 Tailscale 账号。[已核实，来源：[ghostframe PR #95](https://github.com/mountain-reverie/ghostframe/pull/95)]
- 也可以让用户粘贴 auth key 或扫码，作为备选方式。
- **服务器端 riftd 推荐使用带 tag 的 auth key**（例如 `tag:riftd`）。tag 在节点第一次加入时就固定下来；使用 OAuth client 时必须设置 `AdvertiseTags`。[已核实，来源：Tailscale 文档、[tssp](https://github.com/drewlyton/tssp)]

### 3.4 Flutter 还是 React Native

| | Flutter | React Native |
|---|---|---|
| 接入 Go | dart:ffi + 原生资源；iOS 使用 c-archive→dylib，Android 使用 c-shared `.so`。有 quark 的完整先例 | iOS 和 Android 各写一个原生模块（TurboModule），分别包装 gomobile 的 xcframework 和 AAR |
| 工作量 | 一套 FFI 绑定，两端共用 | 两端各写一层原生胶水代码 |
| 公开先例 | quark（Flutter + tsnet，iOS 和 Android 都有） | 只找到 t3code 这类 RN App 处理后台断线的案例，没有找到 RN + tsnet 的先例 |

**推荐 Flutter。** [推断] 另一种思路是：gomobile 产物只暴露 `Start/Stop/Status` 和一个本地端口，UI 通过 `127.0.0.1:port` 访问 riftd。这样 Go 和 UI 之间几乎没有接口，两个框架差别都不大。

### 3.5 节点发现

- `LocalClient().Status(ctx)` 返回 `Peer` 列表，包含 HostName、TailscaleIPs、Online、`Tags`。[已核实，来源：[omgui-netd #505](https://github.com/MrGreenGaming14/omp-gui/issues/505)、tsnet 文档]
- 推荐：riftd 节点带上 `tag:riftd`，手机端按 tag 过滤并只显示在线节点，再对每个节点请求 `GET /api/info` 确认它确实是 riftd、获取版本和能力。[推断]
- 手机端登录的是用户本人账号（不带 tag），需要在 ACL 里允许用户访问 `tag:riftd` 的端口。[推断]

---

## 4. 对架构的影响

1. **riftd 使用 Go + tsnet，不变。** Claude Code 通过 stdio 控制协议接入（`--permission-prompt-tool stdio`），**不需要内置 MCP server**，比原方案更简单。
2. riftd 内部定义统一的 `AgentAdapter`，下面有两种实现：
   - `claude`：stream-json 加控制协议
   - `agy`：ACP 客户端（JSON-RPC over stdio）
   两者的权限审批都能映射为“请求 → 手机端批准或拒绝 → 回复”。
3. 事件需要持久化并带递增序号，以支持手机端断线后补拉（iOS 挂起后一定会断线）。
4. 手机端使用 Flutter + FFI 嵌入 tsnet；iOS 只保证前台连接，通知以后另走推送通道。
5. tailnet 规划：服务器使用 `tag:riftd` 的 auth key，手机用个人账号交互式登录，ACL 只开放 riftd 端口。

## 5. 风险排序

1. **iOS 内嵌 tsnet**（最大风险）：没有找到公开的上架案例；后台必然断线，前台需要每次恢复连接。自用可以通过 TestFlight 绕开审核，但重连体验需要尽早用原型验证。
2. agy ACP 的权限与恢复能力没有直接核实，条款表述也有变化 → 先做一个 ACP 客户端原型实测。
3. Claude Code CLI 发版频繁，控制协议可能有小变动 → 解析时宽松处理，用 `capabilities` 检测功能，未知字段原样透传。
4. `setup-token` 一年后过期且不会自动续期 → riftd 需要提示 token 即将过期。

## 6. 建议的验证原型（按风险排序）

1. Flutter + tsnet（iOS 真机）：登录、发现节点、退到后台再回前台后重连
2. Go 实现：调用 `claude` stream-json，完成一次 `can_use_tool` 审批往返和一次 `interrupt`
3. Go 实现：作为 ACP 客户端调用 `agy acp`，验证 `request_permission` 和 `session/load`

---

## 7. M1 原型结论（2026-12-14）

验证计划见 [plans/m1-prototypes.md](../plans/m1-prototypes.md)；原型代码在 `prototypes/`，录制素材在 `test/fake-agents/fixtures/`。

### 7.1 agy ACP（原型 B，agy 1.5.30）

| 项 | 结论 | 复现 |
|---|---|---|
| R3 权限审批回调 | **可行**。执行命令前 Agent 发 `session/request_permission`，`toolCall` 带 `name`（如 `run_command`）、`kind`（`execute`）、`title`、`rawInput`；`options` 只有 `allow_once` / `reject_once` 两项，**没有“总是允许”**，F9 的“总是允许”要由 riftd 自己记住命令前缀并自动回 `allow_once`。拒绝后工具调用以 `tool_call_update`（失败，内容含 `user denied permission`）结束，本轮正常 `end_turn` | `go run ./prototypes/agy` |
| R3 恢复会话 | **可行**。`initialize` 返回 `agentCapabilities.loadSession: true`，另有 `sessionCapabilities.resume/close/list/fork`；新进程 `session/load` 原 `sessionId` 后会先回放历史 `session/update`，再继续对话且记得上下文 | 同上 |
| 中断 | **可行**。`session/cancel` 通知后 `session/prompt` 返回 `stopReason: "cancelled"`，进程和会话都保留，可继续发消息 | 同上 |
| R2 关闭内置文件和 shell 工具 | **有条件可行**。`session/new` 里的 `disableBuiltInTools`（驼峰、蛇形、放 `_meta` 都试过）在 1.5.30 **不生效**；`agy acp` 也不接受 `--settings`。可行做法：在 agy 的工作目录放 `.agents/agents/rift.md`，frontmatter 写 `excludeDefaultComponents: true`，用 `agy acp --agent rift` 启动并经 `session/new.mcpServers` 挂 riftd 的 MCP 工具。之后内置工具只剩 `call_mcp_tool`、`list_resources`、`read_resource`、`manage_task`，读文件和执行命令都走我们的 MCP。frontmatter 里的 `tools:` 白名单不能引用 MCP 工具（报 `tool ... not found in registry`，整轮失败），不要用 | `PROBE_DECISION=allow PROBE_AGENT_FILE=<agent.md> /tmp/agyproto -probe -probe-new '{"mcpServers":[...]}'` |
| MCP 调用的审批 | MCP 工具调用同样触发 `session/request_permission`（`name: call_mcp_tool`，`rawInput` 含 `ServerName`、`ToolName`、`Arguments`）。借用额度时额度设备上的 riftd 可以对自己的 MCP 工具自动放行，真正的审批放到执行设备 | 同上 |
| 错误表现 | 偶发的上游错误（第一次运行遇到 `NOT_FOUND (code 404)`）**不是** JSON-RPC 错误，而是一段 `agent_message_chunk` 文本（以 `⚠` 开头），`stopReason` 仍为 `end_turn`；riftd 需要识别并标成出错 | — |
| 其他 | Agent 发来的请求 `id` 是字符串；MCP 工具参数里的路径是**相对路径**（相对 `session/new.cwd`），执行设备上的 MCP 实现要按任务工作目录解析并检查白名单；`session/new` 返回可用模型列表 | — |

结论：MVP 仍按 F14a 只支持 Claude Code 借用额度（不改范围）；agy 借用额度在 V1.1 按上面的 `--agent` + `excludeDefaultComponents` 方案做，届时用新版本 agy 再确认一次 `disableBuiltInTools` 是否已生效。

### 7.2 Claude Code（原型 A，Claude Code 2.1.336）

本机 Claude Code 未登录，负责人决定暂不登录，**审批往返、中断、`--resume` 尚未用真实 CLI 验证**（R4 仍未关闭）。已经从真实 CLI 确认的：

- `--input-format stream-json --output-format stream-json --verbose --permission-prompt-tool stdio --include-partial-messages --session-id <uuid>` 参数组合被接受；未登录时每轮仍会输出 `system/init`，进程不退出，可以继续收消息。
- `initialize` 控制请求的响应里有 `account.tokenSource`（未登录为 `"none"`）、`claude_code_version`、`current_permission_mode`、`capabilities` 列表，**riftd 可以用它判断登录状态**，不用真的调一次模型。
- 认证失败时：`assistant.error = "authentication_failed"`、`api_error = "no_credential"`；`result.subtype` 仍是 `"success"`，要看 `is_error: true`、`terminal_reason: "api_error"`。riftd 判断成败只能看 `is_error`，不能看 `subtype`。
- 会执行用户全局配置里的 hooks（输出 `system/hook_started`、`hook_response`）。

M2 先用手写的 `claude-protocol-synthetic.jsonl`（按官方文档和 Python SDK 源码）开发假 Agent；登录后用 `go run ./prototypes/claude` 重新录制并替换，核对的差异记进本节。

### 7.3 推迟的验证

tsnet（D1、D2、D4、F1）挪到 M3 开工前，iOS（R1、R6、D3）挪到 M4 开工前，Windows（R8）挪到 M6 开工前（负责人 2026-12-14 确认）。tsnet 的结论见 7.4。

### 7.4 tsnet 实测（2026-12-15，tailscale.com v1.106.5）

在负责人的真实 tailnet 上用三台设备验证：测试服务器（Linux amd64）、测试 Mac 和开发机（macOS arm64），rift-server 跑在测试服务器上。

| 编号 | 结论 |
|---|---|
| F1 | 可行。riftd 内嵌 tsnet 加入，状态存在 `~/.rift/tailnet/`，重启不需要再加入；开发机经公司网络也能加入。三台设备互相发现、经 7443 转发任务（新建、审批、事件流）都通 |
| D2 | 可行，但有前提：OAuth 凭证签发的密钥必须带凭证的全部标签，或只带被凭证标签管理的标签。凭证只挂 `tag:rift-device` 再签发同名密钥被拒（`requested tags are invalid or not permitted`），改为凭证只挂 `tag:rift-server`、由它管理 `tag:rift-device` 和 `tag:rift-client` 后签发成功，设备加入后直接带标签上线，不需要后台批准（决策 0019） |
| D4 | grants 可写入并生效（经 API 以 HuJSON 补丁写入，原有注释保留）。负责人的规则里本来就有放行全部的 `*` → `*:*`，所以“其他端口不通”无法靠访问规则验证；但 tsnet 成员只提供 riftd 自己监听的端口：从另一台 Rift 设备连测试服务器的 tailnet 地址，7443 能连上，22、80、18080 都被拒绝（该机器本身开着 sshd） |
| D1 | 未验证：三台机器都没装官方客户端 |

### 7.5 手机内嵌 tsnet 实测（原型 C，2026-12-15，Android）

`prototypes/mobilenet`（gomobile AAR）+ `prototypes/mobile-c`（Expo 原生模块），先在 Android 15 模拟器（arm64）上跑，再装到负责人的 Android 真机上。

| 项 | 结论 |
|---|---|
| 加入和发现 | 可行。粘贴加入命令后几秒内上线，列出测试服务器、测试 Mac、开发机；重启 App 不用重新加入（tsnet 状态在 App 私有目录） |
| 请求设备 | 可行。经 tailnet 请求各设备 riftd 的 `/v1/info`（`Authorization: Rift <令牌>`）都成功，模拟器上 39～169 ms，真机重连后 184～335 ms |
| 回前台重连 | 模拟器：后台 60 秒后 2.1 秒、强制深度休眠 180 秒后 0.6 秒。真机：后台 5～6 秒，三次里两次 0.25 秒和 1.5 秒；另一次第一个请求一直挂着，等满原型的 15 秒超时才重试成功（回前台后 17 秒）。推测是请求走了后台前的旧连接，App 被挂起期间连接已断 |
| Android 上的坑 | 必须引入 `tailscale.com/feature/androidbin`（网卡、DNS、根证书）；必须把 `TS_LOGS_DIR`、`TMPDIR` 设到 App 目录，否则 tsnet 启动时 panic（`no safe place found to store log state`）；Gradle 库模块不能直接依赖本地 AAR，改成本地 maven 仓库 |
| 未验证 | 真机 5 分钟以上的后台；iOS（没有签名） |

对 M4 的要求：回前台后的请求单次超时设短（3 秒）并重试，而不是一次等很久；界面在重试期间显示“正在重连”。复现：`prototypes/mobile-c/build.sh` 打 release APK，测试服务器生成加入命令后在 App 里粘贴。

### 7.6 屏蔽宿主机的技能和 MCP、注入 Rift 的（2026-12-17，Claude Code 2.1.336、agy 1.5.32）

只看 `init` / `available_commands` 里加载了什么，没有发模型请求。

| 项 | 结论 |
|---|---|
| Claude Code `--settings` 里 `enabledPlugins:{"<插件>@<市场>":false}`、`skillOverrides:{"<名字>":"off"}` | 宿主机的插件和 `~/.claude/skills` 下的技能都不再加载；用户 `settings.json` 里的 `env`（含认证）照旧生效 |
| Claude Code `--setting-sources project,local` | 不能用：同时丢掉 `~/.claude/settings.json` 里的 `env`，第三方端点的认证跟着丢 |
| Claude Code `--safe-mode` / `--disable-slash-commands` | 不能用：前者连 MCP 一起关，后者连项目技能一起关 |
| Claude Code `--strict-mcp-config` | 宿主机 MCP 不加载，但项目的 `.mcp.json` 也不加载，要显式经 `--mcp-config` 传回 |
| Claude Code `--plugin-dir <目录>` | 目录里 `.claude-plugin/plugin.json` + `skills/<名字>`（可以是链接）即可注入，技能显示为 `rift:<名字>` |
| agy `--include-default-customizations=false` | 不起作用，全局技能照样加载 |
| agy `--gemini-dir <隔离目录>` | 只放 `antigravity-cli/antigravity-oauth-token`（链接）和 `settings.json`（复制）时，全局技能全部消失；`config/skills/<名字>` 的链接会被加载 |
| agy MCP | 经 ACP `session/new` / `session/load` 的 `mcpServers` 传入（`name`、`command`、`args`、`env:[{name,value}]`） |
| 未验证 | agy 在隔离目录里完整回答一轮、令牌刷新后链接是否仍有效（开发机所在地区 agy 不可用） |

结论写进决策 [0114](../decisions/0114-agent-extensions.md)。

## 8. 命令审批与工具说明（2026-12-24 实测，Claude Code 2.1.336、agy 1.6.4）

为环境变量（[方案](../plans/env-vars.md)）测的，用隔离目录、假的 `rift-env` 和假的 MCP 服务。

| 项 | Claude Code | agy |
|---|---|---|
| 启动时把目录放进 `PATH`，命令行工具能否找到里面的程序 | 能 | 能 |
| 用户设置放行过的命令 | 直接运行，不发审批请求（`permissions.allow: ["Bash"]`） | 直接运行，不发审批请求（`permissions.allow: ["command(rift-env)"]` 或 `command(*)`） |
| 让某个命令始终先询问 | `--settings` 里 `permissions.ask: ["Bash(rift-env:*)"]`，优先于放行 | `settings.json` 里 `permissions.ask: ["command(rift-env)"]`，优先于放行，`echo hi && rift-env …` 这样的组合命令也会询问 |
| 只对本次生效的设置 | `--settings` | `agy acp` 不支持 `--settings`，只能写进 `--gemini-dir` 里的 `settings.json` |
| MCP 服务的 `instructions` | 能看到，约 4000 字处截断；`--append-system-prompt` 不截断 | 看不到，用法要写进工具描述 |
| MCP 工具的审批 | 工具名 `mcp__<服务>__<工具>` | `call_mcp_tool`，`rawInput` 含 `ServerName`、`ToolName` |
