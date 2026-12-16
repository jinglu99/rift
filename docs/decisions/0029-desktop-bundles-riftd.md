# 0029 桌面端自带 riftd 并管理它的后台服务

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：重要（负责人已确认，见 [桌面端体验反馈](../feedback/2026-12-15-desktop-trial.md) 方案 A 第二版） ｜ 取代：需求 F26

## 背景

需求 F26 定的是“riftd 未运行时，桌面端提示启动方式，不自动接管 riftd 的生命周期”。负责人从头体验时，首次打开桌面端就要去终端敲命令安装、加入，不符合“按不懂技术的用户设计”；已确认的界面稿（设置页的“本机后台服务 运行中 / 开机自动启动”）本来也要求桌面端管 riftd。

## 决定

riftd 和桌面端**一起装、一起升级，关窗口不停**：

- 安装包里带同版本的 riftd（macOS 在 `Rift.app/Contents/Resources/riftd`），由 `make desktop-riftd` 按 `VERSION` 编译到 `bin/app/riftd`，Forge 的 `extraResource` 放进包里；`make desktop-package` 和 `make e2e` 先编好它，缺了打包直接报错。不再复制到 `~/.local/bin`。
- 桌面端每次启动（`desktop/src/service.ts`）：
  1. 设置了 `RIFTD_SOCKET`（开发、e2e）或没有打包的 riftd（`npm start`）→ 不注册，直接连。
  2. 没注册后台服务，或注册的程序路径不是当前安装包里的 riftd（读 launchd plist / systemd unit，比较解析过符号链接的真实路径）→ 用安装包里的 riftd 执行 `riftd service install`。
  3. 注册的服务没有响应 → 同样重新 `service install`（服务可能被卸载过，install 会重新加载）。
  4. 在运行但 `/v1/info` 的 `riftd_version` 和桌面端版本不同 → 重新 `service install`，它会重启服务。
  5. 注册后最多等 20 秒，直到本地 socket 回答、且版本和桌面端一致；超时或注册失败显示“后台服务没能启动”和“重试”，不提示去终端运行命令（启动屏的样式见 [0081](0081-startup-page.md)）。
- 执行 riftd 时只传 `HOME` 和登录 shell 的 `PATH`（`$SHELL -ilc` 打印，5 秒超时，失败时在当前 PATH 后补上常见安装目录）：`service install` 会把 PATH 写进服务文件，从程序坞打开的应用 PATH 很短，Agent CLI 会找不到。
- 关窗口、退出桌面端都不停 riftd。
- 一行安装脚本 `install.sh` 保留，给没有桌面端的服务器用。

## 原因与取舍

- 注册交给 riftd 自己的 `service install`（决策 0020 那套），桌面端不重复写 plist / unit，只读它判断“注册的是不是我”。
- 版本一致靠“每次启动比对并重装”，而不是单独的升级流程：桌面端升级后第一次打开就会把服务换成新的 riftd。代价是 riftd 版本号必须和桌面端一致（决策 0012 已保证）。
- 真实的 launchd / systemd 注册只做单测和人工验证；e2e 用 `RIFTD_SOCKET` 跳过注册，避免改动跑测试那台电脑的后台服务。
