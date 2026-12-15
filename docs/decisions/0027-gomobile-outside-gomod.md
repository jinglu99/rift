# 0027 gomobile 依赖不进 go.mod，只在打包手机节点时临时加入

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般 ｜ 来源：M4 方案风险 #6

## 背景

`gomobile bind` 要求 `golang.org/x/mobile` 出现在当前模块的 go.mod 里，但 riftd、rift-server 都用不到它；本机访问 `proxy.golang.org` 也不稳定。

## 决定

- `make mobile-native`（`scripts/mobile-native.sh`）打包前临时 `go get golang.org/x/mobile/bind`，结束时（含失败）把 go.mod、go.sum 恢复原样；项目依赖里不出现 x/mobile。
- 下载不通时由调用方设置 `GOPROXY` 环境变量（例如 `GOPROXY=https://goproxy.cn,direct make mobile-native`），脚本不写死镜像。
- AAR 输出到 `mobile/modules/rift-node/android/libs/repo`（本地 maven 仓库，不进 git）；`make mobile-native` 不进 `make check` 和 CI。

## 原因与取舍

保持 go.mod 只含发版程序真正用到的依赖，`make check` 和 CI 不需要 Android 工具链。代价是每次打包都要联网解析一次 x/mobile，版本跟着最新走；需要固定版本时再改成 `go get golang.org/x/mobile/bind@<版本>`。
