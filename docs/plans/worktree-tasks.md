# 新建任务时开 worktree、归档时删 worktree、worktree 根目录可换 技术方案

> 更新：2026-12-18
> 状态：已完成（负责人 2026-12-18 确认）
> 里程碑：不属于 milestones.md 的里程碑，独立迭代；来源：负责人 2026-12-18 提出“新建任务时可选是否开 worktree 和基于哪个分支；归档任务时可选是否删除 worktree；开 worktree 后文件浏览器、终端都去对应目录；可以修改 worktree 根目录”。放开了 [fork-and-context.md](fork-and-context.md) 第 2 节“不做的事”里的两条和决策 0097 的“位置不做设置项”。

## 1. 目标与演示场景

在桌面端新建任务，选项目 `~/code/rift` 后打开“新建 worktree”，分支名用默认的 `rift/a1b2c3`，基于分支从下拉里选 `dev`，发出第一条消息。侧栏 rift 项目下出现带分支名 `rift/a1b2c3` 的任务，Agent、终端面板、文件面板都在 `~/Rift/worktrees/rift-xxxxxx/rift-a1b2c3` 里工作，原项目目录不受影响。任务做完后归档，确认框里勾选“同时删除 worktree”，目录被删掉；分支已合并的一起删，没合并的保留。在设置“通用”里把 worktree 位置改成 `/Volumes/data/worktrees`，之后新建的 worktree 都放在那里，以前的不搬。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| WT-1 | 新建任务时开 worktree | 负责人 2026-12-18 | 新建任务页选了项目后出现“新建 worktree”开关（默认关）。打开后填分支名（默认 `rift/<6 位随机>`），选基于哪个分支（下拉列出本地分支和远程跟踪分支，默认是项目当前所在分支）；基于当前分支时多一个“带上未提交的改动”勾选（默认不勾）。发送后 riftd 在 worktree 根目录下建 worktree 和新分支，任务的 `workdir` 是新目录、`worktree_of` 是项目、`branch` 是新分支。项目有初始化脚本时在新 worktree 里运行（照样可以跳过）。不能建时开关置灰，显示原因 |
| WT-2 | 归档时删除 worktree | 负责人 2026-12-18 | 归档一个 `worktree_of` 非空的任务时，确认框多一个“同时删除 worktree 目录”勾选（默认不勾）；有未提交的改动时写明“里面有未提交的改动，删除后找不回”。勾选后 riftd 执行 `git worktree remove --force` 并删除目录，再用 `git branch -d` 删分支：已合并进项目当前分支的删掉，没合并的保留（确认框里说明）。还有别的未归档任务在用这个目录时不能勾选，显示原因。不勾选时和现在一样只归档 |
| WT-3 | worktree 任务的终端、文件面板在 worktree 目录 | 负责人 2026-12-18 | 现状已满足（`TerminalDir`、`openInProject` 对 `worktree_of` 非空的任务用任务自己的目录，0097 已实现），本迭代只补测试：新建任务开出来的 worktree 任务，终端 `pwd`、文件面板列出的都是 worktree 目录；worktree 被删后打开终端、文件面板提示目录不存在 |
| WT-5 | 项目级操作覆盖 worktree 任务 | 负责人 2026-12-18 | “归档整个项目”也归档这个项目下已结束的 worktree 任务（`worktree_of` 等于项目），只归档不删目录；项目设为免打扰后，它的 worktree 任务也不再通知 |
| WT-6 | 对话也能分叉 | 负责人 2026-12-18（像 Claude Code 的 `/branch`：基于当前会话新建一个对话） | 对话任务的“分叉”按钮不再置灰：点了直接分出一个新对话（不弹选目录 / worktree 的对话框），带着到这一轮为止的聊天记录，Agent 记得之前的内容；新对话和原对话共用同一个文件夹（`/branch` 也不复制文件），出现在侧栏的对话分组里。归档对话时，只有没有别的未归档对话在用这个文件夹才删除它，否则保留，确认框写明“还有 N 个对话在用这个文件夹，文件夹会保留” |
| WT-4 | worktree 根目录可换 | 负责人 2026-12-18 | 设备页在“对话文件夹”下面加“worktree 位置”，显示当前路径，可选文件夹、可恢复默认。换位置只影响之后新建的 worktree（分叉和新建任务都算），已有的不搬 |

### 不做的事

- 合并回原分支的按钮。
- 一次归档整个项目时删除 worktree：批量操作不做不可逆删除（但会归档项目下已结束的 worktree 任务，见 WT-5）。
- 手机端：手机端新建任务不加 worktree 选项，本迭代只做桌面端和网页版（网页版复用桌面端渲染进程代码）。
- 新建任务前拉取远程（`git fetch`）：分支列表只列本机已有的引用，不联网。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant D as 桌面端
  participant R as riftd
  participant G as git
  D->>R: GET /v1/worktree-options?workdir=<项目>
  R->>G: rev-parse / for-each-ref / status
  R-->>D: 能否建、原因、分支列表、当前分支、默认分支名、有没有未提交改动
  D->>R: POST /v1/tasks {workdir, ..., worktree: {branch, base, carry_changes}}
  R->>G: worktree add -b <branch> -- <根目录>/<项目>-<哈希>/<branch> <base>
  R-->>D: Task {workdir: <worktree>, worktree_of: <项目>, branch}
  Note over D,R: 归档
  D->>R: GET /v1/tasks/{id}/worktree-status
  R-->>D: 有没有未提交改动、有没有别的任务在用
  D->>R: POST /v1/tasks/{id}/archive {delete_worktree: true}
  R->>G: worktree remove --force -- <dir>; worktree prune
```

**建 worktree**（WT-1）：
- 复用 `worktree.go` 的 `worktreeBlocker`、`checkBranch`、`worktreeDir`、`addWorktreeTree`；`addWorktree` 增加 `base` 参数，`git worktree add -b <branch> -- <dst> <base>`。
- `base` 必须是 `worktree-options` 列出的某个引用：本地分支 `refs/heads/<名字>` 或远程跟踪分支 `refs/remotes/<名字>`，riftd 再用 `rev-parse --verify --quiet` 确认存在，以 `-` 开头直接拒绝。空值表示当前 HEAD。
- 带上未提交的改动只在基于当前分支（或空）时允许，否则 400“只有基于当前分支时才能带上未提交的改动”，因为改动是相对当前 HEAD 的。
- 新建失败（含初始化脚本之前的任何一步）删掉建了一半的 worktree 和分支，不建任务。
- 条件和 0097 一样：执行设备有 git、项目是仓库根目录且有提交、新建的人是设备主人、不是对话。远程设备上的项目经现有的设备转发调用这两个接口。
- 选了“Agent 在其他设备上运行”（`agent_device_id`）时照样可以开 worktree：worktree 建在执行设备上，文件和命令本来就留在执行设备。

**删 worktree**（WT-2）：
- `SetArchived` 在归档成功后，若 `delete_worktree` 且任务的 `worktree_of` 非空：检查任务目录仍是 `git worktree list --porcelain` 里登记的 worktree，并且没有别的未归档任务的 `workdir` 指向它；满足才在 `worktree_of` 仓库里执行 `git worktree remove --force -- <dir>`，再 `worktree prune`；目录残留时 `os.RemoveAll`（不跟随链接）。之后若没有别的未归档任务的 `branch` 是它，在项目目录执行 `git branch -d -- <branch>`：git 只删已合并进项目当前分支（或其上游）的分支，没合并时保留，归档照样成功。确认框事先从 `worktree-status` 的 `branch_merged` 知道分支会不会一起删。
- 删除前先结束这个任务的 Agent 进程和终端（和归档对话时删文件夹一样）。
- 检查不满足时整个请求失败、不归档（409，带原因），避免用户以为删了。
- 只删 `git worktree list` 里登记过的目录，riftd 不会去删项目目录或任意路径。
- 删过的任务仍可取消归档，但发消息、开终端、看文件会提示“目录已不存在”（现有的 `ErrProjectGone`）。

**根目录**（WT-4）：照搬对话文件夹（决策 0087、0111）：
- `~/.rift/config.json` 新增 `worktree_root`，空值表示默认 `~/Rift/worktrees`。
- `GET/PUT /v1/worktree-root`，只给设备主人（委托设备也拒绝，和 `/v1/chat-root` 一样）。
- 所选目录必须是绝对路径、能创建和写入；不能在任何白名单项目里面，也不能在对话根目录里面（否则项目任务能直接读写别的任务的 worktree）。
- 被分享用户的路径判断额外排除：当前和默认的 worktree 根目录，以及每个 `worktree_of` 非空任务的目录（不论在哪），这样换过位置后旧 worktree 也碰不到。

### 3.2 协议和接口变更

都是新增字段和接口，旧客户端不受影响，`protocol.Version` 不变。

```go
// CreateTaskRequest 新增
Worktree *NewWorktree `json:"worktree,omitempty"`

// NewWorktree asks for the task to run in a new git worktree on a new branch.
type NewWorktree struct {
    Branch       string `json:"branch"`
    Base         string `json:"base,omitempty"`          // 本地分支名或 remotes 下的名字（如 origin/dev）；空值 = 当前 HEAD
    CarryChanges bool   `json:"carry_changes,omitempty"` // 只在 Base 为空或等于当前分支时允许
}

// WorktreeOptions is GET /v1/worktree-options?workdir=
type WorktreeOptions struct {
    OK            bool     `json:"ok"`
    Reason        string   `json:"reason,omitempty"`
    DefaultBranch string   `json:"default_branch,omitempty"` // rift/<6 位随机>
    Current       string   `json:"current,omitempty"`        // 当前分支；分离 HEAD 时为空
    Branches      []string `json:"branches,omitempty"`       // 本地分支在前，再是远程跟踪分支（去掉 */HEAD），最多 500 个
    HasChanges    bool     `json:"has_changes"`
    Root          string   `json:"root,omitempty"`           // worktree 会放在哪个根目录下，界面提示用
}

// ArchiveTaskRequest 新增
DeleteWorktree bool `json:"delete_worktree,omitempty"`

// WorktreeStatus is GET /v1/tasks/{id}/worktree-status
type WorktreeStatus struct {
    Exists     bool   `json:"exists"`
    HasChanges bool   `json:"has_changes"`
    Branch       string `json:"branch,omitempty"`
    BranchMerged bool   `json:"branch_merged"` // 已合并进项目当前分支，删 worktree 时会一起删
    Blocker    string `json:"blocker,omitempty"` // 不能删的原因，如“还有 2 个任务在用这个 worktree”
}

// WorktreeRoot / SetWorktreeRootRequest 同 ChatRoot / SetChatRootRequest
```

| 接口 | 说明 | 错误 |
|---|---|---|
| `GET /v1/worktree-options?workdir=` | 新建任务页用 | 403 非设备主人；400 目录不在白名单 |
| `POST /v1/tasks`（带 `worktree`） | 建 worktree 和任务 | 400 分支名不合法 / 已存在、base 不存在、带改动但 base 不是当前分支；403 分享用户；500 git 失败（带原因） |
| `GET /v1/tasks/{id}/worktree-status` | 归档确认框用 | 404；403 分享用户 |
| `POST /v1/tasks/{id}/archive`（带 `delete_worktree`） | 归档并删 worktree | 409 还有别的任务在用、不是登记过的 worktree；403 分享用户；500 git 失败 |
| `GET/PUT /v1/worktree-root` | 读写根目录 | 400 路径不合法 / 在项目或对话根目录里 / 不能写入；403 非设备主人 |

`shared/types.ts` 同步以上类型；`internal/protocol/sync_test.go` 登记新类型。

### 3.3 数据存储

不改表结构：`worktree_of`、`branch` 已有（0097）。`worktree_root` 存在 `~/.rift/config.json`，不是凭证。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/tasks/worktree.go` | `addWorktree` 支持 `base`；新增列分支、校验 base、`removeWorktreeDir`（只删登记过的 worktree） |
| `internal/tasks/tasks.go` | `CreateAs` 接 `req.Worktree`；`inPrivateFolders` 排除每个 worktree 任务的目录 |
| `internal/tasks/fork.go` | worktree 根目录改为每次从设置读取（不再是固定的 `Options.WorktreeRoot`） |
| `internal/tasks/archive.go` | `SetArchived` 增加 `deleteWorktree`；`WorktreeStatus` |
| `internal/workdirs` | `worktree_root` 读写与校验，仿 `SetChatRoot` |
| `internal/api/api.go` | 三个新接口；归档接口传 `delete_worktree` |
| `internal/protocol`、`shared/types.ts` | 见 3.2 |
| `desktop/src/NewTask.tsx` | worktree 开关、分支名、基于分支下拉、带上改动勾选 |
| `desktop/src/Sidebar.tsx`、归档确认 | worktree 任务归档时的删除勾选和提示 |
| `desktop/src/SettingsView.tsx` | “worktree 位置” |
| `desktop/src/rift.ts`、`preload.ts`、`riftd.ts`、`desktop/src/web` | 新接口的 IPC 和网页版实现 |

### 3.5 安全

- 不涉及凭证和 Agent 请求路径，OAuth 红线不受影响。
- 新接口都挂在已有的鉴权之后；建 worktree、删 worktree、改根目录只给设备主人，分享用户 403（git 命令等于在设备上运行命令）。
- git 命令沿用 `worktree.go` 的 `git()`：不经过 shell、逐个传参、30 秒超时、关交互提示。分支名、base 都先过白名单再过 git 校验，以 `-` 开头拒绝，路径参数前加 `--`。
- worktree 路径由 riftd 拼出，不接受客户端给的路径；删除只针对 `git worktree list` 里登记的、属于这个任务的目录。
- 根目录不能放在项目或对话根目录里；被分享用户访问不到任何 worktree（见 3.1）。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 建 worktree 成功但建任务失败 | 删掉 worktree 和分支 |
| 同一个 `client_msg_id` 重复提交 | 和现在一样 409，不建第二个 worktree（先查重再建） |
| base 是远程跟踪分支 | 新分支从它的提交出发，不设置上游，不联网 |
| 分离 HEAD | `current` 为空，下拉默认选第一个本地分支；带改动勾选只在选“当前 HEAD”时出现 |
| 删除时目录已被用户手动删掉 | `worktree prune` 后视为成功 |
| 删除时 Agent 仍在运行 | 和现在一样不能归档（`archivable`） |
| 换根目录时旧根目录下还有 worktree | 不搬、不删；旧任务照常用原路径 |
| 根目录所在磁盘被卸载 | 新建 worktree 时报 git 的错误；已有任务提示目录不存在 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| WT-1 | 临时仓库：基于本地分支 / 远程跟踪分支 / 当前 HEAD 建 worktree；base 不存在、以 `-` 开头、带改动但 base 不是当前分支被拒；分支列表含本地和远程、去掉 `HEAD`；分享用户 403；建任务失败回滚 worktree | 真实 riftd 经本地 socket 新建带 worktree 的任务，`workdir` 在根目录下，初始化脚本在新目录运行 | e2e：新建任务页打开 worktree、选分支，侧栏项目下出现带分支名的任务 |
| WT-2 | 删除登记过的 worktree；已合并的分支一起删、没合并的保留、别的任务在用这个分支时保留；别的任务在用时 409 不归档；目录已不在时成功；非 worktree 任务带 `delete_worktree` 忽略；分享用户 403 | 归档带 `delete_worktree` 后目录消失、`git worktree list` 里没有它 | e2e：归档确认框勾选后目录被删 |
| WT-3 | — | 新建任务开出的 worktree 任务：终端 `pwd`、文件列表在 worktree；删除后终端、文件面板报目录不存在 | — |
| WT-5 | `ArchiveWorkdir` 归档项目下已结束的 worktree 任务、不删目录，运行中的不动；`archivableIn` 和免打扰判断按 `worktree_of \|\| workdir` | 一次归档项目后 worktree 任务也归档 | — |
| WT-6 | 对话分叉：新对话 `chat=true`、文件夹同原对话、历史和会话恢复同项目任务；原对话归档时文件夹保留，两个都归档后删除；对话分叉带 worktree 被拒；被分享用户仍不能分叉对话 | 真实 riftd 分叉对话后新对话能发消息 | e2e：对话里点分叉，对话分组出现新对话 |
| WT-4 | 路径校验（相对路径、在项目里、在对话根目录里、不能写入）；换位置后新 worktree 在新根目录、旧任务路径不变；分享用户碰不到旧根目录和新根目录下的 worktree | `PUT /v1/worktree-root` 经本地 socket 生效 | e2e：设置页改位置后显示新路径 |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 放开 0097“只在分叉时提供”“不提供删除按钮”“位置不做设置项” | 重要 | 负责人 2026-12-18 提出 | 新决策 0122，部分取代 0097 |
| 2 | 新建任务时 worktree 默认关、带上改动默认不勾 | 一般 | 自定：新建任务多数是从干净的代码开始；分叉默认带改动的理由（Agent 记得对话里的改动）在这里不成立 | 同上 |
| 3 | 归档删 worktree 时分支怎么办 | 重要（不可逆删除） | 负责人 2026-12-18：已合并的一起删（`git branch -d`），没合并的保留 | 同上 |
| 8 | 对话分叉共用原文件夹；文件夹在最后一个使用它的对话归档时才删 | 一般 | 自定：`/branch` 不复制文件，Claude Code 按目录存会话记录，同一目录才能接上；删除只会比原来少删，不会多删。取代 0096 的“对话暂时不能分叉” | 0122 |
| 7 | 项目级归档、免打扰覆盖 worktree 任务 | 一般 | 负责人 2026-12-18 要求并进本迭代 | 同上 |
| 4 | 有别的未归档任务在用这个 worktree 时拒绝删除 | 一般 | 自定：留在同一目录的分叉会共用 worktree | 同上 |
| 5 | 基于分支只列本机已有的引用，不 `git fetch` | 一般 | 自定：不联网、不碰用户的凭证 | 同上 |
| 6 | 根目录不能放在项目或对话根目录里 | 一般 | 自定：否则项目任务能读写 worktree | 同上 |

## 6. 对长期文档的影响

- 新决策 `docs/decisions/0122-worktree-on-new-task.md`，0097 标“部分被取代”。
- `docs/product/requirements.md` 第 7 节加一条。
- `docs/README.md` 登记本方案。
- 总览画板 `design-overview`：新建任务页（worktree 开关展开态）、归档确认框、设置“通用”的 worktree 位置。

## 7. 变更记录

| 日期 | 改动 |
|---|---|
| 2026-12-18 | 初稿 |
| 2026-12-18 | 开发完成：“worktree 位置”放在设备页（紧挨“对话文件夹”，能改任意自己的设备），不放设置“通用”；删除只用 `git worktree remove --force`，不做目录残留时的 `RemoveAll`；决策 0122 |
| 2026-12-18 | 负责人补充：分叉要像 `/branch`，对话里也能用，加 WT-6 |
| 2026-12-18 | 负责人确认：方案通过；删 worktree 时已合并的分支一起删；加 WT-5（项目级归档、免打扰覆盖 worktree 任务） |
