# 0012 版本号统一来源：根目录 VERSION

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：M2 方案

## 决定

- 仓库根目录 `VERSION` 文件是唯一版本号来源（如 `0.1.0`）。
- `make build` 用 `-ldflags -X` 注入 riftd、rift-server 的 `main.version`；未注入时显示 `dev`。
- 桌面端 `package.json`、手机端 `package.json` 和 `app.json` 的版本号必须与 `VERSION` 一致，`scripts/version-check.sh` 在 `make check` 里校验。改版本先改 `VERSION`，再同步其他文件。

## 影响

`Makefile`、`cmd/*`、`scripts/version-check.sh`。
