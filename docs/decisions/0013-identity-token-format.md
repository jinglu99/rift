# 0013 身份令牌用 Ed25519 紧凑格式

> 日期：2026-12-14 ｜ 状态：部分被 [0049](0049-token-binds-device-key.md) 取代 ｜ 级别：一般（自定）｜ 来源：M3 方案

> payload 字段已被决策 0049 取代：新增必填 `key`（设备公钥的 SHA-256），`node` 改为可选，`dev` 是服务端设备 ID；鉴权时 `key` 要等于 TLS 对端公钥的哈希。下面的签名格式、算法、时钟偏差和请求头继续有效。

## 背景

rift-server 给设备签发短期身份令牌，riftd 只用服务端公钥校验（sharing-and-server.md 第 2 节）。

## 决定

- 格式：`base64url(payload) + "." + base64url(签名)`，无填充；签名算法固定 Ed25519，对 payload 的 base64url 文本签名。
- payload 是 JSON：`uid`（用户 ID）、`dev`（设备 StableNodeID）、`iat`、`exp`（Unix 秒）。
- 校验时允许 2 分钟时钟偏差；签名、格式、过期任何一项不对都返回同一个错误。
- 请求头 `Authorization: Rift <token>`。实现在 `internal/token`，只用标准库。

## 原因与取舍

JWT 库要引入依赖，且有算法字段被篡改（`alg: none`、算法混淆）的历史问题；我们只有一种算法、四个字段，自己实现更小也更容易审查。

## 影响

`internal/token`、`internal/server`、`internal/auth`、`internal/serverclient`。
