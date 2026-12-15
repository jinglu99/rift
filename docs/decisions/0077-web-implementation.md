# 0077 网页版的实现选择

> 日期：2026-12-16 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：[plans/web.md](../plans/web.md) 第 5 节 6、8–10

## 背景

决策 0076 定了网页网关的方向，剩下的是网关身份、会话、发布和界面代码怎么组织。

## 决定

- **网关身份**：rift-server 每次启动生成 Ed25519 网关密钥，只在内存；网关令牌 `{uid, dev: "web-gateway", key}` 由服务端签名密钥直接签，10 分钟有效。riftd 不固定发起方公钥，换钥不影响。
- **拨号**：`relay.Hub.DialInternal` 与 `ServeDial` 共用检查和计数，只是发起方不建 WebSocket；流登记在活动流表里，撤销分享、停用账号照样立即断开，流量记在该用户名下。
- **每用户一份目录**：用户有活跃会话时建一份 `devices.Directory` + `discovery.Discoverer` + `peerlink.Dialer`（只走中转），30 分钟没有请求就释放。
- **会话**：256 位随机值，库里只存 SHA-256（表 `web_sessions`），Cookie `HttpOnly; Secure; SameSite=Strict; Path=/web/api`，30 天、使用时顺延；非 GET 必须带 `X-Rift-Web: 1` 且 `Origin` 同源，WebSocket 升级检查 `Origin`。改密码、重置密码、停用账号删掉该用户全部会话。
- **接口形状**：`/web/api/` 下的路径与 riftd 给桌面端的本地接口一致，未登记的路径 404。
- **发布**：网页产物 `//go:embed` 进 rift-server，仓库只放占位页；`make web` 构建并拷入，`make dist` / `make release` 依赖它，`make check` 不依赖。
- **界面**：桌面端渲染进程代码原样复用，`desktop/src/web/webrift.ts` 实现 `Rift`；请求路径抽到 `desktop/src/routes.ts` 两边共用；差异只看 `Rift.platform`。

## 原因与取舍

接口形状和本地接口一致，界面就不用分叉，手机节点也是这么做的（决策 0025）。网关密钥不落盘就没有新的私钥文件要保护。Cookie 加自定义请求头和 `Origin` 检查是浏览器防跨站请求的标准做法，不需要另做 CSRF 令牌。

## 影响

`internal/relay/hub.go`、`internal/server`（`web*.go`、`web/`、存储迁移）、`cmd/rift-server`、`desktop/src/web/`、`desktop/src/routes.ts`、`desktop/vite.web.config.mts`、`Makefile`。
