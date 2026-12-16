# 任务历史按需加载：刷新只推任务列表，点开任务才拉历史

> 更新：2026-12-16
> 状态：草稿（待负责人确认第 5 节）
> 里程碑：不属于 milestones.md 的里程碑，独立迭代；来源：负责人 2026-12-16 反馈网页版刷新后要等很久历史任务才全部出来

## 1. 目标与演示场景

现在客户端每次连上 riftd 的 `/v1/events`（桌面端启动或刷新窗口、网页版刷新、手机端打开 App），riftd 都会把**每个任务的全部历史事件**从头重放一遍，并且按“任务 1 快照 → 任务 1 全部事件 → 任务 2 快照 → …”的顺序发。结果：

- 传输量随所有任务的历史总量增长。负责人的 Mac 实测一次重放 29 MB、约 9 万条事件（其中 24 MB 是一个任务里的 `thinking_tokens` 原始事件，另一个任务正在去掉，见第 3.7 节）。
- 侧栏要等前面任务的历史传完，后面的任务才出现。网页版和手机端经服务端中转，最明显。

本迭代结束时：刷新网页版、重开桌面端窗口或打开手机 App，侧栏**立刻**出现全部任务（只传任务快照）；点开某个任务时才拉它的历史，之后靠事件流增量更新。传输量只和任务数量有关，和历史长短无关。

演示：负责人的 Mac 上有几十个任务，其中一个历史很长。网页版刷新后 1 秒内侧栏列全任务；点开长任务，先显示“正在加载”，随后完整对话出现；在这个任务里发一条消息，输出实时到达；断开网络再恢复，已打开的任务不丢输出，没打开的任务不重拉历史。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| LH-1 | riftd 事件流支持“只推快照”模式 | `GET /v1/events?history=none`：先发 `event: hello`（`{"history":"none"}`），再发所有可见任务的快照，不发任何历史事件；`since` 里列出的任务从该序号之后补发；之后照常推实时快照和事件。不带 `history` 参数时行为和现在完全一样 |
| LH-2 | 按需拉取一个任务的历史 | 客户端点开任务时，若本地没有完整历史，经 `GET /v1/tasks/{id}/events?since=&limit=` 分页拉取（已有接口），和事件流里已到的实时事件按 `seq` 合并去重；拉完前显示“正在加载”，失败显示原因和“重试” |
| LH-3 | 共享状态归约支持“历史未加载” | `shared/state.ts` 区分每个任务的历史状态（未加载 / 加载中 / 完整 / 失败），支持把一段历史并入已有的实时尾部；`shared/sse.ts` 的游标能记下经 REST 拉到的最大序号，断线重连时从这里续 |
| LH-4 | 桌面端、网页版接入 | 三条链路（本机 socket、经本机 riftd 转发的远程设备、网页网关）都用新模式；任务页、右侧栏（文件、Agent、后台步骤）、搜索跳转在历史拉完后表现和现在一致 |
| LH-5 | 手机端接入 | 列表里“等你审批”的任务能直接显示审批卡片（需要它的待审批请求，见第 5 节第 3 项）；任务详情按 LH-2 拉历史 |
| LH-6 | 新旧版本混用 | 新客户端连旧 riftd：旧 riftd 忽略 `history` 参数照常全量重放，客户端识别出没有 `hello` 帧，按全量处理，功能正常（只是不快）。旧客户端连新 riftd：不带参数，行为不变 |

### 不做的事

- 从最新往回翻页（先显示最近 N 条、往上滚再加载更早的）：第一期打开任务时拉完整历史，见第 5 节第 2 项。
- 已打开过的任务在内存里的历史不回收（关掉任务页后仍保留，直到刷新）。
- 服务端（rift-server）不缓存任何任务数据；网关、设备转发、手机节点只透传。
- 不改搜索：搜索本来就在 riftd 上查 SQLite（`GET /v1/tasks/search`），不依赖客户端已有的事件。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant C as 客户端（桌面/网页/手机）
  participant P as 中间层（本机 riftd 转发 / 网页网关 / 手机节点）
  participant R as 执行设备 riftd
  C->>P: GET /v1/events?history=none&since=已加载任务:序号
  P->>R: 透传
  R-->>C: hello {history:none}
  R-->>C: task 快照 × N（无历史事件）
  R-->>C: since 中任务的补发事件
  R-->>C: 实时 task / event
  Note over C: 用户点开任务 T（本地历史未完整）
  C->>P: GET /v1/tasks/T/events?since=0&limit=1000（循环至不足一页）
  P->>R: 透传
  R-->>C: 事件数组
  Note over C: 与事件流里 T 的实时尾部按 seq 合并去重，标记完整，游标记下最大 seq
```

### 3.2 协议和接口变更

**`GET /v1/events` 新增查询参数 `history`**

- `history=none`：首个帧是 `event: hello`，`data: {"history":"none"}`；随后所有 `canSee` 的任务快照；`since` 中列出的任务（且 `canRead`）补发该序号之后的事件；未列出的任务不补发。
- 缺省或其它值：现有行为（未列出的任务从头重放），不发 `hello`。
- 快照改为**先全部发完，再补发事件**（两种模式都这样改，顺序变化不影响旧客户端：归约只要求同一任务快照在事件之前，见 `api.go` 的注释“snapshots always come before events”）。

`hello` 用 SSE 帧而不是响应头：桌面主进程、网页版、手机端都用 `EventCursor` 解析帧，旧客户端会忽略不认识的帧名（`shared/sse.ts` 只处理 `task` 和 `event`），中间的反向代理也不需要处理。

**`GET /v1/tasks/{id}/events`**：不改。`since` 为不含的起点，`limit` 为条数上限，按 `seq` 升序；已经走 `s.task(true, …)` 的读权限检查，经设备转发（`forwardable` 已放行 `GET /v1/tasks/…`）、网页网关、手机节点都能到。

**`protocol.Version` 不加一**：新参数可选，新旧两边混用都能正常工作（LH-6），属于兼容改动。

**`shared/types.ts`**：新增 `Hello` 类型 `{ history: 'none' }`；`Notice` 增加 `{ kind: 'hello'; history: 'none' }`。

**`Rift` 接口（桌面端渲染进程）**：新增 `taskEvents(device, id, since, limit)`，主进程走本地 socket（远程设备经 `/v1/devices/{id}/v1/tasks/{id}/events`），网页版走 `request.ts` 现有的设备路由映射。手机端 `client.ts` 新增同名方法。

### 3.3 数据存储

riftd 的 SQLite 不改表、不迁移。`Store.Events(ctx, id, since, limit)` 已支持分页。客户端不落盘。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/api` | `stream` 解析 `history`；`none` 时发 `hello`、跳过未列出任务的重放；快照先全部发完再补发事件 |
| `shared/sse.ts` | `EventCursor` 处理 `hello` 帧；新增 `advance(taskId, seq)`，经 REST 拉到的历史也计入续传序号；`history` 模式下 `since()` 只列出有事件的任务（现状即如此） |
| `shared/state.ts` | `State` 增加 `history: Record<key, 'none' \| 'loading' \| 'complete' \| 'failed'>` 和 `historyMode`（每台设备一份：收到 `hello` 为按需，否则全量）；新动作 `history-start` / `history-loaded`（并入一段事件：按 `seq` 归并去重，可在已有实时尾部之前插入）/ `history-failed`；全量模式下所有任务视为完整 |
| `shared/notice.ts` | `Notice` 增加 `hello` |
| `desktop/src/stream.ts`、`hub.ts` | 连接时带 `history=none`；把 `hello` 转给渲染进程 |
| `desktop/src/riftd.ts`、`preload.ts`、`main.ts`、`rift.ts`、`routes.ts` | `taskEvents` 的 IPC 和路由 |
| `desktop/src/web/events.ts`、`webrift.ts` | 网页版同上 |
| `desktop/src/App.tsx`、`TaskView.tsx` | 选中任务时若历史不完整就分页拉取（新 hook `useTaskHistory`，放 `desktop/src/history.ts`，逻辑可单测）；加载中 / 失败的界面状态；搜索跳转等历史完整后再定位 |
| `mobile/src/rift/stream.ts`、`client.ts`、`use-tasks.ts` | 同桌面端；等待审批的任务自动拉历史（第 5 节第 3 项采用方案 B 时） |
| `mobile/src/components/task-detail.tsx`、`agent-detail.tsx` | 加载中 / 失败状态 |
| `internal/devices`、`internal/server`（网页网关）、`internal/mobilenode` | 不改：查询参数和 SSE 帧原样透传。补一条集成测试确认 `history=none` 经转发后仍生效 |

### 3.5 安全

- 不新增对外接口；`/v1/events` 和 `/v1/tasks/{id}/events` 仍经双向 TLS 与 `auth.Remote`，`canSee` / `canRead` 判断不变。`history=none` 只会少发数据，不会让调用方看到更多。
- 分享用户（`canSee` 但不能 `canRead` 的任务）：快照照发，点开时 `GET …/events` 返回 403，界面显示“没有权限查看这个任务的内容”。
- 不涉及凭证；日志不打印事件内容。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 拉历史时设备离线或超时 | 该任务标记失败，任务页显示原因和“重试”；实时尾部保留；设备恢复后用户点重试或重新点开任务再拉 |
| 拉历史期间事件流断线重连 | 已到的实时尾部在游标里，重连按 `since` 续传；REST 拉到的部分合并时去重；REST 最大序号小于尾部起点时继续翻页直到接上 |
| 未打开的任务在断线期间有新事件 | 不补发（没在 `since` 里），快照照常更新；点开时一并拉到 |
| 同一任务被连续点开多次 | 同一时间只拉一次（加载中时不重复发起） |
| 任务的历史里有被过滤掉的事件（`raw`，见 3.7）导致序号不连续 | “完整”只看 REST 分页是否拉到最后一页（返回条数小于 `limit`）且已接上实时尾部，不依赖序号连续 |
| 新客户端连旧 riftd | 没有 `hello` 帧 → 该设备按全量模式，所有任务视为完整，不发 REST 请求 |
| 旧客户端连新 riftd | 不带 `history`，行为不变 |
| 新建任务 | 快照 `last_seq=0`，客户端直接标记完整，事件从 1 开始实时到达，不发 REST |
| 超长任务 | 每页 1000 条，顺序拉取；拉完前显示加载进度（已加载条数 / 快照里的 `last_seq`） |

### 3.7 和“事件流不再发 `raw` 事件”的关系

决策 0093 让 riftd 不再存 `thinking_tokens`，`/v1/events` 不再发 `raw` 事件，但 `GET /v1/tasks/{id}/events` 仍返回 `raw`。本方案要求按需拉回的历史与事件流**过滤规则一致**，否则拉回的历史会比实时流多出这些事件。本迭代给 `GET /v1/tasks/{id}/events` 加可选参数 `raw=0`，客户端拉历史时带上（不带时照旧返回，留作排查），并在 0093 注明。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| LH-1 | `api` 包：`history=none` 只发 hello + 快照；`since` 列出的任务补发其后事件；未列出任务不补发；不带参数时与现状一致（全量、无 hello）；快照先于全部事件；分享用户对不可读任务只收快照（拒绝路径） | 编译真实 riftd：`history=none` 经本地 socket、经另一台 riftd 的 `/v1/devices/{id}/v1/events` 转发都生效 | — |
| LH-2 | `history.ts`：分页直到不足一页；与实时尾部合并去重；REST 返回 403 / 网络错误进入失败态；重复点开只拉一次 | 真实 riftd：任务跑完后新连接 `history=none`，再用 `GET …/events` 分页拉回与全量重放逐条相同（除被过滤的 `raw`） | 桌面端 e2e：刷新窗口后侧栏立即有全部任务，点开旧任务看到完整对话；网页版 e2e 同场景 |
| LH-3 | `state.ts`：`history-loaded` 插到实时尾部之前；重叠区间去重；快照 `last_seq` 旧于已有时忽略（现有用例保留）；全量模式不受影响；`sse.ts` 的 `advance` 后 `since()` 含该任务 | — | — |
| LH-4 | 搜索跳转在历史加载完成后定位到对应 `seq` | — | 桌面端 e2e：远程设备的任务点开后完整；断线重连后已打开任务不丢输出（假 Agent 持续输出期间重启事件流） |
| LH-5 | 手机端 jest：等待审批的任务在列表里显示审批卡；任务详情加载中 / 失败态 | — | 人工：真机打开 App 看列表与审批 |
| LH-6 | `state.ts` / `sse.ts`：没有 hello 的连接按全量处理，不发 REST | 集成：新版客户端逻辑对接不认识 `history` 的 riftd（用一个忽略该参数的测试桩）功能正常 | — |

每个新测试按完成标准先看到失败再改代码；测试只用 `test/fake-agents/`，不依赖网络和真实 CLI。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 协议怎么兼容：用可选参数 `history=none` + `hello` 帧协商，默认行为不变，`protocol.Version` 不加一 | 重要（协议） | 建议采用；待负责人确认 | 开工时新写一条 |
| 2 | 打开任务时拉多少：第一期拉完整历史（分页顺序拉完再显示），不做“先显示最近 N 条、往上滚再加载更早的”。原因：右侧栏文件变更、Agent 卡片、待审批请求、队列都从整段历史推导，只拉一截会显示错 | 重要（体验取舍） | 建议第一期拉完整；超长任务打开会慢几秒，显示加载进度 | 同上 |
| 3 | 手机端列表里“等你审批”卡片需要该任务的待审批请求，按需模式下刷新后没有历史。A：任务快照新增 `pending_requests` 字段（riftd 计算）；B：客户端对状态为“等待”的任务自动拉历史 | 重要（协议字段 vs 多请求） | 建议 B：不改协议，等待中的任务通常很少；若负责人希望列表更快可改 A | 同上 |
| 4 | 生效需要设备上的 riftd 升级到新版本；旧 riftd 仍可用，只是不变快 | 一般 | 自定：接受 | — |
| 5 | 快照先全部发完再补发事件，旧客户端也受益（侧栏先出全） | 一般 | 自定：两种模式都改顺序 | — |
| 6 | 已打开任务的内存历史不回收 | 一般 | 自定：本期不做，刷新即清空 | — |

## 6. 对长期文档的影响

- `docs/decisions/0009-sse-event-stream.md`：补充“`history=none` 按需模式”的说明（或新写一条决策并在 0009 注明部分补充）。
- `docs/design/testing.md`：e2e 场景加“刷新后点开旧任务”。
- `docs/design/` 中描述事件流重放的段落（若有）同步改为两种模式。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-16 | 初稿 |
