# 0050 中转协议：控制连接 + 每条流一条 WebSocket

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般（自定）；改为直接依赖 coder/websocket 为重要（负责人确认 2026-12-15）｜ 来源：设计 [relay-and-connectivity.md](../design/relay-and-connectivity.md) 第 6 节

## 背景

中转要穿过反向代理、能在手机（gomobile）里跑，服务端只转发字节。

## 决定

- 接口：`GET /v1/relay/listen`（riftd 的控制连接）、`GET /v1/relay/dial?device=<id>`（发起一条流）、`GET /v1/relay/accept?stream=<id>`（目标接起）、`GET /v1/server-info`。都用设备凭证，在升级为 WebSocket 之前鉴权。
- 每条 TCP 级连接对应一次 dial/accept 拼接，不在一条 WebSocket 里自己做多路复用；服务端两个方向 `io.Copy`。
- 控制连接只传 JSON 文本：`incoming`、`trust_changed`、`replaced`。手机不建控制连接。
- 流 ID 128 位随机、一次性、5 秒有效；目标 5 秒内不 accept 返回 504，不在线返回 404。
- （心跳和重连间隔已由 [0244](0244-broken-connections-within-a-minute.md) 修改）心跳 25 秒，2 次没回判掉线；同设备新控制连接替换旧的；数据流双向 10 分钟没字节断开，最长 24 小时；重连 1 秒起翻倍到 60 秒，±20% 随机。
- WebSocket 用 `github.com/coder/websocket`，改为直接依赖（tsnet 本来就间接依赖，负责人确认）。

## 原因与取舍

- 自建多路复用（或 yamux）要自己做流控和队头阻塞处理，还要新依赖；HTTP 连接池复用后，一条流一次拼接的额外往返影响很小。
- 自定义 HTTP Upgrade 协议不用依赖，但很多代理只认 WebSocket。

## 影响

新包 `internal/relay`（rift-server、riftd、手机节点共用）。
