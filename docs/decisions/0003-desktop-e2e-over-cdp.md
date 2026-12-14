# 0003 桌面端 e2e 通过 CDP 连接打包后的应用

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：测试搭建

## 背景

Playwright 自带的 `_electron.launch` 需要 Node 的 `--inspect` 参数，而 `desktop/forge.config.mts` 的 Electron fuses 关闭了 `EnableNodeCliInspectArguments`（安全加固），打包后的应用无法用这种方式启动。

## 决定

- e2e 启动打包后的可执行文件，带 `--remote-debugging-port=<空闲端口>` 和独立的 `--user-data-dir`，Playwright 用 `chromium.connectOverCDP` 连接（`desktop/e2e/launch.ts`）。
- 不为了测试放开 fuses。
- 每个用例使用独立的 riftd socket 和临时目录；macOS 上 socket 放在 `os.tmpdir()` 下的短目录，避免超过 104 字节的路径上限。

## 原因与取舍

放开 `--inspect` 会让发布版本也能被注入调试，不可接受；测试开发模式（未打包）又测不到打包后的真实行为。CDP 连接两者都不牺牲。

## 影响

`desktop/e2e/`、`Makefile` 的 `e2e` 目标。
