# 大对话分页懒加载 技术方案

> 更新：2026-12-24
> 状态：已完成（2026-12-24）
> 里程碑：不属于 milestones.md 的里程碑，独立迭代；来源：负责人 2026-12-24 反馈“对于大对话，不同设备打开加载仍然很慢，可以懒加载么”
> 前置：[lazy-history.md](lazy-history.md)（决策 0095）、[0135](../decisions/0135-slim-task-history.md)

## 1. 目标与演示场景

决策 0095 让事件流只推任务列表、点开任务才拉历史，0135 又省掉了重复的流式碎片并加了压缩；但点开任务时客户端仍然要**一次性拉完整段历史**（每页 5000 条循环到底），再一次性解析、生成全部消息块并渲染。对话越长，经中转打开时要传的数据和要画的 DOM 就越多，不同设备上仍然很慢。

本迭代结束时，打开任务的耗时只和最近一屏有关，和整段对话有多长无关：先加载最近一页并显示，向上滚动到顶部时再按页加载更早的记录；需要完整历史的操作（搜索定位、审查面板等）按需把缺的就补上。rift-server 和中转链路不改，服务端仍然不缓存任何对话内容。

演示：
1. 在 Mac 上有一份很长的对话（跨很多轮、超过一页），用手机或网页版经中转打开，先看到最近的内容，更早的内容还没请求；滚到顶部后出现“正在加载更早的消息…”，随后更早的内容接在前面，当前看到的消息位置不跳。
2. 一直往上翻到最早，提示已经到底；在往上翻着看的时候底部有新输出到达，不会被拉回底部，也不冒“未读”提示。
3. 在桌面端 ⌘K 搜索里点一条很早的消息，自动按页补到那条消息并定位过去；打开右侧“代码评审”，等它加载完整段历史后列出所有改动。
4. 任务停在等审批、但审批请求不在最近一页时，继续往前加载直到找到审批卡片为止。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| LW-1 | riftd 向前分页接口 | F5 | `GET /v1/tasks/{id}/events?before=<序号>&limit=<条数>`：`before=0` 返回最新的 `limit` 条客户端可见事件；`before>0` 返回 `seq < before` 的最近 `limit` 条；都按 `seq` 升序；按现有规则去掉 `raw` 和被完整内容取代的碎片；`before` 与 `since` 同时出现、`limit<=0` 或不合法返回 400；鉴权、分享和可读性检查不变 |
| LW-2 | 协议版本 | — | 新增的“最新一页/往前一页”语义旧版 riftd 不认，`protocol.Version` 3 → 4；事件增加可选 `forked_turns`；两端版本不一致时按现有规则提示不兼容 |
| LW-3 | 客户端窗口游标 | F21 | `EventCursor` 初次只拉最新一页，不再循环拉到底；`len == limit` 时认为可能还有更早，`len < limit` 即为最开头；往下加载不影响断线续传游标（仍记已加载的最大序号）；加载期间重连过就丢弃重拉（最多 3 次）；发出 `history` / `earlier` 通知并带上是否到底；`reset` 后重新从最新一页开始 |
| LW-4 | 状态归约保存部分历史 | F5 | 每个任务的事件是连续的末尾一段；`history` 与实时尾部按 `seq` 合并去重，`earlier` 前插合并去重；记下该任务是否已加载全部更早记录；`reset`、删除、移除时清掉；窗口从某轮或某个子 agent 中间开始时，归约结果不出现错位（见 3.6） |
| LW-5 | 共享加载器和三端通道 | F5、F21 | `HistoryLoader` 管“加载最新一页”和“加载更早一页”两种状态：同一任务同时只发一个同类请求；失败原因保留到重试或设备重新连上；桌面端 IPC、网页版、手机端都有“加载最新”“加载更早”两个调用，桌面/网页/手机共用每页 100 条可见事件的常量 |
| LW-6 | 依赖完整历史的操作 | F5、F21 | 搜索跳转和通知定位：顺序往前加载到包含目标 `seq` 的页再定位；等审批：最近一页里没有待审批请求时继续往前加载，直到找到或加载到开头；审查面板：打开时把剩余更早记录全部加载完再算改动文件；分叉和回退的候选轮次只含已加载的轮次，窗口不完整时第一轮不当作分叉或回退的候选（见 3.6） |
| LW-7 | 桌面端和网页版界面 | F5、F22 | 打开任务只加载最新一页，滚动到最新；顶部显示加载更早的入口/自动触发、加载中、失败原因和“重试”、到底提示；加载更早前后阅读位置不跳，不触发“回到最新”和未读；设置里的“记录”对话框同样分页；网页版行为一致 |
| LW-8 | 手机端界面 | F16、F17、F18 | 同 LW-7；和现有 `useTail` 的块级只画末尾配合：块用完了再向设备要更早一页；等待审批的任务自动先拉最新一页，找不到待审批请求再往前拉；`?at=` 定位、搜索跳转走 LW-6；手机、折叠屏展开、平板三种宽度都能用 |

### 不做的事

- 不做消息虚拟滚动或已加载事件回收：本次靠页大小控制首次渲染量，已加载的页留在内存里，切换任务/刷新后清空。
- 不把“任意位置窗口”拼进状态：已加载事件始终是连续的末尾一段；跳到很早的消息也按页往前补，不做中间挖洞。
- 不改 rift-server、网页网关、中转和设备转发：它们继续透传，不缓存对话。
- 不新增存储表、索引或派生“可见事件”表；服务端每页仍走现有 `history` 规则过滤。
- 不改分叉、回退、搜索、删除、归档的服务端语义，不改任务快照字段。
- 不兼容旧版客户端和旧版 riftd 混用（随 `protocol.Version` 一起升级，沿用决策 0095 的开发阶段约定）。
- 不调整移动端 `useTail` 的块数步长和触发距离，只把“块用完了”接上服务端分页。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant U as 用户
  participant UI as 桌面 / 网页 / 手机界面
  participant L as HistoryLoader（共享）
  participant S as EventCursor（持有游标）
  participant R as 执行设备 riftd
  participant DB as SQLite

  UI->>L: 打开任务，ensure(未加载)
  L->>S: loadHistory(task)
  S->>R: GET /v1/tasks/T/events?before=0&limit=100
  R->>DB: 按规则过滤 raw / 重复碎片
  R-->>S: 最近一页（升序）
  S-->>L: history 通知（events，complete）
  L-->>UI: 标记已加载，归约后显示末尾
  Note over UI: 用户向上滚到顶部
  UI->>L: ensureEarlier(events[0].seq)
  L->>S: loadEarlier(task, before)
  S->>R: GET /v1/tasks/T/events?before=<最早序号>&limit=100
  R-->>S: 更早一页
  S-->>L: earlier 通知（events，complete）
  L-->>UI: 前插合并，保持阅读位置
  Note over S,R: 实时事件流不中断，按 seq 接在末尾
```

### 3.2 协议和接口变更

**`internal/protocol`**

- `Version` 3 → 4（`internal/protocol/protocol.go`）。
- `Event` 增加可选字段，用于窗口不完整时仍能正确显示分叉说明：

```json
{ "type": "forked", "text": "原任务", "forked_turns": 3 }
```

```go
// ForkedTurns is the number of source turns before the fork; absent on forks made before it existed.
ForkedTurns int `json:"forked_turns,omitempty"`
```

`shared/types.ts` 同步加 `forked_turns?: number`。

**riftd HTTP 接口：`GET /v1/tasks/{id}/events`**

| 参数 | 行为 |
|---|---|
| 不传 `before` | 保持现有行为：`since` 之后的客户端可见事件，按 `seq` 升序，`limit<=0` 表示全部。旧客户端继续用 |
| `before=0` | 取**最新**的 `limit` 条客户端可见事件，按 `seq` 升序 |
| `before>0` | 取 `seq < before` 的**最近** `limit` 条客户端可见事件，按 `seq` 升序 |
| `limit` | `before` 模式下必填且 `> 0` |
| `since` + `before` | 同时出现返回 400 |
| 不合法参数 | 返回 400，沿用“since 和 limit 必须是非负整数”的风格，说明 `before` / `limit` 的要求 |

响应仍是 `Event[]`。客户端以 `len < limit` 判定已到开头；`len == limit` 且其实已到开头时，再请求一次得到空数组即可判定，不影响正确性。鉴权仍走 `s.task(true, …)`，分享用户对不可读任务仍返回 403。

**`shared/routes.ts`** 新增：

```ts
taskEventsBefore: (device: unknown, id: unknown, before: number, limit: number) =>
  r('GET', `${taskPath(device, id)}/events?before=${before}&limit=${limit}`),
```

现有 `taskEvents(since, limit)` 保留给旧接口和现有测试。

**`shared/notice.ts`**

```ts
export type Notice =
  | ...
  | { kind: 'history'; task_id: string; events: Event[]; complete: boolean }
  | { kind: 'earlier'; task_id: string; events: Event[]; complete: boolean }
  ...
```

`complete` 为真表示这一页已经是任务的最开头（本页不足一页）。`history` 替换原来的“整段历史”通知，`earlier` 是新的前插通知。

**桌面端和手机端的窗口调用**

- 桌面端 `Rift` 接口、`preload.ts`、`main.ts`：保留 `loadHistory(device, id)`，新增 `loadEarlier(device, id, before)`；主进程交给该设备的 `EventStream`。
- 网页版 `WebRift` / `web/events.ts`：同名两个方法，走 `DeviceStream`。
- 手机端 `mobile/src/rift/stream.ts`、`client.ts`：同名两个方法，走手机节点或直连 riftd 的同一接口。

### 3.3 数据存储

- riftd 的 SQLite 不改表、不迁移。`internal/store` 增加 `ClientEventsBefore(ctx, taskID, before, limit)`：
  - SQL 在现有查询基础上排除 `raw`，`before > 0` 时加 `seq < before`，按 `seq` 升序读出；
  - 先按现有 `history` 规则过滤完整任务（完整正文可能在分页边界后，决定前页的重复碎片是否省略），再取 `seq < before` 的结果末尾 `limit` 条（`history.tailBefore`）；
  - `before = 0` 时无上界。
- 客户端只在内存里保存已加载事件和 `complete` 标记，不落盘。
- 已知代价：`ClientEventsBefore` 每页都要在设备上按现有规则过滤完整任务再截窗口，不在服务端保存派生索引。网络传输量和首次渲染量已经按窗口降下来；如果以后实测超长任务在设备端扫描成为瓶颈，再单独立项做可见事件索引/缓存。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `Version = 4`；`Event.ForkedTurns` |
| `internal/store` | `history` 取末尾；`ClientEventsBefore`；分叉写入时记录源任务轮次数（`Fork.Turns`） |
| `internal/tasks` | `Manager.EventsBefore`；`Fork` 计算 `Turns`；历史事件读取仍走 `get` 不加任务锁 |
| `internal/api` | `GET /v1/tasks/{id}/events` 支持 `before` 参数和参数校验；其他接口不变 |
| `shared/notice.ts` | `history` 带 `complete`，新增 `earlier` |
| `shared/routes.ts` | `taskEventsBefore` |
| `shared/sse.ts` | `pageSize` 5000 → 100；`loadHistory` 只拉最新一页并推进游标；新增 `loadEarlier(taskId, before)`（不推进续传游标）；两种分页都做连接代数检查和最多 3 次重试；发出带 `complete` 的通知 |
| `shared/state.ts` | `State` 增加 `complete: Record<string, true>`；`history` 合并尾部、`earlier` 前插；`reset` / `drop` / `gone` 清掉；`conversation` / `feed` 忽略父步骤还没加载的子 agent 事件；`rewindTargets` 支持不完整窗口；`forkedNote` 优先用 `forked_turns`；`pendingRequests` 等保持只基于已加载事件，缺待审批时由上层补页 |
| `shared/history.ts` | `HistoryLoader` 增加 `ensureEarlier`、`earlierStatus`；初始加载和更早加载各自同时只跑一个；一处失败可重试；设备重新连上时清除失败并重试；初始加载成功后清掉旧的更早错误 |
| `desktop/src/stream.ts`、`hub.ts`、`main.ts`、`preload.ts`、`rift.ts`、`web/events.ts`、`web/webrift.ts` | 新增 `loadEarlier` 的 IPC / 网页实现；分页请求改走 `routes.taskEventsBefore` |
| `desktop/src/history.ts`、`TaskView.tsx`、`RecordDialog.tsx` | 打开任务拉最新一页；顶部滚动触发和按钮加载更早；加载中/失败/到底行；前插时保持滚动位置并抑制未读；搜索跳转补页；待审批补页；审查面板补全 |
| `desktop/src/follow.ts` | 识别“内容从前面增加了”，不改变跟随状态、不标未读；前插时配合 `TaskView` 恢复滚动位置 |
| `mobile/src/rift/stream.ts`、`client.ts`、`tasks.tsx`、`use-tasks.ts` | 同桌面端通道；等待审批任务的 `ensure` 改为先最新页、缺待审批再往前 |
| `mobile/src/components/task-detail.tsx`、`use-tail.ts`、`use-follow.ts`、`review-panel.tsx`、`agent-detail.tsx`、`thought-detail.tsx` | 接入服务端分页：`useTail` 块用完时触发 `ensureEarlier`；保留 `maintainVisibleContentPosition`；搜索/`?at=` 补页；审批补页；审查补全；前插不触发未读 |
| `desktop/e2e`、`mobile/src/__tests__`、`test/fake-*` | 见第 4 节；需要时给假 Agent 加一次产生多轮/超过一页事件的标记 |
| `internal/server`、`internal/relay`、`internal/devices`、`internal/mobilenode` | 不改，继续透传 |

### 3.5 安全

- 不新增监听面，不新增接口路径；`GET /v1/tasks/{id}/events` 仍在远程监听上经双向 TLS 1.3 与 `auth.Remote`，本地 socket 仍是设备主人。
- 分享用户仍按 `canSee` / `canRead` 限制：不可读任务的快照和事件都拿不到，分页接口同样拒绝，只会少发数据。
- 服务端和中转仍不存、不缓存对话内容；错误信息和日志不写对话正文；新参数只含序号和条数。
- 分叉轮次数只是计数，不含对话内容。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 首次加载时设备离线、超时或 403 | 沿用现有任务页错误提示和“重试”；期间实时收到的事件保留，重试后合并去重 |
| 加载更早失败 | 顶部加载行显示原因和“重试”，已显示的内容不动；重试仍用当前的 `events[0].seq` 作为 `before` |
| 同一任务连续滚到顶部 / 重复点击 | `HistoryLoader` 同时只发一个更早请求，重复调用直接忽略 |
| 加载期间事件流重连 | 用连接代数判断，丢弃结果重拉最多 3 次，仍失败报错；`reset` 清空后界面重新拉最新一页 |
| 加载期间到达实时事件 | 实时事件照常按 `seq` 接在末尾；历史结果按 `seq` 合并去重，两边的“最新序号”只取较大值 |
| 加载更早期间游标 | 不让“已加载最早序号”影响断线续传的 `since`；续传游标只由最新窗口和实时事件推进 |
| 任务被删除 / 设备被移除 | 现有 `removed` / `forget` 清掉事件和 `loaded`，同时清掉 `complete` 和加载器的错误/进行中状态（返回时丢弃） |
| 窗口从某一轮中间开始 | `rewindTargets(events, complete)` 在 `complete=false` 时先把“本轮已打开”，直到窗口里遇到第一个回合结束事件，避免把插话消息当回退目标；这一轮的耗时起点可能等加载到轮首后才出现 |
| 窗口从某个子 agent 中间开始 | `conversation` / `feed` 对 `parent_tool_use_id` 指向未加载父调用的子 agent 事件先丢弃；加载到父调用后重新归约自然出现，不会混进主对话 |
| 待审批请求在更早的页 | 任务状态为等待且已加载事件里找不到未关闭的审批请求时，继续按页往前加载，直到找到或 `complete`；审批卡片出现后停止 |
| 搜索 / 通知定位到更早的消息 | 从最新页开始按页往前加载，直到 `events[0].seq <= 目标 seq` 或 `complete`；目标在已加载窗口里就定位，加载到开头仍没有就按现在“找不到目标”处理；期间显示加载状态 |
| 审查面板需要完整历史 | 打开面板时如果 `complete` 为假，先顺序加载剩余更早页，加载中不展示不完整的文件列表，失败可重试，加载完再显示全部改动 |
| 分叉和回退 | 只能对已加载且连续的轮次操作；滚上去加载更早后自然出现更早的候选；分叉请求仍由 riftd 校验 |
| 分叉说明的轮次数 | 新分叉由 riftd 写入 `forked_turns`，任意窗口显示都正确；升级前建的旧分叉没有该字段，沿用当前按已加载事件计数的回退方式 |
| 一页正好是剩余全部 | 本次先返回 `complete=false`，下一次自动请求得到空数组后标记 `complete=true`；多一次空请求，不影响展示 |
| 失败后重试与状态清理 | 初始加载成功、`reset` 或任务被删时清掉该任务的更早加载错误和进行中标记 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| LW-1 | `store`：`before=0` 取最新、`before>0` 不含边界、返回最后 `limit` 条且升序；窗口切在一段流式碎片或完整正文中间时与全量可见结果一致；子 agent 和 `raw` 过滤；正好一页/空任务。`api`：新参数正常、`since` 与 `before` 同时出现 400、`limit<=0` 400、非法 `before` 400；分享用户不可读任务 403；`TestRemoteDeniesWithoutTrust` 覆盖路径不变 | 真实 riftd 分页拉完再拼接，和一次全量可读结果逐条相等 | — |
| LW-2 | `protocol` 版本常量测试；Go/TS 协议类型镜像测试覆盖 `forked_turns`；分叉创建写入轮次数（含旧数据缺字段） | 版本不一致的设备按现有规则显示不兼容 | — |
| LW-3 | `shared/sse.ts`：只拉最新一页、`complete` 判定、前插用 `before=最早序号`、`loadEarlier` 不改续传游标、连接代数变化重拉、重试用尽报错、`reset` 后从头、实时事件与分页结果不重复 | — | — |
| LW-4 | `shared/state.ts`：`history` 与实时尾部合并、`earlier` 前插排序去重、`complete` 只在到底/`reset`/删除时变化；窗口从轮中间/子 agent 中间开始时 `conversation` 不混入孤儿事件；`rewindTargets` 不完整窗口的保守判定；`forked_turns` 优先 | — | — |
| LW-5 | `shared/history.ts`：初始与更早请求各自只跑一个、失败保留和重试、设备重连后重试、初始成功清旧错误；`desktop` 和 `mobile` 的通道测试覆盖 `loadEarlier` 参数和错误透传 | — | — |
| LW-6 | `shared`：搜索目标补页条件（未到 `seq` 继续、到开头停止）、待审批补页条件、审查面板补全条件；`forked` 新字段 | 真实 riftd 上大任务里定位早消息、等待审批任务自动补页 | 桌面端 e2e：长对话里搜索跳转很早的消息和打开审查面板；等待审批不在最近一页时仍弹出审批卡 |
| LW-7 | `desktop`：前插时 `useFollow` 不设未读、滚动位置补偿计算；`stream` / `hub` / `web` 的 `loadEarlier` 路由 | — | 桌面端 e2e：用假 Agent 产生超过一页、多轮的对话，打开只看到最近内容，滚到顶部加载更早、位置不跳、持续加载到开头提示到底；网页版 e2e 刷新后点开长任务能看到最新内容并向上加载完整对话 |
| LW-8 | jest：假客户端支持分页返回；打开长对话先只请求最新页、块用完后请求更早页；等待审批任务补页到审批请求；`?at=` 跳转补页；前插不触发未读；审查面板补全 | — | 人工：安卓真机（普通屏）、折叠屏展开、平板各过一遍打开长对话、向上翻页、搜索定位、审批 |

需要新增的测试工具：假客户端 / 假 riftd 的分页历史返回（按 `before` 和 `limit` 截取）以及“记录请求参数”的能力，用来断言首次只请求了最新一页、滚动后才请求更早一页。e2e 若需要快速造长对话，给 `test/fake-agents/fakeclaude` 增加一个一次输出很多轮/很多事件的标记，仍只用假 Agent，不连真实 CLI。

所有新测试按完成标准先看到失败再改代码；覆盖正常、出错和越权路径。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 推翻决策 0095“打开任务时拉完整历史”，改为先拉最近一页、向上滚动再加载更早 | 重要（修改已定决策） | 负责人确认：按本方案改为分页懒加载，每页 100 条可见事件（2026-12-24） | 0163 |
| 2 | 新增 `before` 分页语义旧版 riftd 不认，需要把 `protocol.Version` 3 → 4，客户端和 riftd 一起升级 | 重要（不兼容的协议改动） | 负责人确认：沿用 0095 开发阶段一起升级的约定，不兼容旧版（2026-12-24） | 0163 |
| 3 | 每页条数 | 一般 | 自定：最新一页和更早页都用 100 条客户端可见事件，三端共用常量 | 0163 |
| 4 | 搜索跳转、通知定位、等待审批、审查面板怎么补数据 | 一般 | 自定：搜索/定位顺序往前补到目标；等待审批往前补到找到待审批请求；审查面板打开时补完整段历史 | 0163 |
| 5 | 分叉说明的轮次数在窗口不完整时会算错 | 一般 | 自定：分叉事件新增可省略的 `forked_turns` 由 riftd 写入，旧事件回退现有计数 | 0163 |
| 6 | 服务端和 relay 是否参与缓存 | 一般 | 自定：不改，服务端仍不缓存任何对话内容 | 0163 |

## 6. 对长期文档的影响

- 新写决策 0163，记录分页懒加载、协议版本 4、每页 100 条和依赖完整历史操作的补页规则；在 0095 和 0135 中标注相关条款被 0163 取代（0095“打开任务拉完整历史”、0135“每页 5000 条”）。
- `docs/design/testing.md`：e2e 场景补上“长对话只加载最近一页、向上滚动加载更早”，集成测试说明补上分页接口。
- `docs/plans/lazy-history.md` 是已完成方案，按文档规则不再修改。
- 更新 `docs/README.md` 登记本方案（已登记）。
- 不需要改 `docs/product/requirements.md` 第 7 节：这是实现层面的体验优化，没有新的产品范围决定。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-24 | 初稿 |
| 2026-12-24 | 实现：向前分页先过滤完整任务再截窗口，避免分页边界把后面有完整正文的重复碎片多带回来 |
| 2026-12-24 | 已完成，CI 的 go / desktop / mobile / e2e-linux 通过（macOS e2e 当时未分到机器） |
