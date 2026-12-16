# 0094 服务端生成的安装命令按构建时的发布标签选下载地址

> 日期：2026-12-16 ｜ 状态：生效 ｜ 级别：一般（负责人选定方案） ｜ 来源：添加 Linux 设备失败

## 背景

负责人用 dev 版 rift-server 添加 Linux 设备，复制的命令是 `.../releases/download/v0.1.1/install.sh | sh -s -- --login ...`，报“不认识的参数：--login”。决策 0020 让服务端按自己的版本号拼下载地址，但 `VERSION` 只在发正式版时才升，dev 上的构建也带着 `0.1.1`，于是指向了旧的正式版：那里的 `install.sh` 只认 `--join`，riftd 也没有 `login`。

## 决定

- 下载地址不再按版本号拼，改按构建时的发布标签：`make` 用 `-X main.releaseTag=$(RELEASE_TAG)` 写进 rift-server，默认地址是 `releases/download/<标签>`；标签为空（不经 make 的 `go build`）时用 `releases/latest/download`。
- `RELEASE_TAG` 默认 `dev-build`：本地 `make build` / `make dist`、推送 dev 后的测试包都指向 `dev-build` 预发布页。只有正式版流水线（`release.yml`）传 `RELEASE_TAG=v<版本>`。
- `install.sh` 的固定版本也用同一个标签，服务端和它生成的命令始终指向同一个 Release。
- `--download-url` 照旧可以覆盖。

## 原因与取舍

“是不是正式版”只有构建的人知道，按版本号猜会在两次发版之间一直猜错。默认 dev-build 的代价是：本地手工编出来再拿去当正式版部署的服务端会指向测试包，正式部署应使用 Release 里的二进制。

## 影响

部分取代 0020（“开发版指向 `latest`”）。改动：`Makefile`、`.github/workflows/release.yml`、`cmd/rift-server/main.go`、`internal/server/server.go`、`AGENTS.md`。
