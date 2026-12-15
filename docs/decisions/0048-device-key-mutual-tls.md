# 0048 设备密钥与端到端双向 TLS 1.3

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：重要（安全，负责人确认 2026-12-15：“用最安全的方式”）｜ 来源：设计 [relay-and-connectivity.md](../design/relay-and-connectivity.md) 第 4、5 节

## 背景

走中转时没有 tailnet 的 WhoIs，需要一种不依赖传输路径的设备身份，并且让服务端只能看到密文。

## 决定

- 每台设备（riftd、手机节点）第一次登录时生成 Ed25519 设备密钥，私钥存 `device.key`，公钥随登录请求登记到服务端 `devices.pubkey`。一个设备 ID 的公钥只能设一次；退出或被移除时删掉私钥。
- 设备之间的每条连接（tsnet 和中转都一样）先做 TLS 1.3 双向握手，**只用 Go 标准库 `crypto/tls`**，不引入 Noise 或其他加密库。
- 加固项（全部是硬性要求，每条有拒绝用例）：
  1. `MinVersion`、`MaxVersion` 都锁定 TLS 1.3，不允许降级。
  2. 双方都用 Ed25519 设备密钥现场生成自签证书（只含公钥、有效期 1 小时、每条连接重新生成、不落盘）；对端不是单张 Ed25519 自签证书一律拒绝。
  3. 不加载、不信任系统 CA；对端身份只按服务端签过的公钥哈希判断：发起方比对 `accessible-devices` 给的公钥，接收方比对令牌里的 `key`（0049）。
  4. 本机固定已见过的“设备 ID → 公钥”（`peers.json`），发现变化就拒绝并提示“这台设备的身份变了”。
  5. 关闭会话恢复：`SessionTicketsDisabled: true`、不设 `ClientSessionCache`，每条连接都完整握手、都执行对端校验。
  6. 设备私钥只存本机，权限 0600，不进日志、SQLite 和错误信息；启动时权限不是 0600 或属主不是当前用户就拒绝使用。
  7. 密钥交换只用 `X25519MLKEM768`（优先）和 `X25519`：标准库自带的混合后量子方案，防止中转经过服务端的密文被“现在截下、以后解密”。
  8. 公钥比对写在 `VerifyConnection` 回调里；`InsecureSkipVerify` 只允许和它配套出现，由单测扫描源码保证。
  9. 令牌只在握手和对端公钥核对通过之后才发出。
  10. ALPN 固定 `rift/1`，不匹配直接断开。
- `auth.Remote` 对 tsnet 监听和中转监听挂同一个 handler；tsnet 路上额外检查 WhoIs 标签。

## 原因与取舍

- Noise：要新增加密库，握手模式和密钥确认要自己处理；标准库 TLS 1.3 经过广泛审计，且 V1.1 子网 riftd 本来就要“TLS + 固定指纹”，可以共用。
- 第 7–10 条是负责人要求之外补的、不需要新库的加固。
- 不采用：私钥放进系统钥匙串（要 cgo 或新依赖，服务器上没有统一的密钥服务）；TLS 导出密钥做额外通道绑定（令牌已绑定对端公钥，不增加安全性）。
- tsnet 路上也套 TLS 会多一点 CPU，换来两条路完全一样的身份判断。

## 影响

新包 `internal/peerlink`；`internal/auth`、`internal/devices`、`internal/discovery`、`internal/mobilenode`、`internal/server`（`devices.pubkey`）、`internal/protocol`（`LoginDevice.pubkey`、`AccessibleDevice.pubkey`）、`shared/types.ts`。
