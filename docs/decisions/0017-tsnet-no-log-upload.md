# 0017 tsnet 不上传日志，实现放在 internal/tailnet/ts

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：M3-7

## 背景

tsnet 默认把节点的调试日志上传到 Tailscale 的日志服务（log.tailscale.io）。这些日志不受我们控制，与“日志里不出现任何令牌或凭证”的红线冲突，也会把设备信息发给第三方。

## 决定

- `internal/tailnet/ts` 在启动 tsnet 前调用 `envknob.SetNoLogsNoSupport()`，等同 `TS_NO_LOGS_NO_SUPPORT=true`：日志只写进本机状态目录（`~/.rift/tailnet/`，0700），不上传。tsnet 的内部日志丢弃，只把面向用户的提示（如需要登录）交给 riftd 的日志。
- 真实实现放在子包 `internal/tailnet/ts`，`internal/tailnet` 只保留接口；这样只用假 tailnet 的包和测试不引入 tailscale.com 的依赖。
- 是否加入过以状态目录里的 `tailscaled.state` 为准：没有它又没有加入密钥时返回 `ErrNotJoined`，不让 tsnet 走浏览器登录。
- 单元测试用 tailscale.com 自带的 `testcontrol` 和本机 DERP 在进程内组网，不依赖网络和 Tailscale 账号；`Network.ControlURL` 只给测试使用。

## 原因与取舍

关掉上传后 Tailscale 官方无法帮忙排查这些节点的问题（"no logs, no support"）。Rift 的设备都由用户自己管理，排查用本机日志即可。

## 影响

管理后台里这些设备可能显示日志已关闭；需要排查时看设备上 `~/.rift/tailnet/` 里的日志文件。
