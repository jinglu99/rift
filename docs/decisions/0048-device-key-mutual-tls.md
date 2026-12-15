# 0048 设备密钥与端到端双向 TLS

> 日期：2026-12-15 ｜ 状态：草稿（待负责人确认 Q1、Q2）｜ 级别：重要（安全）｜ 来源：设计 [relay-and-connectivity.md](../design/relay-and-connectivity.md) 第 4、5 节

## 背景

走中转时没有 tailnet 的 WhoIs，需要一种不依赖传输路径的设备身份，并且让服务端只能看到密文。

## 决定

- 每台设备（riftd、手机节点）第一次登录时生成 Ed25519 设备密钥，私钥存 `device.key`（0600），公钥随登录请求登记到服务端 `devices.pubkey`。一个设备 ID 的公钥只能设一次，退出或被移除时删掉私钥。
- 设备之间的每条连接（tsnet 和中转都一样）先做 TLS 1.3 双向握手，只用标准库：证书是现场用设备密钥生成的自签证书，不落盘；ALPN `rift/1`。
- 发起方校验对端公钥等于 `accessible-devices` 给出的公钥，且和本机 `peers.json` 里固定的一致，否则断开、不发送任何 HTTP 请求。
- 接收方要求对端出示 Ed25519 证书，“这把钥匙属于谁”由令牌判断（0049）。
- `auth.Remote` 对 tsnet 监听和中转监听挂同一个 handler；tsnet 路上额外检查 WhoIs 标签。

## 原因与取舍

- Noise：要新增依赖，握手模式、密钥确认要自己处理；TLS 1.3 在标准库里，且 V1.1 子网 riftd 本来就要“TLS + 固定指纹”，可以共用。
- tsnet 路上也套 TLS 会多一点 CPU，但换来两条路完全一样的身份判断，避免“某条路少查一项”。
- 公钥固定（TOFU）防止被入侵的服务端悄悄替换已有设备的公钥。

## 影响

新包 `internal/peerlink`；`internal/auth`、`internal/devices`、`internal/discovery`、`internal/mobilenode`、`internal/server`（`devices.pubkey`）、`internal/protocol`（`LoginDevice.pubkey`、`AccessibleDevice.pubkey`）。
