# 0249 点过的不受后面的影响：「先不管」只管还没点的，一条消息只发一次，引用里不露任务编号

> 日期：2026-12-29 ｜ 状态：生效 ｜ 级别：一般 ｜ 来源：对 v0.1.6 到 9768c81c 的审查，负责人说“修”；补充 [0223](0223-cut-off-tasks.md)、[0228](0228-work-and-talks-beside-the-boss.md)、[0232](0232-quoting-what-was-said.md)、[0239](0239-a-bubble-for-each-thing.md)

## 决定

1. **「先不管」和「全部继续」处理同一批**：只有还没点过的。已经点了「继续」、正在等网络的不受影响；一个都不剩时两个按钮都不能点。
2. **总管右侧栏里被打断的任务，「继续」「再试一次」收到回答就能再点**，不等任务有变化：继续失败时任务的更新时间不变，两次失败的原因也可能一字不差。重复点由 0223 第 4 条的编号挡住，只继续一次。出错的「继续」发的是普通消息，仍然点过就停用（0228）。
3. **电脑上一条消息在发送中时，再按回车不会再发**，离开这一页再回来也一样。没发出去的，文字、附件和引用都留着，可以再发。设备连不上时不发请求，直接说明。
4. **引用标签、引用的全文和挑选窗口里不带任务编号**，写成链接的只留文字。交给 Agent 的仍是原文（0239 第 4 条）。

## 影响

`shared/tasklink.ts`（从 `bossreply.ts` 分出来，引用和总管的回复都用它）、`shared/quote.ts`、`shared/bosspanel.ts`；`desktop/src/` 的 `CutOff`、`TaskView`、`Quotes`、`QuotePicker`、`panels/BossPanel`；`mobile/src/components/` 的 `cut-off`、`boss-panel`、`quotes`、`quote-picker`。接口、`protocol.Version` 和数据库不变。
