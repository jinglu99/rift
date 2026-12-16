# 0101 一键安装 Agent 的补充：Claude Code 登录关闭非必需请求，agy 先查处理器

> 日期：2026-12-16 ｜ 状态：生效 ｜ 级别：一般 ｜ 来源：真机测试（Astra：QEMU 虚拟机，经透明代理上网）

## 背景

决策 0099 的登录终端只运行 Agent 自己的登录命令。在 Astra 上实测：

1. `claude auth login` 在 90 秒内一个字都不输出：它把终端切到原始模式，先等启动时的非必需请求（遥测、更新检查等），其中有请求一直挂着，界面就一直不画。用户看到空白终端，只能关掉。带上 `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` 后 0.1 秒就输出登录链接和「Paste code here if prompted >」。
2. agy 能装上，但一运行就退出：`FATAL ERROR: This binary was compiled with pclmul enabled, but this feature is not available on this processor`。Astra 的处理器是 QEMU 默认的 `QEMU Virtual CPU version 2.5+`，`/proc/cpuinfo` 里没有 `pclmulqdq`。

## 决定

1. Claude Code 的登录终端额外带 `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`（`agentinstall.LoginEnv`）。只影响登录命令，任务照旧；它不涉及 `ANTHROPIC_BASE_URL` 和令牌，不碰安全红线。
2. 在 Linux x86-64 上，安装和登录前读 `/proc/cpuinfo`，缺 Agent 官方构建需要的指令（目前只有 agy 的 PCLMUL）就拒绝，回 409 和大白话原因，提示虚拟机把 CPU 类型改成直通宿主机（host）。读不到或没有 flags 行时不拦。
3. 其他系统和架构不检查：agy 的报错只在 x86-64 上见过，macOS 和 ARM 没有这条指令的问题。

## 原因与取舍

- 让用户装完再看到一段崩溃信息，不如在点安装时就说清楚，并且告诉他能怎么改。
- 只列确认过的指令，不猜 agy 还要哪些（比如 AVX）；以后遇到再补进 `CPUNeeds`。

## 影响

- `terminal.Manager.AttachCommand` 多一个 `env` 参数；`api.Installer` 多一个 `Unsupported`；协议不变。
