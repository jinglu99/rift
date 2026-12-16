# 0020 一行安装脚本从 GitHub Releases 下载

> 日期：2026-12-15 ｜ 状态：部分被 [0094](0094-server-download-by-release-tag.md) 取代（下载地址改按构建时的发布标签） ｜ 级别：重要（负责人确认）｜ 来源：M3-12 部署

## 背景

加入新设备原来要先手动拿到 riftd 二进制，再运行 `riftd up --join`，加入后按 Ctrl-C，再运行 `riftd service install`。需求 F2 要求 Linux 有一行安装脚本，需要定二进制从哪里下载。

## 决定

- 推送 `v<版本>` 标签后由 GitHub Actions 把各平台的 riftd、rift-server、`install.sh` 和 `SHA256SUMS` 上传到同名 GitHub Release。
- rift-server 生成的加入命令改为 `curl -fsSL <下载地址>/install.sh | sh -s -- --join '<服务端地址>#<加入码>'`，下载地址默认指向服务端自己版本的 Release，开发版指向 `latest`。
- `install.sh` 校验 `SHA256SUMS` 后才安装到 `~/.local/bin`，然后用新增的 `riftd join` 加入、`riftd service install` 常驻。
- 不需要 root；以 root 运行只提示。

## 原因与取舍

GitHub Releases 免费、和公开仓库在一起，用户只需一条命令。下载地址按服务端版本固定，避免新设备装到和服务端不兼容的版本。校验和只防下载损坏，防不了 Release 本身被篡改；代码签名和安装包留到 M7。

## 影响

发版流程多一步推标签；`docs/design/device-discovery.md` 的加入步骤和桌面端“添加设备”的说明随之改为一行命令。
