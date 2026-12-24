# 0068 e2e 只在 GitHub Actions 上跑，CI 拆成并行任务

> 日期：2026-12-15 ｜ 状态：部分被 0074 取代（e2e 同时在 Linux 上跑，macOS 只在进 main 前必须通过）（本机跑 `make check` 的规定被 0166 修改） ｜ 级别：重要（修改决策 0002、0005，负责人 2026-12-15 要求）｜ 部分取代 0002、0005

## 背景

e2e 原先不进 CI（决策 0002），在本机或经 `make e2e-remote` 在测试 Mac 上跑：本机跑会弹窗抢焦点，测试 Mac 要单独维护 Go、Node 和依赖。CI 只跑在 Linux 上是因为私有仓库的 macOS 分钟按 10 倍计费（决策 0005），而仓库现在已公开，GitHub 托管的 runner 不再计费。原来的 CI 也只有一个串行任务，Go、桌面端、手机端依次跑，npm 依赖没有缓存。

## 决定

- `.github/workflows/ci.yml` 拆成四个并行任务：`go`（`make go-check`）、`desktop`（`make desktop-check`）、`mobile`（`make mobile-check`）跑在 `ubuntu-latest`；`e2e`（`make e2e`）跑在 `macos-latest`。
- 每次推送和 PR 都跑；只改 `docs/` 或 Markdown 时跳过。同一分支有新推送时取消旧的运行。npm 依赖按锁文件缓存，Go 由 `setup-go` 缓存。e2e 失败时上传 `desktop/test-results`。
- 不在本机或测试 Mac 上跑 e2e，删掉 `make e2e-remote`。`make e2e` 保留，作为 CI 调用的入口。
- 要在提交前看 e2e 结果时用 `make e2e-ci`（`scripts/e2e-ci.sh`）：用临时 index 把当前工作区（含未提交改动）做成快照提交，推到临时分支 `ci-e2e/<分支>-<时间>`，等这次 CI 结束并打印结果，然后删掉临时分支。不动当前分支、index 和 stash。
- `make check` 仍在本机跑；Linux 上的 CI 依然不能依赖 macOS 特有的行为。

## 原因与取舍

- e2e 目前只在 macOS 上跑通，放在 macOS runner 上不用改用例。Linux 加 xvfb 也许能跑，但还没验证过，等需要时另做。
- 快照推到公开仓库前，脚本会列出要带上的未跟踪文件，避免误传本地文件。

## 影响

`.github/workflows/ci.yml`、`Makefile`（`setup-desktop`、`setup-mobile`、`e2e-ci`）、`scripts/e2e-ci.sh`、`desktop/playwright.config.ts`（CI 上加 `github` 报告）、`AGENTS.md`、`README.md`、`docs/design/testing.md`、`docs/design/accounts-and-devices.md`。
