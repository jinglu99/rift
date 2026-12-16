# 任务历史按需加载：刷新只推任务列表，点开任务才拉历史

> 更新：2026-12-16
> 状态：已确认（负责人 2026-12-16 确认第 5 节），已实现
> 里程碑：不属于 milestones.md 的里程碑，独立迭代；来源：负责人 2026-12-16 反馈网页版刷新后要等很久历史任务才全部出来

## 1. 目标与演示场景

现在客户端每次连上 riftd 的 `/v1/events`（桌面端启动或刷新窗口、网页版刷新、手机端打开 App），riftd 都会把**每个任务的全部历史事件**从头重放一遍，并且按“任务 1 快照 → 任务 1 全部事件 → 任务 2 快照 → …”的顺序发。结果：

- 传输量随所有任务的历史总量增长。负责人的 Mac 实测一次重放 29 MB、约 9 万条事件（其中 24 MB 是 `thinking_tokens` 原始事件，已由决策 0093 去掉）。
- 侧栏要等前面任务的历史传完，后面的任务才出现。网页版和手机端经服务端中转，最明显。

本迭代结束时：刷新网页版、重开桌面端窗口或打开手机 App，侧栏**立刻**出现全部任务（只传任务快照）；点开某个任务时才拉它的历史，之后靠事件流增量更新。传输量只和任务数量有关，和历史长短无关。

演示：网页版刷新后侧栏立即列全任务；点开长任务，先显示“正在加载”，随后完整对话出现；在这个任务里发一条消息，输出实时到达；断开网络再恢复，已打开的任务不丢输出。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| LH-1 | riftd 事件流只推快照 | `GET /v1/events`：先发全部可见任务的快照，再给 `since` 里列出的任务（且可读）补发该序号之后的事件；没列出的任务不发历史；之后照常推实时快照和事件。`protocol.Version` 2 → 3 |
| LH-2 | 分页接口不返回 `raw` | `GET /v1/tasks/{id}/events?since=&limit=` 在 SQL 里排除 `raw`，分页按条数准确（不满一页即到底） |
| LH-3 | 客户端按需拉一个任务的历史 | 持有事件流的一方（桌面主进程、网页版、手机端）提供“拉历史”：分页拉到底，作为一批 `history` 通知交给状态归约，并把游标推进到拉到的最大序号；拉取期间事件流重连过就重拉（最多 3 次），仍不行报错 |
| LH-4 | 状态归约 | `history` 通知按 `seq` 合并去重（可插到已有实时尾部之前），标记该任务已加载；事件流重新从头开始（游标清空后首次连上）时发 `reset` 通知，清掉该设备所有任务的事件和已加载标记 |
| LH-5 | 桌面端、网页版 | 选中任务时若未加载就拉；拉取中显示“正在加载”，失败显示原因和“重试”；搜索跳转在加载完成后定位 |
| LH-6 | 手机端 | 任务详情同 LH-5；列表里状态为“等你审批”的任务自动拉历史，以便显示审批卡片 |

### 不做的事

- 不做兼容：开发阶段，新客户端只对新 riftd，旧客户端连新 riftd 点开任务看不到历史；靠 `protocol.Version` 加一提示两边升级（负责人确认）。
- 不做“先显示最近 N 条、往上滚再加载”：打开任务拉完整历史（负责人确认）。
- 已打开过的任务在内存里的历史不回收（刷新即清空）。
- 服务端（rift-server）不缓存任何任务数据；网关、设备转发、手机节点只透传。
- 不改搜索：搜索在 riftd 上查 SQLite，不依赖客户端已有的事件。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant C as 客户端状态
  participant S as 事件流对象（持有游标）
  participant R as 执行设备 riftd
  S->>R: GET /v1/events?since=已有事件的任务:序号
  R-->>S: task 快照 × N
  R-->>S: since 中任务的补发事件，之后实时 task / event
  S-->>C: reset（仅游标清空后首次连上）、task、event
  Note over C: 用户点开任务 T（未加载）
  C->>S: loadHistory(T)
  S->>R: GET /v1/tasks/T/events?since=0&limit=1000（循环至不足一页）
  R-->>S: 事件数组
  S-->>C: history(T, 全部事件)，游标推进到最大序号
```

### 3.2 协议和接口

- `GET /v1/events`：快照先全部发完；只补发 `since` 中列出的任务。行为不兼容旧客户端，`protocol.Version` 改为 3（`shared/types.ts` 不镜像版本号，无需改）。
- `GET /v1/tasks/{id}/events`：不再返回 `raw`（决策 0093 的“分页接口照常返回”改为不返回，`raw` 只留在 SQLite）。
- `shared/notice.ts` 的 `Notice` 增加：
  - `{ kind: 'history'; task_id: string; events: Event[] }`
  - `{ kind: 'reset' }`
- 桌面端 `Rift` 接口新增 `loadHistory(device, id): Promise<Reply<null>>`：主进程交给对应设备的事件流对象；网页版交给 `WebEvents` 里该设备的流；手机端 `EventStream` 同名方法。

### 3.3 一致性：为什么不会漏事件

- 拉历史时事件流已经订阅了实时事件：拉到的部分覆盖读取时刻之前，实时流覆盖之后，按 `seq` 去重。
- 拉完把游标推进到 `max(游标, 拉到的最大序号)`：之后断线重连时这个任务在 `since` 里，riftd 补发之后的事件。
- 拉取过程中事件流重连过（游标里的“连接代数”变了）：重连时这个任务可能还不在 `since` 里，中间可能漏事件，所以丢弃结果重拉。
- 游标被清空（桌面端重开窗口、设备掉线后重新关注、手机端重新开始）后首次连上：发 `reset`，归约清掉该设备的事件和已加载标记，正在看的任务重新拉。

### 3.4 数据存储

riftd 的 SQLite 不改表、不迁移。`Store.Events` 增加按类型排除的查询（`json_extract(data,'$.type') != 'raw'`），供分页接口用。客户端不落盘。

### 3.5 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `Version = 3` |
| `internal/store`、`internal/tasks` | 给客户端的分页查询排除 `raw` |
| `internal/api` | `stream` 先发全部快照，只补发 `since` 中的任务 |
| `shared/notice.ts`、`shared/sse.ts` | 新通知；`EventCursor` 记连接代数、清空后首次连上发 `reset`、`loadHistory(taskId, page)` 分页并推进游标 |
| `shared/state.ts` | `State.loaded`；`history` 合并、`reset` 清理 |
| `shared/history.ts`（新） | `HistoryLoader`：同一任务同时只拉一次，失败原因保留到重试；桌面端、网页版、手机端共用 |
| `desktop/src/stream.ts`、`hub.ts`、`main.ts`、`preload.ts`、`rift.ts`、`routes.ts` | `loadHistory` 的 IPC 和分页请求；`EventStream` 改为按设备构造（`device` 代替 `path`），两条路径都由 `routes` 生成 |
| `desktop/src/web/events.ts`、`webrift.ts` | 网页版 `loadHistory` |
| `desktop/src/history.ts`（新）、`App.tsx`、`TaskView.tsx` | 选中任务时拉历史，加载中 / 失败状态 |
| `mobile/src/rift/stream.ts`、`client.ts`、`use-tasks.ts`、`tasks.tsx`、`components/task-detail.tsx`、`agent-detail.tsx` | 同上；等待审批的任务自动拉 |
| `internal/devices`、`internal/server`、`internal/mobilenode` | 不改，透传 |

### 3.6 安全

不新增对外接口；`/v1/events` 和 `/v1/tasks/{id}/events` 仍经双向 TLS 与 `auth.Remote`，`canSee` / `canRead` 不变，只会少发数据。分享用户点开不可读的任务时分页接口返回 403，界面显示原因。

### 3.7 失败和边界情况

| 情况 | 行为 |
|---|---|
| 拉历史时设备离线、超时或 403 | 任务页显示原因和“重试”；已有的实时事件保留 |
| 拉取期间事件流重连 | 丢弃结果重拉，最多 3 次，仍不行报错 |
| 同一任务连续点开多次 | 同一时间只拉一次 |
| 未打开的任务收到实时事件 | 归约照常收下，作为尾部；点开时拉历史合并 |
| 新建的任务 | 和其他任务一样点开即拉，数据量很小 |
| 超长任务 | 每页 1000 条顺序拉，拉完前显示“正在加载” |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| LH-1 | `api`：快照先于事件；未列在 `since` 的任务不发历史；`since` 列出的任务补发其后事件；分享用户对不可读任务只收快照 | — | — |
| LH-2 | `store` / `api`：分页排除 `raw`，`limit` 按非 `raw` 条数 | — | — |
| LH-3 | `sse.ts`：分页到不足一页、推进游标、连接代数变化时重拉、重试用尽报错、清空后首次连上发 `reset` | 真实 riftd：任务跑完后新连接不含历史，分页拉回与存储一致 | — |
| LH-4 | `state.ts`：`history` 插到实时尾部之前并去重；`reset` 只清该设备 | — | — |
| LH-5 | `shared/history.ts`：只拉一次、失败可重试；`stream.ts` / `hub.ts` / `web/events.ts`：按设备分页拉、报错原样带回 | — | 桌面端 e2e：刷新后点开等审批的任务能看到审批卡；网页版 e2e：刷新后点开旧任务看到完整对话 |
| LH-6 | jest：等待审批的任务自动拉历史并显示审批卡；详情加载中 / 失败 | — | 人工：真机 |

每个新测试按完成标准先看到失败再改代码；只用 `test/fake-agents/`。

## 5. 确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 是否兼容旧版本 | 重要（协议） | 不兼容，`protocol.Version` 加一（负责人 2026-12-16 确认：开发阶段不考虑兼容） | 0095 |
| 2 | 打开任务时拉多少 | 重要（体验） | 拉完整历史（负责人确认） | 0095 |
| 3 | 手机端“等你审批”卡片要的待审批请求从哪来 | 重要 | 客户端对等待审批的任务自动拉历史，不改快照（负责人确认） | 0095 |
| 4 | 生效需要 riftd、rift-server、客户端一起升级 | 一般 | 接受 | — |

## 6. 对长期文档的影响

- `docs/decisions/0009-sse-event-stream.md` 注明被 0095 部分取代；0093 注明分页接口也排除 `raw`。
- `docs/design/testing.md`：e2e 场景加“刷新后点开旧任务”。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-16 | 初稿 |
| 2026-12-16 | 负责人确认：不做兼容（去掉 `history=none` 和 `hello`，版本号加一）、拉完整历史、手机端自动拉等待审批任务；拉历史放进持有游标的事件流对象，加 `reset` 通知和连接代数 |
| 2026-12-16 | 实现：拉取状态抽到 `shared/history.ts` 三端共用；桌面端 `EventStream` 按设备构造 |
