# 0197 正式版另发 dmg，zip 留给自动更新

> 日期：2026-12-25 ｜ 状态：生效 ｜ 级别：一般（负责人确认）｜ 来源：负责人问安装包为什么不是 dmg；补充 0171、0196

## 背景

Mac 只有 zip：解压后容易直接在“下载”文件夹里运行，这样既不能自动更新，后台服务也会登记到临时位置。

## 决定

- 正式版同时发 `rift-<版本>-macos-arm64.dmg` 和 zip，两个包里是同一个应用。dmg 里只有 Rift 和“应用程序”的快捷方式。
- `make desktop-mac-dmg` 用系统的 `hdiutil` 打，打完挂载一次，检查里面应用的签名。
- 缺了 dmg，Release 不公开。它不写进 `update.json`：客户端仍下载 zip 更新。
- 测试包仍只有 zip，在 Linux 上打。

## 原因与取舍

- 不让自动更新改用 dmg：已经发布的 0.1.4 只认 zip，而且挂载、复制、卸载比解压多出几种失败情况。
- 不做背景图和图标排列：要用脚本控制 Finder，在 CI 上容易失败。
- 没有苹果开发者签名，第一次打开仍要手动放行。

## 影响

`scripts/desktop-mac-dmg.sh`、`Makefile`、`.github/workflows/release.yml`、`cmd/rift-release`、`README.md`、`AGENTS.md`。
