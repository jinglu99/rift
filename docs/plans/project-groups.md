# 项目组：一个文件夹里的多个仓库当成一个项目，新建任务时给每个仓库建 worktree 技术方案

> 更新：2026-12-23
> 状态：进行中（负责人 2026-12-23 确认第 5 节）
> 里程碑：不属于 milestones.md 的里程碑，独立迭代；来源：负责人 2026-12-23 提出“新增一种项目组的概念，他们是一组项目，类似于本机的 dev 项目，新建时也需要对项目组下的项目创建 worktree”。扩展 [worktree-tasks.md](worktree-tasks.md)（决策 0122）。

## 1. 目标与演示场景

`~/code/dev` 不是 git 仓库，里面是 14 个独立仓库和一份总的 `CLAUDE.md`。它现在能加成项目，但新建任务时“新建 worktree”是灰的，提示“任务目录不是 git 仓库”，任务只能直接改原目录。

做完后：选项目 `dev`，它标着“项目组 · 14 个仓库”。打开“新建 worktree”，分支名用默认的 `rift/a1b2c3`，发出第一条消息。riftd 建出：

```
~/Rift/worktrees/dev-xxxxxx/rift-a1b2c3/     ← 任务的工作目录
├── CLAUDE.md  → ~/code/dev/CLAUDE.md      ← 软链，非仓库内容都这样
├── .claude    → ~/code/dev/.claude
├── api/                           ← worktree，分支 rift/a1b2c3
├── common/                        ← worktree，分支 rift/a1b2c3
└── …
```

Agent、终端、文件面板都在这个目录里，目录结构和 `dev` 一样，跨仓库改动不影响原目录。归档时一次删掉整套 worktree，没有新提交的分支一起删，有没合并提交的保留。

### 设计依据（2026-12-23 在负责人电脑上只读查看，耗时用临时克隆测）

| 事实 | 对设计的影响 |
|---|---|
| `dev` 已在 Rift 的项目列表里 | 项目组就是一种项目，不另做一套列表 |
| 14 个仓库里 10 个的本地 `master` 落后于 `origin/master`，最多 122 个提交 | 默认基于 `origin` 的主分支，不基于当前分支 |
| 从较新的 `origin/master` 开出的空分支，`git branch -d` 拒绝删除（已复现） | 0122 的删分支规则要扩展，否则每个任务留下 14 个空分支 |
| 14 个仓库建 worktree：逐个 7.3 秒，4 个并行 3.6 秒；一套约 420 MB | 默认全选可行，不需要后台建 |
| Orca 给 `dev` 建的工作区也是每个仓库一个 worktree，`CLAUDE.md` 用链接 | 目录结构照此做，用起来一样 |

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| PG-1 | 添加已有的根目录 | 项目文件夹不在任何 git 仓库里，并且直接子文件夹里至少有 2 个 git 仓库，就是项目组。不用手动设置；新克隆进去的仓库自动算进来。新建任务的项目选择和项目设置里显示“项目组 · N 个仓库” |
| PG-5 | 填 git 地址新建项目组 | 填名称、放在哪个文件夹（默认 `~/Rift/projects`）、一个或多个 git 地址和默认分支；创建后马上出现在项目列表里，仓库在后台下载。项目设置里看得到每个仓库“正在下载 / 已下载 / 失败和原因”，失败的可以重试或去掉；之后还能继续加地址 |
| PG-6 | 项目组的默认分支 | 项目设置里可填一个默认分支。新建任务时每个仓库默认基于它，也可以按仓库改。仓库没有这个分支时改用 `origin` 的主分支，那一行写明没有默认分支 |
| PG-2 | 新建任务时给每个仓库建 worktree | 选了项目组后“新建 worktree”可用，默认打开。填一个分支名，所有仓库共用；默认勾选全部仓库，可以取消几个；默认基于项目组的默认分支（没设时是各仓库 `origin` 的主分支），可以逐个改。根目录下所有不是 git 仓库的文件和文件夹软链进工作目录。任一仓库失败则全部撤销、不建任务，错误写明是哪个仓库 |
| PG-3 | 任务里看得到各仓库的状态 | 标题栏的分支处显示“14 个仓库 · rift/a1b2c3”（各仓库分支不同时写“分支不同”），点开列出每个仓库此刻的分支。终端和文件面板打开整套目录，文件面板能打开软链过来的文件和文件夹 |
| PG-4 | 归档、删除任务时清理整套 worktree | 确认框列出哪些仓库有未提交的改动、哪些分支会保留。确认后删掉各仓库的 worktree 和外层目录；没有新提交或已合并的分支一起删，其余保留 |

### 不做的事

- 把散在不同位置的项目拼成一组（见第 5 节第 1 项）。
- 任务建好后再加仓库；要用没勾选的仓库就新建任务。
- 从项目组任务分叉到新的 worktree：留在同一目录的分叉照常可用，选新 worktree 时提示“项目组暂时不能分叉到新的 worktree”。
- 跨仓库一起提交、推送、开 MR。
- 建任务前自动 `git fetch`：只用本机已有的远端记录。
- 从项目组里去掉已下载的仓库：Rift 不删用户的代码，自己删文件夹即可。
- 运行各仓库自己的初始化脚本：只运行项目组的，在外层目录里运行一次，需要时可在脚本里进各仓库。
- 手机端：和 0122 一样，只做桌面端和网页版。

## 3. 技术方案

### 3.1 界面

新建任务页，输入框底部一行（画板 `design/artboard/group-worktree`，负责人 2026-12-23 选方向 A，单仓库项目用同一行）：

```
┌──────────────────────────────────────────────────────────────┐
│ 要做的事…                                                      │
│ 📎  这台电脑  Claude Code · …  dev                          ( ↑ )│
├──────────────────────────────────────────────────────────────┤
│ (●) 新建 worktree │ rift/a1b2c3   14 个仓库 ⌄   从 origin/master ⌄   ⓘ │
└──────────────────────────────────────────────────────────────┘
```

- 平时只有一行。关掉时写“直接改原目录里的文件”，不能建时写原因。
- **分支名**：直接在这一行里改。
- **仓库**：点开是可搜索的列表，勾选、全选、全不选；每行右侧是它基于的分支，和多数不同的才加底色；不能建的置灰写原因；基于当前分支且有未提交的改动时，可勾“带上未提交的改动”。
- **从**：点开搜索分支，一次改全部选中的仓库；有的仓库没有这个分支时写明“3 / 14 个仓库有”，没有的保持各自默认。几个仓库起点不同时写“origin/master 等 2 个分支”。在仓库列表里点某一行的分支，只改它。
- **搜索分支**由 riftd 做：`GET /v1/worktree-branches?workdir=&q=&sort=`，空格分开的词都要包含、不分大小写；一次最多 60 个。排序可选“最近提交”（单仓库默认）、“名称”，项目组还有“最多仓库有”（默认），客户端记住上次选的。搜索和排序都不在界面里做，因为一个仓库可以有上千个分支。
- 客户端按“设备 + 项目”记住上次开关和取消勾选了哪些仓库；新出现的仓库默认勾选。
- 点“开始”后显示“正在为 14 个仓库新建 worktree…”。

新建项目组（设置“项目”里和新建任务的项目菜单里都有入口）：

```
新建项目组
  名称        [ dev                                       ]
  放在        ~/Rift/projects             [选择文件夹…]
  git 地址    [ 每行一个                                  ]
  默认分支    [ 可不填，如 master                         ]
                                      [取消] [创建并下载]
```

归档确认框（选了删除 worktree 时）：

```
2 个仓库有未提交的改动，删除后找不回：api、web
1 个分支还没合并，会保留：common
其余 13 个分支没有新提交或已经合并，会一起删除
```

“项目组”只指这个新概念。项目设置里已有的“在列表里和谁合成一组”（决策 0130）是把不同设备上的同一个项目放在一起，与此无关，文案不变；代码里 `ProjectGroup` 已被它占用，新字段一律用 `repos`。

### 3.2 整体流程

```mermaid
sequenceDiagram
  participant D as 桌面端
  participant R as riftd
  participant G as git
  D->>R: GET /v1/worktree-options?workdir=<项目组>
  R->>G: 每个仓库：能不能建、当前分支、origin 主分支、有没有改动
  R-->>D: repos[]
  opt 用户改基于的分支
    D->>R: GET /v1/worktree-branches?workdir=<项目组或仓库>&q=
  end
  D->>R: POST /v1/tasks {workdir, worktree: {branch, repos[]}}
  R->>R: 检查全部仓库，有一个不行就返回，什么都不建
  R->>G: 最多 4 个并行 worktree add
  R->>R: 软链根目录下所有非仓库的内容
  R-->>D: Task {workdir: <外层目录>, worktree_of: <项目组>, branch, worktree_repos[]}
```

- **识别**：读一层目录，看子文件夹里有没有 `.git`，不运行 git。跳过隐藏文件夹和链接，最多 50 个仓库，超过时不能建 worktree 并说明原因。
- **位置**：外层目录沿用 `worktreeDir(根目录, 项目组, 分支)`，仓库放在 `<外层>/<仓库文件夹名>`。
- **默认基于**：项目组设了默认分支 `x` 时，依次找 `origin/x`、本机分支 `x`（先看远端记录，因为本地分支常常落后）；都没有或没设时用 `origin/HEAD` 指向的分支；再没有用当前 HEAD。不 `fetch`。
- **软链**：根目录下除仓库外的每一项（含 `.claude` 等隐藏项）都链接过来，只跳过 `.DS_Store`、正在下载的临时文件夹，和整份只写了 `@AGENTS.md` 的 `CLAUDE.md`（决策 0283）。没勾选的仓库不链接。用链接不用复制：内容始终一致，任务里补充的规范不会随工作目录被删。代价是任务里改它等于改原文件（负责人 2026-12-23 要求软链）。
- **下载**：在项目组里先 clone 到 `.rift-clone-<名字>`，成功后改名，没下完的不会被当成仓库。最多 3 个同时下载。没下完的地址记在 `config.json`，riftd 重启后接着下。
- **撤销**：任一步失败，对已建好的仓库逐个执行现有的 `removeWorktree`，再删外层目录。

### 3.3 协议和接口变更

只增不改，`protocol.Version` 不变。

| 接口 | 说明 |
|---|---|
| `POST /v1/project-repos` | `{path, urls}` 给已有项目组加仓库或重试失败的；`{parent, name, urls, default_branch}` 新建项目组。返回 `Project`，不等下载完 |
| `DELETE /v1/project-repos` | `{path, name}` 去掉一个没下完或失败的仓库，已下载的不能删 |
| `GET /v1/worktree-branches?workdir=&q=&sort=` | 搜索能作为起点的分支：`{branches: [{name, repos}], more}`，`repos` 只在项目组时有；`sort` 是 `shared`、`recent` 或 `name`，其他值 400 |

这些接口只给设备主人，加进设备转发白名单。`PUT /v1/projects` 新增 `default_branch`，不带时保持原值。

```go
// Project 新增
MultiRepo     bool          `json:"multi_repo,omitempty"` // 是项目组
Repos         []ProjectRepo `json:"repos,omitempty"`
DefaultBranch string        `json:"default_branch,omitempty"`

type ProjectRepo struct {
    Name  string    `json:"name"`
    State RepoState `json:"state"`           // ready / cloning / failed
    URL   string    `json:"url,omitempty"`   // 只在 cloning、failed 时有
    Error string    `json:"error,omitempty"`
}

// WorktreeOptions 新增：项目组的每个仓库
Repos []WorktreeRepoOption `json:"repos,omitempty"`

type WorktreeRepoOption struct {
    Name       string `json:"name"`
    Reason     string `json:"reason,omitempty"`  // 不能建的原因
    Current    string `json:"current,omitempty"`
    Base       string `json:"base,omitempty"`    // 默认基于的分支，如 origin/master
    HasChanges bool   `json:"has_changes"`
    NoDefault  bool   `json:"no_default,omitempty"` // 没有项目组的默认分支，Base 是替代的
}

// NewWorktree 新增：选中的仓库。项目组没带它时，给所有能建的仓库按默认分支建
Repos []NewWorktreeRepo `json:"repos,omitempty"`

type NewWorktreeRepo struct {
    Name         string `json:"name"`
    Base         string `json:"base,omitempty"` // 空值 = 默认基于的分支
    CarryChanges bool   `json:"carry_changes,omitempty"`
}

// Task 新增：任务的 worktree 里有哪些仓库；空 = 普通 worktree 任务
WorktreeRepos []TaskRepo `json:"worktree_repos,omitempty"` // {name, base}
WorktreeBase  string     `json:"worktree_base,omitempty"`  // 普通 worktree 任务基于的分支

// TaskGit 新增：每个仓库此刻的分支
Repos []RepoGit `json:"repos,omitempty"`      // {name, branch, commit}

// WorktreeStatus 新增；has_changes、branch_merged 是汇总（任一有改动 / 全部已合并）
Repos      []RepoStatus `json:"repos,omitempty"` // {name, has_changes, branch_merged}
ExtraFiles []string     `json:"extra_files,omitempty"` // 外层目录里仓库和链接以外的东西
```

错误：没选仓库、仓库名不在识别结果里、某个仓库已有同名分支或找不到基于的分支 → 400，写明仓库名；非设备主人 → 403；git 失败 → 500，写明仓库名。旧客户端不认识 `repos`，对项目组打开 worktree 时等于全选、按默认分支建。

### 3.4 数据存储

`tasks` 表加两列 `worktree_repos`（JSON 数组）和 `worktree_base`。`config.json` 的项目设置加 `multi_repo`、`default_branch`、`clones`（没下完的 `{name, url}`）。仓库的原位置和 worktree 位置由 `worktree_of`、`workdir` 加名字拼出，不另存。记下建了哪些，是因为之后项目组里的仓库会增减。留在同一目录的分叉复制这个字段。

### 3.5 清理规则

1. 先检查全部仓库：没有别的未归档任务在用外层目录；每个仓库目录要么已不在，要么是 `git worktree list` 里登记的。有一个不满足就 409，什么都不删。
2. 逐个 `git worktree remove --force`，再处理分支。
3. 分支已合并进项目当前 HEAD、`origin` 的主分支，或创建时基于的分支，就删（刚开出来没有新提交的也算）；其余保留。0122 只看当前 HEAD。单仓库 worktree 用同一规则。
4. 外层目录里软链以外还有别的东西时，确认框列出名字，算作未提交的改动；确认后随外层目录删除，删除不跟随链接。删之前核对这个路径确实是 riftd 按规则起的。
5. 中途失败：任务不归档，提示哪个仓库没删掉；再点一次从剩下的继续。

### 3.6 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/workdirs` | 项目设置加默认分支、是不是新建出来的项目组、没下完的仓库 |
| `internal/tasks/projectrepos.go`（新文件） | 识别项目组、新建、后台下载 |
| `internal/tasks/groupworktree.go`（新文件） | 项目组的检查、并行创建、撤销、状态、清理；单个仓库复用 `worktree.go` |
| `internal/tasks`：`newworktree.go`、`tasks.go`、`archiveworktree.go`、`delete.go`、`taskgit.go`、`fork.go`、`files.go` | 有 `repos` 时走项目组分支；文件面板放行软链 |
| `internal/store` | 新增列 |
| `internal/protocol`、`shared/types.ts` | 见 3.3 |
| `desktop/src`：`NewTask.tsx`、`newworktree.ts`、`Workplace.tsx`、`Projects.tsx`、归档和删除确认框 | 见 3.1；网页版共用 |

### 3.7 安全

- 不涉及模型请求。建、看、删 worktree 和新接口都只给设备主人。
- git 地址只接受 `https`、`http`、`ssh`、`git`、`file` 和 `git@host:path`；带用户名密码、令牌或 `?` 参数的直接拒绝，所以 `config.json` 和接口里不会有凭证。下载用那台设备上已有的 git 登录和 SSH 密钥，不弹出输入框；git 的报错去掉地址里的登录信息再显示，不写日志。`ext::` 这类能运行命令的地址拒绝，并用 `GIT_ALLOW_PROTOCOL` 再挡一层。
- 客户端只能传仓库名，riftd 只接受自己识别出来的名字，路径由 riftd 拼。
- 分享用户碰不到：外层目录在 worktree 根目录下，并登记进 `worktreeDirs`，沿用 `inPrivateFolders`。
- 文件面板只放行外层目录第一层里、指向项目组同名文件或文件夹的软链，打开时改以项目组目录为根做同样的检查；其他指向外面的链接仍打不开。
- 和现在的 worktree 任务一样，项目组的原目录仍在白名单里，Agent 按权限档位可以碰到它；worktree 防误改，不是隔离边界。

### 3.8 失败和边界情况

| 情况 | 行为 |
|---|---|
| 部分仓库不能建（没有提交等） | 那一行置灰写原因，其余照常；一个都不能建时整个开关置灰 |
| 外层目录已存在 | 报错，不覆盖 |
| 建到一半客户端断开或磁盘满 | 全部撤销，不建任务 |
| 建好后项目组里删了某个仓库 | 任务里那个仓库的 git 不可用，其余照常；清理时提示它没删掉 |
| Agent 在某个仓库切了分支 | 标题栏显示实际分支；清理只删创建时的分支 |
| 下载时断网、没权限、地址不对 | 那个仓库标成失败并写原因，其他照常；可重试 |
| 下载中移除项目组 | 停止下载，删掉临时文件夹，已下载的留着 |
| 仓库还在下载时新建任务 | 那一行置灰写“正在下载”，其余照常 |
| 在其他设备上建 | 走现有转发，写请求最长等 2 分钟 |
| 仓库文件夹本身也是单独的项目 | 互不影响，各走各的设置 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e |
|---|---|---|---|
| PG-1 | 2 个仓库算、1 个不算、自己在仓库里不算；跳过隐藏文件夹和链接；超过 50 个 | `GET /v1/projects` 返回 `repos` | 项目选择里显示“项目组 · 2 个仓库” |
| PG-2 | 全选 / 部分选；默认基于 `origin` 主分支和没有它时；带改动；第 2 个仓库分支重名时什么都没建；`worktree add` 中途失败全部撤销；未知仓库名、`../x` 被拒；分享用户 403；不带 `repos` 时全建 | 真实 riftd 建项目组任务，目录、分支、链接都对，初始化脚本在外层目录运行 | 打开开关、取消一个仓库、发送，任务出现 |
| PG-3 | 各仓库分支不同、分离 HEAD；只放行指向同名内容的软链 | 终端 `pwd`、文件列表在外层目录 | 标题栏点开看到各仓库分支 |
| PG-5 | 地址解析和拒绝；下载成功、失败、重试、去掉、重启后继续；报错里没有凭证；分享用户 403 | 用 `file://` 地址新建，下载完能建任务 | 填地址新建项目组，看到下载完成 |
| PG-6 | 有远端 / 只有本地 / 没有这个分支；不带字段时保持原值 | 设默认分支后新任务从它开始 | — |
| PG-4 | 本地主分支落后时空分支也被删；有新提交的保留；检查后分支变了不删；一个仓库不满足时全不删；中途失败后重试；外层多余文件；目录共用时 409；删除任务同样覆盖 | 归档后目录和各仓库的 worktree 登记都没了 | 确认框列出有改动的仓库，勾选后目录被删 |

## 5. 风险与确认项

| # | 问题 | 级别 | 做法 | 结论 |
|---|---|---|---|---|
| 1 | 项目组是什么 | 重要 | 一个装着多个仓库的文件夹；可以添加已有的，也可以填 git 地址新建并自动下载，目录可选 | 负责人 2026-12-23 确认 |
| 2 | 基于哪个分支 | 重要 | 可按仓库选，项目组设默认分支；不自动 fetch（自定，已告知） | 负责人 2026-12-23 确认 |
| 3 | “已合并”的范围 | 重要 | 合并进 `origin` 主分支、创建时基于的分支也算，单仓库一起改 | 负责人 2026-12-23 确认删 |
| 4 | 项目组的 worktree 默认打开、默认全选 | 一般 | 实测约 4 秒、420 MB | 自定 |
| 5 | 非仓库内容用软链，包括隐藏的 | 重要 | 见 3.2 | 负责人 2026-12-23 要求 |
| 6 | 所有仓库共用一个分支名，有重名就报错，不自动加后缀 | 一般 | 自定：默认名是随机的，几乎不会重 | 自定 |

## 6. 对长期文档的影响

- 新决策 `docs/decisions/0138-project-groups.md`（编号以合入时为准），0122 标“部分被取代”（删分支的判断）。
- `docs/product/requirements.md` 第 7 节加一条。
- 总览画板 `design-overview`：新建任务页的项目组展开态、标题栏的仓库列表、归档确认框。

## 7. 变更记录

| 日期 | 改动 |
|---|---|
| 2026-12-23 | 初稿 |
| 2026-12-23 | 负责人确认并补充：可填 git 地址新建项目组（PG-5）、项目组默认分支（PG-6）、所有非仓库内容软链、合并后的分支删除 |
| 2026-12-23 | 试用后负责人要求重做新建 worktree 的界面、分支可搜索、可排序：改成输入框底部一行，新增分支搜索接口；基于的分支名不再限制为英文字母 |
