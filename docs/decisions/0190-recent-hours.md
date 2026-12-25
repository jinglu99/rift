# 0190 看过的任务多久后移出“最近”，可以自己选

> 日期：2026-12-25 ｜ 状态：生效 ｜ 级别：一般 ｜ 来源：负责人要求“加个配置，可以修改自动移除最近的时间”；修改 [0149](0149-recent-tasks-on-top.md) 第 3 条（时间写死）和 [0161](0161-desktop-recent-and-waiting-card.md) 第 2 条

## 决定

1. 设置 → 通用 → 任务列表里有“‘最近’保留多久”：30 分钟、2 小时、8 小时、1 天、3 天、7 天，默认仍是 2 小时。桌面端、网页版、手机端都有，改了马上生效。
2. 只给固定的几档，不能随便填；没有“一直保留”，那样“最近”会变成全部任务，要长期留着的用置顶。
3. 每个客户端各记各的，和分组、排序一样：电脑和手机的使用习惯、屏幕大小不同。桌面端和网页版存 `rift.sidebar.recent_hours`，手机端存 `rift.tasklist.recent_hours`。
4. 其他规则不变：正在跑的、没看过的、置顶的不受这个时间影响。

## 代价

- 选得长时“最近”会很多，仍然只先显示 4 个，其余在“更多”里。

## 影响

`shared/sessionlist.ts`（`recentChoices`、`asRecentHours`，输入加 `recentHours`）、`shared/settingsnav.ts`、`desktop/src/` 的 `listview`、`App`、`Sidebar`、`SettingsView`、`mobile/src/` 的 `rift/tasks`、`components/use-task-list`、`components/settings/general-page`。
