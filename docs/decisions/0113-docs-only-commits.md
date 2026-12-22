# 0113 只改文档和设计稿的提交不跑检查和 CI

> 日期：2026-12-17 ｜ 状态：生效（第 5 条的找法已被 [0127](0127-ci-watch-run-of-a-docs-only-tip.md) 修改：先等最新提交自己那一轮，没有才沿用代码相同的提交；第 2、4 条的 `.artideck/` 已被 [0128](0128-designs-in-repo.md) 改为 `design/`） ｜ 级别：重要（负责人 2026-12-17 要求）｜ 来源：提交设置页改版和设备设置的方案

## 背景

`AGENTS.md` 要求每次提交前跑 `make check`，进 `dev` 前跑完整 CI。只改方案文档、决策记录、Artideck 设计稿时，这些检查覆盖不到改动的内容，却要等几分钟到几十分钟。

## 决定

1. 只改文档和设计稿的提交，不跑 `make check`，也不跑 `make e2e-ci`、不等 `make ci-watch`，直接提交。
2. “文档和设计稿”指：`docs/` 下的文件、`.artideck/` 下的画板和文档、`AGENTS.md` 和各目录的 `AGENTS.md` / `CLAUDE.md`。
3. 只要同一个提交里有任何代码、配置、脚本、依赖、`Makefile`、CI 配置、测试数据的改动，就按原规则跑检查和 CI。
4. CI 自动跳过这类推送：`ci.yml`（push、PR）和 `dev-build.yml` 的 `paths-ignore` 是 `docs/**`、`.artideck/**`、`**/*.md`，与第 2 条的范围一致，改一处要同步另一处。
5. `make ci-watch`（以及调用它的 `make e2e-ci`）要等的提交如果只改了文档和设计稿，就沿着父提交往前找到最近一个改了代码的提交，用它的 CI 结果（代码完全相同），不再空等 5 分钟后失败；这条判断和 `paths-ignore` 用同一份路径。进 `dev`、`main` 的流程（决策 0069）因此不需要为文档提交单独跑 CI。
6. Artideck 的 Check 仍要通过（它检查的就是设计稿本身）。

## 原因与取舍

- 文档和设计稿不参与编译和测试，跑检查只花时间，不能发现它们的问题。
- 混了代码的提交不能例外，否则例外会被拿来绕过检查。

## 影响

- `AGENTS.md` 的完成标准第 1 条、「提交」一节加上例外。
- `.github/workflows/ci.yml`、`dev-build.yml` 的 `paths-ignore` 加上 `.artideck/**`；`scripts/ci-watch.sh` 新增只改文档时沿用祖先提交 CI 的逻辑。
- 决策编号 0107–0112 已被待开发的方案（devices-and-providers.md）预留，本条取 0113。
