# 会话管理：删除、置顶、排序和多设备展示 技术方案

> 更新：2026-12-22
> 状态：已完成（2026-12-22）
> 里程碑：[milestones.md](../product/milestones.md) 中 M3（多设备）和 F5、F16、F22 的补充功能
> 设计：Open Artifacts 文档 `design/document/session-management/`（负责人 2026-12-22 批准，指针 [docs/artideck/specs/2026-12-22-session-management-design.md](../artideck/specs/2026-12-22-session-management-design.md)），画板 `design/artboard/session-list/`

界面长什么样、每条规则怎么定的，以设计文档为准；这里写怎么实现、怎么验收。

## 1. 目标与演示场景

打开桌面端，左侧栏最上面是等你处理的和置顶的会话，下面是“对话”（先显示 5 个）和各个项目；rift 在本机和 Astra 上的任务在同一组里，每行标着在哪台设备。点“按项目 · 最近活动”换成按设备、按名称排，重启后还是这样。右键一个任务选“删除”，确认框写清会删什么，确认后它从桌面端、网页版和手机上一起消失；手机当时没连上，下次打开也看不到它。到“设置 → 任务和对话”，筛出 Astra 上 30 天没动过的已归档任务，点开几个看记录，全选、删除，运行中的被跳过并写明原因。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| SM-1 | 删除会话（riftd） | F5 | `DELETE /v1/tasks/{id}` 之后，每张表都没有这个任务的行，附件目录没了，数据库文件里找不到它的文字；运行中、等你处理返回 409；后台还有命令时返回 409 和 `background_running`，带 `stop_background=1` 才删；正在用它的请求按任务不存在处理 |
| SM-2 | 删除时的目录（riftd） | F5 | 对话文件夹在没有别的未归档对话或任务用时删掉，不论先删的是哪个；worktree 只在要求时删，有没提交的改动（`keep_dirty=1`）或还有人用就留下并说明，同一个项目的其他 worktree 不受影响；目录删不掉或找不到（磁盘没接上）时记录照样删，结果写明原因；留下的目录在重启后仍挡住被分享的用户；Rift 文件夹里 agy 的那份记录删掉，别的会话和 `~/.gemini` 不变 |
| SM-3 | 置顶（riftd） | F16 | `PUT /v1/tasks/{id}/pinned` 只有创建者能调，返回带 `pinned_at` 的任务并推一次快照，`updated_at` 不变；归档再取消归档后还置顶 |
| SM-4 | 事件流的 `removed` 和 `synced`（riftd） | F5 | 删除时看得到它的连接收到 `removed`，看不到的收不到；每次连上，全部快照之后有一个 `synced`；补发历史途中任务被删，流不断开 |
| SM-5 | 项目的仓库和分组设置（riftd） | F16 | `GET /v1/projects` 带 `repo`、`repo_dir`、`group`；四种写法的地址得到同一个 `repo`，返回和日志里没有令牌；读 git 超时不拖住列表；旧客户端的 `PUT` 不改 `group` |
| SM-6 | 搜索整组（riftd） | F5 | `workdir` 可以带多个，worktree 里的任务也搜得到 |
| SM-7 | 客户端跟上删除和离线 | F5、F16 | 断线期间删掉的任务，重连后从列表消失；正开着它时显示“这个任务已经删除”；离线设备的会话灰着显示最后一次的列表，重启后还在（网页版除外） |
| SM-8 | 左侧栏：两段、分组、排序、每组 5 个 | F16、F22 | 设计第 3 节；换过的分组和排序重启后保持 |
| SM-9 | 设备筛选 | F16 | 点设备标签只看它的会话，“新建”默认选它；别的设备有等你处理的时标签上有数字 |
| SM-10 | 项目菜单作用于整组 | F16 | 归档、隐藏、免打扰、搜索对组里每台设备生效；项目设置和复制路径先选设备；只看一台设备时只对它生效 |
| SM-11 | 任务菜单、任务页“⋯”、删除确认框、已归档列表 | F5、F16 | 能置顶、重命名、归档、删除；确认框默认停在“取消”；不能删时置灰并写原因 |
| SM-12 | 项目设置里的“在列表里和谁合成一组” | F16 | 自动、单独一组、指定；改完各客户端的分组跟着变 |
| SM-13 | 设置页“任务和对话” | F5 | 设计第 6 节：筛选、排序、全选只选筛出来的、批量删除 / 归档 / 取消归档、跳过的写原因 |
| SM-14 | 记录对话框 | F5 | 点标题打开，内容和任务页一样、只能看；关掉后筛选和勾选还在 |
| SM-15 | 手机首页 | F16 | 同样的两段、分组和排序，每组 3 个；已归档在单独一页 |
| SM-16 | 手机长按菜单 | F5、F16 | 置顶、重命名、归档、删除 |

### 不做的事

自动归档或自动删除、回收站、标签、移动到别的项目、自动起标题、手机上的批量管理、手机上指定同一个项目。

## 3. 技术方案

### 3.1 删除的流程

```mermaid
sequenceDiagram
  participant C as 客户端
  participant A as riftd 接口
  participant M as tasks.Manager
  participant S as SQLite
  C->>A: DELETE /v1/tasks/{id}?…
  A->>M: Delete（设备主人或创建者）
  M->>M: 锁里检查状态和后台命令，标成“正在删除”
  M->>M: 关终端，结束 Agent 进程，等它的事件处理完
  M->>S: 一个事务：登记留下的目录，删掉所有行；截断 WAL
  M->>M: 删附件、agent-tools 配置、对话文件夹、worktree、agy 记录
  M-->>C: removed（发给看得到它的每个连接）
  A-->>C: 200 {chat_folder, worktree}
```

- **标记**：`task.deleting`（原子变量）。`Manager.get(id)` 看到标记就返回 `ErrNotFound`；`Manager.lock(id)` 取代现在各处的 `get` + `t.mu.Lock()`，拿到锁之后再看一次。读聊天记录（`Events`）只用 `get`、不拿任务锁，免得某个任务正在启动 Agent 时拖住整条事件流。不经过任务锁写库的只有附件（上传、Agent 交付图片），在插入那一行时用 `WHERE EXISTS (SELECT 1 FROM tasks …)` 判断，没插进去就把文件和空目录删掉。
- **等事件处理完**：`attach` 给任务记一个 `pumped` 通道，`pump` 结束时关闭；删除在 `Close` 之后等它，之后就没有人再写这个任务的行了。侧边追问、读上下文用量晚到的写入只更新已有的行，找不到就算了，不再打日志。
- **共用的目录**：`Manager.dirMu` 让“数还有谁在用、再删目录”和“从别的任务分叉、共用它的目录”不会交错。归档对话、归档并删 worktree 也用它。
- **失败**：事务失败时去掉标记、重推一次快照，返回 500，任务还在（进程已经结束，下一条消息会重新启动它）。事务之后的失败只体现在结果里。

### 3.2 协议和接口变更

`internal/protocol`（`shared/types.ts` 同步，`protocol.Version` 不变）：

| 类型 | 改动 |
|---|---|
| `Task` | 加 `pinned_at`（空表示没置顶） |
| `SetPinnedRequest` | `{"pinned": true}` |
| `DeleteTaskResponse`、`FolderOutcome` | `{"chat_folder": {"state": "deleted"}, "worktree": {"state": "kept", "reason": "里面有没提交的改动"}}`；`state` 是 `deleted` / `kept` / `failed` |
| `TaskRemoved` | `removed` 帧的内容 `{"id": "t_…"}` |
| `ErrorResponse` | 加 `code`，现在只有 `background_running` |
| `Project` | 加 `repo`、`repo_dir`、`group` |
| `ProjectGroup` | `{"mode": "auto"}`、`{"mode": "alone"}`、`{"mode": "with", "device_id": "…", "path": "/…"}` |
| `UpdateProjectRequest` | 加 `group`，不带就保持原值 |

| 接口 | 鉴权 | 说明 |
|---|---|---|
| `DELETE /v1/tasks/{id}` | 设备主人或创建者；`delete_worktree` 只认设备主人（403） | 见 3.1；`404` 表示已经没有了 |
| `PUT /v1/tasks/{id}/pinned` | 创建者 | 返回 `Task` |
| `GET /v1/events` | 不变 | 加 `removed`、`synced` 两种帧 |
| `GET/PUT /v1/projects` | 设备主人 | 加上面的字段 |
| `GET /v1/tasks/search` | 不变 | `workdir` 可以重复，匹配 `workdir` 或 `worktree_of` |

设备之间的转发（`internal/devices`）和网页网关已经放行这些方法和路径，不用改规则。

### 3.3 数据存储

riftd 的 SQLite，两次迁移（只追加）：

- 迁移 14：`tasks` 加 `pinned_at TEXT NOT NULL DEFAULT ''` 和 `fork_init INTEGER NOT NULL DEFAULT 0`；新表 `kept_dirs (path TEXT PRIMARY KEY, maker TEXT NOT NULL DEFAULT '')`。
- 迁移 15：`INSERT INTO event_text(event_text, rank) VALUES('secure-delete', 1)`。

`fork_init`：分叉到新 worktree、还没发过消息的任务，重启后靠原任务的记录判断要不要先跑项目的初始化脚本。原任务删掉就判断不了，所以删的事务里给这样的分叉写上 1。

`secure_delete` 只在 riftd 的库上打开（`accounts.db` 不变）。`group` 和名称一起存在 `~/.rift/config.json` 的 `projects`。库和配置里都没有仓库地址；`repo` 只在内存里缓存。

客户端：分组、排序、折叠和离线列表，桌面端存 `localStorage`（在应用数据目录里），手机存 AsyncStorage；离线列表只有会话快照、项目列表和设备名，项目的初始化脚本和环境变量不存（里面可能有密钥）。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | 3.2 的类型 |
| `internal/store` | 迁移；`DeleteTask`、`SetPinned`、`KeptDirs`、`DropKeptDir`；`CreateAttachment` 判断任务还在；`SearchTasks` 多个目录 |
| `internal/tasks` | `delete.go`（`Delete`）、`pinned.go`、`repo.go`（读仓库地址和缓存）；`Manager.lock`；`chat.go`、`archiveworktree.go` 改成可返回结果、认得 `kept_dirs` |
| `internal/agent` | 可选接口 `RecordDeleter`；`agy/records.go` 实现它（删 agy 自己的记录，文件布局是 agy 的知识，所以放在引擎包里） |
| `internal/workdirs` | `settings.Group`，`PUT` 时校验和保留 |
| `internal/api` | 新接口、两种帧、补发时跳过已删的任务、`ErrorResponse.code` |
| `shared/` | `types.ts`；`sse.ts`、`notice.ts`、`state.ts` 处理两种帧；新文件 `sessionlist.ts`（两段、分组、排序、显示几个）、`sameproject.ts`（同一个项目的算法）、`deletion.ts`（能不能删、确认框文案、结果提示）、`taskmenu.ts`（任务菜单里有哪些项、为什么不能点）、`bulk.ts`（对一批会话逐个操作，每台设备最多同时 4 个）、`lastseen.ts`（最后一次看到的列表怎么存、什么时候清掉）；删掉只按设备分组的 `groupTasks`、`chatGroup` |
| `desktop/src` | `Sidebar.tsx` 拆出 `SessionList.tsx`（行和组）、`DeviceFilter.tsx`、`Menu.tsx`；菜单内容 `taskmenu.ts`、`projectmenu.ts`；`taskactions.tsx`（置顶、归档、删除和它们的确认框）、`DeleteDialog.tsx`；`listview.ts`（记住分组和排序）、`lastseen.ts`（最后一次的列表）；`TaskView.tsx` 标题栏“⋯”；`Projects.tsx`、`projectgroup.ts` 分组设置；`Sessions.tsx`（设置页“任务和对话”）、`sessiontable.ts`（筛选、排序、哪些能做和确认框、结果的文字）、`bulkrun.ts`（一批操作，离开设置页也做完）、`RecordDialog.tsx`（记录对话框，用 `TaskView.tsx` 里画对话的那些组件） |
| `mobile/src` | 首页和已归档页共用的 `task-list.tsx`、`task-row.tsx`、`device-filter.tsx`、`view-sheet.tsx`（分组和排序）；新页面 `archived.tsx`；长按菜单和它的确认框 `task-menu.tsx`，底部弹出的面板 `sheet.tsx`；`use-last-seen.ts`（最后一次的列表）、`stored.ts`（记住分组、排序和折叠）；任务页写明任务被删、设备离线 |

`shared/` 的新文件都是纯函数，没有现成的文件能放下：`state.ts` 已经一千多行，`archive.ts` 只管归档。

### 3.5 安全

- 凭证和令牌：仓库地址去掉用户名、密码和查询参数后才离开 `repo.go`；`git` 的输出、报错和地址解析的错误都不进日志、不返回。日志里只写任务编号和目录。
- 删除只碰：Rift 数据目录下按任务编号命名的文件；名字能认出是 Rift 建的对话文件夹；`git worktree list` 登记过的 worktree；Rift 数据目录里的 agy 文件夹。`RemoveAll` 不跟随链接。
- 新接口都在 `auth.Remote` 之后、按 3.2 鉴权，默认拒绝；加进 `TestRemoteDeniesWithoutTrust`。rift-server 不参与，也不存会话。
- 被分享用户的路径判断加上 `kept_dirs`。

### 3.6 失败和边界情况

设计文档第 8 节 C 列了客户端看得到的情况，这里只补实现上的：

| 情况 | 行为 |
|---|---|
| 请求断开（客户端关了） | 标记之后继续做完 |
| 两个客户端同时删 | 后一个得到 404 |
| 删除时有上传、交付图片、发消息、分叉 | 按任务不存在处理，写下的文件清掉 |
| `git` 没装、项目目录没了 | worktree 记为 `failed` 并写原因，记录照样删 |
| 删除后 WAL 截不掉 | 只打日志，下次删除或关闭时再截 |
| riftd 旧、没有 `repo` | 按名称认 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| SM-1 | `store`：每张表、搜索、数据库文件里找不到原文；`tasks`：运行中、等待、后台命令、标记后各写操作 404、事务失败后还能用；`api`：主人能删别人建的、分享用户只能删自己的、`delete_worktree` 403 | 真实 riftd 上删掉一个跑过的任务，重启后也没有 | 第 2 步的 e2e |
| SM-2 | 对话：先删最早的再删分叉、先归档再删、共用时留下、被换成链接；worktree：干净、有改动、有人用、没登记、git 失败；重启后分享用户仍被挡；agy：只删自己的那份、下级会话、`jetbox` 的一条、路径不对不删 | — | — |
| SM-3 | `store`、`tasks`、`api`（创建者以外 403） | 跟 SM-1 同一个用例 | 第 2 步 |
| SM-4 | `api`：`synced` 的位置、`removed` 发给谁、补发途中删除 | 断线期间删掉，重连后 `synced` 之前没有它 | — |
| SM-5 | 地址写法表驱动（含带令牌、查询参数、本机路径）；子目录、linked worktree、没有 origin、不是 git；超时用旧值；`PUT` 不带 `group` | — | 第 2 步 |
| SM-6 | `store`、`api` | — | — |
| SM-7～SM-12 | `shared/` 表驱动；桌面端 vitest | — | `make e2e-ci`：换分组排序并重启、置顶、删任务、删对话、两台设备同一个项目合组再拆开、断线期间删除 |
| SM-13、SM-14 | 筛选、全选、跳过原因、批量执行的并发和部分失败 | — | 筛选、全选、批量删除；点标题看记录再关掉 |
| SM-15、SM-16 | jest 里跑真实的首页、已归档页、新建页和任务页，由测试控制每台设备发来的内容：两段、分组排序、筛选、重启后还在；长按菜单的每一项、确认框、失败；离线设备的列表、退出登录和换账号 | — | 安卓模拟器上看一遍 |

假 Agent 需要能留下一个后台还在跑的命令（`[[longtask … ]]` 转后台已有）。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 记录可以手动删除，改动需求第 7 节“记录保留” | 重要 | 负责人确认（设计文档） | 0129 |
| 2 | 任务列表改成按项目分组，取代“任务列表分组（2026-12-15）” | 重要 | 负责人确认（设计文档） | 0130 |
| 3 | agy 的记录跟着一起删 | 重要 | 负责人确认（设计文档第 9 节第 4 条） | 0129 |
| 4 | agy 还有一份 `jetbox_summaries_proto.pb` 存着标题，设计里没列；`implicit/` 里没有会话内容、文件名也对不上，不删 | 一般 | 自定：同一份记录，一起删 | 0129 |
| 5 | 删最早的对话后，分叉出来的不认得文件夹是 Rift 建的 | 一般 | 自定：`kept_dirs` | 0129 |

顺序：每一步单独合进 `dev`。

1. riftd 和协议（SM-1～SM-6）。
2. 桌面端和网页版的左侧栏、任务页、项目设置（SM-7～SM-12）。
3. 设置页和记录对话框（SM-13、SM-14）。
4. 手机端（SM-15、SM-16）。

## 6. 对长期文档的影响

- `docs/product/requirements.md`：第 7 节“任务列表分组（2026-12-15）”“首页任务列表”“记录保留”，F5、F16、F22 的说明。
- `docs/decisions/`：0129、0130；0045、0054、0055 标注被改动的部分。
- `docs/design/sharing-and-server.md`：分享用户能删自己建的任务、设备主人能删别人建的。
- 总览画板 `design-overview`（决策 0106），第 4 步做完后更新。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-22 | 初稿 |
| 2026-12-22 | 第 2 步：离线列表存 `localStorage`，不另写文件；`shared/` 多出 `bulk.ts`（第 3 步的批量操作也用）和 `lastseen.ts` |
| 2026-12-22 | 第 2 步审查后：项目设置只用设备自己发来的项目，记下的那份只用来分组；取消隐藏恢复整组；搜索写明哪台设备搜不到；删除时确认框排队、worktree 状态不明时写明会留着；新建页换设备时保留打好的字 |
| 2026-12-22 | 第 3 步：批量归档不另外确认，做完写明归档了几个、跳过几个和原因；结果留在设置页上直到关掉，不在设置页时用底部的提示告诉用户 |
| 2026-12-22 | 第 3 步审查后：删除确认框按表格现在的样子算，开着时离开筛选的不会删；批量归档和取消归档可以撤销，只撤刚做的那些；结果框吸在上方；几个一起删、共用一个文件夹的，最后删掉了就不再写“留着”；置顶的标出来，删除前写明有几个 |
| 2026-12-22 | 第 4 步：手机上整组的任务都在上面两段时不显示空的组名（手机没有项目菜单）；切到后台时立刻存好离线列表；任务页在任务被删时写明，不再一直“正在读取”；测试和正式包一样启用 React 编译器，修好正式包里看不到“正在加载对话记录”和加载失败原因的问题，离线设备上的记录等它上线后自动加载 |
| 2026-12-22 | 第 4 步审查后：手机上刚弹出的确认框和刚变动的“批准”“拒绝”，头半秒不响应，连点两下不会跳过确认框，也不会批准没看过的请求；对话记录加载失败后，设备重新连上时自动再试，列表里写明原因；归档和删除有 worktree 的任务时先问设备：目录已经不在就照实写，自己不能删的不再让人去电脑上删；几个页面共用一个确认框队列；任务页的项目名用这台设备自己的叫法；换账号后才到的项目列表丢掉；流式输出时列表不再整列重画 |
| 2026-12-25 | 桌面端设备筛选放不下时不再左右滑动：收进最右侧的“…”菜单，选中的那台始终留在外面；只看一台设备时，收起的设备有等你处理的，“…”上有圆点、菜单里写数量 |
