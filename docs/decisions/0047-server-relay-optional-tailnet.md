# 0047 服务端中转，tsnet 变成可选

> 日期：2026-12-15 ｜ 状态：草稿（方向负责人已定，细节随设计批准生效）｜ 级别：重要（负责人确认）｜ 来源：反馈 2026-12-15 #28，设计 [relay-and-connectivity.md](../design/relay-and-connectivity.md)

## 背景

设备之间只能经 tailnet 互连：服务端必须配 Tailscale OAuth 凭证，网络屏蔽 UDP / DERP 或和官方客户端冲突时设备之间彻底不通；鉴权第一关也绑在 tailnet 标签上。

## 决定

- rift-server 增加中转服务：设备之间不能直连时，经服务端转发端到端加密的字节。
- tsnet 变成可选：服务端配了 Tailscale 凭证时设备登录后自动加入，访问其他设备时先试 tsnet、不行退回中转；没加入的设备只走中转。服务端不配 Tailscale 凭证也能完整运行。
- 单台设备可以用 `riftd up --no-tailnet` 或桌面端“本机后台服务 › 尝试直连”关掉 tsnet（自定）。
- 服务端看不到中转内容，但能看到元数据（哪台连哪台、何时、多少字节）；需求第 7 节“服务端不经手任务内容和凭证”批准后改为这一说法。

## 原因与取舍

- 只在服务端内嵌 DERP、tsnet 仍然必选：负责人已否决，部署门槛和“tailnet 不通就没办法”都没解决。
- 中转用 WebSocket 跑在现有 HTTPS 上，反向代理（Caddy）不用另开端口。

## 影响

批准后取代 device-discovery.md 第 1、3.2–3.6 节和 sharing-and-server.md 第 2、3 节的相关原则，需求第 7 节“服务端”“鉴权”“tailnet 访问规则”三行。具体实现见 0048–0052。
