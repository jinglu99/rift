# 0025 手机内嵌 Go 节点，界面经带密钥的回环接口访问

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：重要（安全），负责人确认 ｜ 来源：M4 方案风险 #2

## 背景

手机要加入 tailnet、发现设备、把请求转发给执行设备。原型 C 已在 Android 上验证 tsnet 可以经 gomobile 跑在 App 里。剩下的问题是 React Native 界面怎么和这个 Go 节点说话。

## 决定

- App 内嵌 Go 写的手机节点（`internal/mobilenode`，经 `mobile/native/riftbind` 打包），负责加入、发现、设备目录和转发；不在 tailnet 上监听任何端口。
- 节点只在 `127.0.0.1` 的随机端口提供 HTTP，接口形状和 riftd 给桌面端的一样（`/v1/devices`、`/v1/devices/{id}/v1/...`）。
- 同一台手机上的其他 App 也能连回环地址，所以每次启动生成一个随机密钥，只经原生模块交给 Rift 自己的界面；请求不带 `Authorization: Local <密钥>` 一律 401，比较用常量时间。端口和密钥不写日志、不落盘。

## 原因与取舍

界面可以直接复用桌面端的接口和 `shared/` 里的状态归约，事件流也能沿用 SSE。另一种做法是把每个接口都包成原生模块方法，但流式事件和取消请求在原生模块里要自己实现一遍，工作量大很多。

## 影响

手机端的数据层（`mobile/src/rift/client.ts`）按 HTTP + `Local` 密钥实现；`internal/mobilenode` 的回环接口要有拒绝无密钥、错密钥请求的测试。
