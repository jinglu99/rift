# 0049 身份令牌绑定设备公钥

> 日期：2026-12-15 ｜ 状态：草稿（待负责人确认 Q2、Q5）｜ 级别：重要（安全、不兼容协议改动）｜ 来源：设计 [relay-and-connectivity.md](../design/relay-and-connectivity.md) 第 4.3、9 节 ｜ 批准后部分取代 0013（payload 字段）

## 背景

M4.5 的令牌带 `uid`、`dev`、`node`，校验要求 `node` 等于 WhoIs 查到的 tailnet 节点，防止令牌被拷到别的设备上用。中转路上没有 WhoIs。

## 决定

- payload 新增必填 `key`：设备公钥的 SHA-256（base64url）；`node` 改为可选（加入了 tailnet 才有）。签名格式、算法、有效期不变（0013、24 小时）。
- 校验：`key` 必须等于本条 TLS 连接对端公钥的哈希；有 `node` 且来自 tsnet 时还要等于 WhoIs 节点。
- 服务端签令牌时从 `devices.pubkey` 取值；设备没有登记公钥时 `POST /v1/token` 返回 409。
- 已登录但没有公钥的设备（M4.5 版本）升级后用设备凭证调 `PUT /v1/devices/self/pubkey` 补登记，只在为空时接受。
- `protocol.Version` 加一：M4.5 发版前合入并进 2，否则升到 3（待确认 Q5）。

## 原因与取舍

令牌里由服务端签公钥哈希，接收方不用提前同步所有来访设备的公钥，仍然可以离线校验。也考虑过直接用设备公钥签名每个请求代替令牌，但令牌已经承载用户和过期信息，改动更大。

## 影响

`internal/token`、`internal/auth`、`internal/server`、`internal/serverclient`。批准后 0013 标“部分被 0049 取代”。
