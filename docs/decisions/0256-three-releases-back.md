# 0256 新版至少能和往前 3 个正式版的设备一起用

> 日期：2026-12-30 ｜ 状态：生效 ｜ 级别：重要（负责人 2026-12-28 要求，2026-12-30 确认怎么数、在哪里调）｜ 来源：“以后迭代需要开始考虑兼容性，最低兼容版本至少低 3 个版本（可配置）”；取代 [0095](0095-lazy-task-history.md)、[0163](0163-lazy-history-window.md) 里“各端一起升级、不兼容旧版”的做法

## 背景

各台设备不会同时升级，服务端还要先升。以前两台设备的 `protocol.Version` 必须相等，这个号一加，没升级的设备马上连不上。0.1.4 到 0.1.8 都是 4，所以现在还没有人碰到。

## 决定

1. **按正式发布的版本数**：0.1.9 要能和 0.1.6、0.1.7、0.1.8 一起用。个数只写在 `protocol.CompatibleReleases` 一处，改了从下一版生效，不做成设置：能兼容多旧取决于代码里还留着哪些旧做法，运行时调大没有用。
2. **每一版支持一段协议版本**，从 `MinVersion` 到 `Version`。两台设备的范围有重叠就能连，否则说明要更新哪一边。
3. **`Info.protocol` 和换令牌时上报的，都是还支持的最旧版本**，最新的放在新字段 `protocol_latest`。0.1.8 及更早的设备只认 `protocol` 和自己的相等，已经装出去改不了；这样它们也愿意连新版。没有 `protocol_latest` 的，就当它只支持 `protocol` 那一个。
4. **检查时核对**：`TestSpeaksWithEarlierReleases` 按 `docs/releases/` 里的发版说明往前数，那一版说的协议低于 `MinVersion` 就失败。`Version` 加一时，还要在测试的 `firstRelease` 里写上由哪一版带来。版本号升上去之前按已发布的那一版往前数，会多留一版。
5. **更旧但说得通的不拦**：超出 3 个版本、协议仍有重叠的照样能连，只是不保证。
6. 设备刚登录、还没换过令牌时，服务端把它的协议记成 0（不知道），不再填服务端自己的。

## 以后改协议时

- 能只加字段就只加，`Version` 不变；对方没有新功能时怎么办，看 `Info` 里报的能力（如 `hub`、`steers`）。
- 非改不可时，`Version` 加一，`MinVersion` 不动，对旧设备继续用旧做法（用 `Info.Protocols()` 看对方支持到哪）。
- 等说旧协议的版本都出了范围，再调高 `MinVersion`，删掉旧做法。

检查只能看出版本号有没有守住，看不出旧做法是不是真的还能用。改了协议，合进 `dev` 前要拿真的旧版程序混用一遍。

## 影响

`internal/protocol/{protocol,compat}.go`、`internal/devices`、`internal/discovery`、`internal/server/accounts.go`、`internal/serverclient`、`cmd/riftd`、`shared/types.ts`。`protocol.Version` 不变，不改数据库。
