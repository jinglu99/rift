# 0009 事件流用 SSE，操作用 REST

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：重要（负责人确认）｜ 来源：M2 方案

## 背景

需求文档架构表原写“WebSocket（事件流）+ REST”。Go 标准库没有 WebSocket 服务端；而客户端发给 riftd 的操作（发消息、审批、中断）本来就走 REST，事件流只需要单向推送。

## 决定

- riftd 的事件推送用 Server-Sent Events（`text/event-stream`），客户端到 riftd 的所有操作用 REST。
- 每条事件带任务内递增的 `seq`；客户端重连时带上已知的最后 seq，服务端先补发再推实时事件。（0095 补充：首次连接只发任务快照，不重放历史，点开任务时再分页拉。）
- 保持连接的心跳用 SSE 注释行（`: ping`），间隔 15 秒。

## 原因与取舍

SSE 标准库即可实现，经 HTTP 和 tsnet 不需要额外处理；WebSocket 的双向能力用不上，还要加依赖。手机端用 `expo/fetch` 的流式响应读取。

## 影响

`internal/api`、桌面端主进程、`docs/product/requirements.md` 第 2 节。
