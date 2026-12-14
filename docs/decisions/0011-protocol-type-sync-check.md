# 0011 Go 与 TS 协议类型用测试比较字段名

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：M2 方案

## 背景

`desktop/src/types.ts` 手写镜像 `internal/protocol`，M0 已经出现漏了 `Load` 的情况。

## 决定

- `internal/protocol` 里有一个测试，用反射取每个导出结构体的 JSON 字段名，再用正则读取 `desktop/src/types.ts` 里同名 `export type`（Go 结构体名与 TS 类型名相同）的字段名，两边集合必须一致。
- 只比较字段名，不比较类型；TS 里额外的、只给界面用的类型不能和协议类型重名。
- 新加协议结构体时必须在 types.ts 里加同名类型，否则测试失败。

## 原因与取舍

代码生成要引入工具链；字段名比较零依赖，能挡住最常见的漏字段和拼错。

## 影响

`internal/protocol/sync_test.go`、`desktop/src/types.ts`。
