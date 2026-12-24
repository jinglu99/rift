# 0074 e2e 同时在 Linux 和 macOS 上跑；macOS 只在进 main 前必须通过，分不到机器时用局域网测试 Mac

> 日期：2026-12-15 ｜ 状态：生效（部分被 0164 修改：开发分支不跑 macOS e2e；被 0173 修改：`dev` 上只取消刚开始的旧 CI） ｜ 级别：重要（负责人 2026-12-15 规定；部分取代 0068，补充 0069）

## 背景

e2e 原来只在 GitHub Actions 的 `macos-latest`（arm64）上跑（决策 0068），而这类机器常常排不上：同一天两次排队 15 分钟后被 GitHub 以“not acquired”取消。集成流程（决策 0069）每一步都要 e2e 通过，排不上队就会卡住整条流程。试验发现同一套 e2e 不改代码就能在 GitHub 的 ubuntu 机器上用 xvfb 跑通（66 个用例全过，约 4 分钟，几乎不排队）。

## 决定

- CI 里有两个 e2e 任务：`e2e-linux`（ubuntu + xvfb）和 `e2e-macos`（`macos-latest`），和 Go、桌面端、手机端检查并行。
- 开发分支和 `dev`：`scripts/ci-watch.sh`（`make ci-watch BRANCH=<分支>`，`make e2e-ci` 也用它）要求除 `e2e-macos` 以外的任务全部通过。`e2e-macos` 在其他任务结束前分到了机器就等它跑完、失败算失败；还在排队就不等，报告“macOS e2e 没分到机器，未跑”，不阻塞。
- 进 `main` 前要完整测试：`make ci-watch BRANCH=dev FULL=1` 还要求 macOS e2e 通过。`e2e-macos` 排队超过 `RIFT_E2E_QUEUE_MINUTES`（默认 15）分钟，或者没开始就被 GitHub 结束时，把同一个提交交给局域网测试 Mac 上的 e2e 队列跑 `make e2e`，用它的结果代替。
- 同一分支只保留最新的一轮：`ci.yml` 和 `dev-build.yml` 的 concurrency 会取消还没跑完的旧一轮；`ci-watch.sh` 等的那轮被取消、而分支上更新的提交包含它时，改等新的那轮，不报失败。
- 测试 Mac 上常驻一个 e2e 队列（`scripts/lan-ci/lan-ci.sh`，由 `make lan-ci-install` 装成用户登录后运行的 LaunchAgent `dev.rift.lan-ci`，目录 `~/rift-e2e/ci`）。多个任务同时要跑时按提交先后排队，一次只跑一个：e2e 要独占屏幕和端口，并行会互相干扰。每个任务限时 40 分钟（`RIFT_LAN_CI_TIMEOUT`），结束后清掉残留的应用和 riftd；worker 重启时把中断的任务记为失败；任务目录保留 7 天。
- `scripts/e2e-lan.sh`（`make e2e-lan COMMIT=<提交>`）用 `git archive` 把提交原样交给队列，打印排在第几位，等到结果后打印日志末尾并按结果退出；`--wait <任务号>` 可以接着等之前提交的任务。工作目录只保留 `desktop/node_modules`，锁文件变了才重装。测试 Mac 默认 `jinglu@192.168.2.6`，可用 `RIFT_E2E_HOST`、`RIFT_E2E_KEY` 改；需要 `~/rift-e2e/tools/go`、`~/rift-e2e/tools/node`，版本和 `go.mod`、`.nvmrc` 一致。
- 报告里写明 macOS e2e 是 GitHub 跑的、测试 Mac 代跑的，还是没跑。
- 不把测试 Mac 注册成 GitHub 自托管 runner。

## 原因与取舍

日常改动大多和平台无关，Linux 上的 e2e 能及时拦住它们；macOS 特有的行为（launchd、伪终端、打包）留到进 main 前一次性把关，避免每次都等 Mac 机器。代价是 macOS 特有的问题可能到进 main 前才发现。

仓库是公开的，自托管 runner 会让任何人提的 PR 在局域网机器上执行代码。由本机脚本在需要时 SSH 过去提交，只会跑负责人自己推送的提交。代价是测试 Mac 的结果不会显示在 GitHub 的检查状态里，只出现在脚本输出和报告中。

## 影响

`.github/workflows/ci.yml`、`scripts/ci-watch.sh`、`scripts/e2e-lan.sh`、`scripts/lan-ci/`、`scripts/e2e-ci.sh`、`Makefile`（`ci-watch`、`e2e-lan`、`lan-ci-install`）、`AGENTS.md`、`docs/design/testing.md`。
