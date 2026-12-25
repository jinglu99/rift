# 0191 “看过”在各端互通，由任务所在的设备记录

> 日期：2026-12-25 ｜ 状态：生效 ｜ 级别：重要（负责人要求“我想互通看过”）｜ 方案：[plans/seen-sync.md](../plans/seen-sync.md)；修改 [0149](0149-recent-tasks-on-top.md) 的“记录只在这部手机上”和 [0161](0161-desktop-recent-and-waiting-card.md) 第 5 条的存放位置

## 决定

1. 在任意一端打开看过，或点“全部看过”，其他端（桌面端、网页版、手机端）的蓝点一起消失。“最近”保留多久也从任意一端最后一次打开算起；保留时长仍是各端自己的（[0190](0190-recent-hours.md)）。
2. **由任务所在的设备记录**，不放服务端：不登录也能用，服务端不知道用户看了什么。协议加可选字段 `Task.seen_at`（看过的是哪个 `updated_at`）、`Task.opened_at`，接口 `PUT /v1/tasks/{id}/seen`，经已有的任务通知推给各端。`protocol.Version` 不变。
3. 客户端仍先记在本地，界面马上变，再发给设备；判断时取两者中较新的。设备离线时看过的，等它上线后补发。
4. riftd 只往新的方向改，`seen_at` 不超过任务当前的 `updated_at`，`opened_at` 不超过当前时间：晚到的记录、偏快的时钟都不能把新结果盖成看过。写入不动 `updated_at`，列表顺序不变。
5. 只有建任务的人能记，和置顶一样（0130）。设备主人看别人建的任务，只在自己这边算打开过。

## 代价

- 数据库版本加一，升级后的 riftd 不能直接换回旧版。
- 设备上的 riftd 没升级时，这台设备上的任务仍和以前一样各端各记各的，不提示。
- 设备主人的客户端会收到别人任务的这两个时间（和置顶时间一样），界面不显示、不使用。

## 影响

`internal/protocol/task.go`、`internal/store`、`internal/tasks/seen.go`、`internal/api`、`shared/` 的 `seen`、`sessionlist`、`routes`、`types`、`desktop/src/` 的 `App`、`main`、`preload`、`rift`、`web/webrift`、`mobile/src/rift/` 的 `client`、`tasks`。
