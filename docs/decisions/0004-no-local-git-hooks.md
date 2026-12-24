# 0004 不使用本地 git 钩子，靠 CI 和规范保证提交质量

> 日期：2026-12-14 ｜ 状态：生效（本机跑 `make check` 的规定被 0166 修改） ｜ 级别：重要（负责人确认）｜ 来源：首次提交

## 背景

开发机的全局 git 配置设置了 `core.hooksPath`，指向公司的安全钩子目录，仓库里的 `.git/hooks` 不会被执行；那个目录里也没有 pre-commit。

## 决定

- 不做本地 pre-commit 钩子，不修改仓库或全局的 `core.hooksPath`。
- 提交前由提交者（包括 Agent）自己跑 `make check`；CI 对每次推送再跑一遍。

## 原因与取舍

考虑过两种替代：在本仓库设置 `core.hooksPath` 并转调公司钩子（要改 git 配置，且公司钩子变化时需要同步）；用 Claude Code 钩子只拦 Agent 的提交（手动提交不受约束）。负责人选择不做本地钩子。

## 影响

`AGENTS.md` 提交规范；`Makefile` 不提供 hooks 目标。
