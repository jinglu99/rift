# 反馈 #19 第 5 批：右侧栏「终端」面板 技术方案

> 更新：2026-12-15
> 状态：已确认（2026-12-15），已实现
> 来源：[桌面端试用反馈](../feedback/2026-12-15-desktop-trial.md) #19 方案 O 第 5 批；决策 [0058](../decisions/0058-terminal-panel.md)

## 1. 目标与演示场景

在任务页右侧栏打开「终端」面板，得到一个运行在**执行设备**上、起始目录是**任务项目目录**的交互式终端。本机任务和别的电脑上的任务都能用；切到别的任务再切回来，终端还在、之前的输出还在；关掉标签，终端里的进程一起结束。

演示：在本机任务里打开终端，输入 `pwd` 看到项目目录，`ls --color` 有颜色，拖宽右侧栏后 `tput cols` 跟着变；切到另一台设备上的任务，打开终端，`hostname` 显示那台设备；在终端里跑 `sleep 1000`，关掉标签，那台设备上 `sleep` 不在了。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| T-1 | 打开终端 | 添加面板页「终端」可点；打开后在执行设备上启动用户的登录 shell，起始目录 = 任务项目目录；`TERM=xterm-256color`，颜色、光标移动、全屏程序（`vim`、`top`）正常 |
| T-2 | 输入与尺寸 | 键入即时回显；面板尺寸变化（拖右侧栏、改窗口大小）后 `stty size` 跟着变 |
| T-3 | 离开再回来 | 切到别的任务、刷新页面、网络断一下，终端进程不停；回来后自动重连，补上离开期间的输出（最多最近 256 KiB），不重复 |
| T-4 | 关闭 | 关掉「终端」标签 = 关掉终端：shell 和它启动的前台、后台任务一起结束；shell 自己退出时显示“终端已退出（退出码 N）”和「重新打开」 |
| T-5 | 跨设备 | 执行设备是别的电脑时，经本机 riftd 转发到那台设备（现在走 tailnet，#28 之后可能走服务端中转），体验同本机 |
| T-6 | 只给设备主人 | riftd 在接口里强制：不是设备主人一律 403，不启动任何进程；被分享的用户（M6 以后）同样拒绝，不靠界面隐藏 |
| T-7 | 不留痕 | 终端内容不写日志、不写 SQLite、不进任务事件；riftd 日志只记“哪个任务开/关了终端、退出码” |

### 不做的事

- 手机端终端（以后手机节点可以把同一条 WebSocket 转给 App）。
- 一个任务开多个终端、终端分屏、终端里搜索和链接点击（以后按需加，xterm.js 都有现成插件）。
- 限制终端里能执行的命令（做不到，见 3.5）；Windows 执行设备（riftd 本来就不支持）。

## 3. 技术方案

### 3.1 依赖（重要，需负责人确认）

| 用在哪 | 依赖 | 许可证 | 大小 | 维护 | 为什么要它 / 不用标准库的理由 |
|---|---|---|---|---|---|
| riftd | `github.com/creack/pty` v1.1.24 | MIT | 纯 Go、零依赖，约 1.8k 行（含测试） | 2024-10 最新版；Go 生态事实标准，tailscale（`ssh/tailssh`）、gotty 等在用；接口多年稳定 | 已在 `go.sum`（tailscale 间接依赖，版本由它固定），改成直接依赖不会下载新模块；目前没有链接进 riftd，会让 riftd 二进制增加几十 KB。标准库做法是自己对 `/dev/ptmx` 发 ioctl（macOS 的 `TIOCPTYGRANT/UNLK/GNAME`、Linux 的 `TIOCSPTLCK/TIOCGPTN`），等于把 creack/pty 重写一遍、分平台各维护一份，不值得 |
| riftd | `github.com/coder/websocket` v1.8.15 | ISC | 已经链接进 riftd（tailscale 的 local client 在用） | 2026-06 最新版，Coder 公司维护 | 决策 0050 已确认为中转改成直接依赖；终端复用它，**不增加任何成本** |
| 桌面端渲染进程 | `@xterm/xterm` 6.0.0 + `@xterm/addon-fit` 0.11.0 | MIT | 零依赖；打包进去的 `lib/xterm.mjs` gzip 后约 88 KB，addon-fit 约 20 KB（解包体积 5.9 MB 大多是源码映射和类型） | 2026-11 最新版，xterm.js 官方组织维护，VS Code、Hyper 等在用 | 浏览器里没有终端模拟器；自己写 VT100/xterm 解析和渲染不现实。现有 CSP（`style-src 'self' 'unsafe-inline'`、无 `unsafe-eval`）够用，不用放宽 |
| 桌面端主进程 | `ws` 8.23.2 | MIT | 零依赖，解包 157 KB | 2026-12 最新版，Node 生态事实标准 | 主进程要经**本地 socket** 连 riftd；Electron 自带的 `WebSocket` 不能连 Unix socket，`ws` 支持 `ws+unix://`。不用它就得在 `http.request` 的 `upgrade` 事件上手写客户端帧（掩码、分片、ping/pong、关闭握手），容易错 |

合计新增：Go 直接依赖 1 个（pty；websocket 已由 0050 确认），npm 3 个。

**考虑过、不推荐的做法：不用 WebSocket，自定义 HTTP Upgrade（`Upgrade: rift-terminal.v1`）+ 自己的长度前缀帧。** Go 和 Node 两端都只用标准库，能省掉 `ws`；但要自己写、自己测帧格式和心跳，手机节点以后也没法直接把它交给 React Native 的 `WebSocket`。0050 也说过很多代理只认 WebSocket（终端这一跳在端到端加密隧道里，不经代理，影响不大）。省一个 157 KB 的包不值得多一套协议。

**考虑过、不采用的做法：SSE 推输出 + 每次按键 POST 输入（沿用决策 0009）。** 0009 选 SSE 是因为事件流只要单向；终端是双向、每个按键都要往回送。现在转发写请求的连接 `DisableKeepAlives`，每次 POST 都要新建一条 tailnet 连接，#28 之后走中转还要多一次 dial/accept 拼接，打字会明显卡。

### 3.2 整体流程

```mermaid
sequenceDiagram
  participant R as 渲染进程（xterm.js）
  participant M as 主进程（ws）
  participant L as 本机 riftd
  participant D as 执行设备 riftd
  R->>M: IPC terminal.open(设备, 任务, cols, rows)
  alt 本机任务
    M->>L: WS ws+unix://riftd.sock:/v1/tasks/{id}/terminal?cols&rows&since
    L->>L: auth.Local（主人）→ 主人检查 → 启动或接上 shell
  else 别的设备
    M->>L: WS /v1/devices/{dev}/v1/tasks/{id}/terminal?...
    L->>D: ReverseProxy 带身份令牌升级（tailnet；#28 后 tsnet 或服务端中转）
    D->>D: auth.Remote → 主人检查 → 启动或接上 shell
  end
  D-->>R: hello {session_id, offset, restarted, truncated} + 补发输出
  R->>D: 二进制帧 = 键入的字节；文本帧 resize / close
  D-->>R: 二进制帧 = 终端输出；文本帧 exit {code}
```

渲染进程不碰 socket（AGENTS.md 桌面端规则）：`preload.ts` 暴露 `terminal.open / write / resize / close / detach / onEvent`，主进程（新文件 `desktop/src/terminal.ts`）按窗口记录打开的连接，窗口关闭时全部断开（只断开，不关终端）。

### 3.3 协议和接口

**`GET /v1/tasks/{id}/terminal?cols=<n>&rows=<n>&since=<offset>`**（WebSocket 升级）

- 这个任务还没有终端：按 `cols`×`rows` 启动；已有：接上它，先补发 `since` 之后的输出（`since` 早于缓冲区起点时从缓冲区起点补，`truncated: true`）。
- 同一终端同时只接一个客户端；新的接上时旧的收到关闭码 4000 “终端在别处打开了”（例如另一台电脑上的桌面端打开了同一个任务）。尺寸以最新接上的为准。
- 二进制消息：双向原样字节（输入单条上限 64 KiB，输出按 32 KiB 切块）。
- 文本消息（JSON，类型 `protocol.TerminalMessage`）：
  - 客户端 → riftd：`{"type":"resize","cols":120,"rows":40}`（各限 1–1000，越界丢弃）、`{"type":"close"}`
  - riftd → 客户端：`{"type":"hello","session_id":"term_…","offset":12345,"restarted":false,"truncated":false}`、`{"type":"exit","code":0}`
- 心跳：riftd 每 25 秒发 WebSocket ping，连续 2 次没回就断开这条连接（终端不停）。这也让终端在 #28 中转“10 分钟没字节就断”（0050）的规则下不被误断。
- 错误（升级前，普通 JSON `ErrorResponse`）：不是 WebSocket 升级 426；任务不存在 404；不是设备主人 403“只有设备主人能使用终端”；项目目录已不在白名单或不存在 409“项目目录已不在允许的工作目录里”；本机终端数到上限 429；shell 启动失败 500（只带系统错误，不带环境变量）。

**`POST /v1/tasks/{id}/terminal/close`**：没有连接时关闭终端（例如断线时关掉了标签）；没有终端时也回 204。

`internal/protocol` 新增 `TerminalMessage`（`type`、`cols`、`rows`、`session_id`、`offset`、`restarted`、`truncated`、`code`），同步 `shared/types.ts`；只新增，不升 `protocol.Version`。

**转发**：`devices.forwardable` 里 `/v1/tasks/` 前缀已允许 GET 和 POST，不用改；`httputil.ReverseProxy` 原生支持协议升级，令牌照常由 `tokenTransport` 加上。#28 的 `internal/peerlink` 落地后，中转按“每条 TCP 级连接一次拼接、端到端双向 TLS”（0048、0050）传字节，升级后的 WebSocket 在隧道里透明通过，服务端只看到谁连谁和字节数；切回 tsnet 时被关掉的连接（0051）按 3.6 的重连处理。

### 3.4 数据存储

不落盘。每个终端在 riftd 内存里保留最近 256 KiB 输出（环形缓冲，带绝对偏移），只用于重连补发，终端关闭即释放。不写 SQLite、不写任务事件、不写日志。

### 3.5 安全

- **只给设备主人，在 riftd 里强制。** 两个接口都包在现有 `ownerOnly` 里（`auth.Principal.Owner`），在启动任何进程之前判断。本地 socket 经 `auth.Local` 视为主人；tailnet 端口一律先经 `auth.Remote`。现在 `auth.Remote` 本来只放行主人，`ownerOnly` 是给 M6 分享上线后的第二道锁：被分享的用户即使能用这台设备跑任务，也打不开终端。界面不额外判断，403 原样显示。
- **WebSocket 的跨站问题。** 本地 socket 浏览器连不到；tailnet 端口要求 `Authorization` 头里的身份令牌，浏览器发起的 WebSocket 带不上这个头；另外保留 `coder/websocket` 默认的 Origin 校验（桌面端主进程不发 Origin）。
- **工作目录。** 起始目录固定为任务的项目目录，打开时重新检查它仍然存在、仍在白名单（`Workdirs.Allowed`），否则 409。但要讲清楚：**终端就是在执行设备上以 riftd 用户身份执行任意命令，白名单只决定从哪个目录开始，限制不住 `cd` 和任何命令。** 这就是只给设备主人的原因，等同于主人坐在那台电脑前开终端。
- **凭证。** 环境变量沿用 riftd 的，去掉所有 `RIFT_*`，加 `TERM=xterm-256color`、`COLORTERM=truecolor`；实现时核对 riftd 进程环境里没有身份令牌或服务端凭证。Agent 的凭证（如钥匙串里的 Claude 登录）对这个 shell 可见——和主人本机开终端一样，Rift 不会主动读取或转发；不设置 `ANTHROPIC_BASE_URL`。
- **不留痕。** 终端字节只在内存缓冲和连接里；riftd 日志只记 `terminal: task=<id> opened/closed exit=<code>`；主进程不打印终端数据；错误信息只来自 HTTP 状态和系统错误。
- **数量上限。** 每个任务 1 个、每台设备 8 个（429），防止失控的客户端开一堆 shell。

### 3.6 会话生命周期、孤儿进程、失败情况

- **启动**：shell 取 `$SHELL`；riftd 作为后台服务没有 `$SHELL` 时，Linux 读 `/etc/passwd` 里本用户的 shell，macOS 用 `/bin/zsh`，都没有就 `/bin/sh`；以登录 shell（`-l`）启动，好让 PATH 和平时一致。用 `creack/pty` 启动，`Setsid` + `Setctty`，shell 是新会话的首进程。
- **断开 ≠ 关闭**：连接断了（切任务、刷新、网络抖动、中转切路），终端继续跑，输出进环形缓冲。
- **关闭的时机**：① 用户关掉「终端」标签（`close` 消息或 `POST …/close`）；② shell 自己退出（发 `exit`）；③ 30 分钟没有客户端接着；④ riftd 正常停止（和 `tasks.Manager.Close` 一起）；⑤ 任务被归档（单个 `POST /v1/tasks/{id}/archive` 或按项目 `POST /v1/tasks/archive`，决策 0055）：归档成功后 `internal/api` 关掉这些任务的终端。Rift 还没有删除任务，有了之后同样处理。
- **怎么关、会不会留孤儿**：先关掉伪终端主端并给 shell 发 SIGHUP——这和关掉一个普通终端窗口一样，zsh / bash 会把 SIGHUP 转给自己的前台和后台任务；2 秒后 shell 还在就对它所在进程组发 SIGKILL。riftd 崩溃时内核关闭主端，同样向会话发 SIGHUP。**会留下来的只有用户有意脱离终端的进程**（`nohup`、`setsid`、`disown`、tmux / screen），和普通终端行为一致，不去追杀。
- **背压**：读伪终端从不等客户端：输出先进环形缓冲，再放进客户端的发送队列（256 条）；队列满说明客户端收得太慢，直接断开它，桌面端按偏移重连补发。没有客户端时只写环形缓冲，不阻塞 shell。
- **重连**（桌面端主进程）：面板可见时 1 秒起翻倍到 30 秒重连，带上已收到的 `offset`；`hello.session_id` 变了（riftd 重启或终端被关过）就清屏并提示“终端已重新开始”；`truncated` 时提示“离开期间的部分输出已丢弃”；收到关闭码 4000 不自动重连，显示“终端在别处打开了”和「在这里继续」。
- **错误显示**：403 / 409 / 429 / 502（设备离线，来自转发）原样显示服务端给的中文原因，不重连；shell 退出显示退出码和「重新打开」。

### 3.7 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/terminal`（新包） | 终端会话管理：启动 shell、环形缓冲、接上 / 断开 / 关闭、空闲回收、数量上限。现有包放不下：`internal/tasks` 管的是 Agent 会话和事件日志，终端不进事件日志、生命周期也不同；放在独立包里，归档时由 `internal/api` 在归档成功后调用它，`tasks` 不依赖它 |
| `internal/api` | 两个路由，`ownerOnly` 包裹；WebSocket 消息循环和心跳 |
| `internal/protocol`、`shared/types.ts` | `TerminalMessage` |
| `cmd/riftd` | 构造 `terminal.Manager` 并在停止时关闭 |
| `desktop/src/terminal.ts`（主进程）、`main.ts`、`preload.ts` | `ws` 客户端、重连、IPC |
| `desktop/src/panels/` | `TerminalPanel.tsx`；`catalog.ts` 给「终端」补上 `kind: 'terminal'`；`state.ts` 增加 `PanelKind`；关标签时调用 close |
| `docs/` | 决策 0058、反馈文档、requirements 第 7 节“右侧栏面板”一行、testing.md 现有用例 |

xterm 的颜色和字体从 `index.css` 的 `@theme` 变量运行时读出（`getComputedStyle`），不写裸色值。

## 4. 测试计划

| 功能点 | 单测（Go / vitest） | 集成测试 | e2e（测试 Mac，`scripts/e2e-remote.sh`） |
|---|---|---|---|
| T-1 | `terminal`：用 `/bin/bash` 在临时目录启动，写 `pwd\n` 读到该目录；环境里没有 `RIFT_*`、`TERM` 正确；shell 不存在时报错 | 编真实 riftd，经本地 socket 打开终端执行 `echo` 收到输出 | 打开终端面板，`pwd` 显示项目目录 |
| T-2 | resize 后 `stty size` 变化；越界尺寸被丢弃；帧编解码（含超长输入被拒） | — | 拖宽右侧栏后 `tput cols` 变大 |
| T-3 | 环形缓冲按偏移补发、超出时 `truncated`；断开后进程仍在；新客户端接上时旧的收到 4000；30 分钟空闲回收（注入时钟）；`hello.session_id` 在重启后变化 | 断开 WebSocket 再带 `since` 接上，输出不重复 | 切到别的任务再回来，之前的输出还在 |
| T-4 | 关闭后 shell 和 `sleep 1000 &` 都不在了；单个归档只结束这个任务的终端，按项目归档结束其余的；shell 忽略 SIGHUP 时 2 秒后被 SIGKILL；`exit 3` 收到 `{"type":"exit","code":3}` | — | 关掉标签后终端进程不在；`exit` 后显示退出码，「重新打开」可用 |
| T-5 | `devices`：经 `Proxy` 升级的 WebSocket 能双向收发（两个 httptest 服务） | — | 多设备用例（`launch({ network: true })`）里在另一台设备的任务上打开终端，`pwd` 显示那台设备的项目目录（两台 riftd 的项目目录不同） |
| T-6 | `api`：注入非主人 `Principal` → 403 且启动函数一次都没被调用；项目移出白名单 → 409；非升级请求 → 426；`auth` 的路由表加上两个新路由（没令牌一律 403） | — | — |
| T-7 | 注入日志输出，跑一段带标记字符串的会话，断言日志里没有标记；SQLite 里没有标记 | — | — |
| 桌面端 | `terminal.ts`：重连退避、带 offset、4000 不重连、窗口关闭时断开；`panels/state` 认识 `terminal` | — | 添加面板页「终端」可点 |

按完成标准：拒绝路径的测试要亲眼看到失败过（临时去掉 `ownerOnly` 确认 T-6 用例失败）。测试不依赖网络和 Agent；用的 shell 是系统自带的 `/bin/bash`（CI Linux 和测试 Mac 都有）。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 新增依赖：Go `creack/pty`；npm `@xterm/xterm`、`@xterm/addon-fit`、`ws`；`coder/websocket` 复用 0050 | 重要 | 已确认（2026-12-15） | 0058 |
| 2 | 终端 = 设备主人在执行设备上远程执行任意命令；只给主人（riftd 强制），被分享的用户一律拒绝 | 重要（安全） | 已确认（2026-12-15） | 0058 |
| 3 | 传输用 WebSocket（不用 SSE + POST，也不用自定义 Upgrade） | 重要（偏离 0009 的做法） | 已确认（2026-12-15） | 0058 |
| 4 | 每任务 1 个终端、每设备 8 个；30 分钟无人接回收；缓冲 256 KiB；关标签直接结束进程不再确认 | 一般 | 自定，数值可改 | 0058 |
| 5 | `nohup` / `setsid` / tmux 启动的进程不追杀 | 一般 | 自定，和普通终端一致 | 0058 |

## 6. 对长期文档的影响

- 新决策 `docs/decisions/0058-terminal-panel.md`，登记索引。
- `docs/product/requirements.md` 第 7 节“右侧栏面板”一行补上终端。
- `docs/design/testing.md` 现有 e2e 用例补终端。
- #28 实现（M4.6）时，`docs/design/relay-and-connectivity.md` 需要知道终端是一条长连接 WebSocket，靠 25 秒心跳保活。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-15 | 初稿 |
| 2026-12-15 | 负责人确认三项，开始实现。实现中的调整：背压改为“收得慢的客户端被断开、按偏移重连补发”，不让慢客户端挡住 shell；关标签走 `POST …/terminal/close`，被别处接管收到 4000、shell 退出收到 `exit`；`ws` 的类型在 `declarations.d.ts` 里本地声明，不加 `@types/ws`；`coder/websocket` 由间接依赖变为 go.mod 的直接依赖（模块本身不变）；任务归档（0055，rebase 到 main 后）时关闭终端，单个和按项目批量都算；Rift 还没有删除任务，有了再接；测试用的 shell 是 `/bin/bash --noprofile --norc +H -i` |
