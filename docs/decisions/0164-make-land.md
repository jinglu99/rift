# 0164 用 make land 推 dev；一份代码只跑一轮 CI；开发分支不跑 macOS e2e

> 日期：2026-12-24 ｜ 状态：生效（只改注释也不用重跑，见 [0174](0174-comments-need-no-ci.md)；几个分支可以整批跑一次，见 [0205](0205-batches-land-together.md)） ｜ 级别：重要（负责人 2026-12-24 确认三项改动；脚本的具体做法自定）｜ 来源：几个需求并行时推 `dev` 总被抢先；补充 [0091](0091-ci-on-latest-dev.md)，修改 [0074](0074-e2e-lan-fallback.md) 的 macOS e2e 范围

## 背景

几个任务并行往 `dev` 推，开发分支 CI 跑完时 `dev` 常常已经有新提交。0091 定了“变基无冲突就直接推，不重跑”，但只是文字，每次要手动 fetch、变基、推送，推送又被抢先时再来一遍。

查 2026-12-18 到 12-24 的 CI 记录，另有两处拖慢：

- `make e2e-ci` 的 66 个快照里有 49 个同时跑了两轮 CI。改动都已提交时快照本身没有改动，脚本以为 GitHub 不会触发 CI，就手动触发一轮；实际上快照下面的提交也是第一次推上去，66 次全都自动触发了。两轮抢同样的机器，40 对都有结果的里有 3 对一轮通过、一轮失败。
- 除 `e2e-macos` 外的任务约 6 分钟跑完，分到 Mac 时整轮约 13 分钟。0074 规定它只在进 `main` 前必须通过，但分到了机器就要等，失败也算失败。

## 决定

1. `make land`（`scripts/land.sh`）把当前分支推到 `dev`：取最新 `origin/dev`，有新提交就变基，再快进推送；推送时又被抢先就再来一次，不强推。
2. 推之前确认这份改动通过了 CI。`make e2e-ci` 通过后把改动的哈希（`scripts/ci-change.sh`：相对 `dev` 的 diff，去掉行号，不含文档和设计稿）记在 `.git/rift-ci-passed`，各 worktree 共用；`make land` 算出的哈希不在里面就停下。无冲突的变基不改变哈希，手动变基过也认；跑完 CI 又改了代码、解冲突改了代码就不认，要重跑。文档和设计稿的改动、冲突都不影响，只改它们的不用 CI（决策 0113）。
3. `dev` 最近一轮 CI 有任务失败时停下（`e2e-macos` 没分到机器不算）；还在跑、没有失败的不挡。推的就是修复时用 `make land FIX=1`。
4. 变基有冲突、有没提交的改动时停下，分支保持原样，不停在变基中途。
5. `make e2e-ci` 推送后先等 GitHub 自己触发的那一轮，60 秒（`RIFT_CI_PUSH_WAIT`）内没有才手动触发。
6. `e2e-macos` 只在 `dev`、`main`、版本标签和 PR 上跑，其他分支跳过。进 `main` 前必须通过的规定不变。

## 原因与取舍

- 只认 `make e2e-ci` 的记录，不认推送开发分支跑的 CI：那种情况按 0091 手动推。
- 哈希不含文档：每个需求都往 `docs/decisions/README.md` 末尾加一行，并行时几乎必然冲突，为它重跑一轮 CI 没有意义。
- 哈希不用 `git patch-id`：它不看二进制文件的内容，换了图标也会当成没变。
- 改动附近的几行被 `dev` 改过时，手动变基后哈希会变，要重跑一轮。这是偏保守的一边；由 `make land` 自己变基不受影响，因为它在变基前核对。
- 只在 macOS 上出现的问题会晚到 `dev` 才发现。换来开发分支少等一半时间，Mac 机器留给 `dev`。开发分支上要看 macOS 的结果时用 `make e2e-lan`。
- GitHub 的合并队列只支持组织名下的仓库，这个仓库在个人账号下，用不了。

## 影响

`scripts/land.sh`、`scripts/ci-change.sh`、`scripts/e2e-ci.sh`、`scripts/ci-watch.sh`、`.github/workflows/ci.yml`、`Makefile`、`test/fake-gh`、`test/integration/land_test.go`、`AGENTS.md`、`docs/design/testing.md`。
