# 0049 身份令牌绑定设备公钥

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：重要（安全、不兼容协议改动，负责人确认 2026-12-15）｜ 来源：设计 [relay-and-connectivity.md](../design/relay-and-connectivity.md) 第 4.3、9 节 ｜ 部分取代 0013（payload 字段）

## 背景

M4.5 的令牌带 `uid`、`dev`、`node`，校验要求 `node` 等于 WhoIs 查到的 tailnet 节点，防止令牌被拷到别的设备上用。中转路上没有 WhoIs。

## 决定

- payload 新增必填 `key`：设备公钥的 SHA-256（base64url）；`node` 改为可选（加入了 tailnet 才有）。签名格式、算法不变（0013），有效期 24 小时（M4.5）。
- 鉴权第一关：`key` 必须等于本条 TLS 连接对端公钥的哈希；有 `node` 且来自 tsnet 时还要等于 WhoIs 节点，并检查标签。
- 服务端签令牌时从 `devices.pubkey` 取值；登录时必须带公钥，没有公钥的设备记录不签发令牌。
- `protocol.Version` 和 M4.5 一起升到 2；M4.5 不单独发版，不做公钥补登记的迁移。开发版留下的没有 `device.key` 的登录状态按“需要重新登录”处理。

## 原因与取舍

令牌里由服务端签公钥哈希，接收方不用提前同步所有来访设备的公钥，仍然可以离线校验。也考虑过直接用设备公钥签名每个请求代替令牌，但令牌已经承载用户和过期信息，改动更大。

## 影响

`internal/token`、`internal/auth`、`internal/server`、`internal/serverclient`。0013 已标“部分被 0049 取代”。
