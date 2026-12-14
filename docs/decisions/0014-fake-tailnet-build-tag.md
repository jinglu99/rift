# 0014 假 tailnet 只在 rifttest 构建标签下编译

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：M3 方案

## 背景

多设备的集成测试和 e2e 不能依赖网络和 Tailscale 账号（AGENTS.md 完成标准第 4 条），但远程鉴权要用 tailnet 的 WhoIs 结果。

## 决定

- `internal/tailnet` 定义 `Network` 接口（加入、监听、拨号、WhoIs、成员列表和变化）；真实实现用 tsnet。
- 假实现放在 `internal/tailnet/fake`，文件带 `//go:build rifttest`。每台假设备在共享目录里有一个 unix socket，拨号时先写一行调用方身份，WhoIs 读这一行；成员列表是同目录下的 JSON 文件。
- 集成测试和 e2e 用 `go build -tags rifttest` 编译 riftd，并用 `--fake-tailnet <目录>` 启动。正式构建没有这个参数，也没有这段代码。

## 原因与取舍

假实现让调用方自报身份，如果进了正式构建就是一个后门；用构建标签保证它只存在于测试二进制里。也考虑过在 127.0.0.x 上用不同地址区分设备，但 macOS 默认只有 127.0.0.1。

## 影响

`internal/tailnet`、`cmd/riftd`、`test/integration`、`Makefile` 的 e2e 目标。
