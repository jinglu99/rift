# 0008 SQLite 驱动用 modernc.org/sqlite

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：重要（负责人确认）｜ 来源：M2 方案

## 背景

riftd 用 SQLite 持久化（需求已定），Go 标准库没有 SQLite 驱动。

## 决定

- 使用 `modernc.org/sqlite`（纯 Go 实现，经 `database/sql` 使用，驱动名 `sqlite`）。
- 不使用 cgo；riftd 保持 `CGO_ENABLED=0` 可编译，便于交叉编译到 Linux、Windows。
- 只在 `internal/store` 里 import 驱动。

## 原因与取舍

`mattn/go-sqlite3` 需要 cgo，交叉编译要配 C 工具链；modernc 依赖体积更大，但换来单二进制和简单的交叉编译。

## 影响

`go.mod`、`internal/store`。
