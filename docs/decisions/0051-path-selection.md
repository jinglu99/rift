# 0051 选路、切换和设备目录以服务端为准

> 日期：2026-12-15 ｜ 状态：tsnet 部分被 0157 暂停，其余生效 ｜ 级别：一般（自定）｜ 来源：设计 [relay-and-connectivity.md](../design/relay-and-connectivity.md) 第 7 节

## 决定

- 设备目录以服务端 `accessible-devices` 为准；tailnet 成员列表只用来判断能不能走 tsnet（服务端支持 tailnet、本机已加入、目标在线带 `tag:rift-device`、节点 ID 等于服务端记录的 `node_id`）。不再取两者交集。
- 新连接：能走 tsnet 就先拨 tsnet，1.5 秒内没完成 TLS 握手就并行发起中转，先完成的胜出。
- tsnet 失败后 30 秒内直接中转；之后每次心跳在后台探测 tsnet，连续 2 次成功才切回，失败时探测间隔加倍到 5 分钟。
- 已建立的连接不迁移；切回 tsnet 时主动关掉经中转的空闲连接和 SSE（客户端按序号重连），不动进行中的写请求。
- `protocol.Device.path`：`direct`（tsnet 点对点，或以后的内网直连）、`tailnet_relay`（tsnet 经 DERP）、`server_relay`；界面只说“直连 / 中转”，详细说明放悬停。

## 原因与取舍

先给 tsnet 1.5 秒，让有 tsnet 的设备绝大多数流量不经服务端；连续 2 次才切回，避免网络抖动时来回切。

## 影响

`internal/peerlink`、`internal/devices`、`internal/discovery`、`internal/mobilenode`、`internal/protocol`、`shared/types.ts`、桌面端和手机端设备卡片。
