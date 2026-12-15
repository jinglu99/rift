# 0058 右侧栏终端面板：伪终端 + WebSocket，只给设备主人

> 日期：2026-12-15 ｜ 状态：生效（2026-12-15 负责人确认依赖、只给主人、WebSocket 三项）｜ 级别：重要（新增依赖、安全：远程执行任意命令、传输偏离 0009）+ 一般（数量上限、回收时间等取值，自定）｜ 来源：桌面端体验反馈 #19 方案 O 第 5 批；技术方案 [f19-terminal-panel.md](../plans/f19-terminal-panel.md)

## 背景

决策 0039 的右侧栏里「终端」一直置灰。终端要在执行设备的项目目录里开一个交互式 shell：riftd 需要伪终端，桌面端需要终端模拟器，传输要双向、低延迟，并且能经 tailnet 转发、#28 之后经服务端中转（0047–0052）。终端等于在执行设备上远程执行任意命令。

## 决定

- **依赖**：riftd 直接依赖 `github.com/creack/pty`（MIT，已在 go.sum）；WebSocket 复用 0050 已确认的 `github.com/coder/websocket`。桌面端渲染进程加 `@xterm/xterm`、`@xterm/addon-fit`（MIT），主进程加 `ws`（MIT，用于经 Unix socket 连 riftd）。
- **接口**：`GET /v1/tasks/{id}/terminal?cols&rows&since`（WebSocket；二进制消息是终端字节，文本消息是 `protocol.TerminalMessage`：`resize` / `close` / `hello` / `exit`），`POST /v1/tasks/{id}/terminal/close`。跨设备沿用 `/v1/devices/{id}/…` 转发；riftd 每 25 秒 ping 保活。
- **只给设备主人**：两个接口在 riftd 里经 `ownerOnly` 强制，远程先经 `auth.Remote`；不是主人 403，不启动进程；被分享的用户一律拒绝。
- **工作目录**：起始目录固定为任务项目目录，打开时重新检查白名单；白名单限制不了 shell 里的命令，这是只给主人的原因。
- **不留痕**：终端内容只在内存（每终端最近 256 KiB，用于重连补发），不写日志、SQLite、任务事件。
- **生命周期**（自定）：每任务 1 个、每设备 8 个；断开不关闭；关标签、shell 退出、30 分钟没人接、riftd 停止、任务归档时关闭（单个或按项目批量，0055；Rift 还没有删除任务，有了之后一并关闭）；关闭时 SIGHUP，2 秒后 SIGKILL（SIGHUP 由 riftd 发给 shell 会话里的每个进程组，不依赖 shell 转发：Linux 上的 bash 收到 SIGHUP 会直接退出、不挂断后台任务；2026-12-15 补充）；`nohup` / `setsid` / tmux 脱离终端的进程不追杀。

## 原因与取舍

- 不用 SSE + POST（0009）：终端每个按键都要回送，现在转发写请求不复用连接，#28 后经中转还要多一次拼接，打字会卡。
- 不用自定义 HTTP Upgrade：能省掉 `ws`，但要自己写帧和心跳，手机以后也没法直接用 React Native 的 WebSocket。
- 不自己对 `/dev/ptmx` 发 ioctl：等于分平台重写 creack/pty。
- 收得慢的客户端不拖住 shell：发送队列满了就断开这个客户端，它按偏移重连补发；没人接时只写环形缓冲。
- `ws` 的类型只在 `declarations.d.ts` 里声明用到的几个方法，不加 `@types/ws`。

## 影响

新包 `internal/terminal`；`internal/api`、`internal/protocol`、`shared/types.ts`、`cmd/riftd`；桌面端 `src/terminal.ts`、`main.ts`、`preload.ts`、`panels/`。手机端暂不提供。
