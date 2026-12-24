# 自动更新第 2 步：服务器上的 riftd 自动更新 实施计划

> 更新：2026-12-24
>
> **执行者：** 用 superpowers:subagent-driven-development 或 superpowers:executing-plans 按任务逐个做，做完勾选。

**目标：** 用安装脚本装的 riftd 把下载好的新版换上并重启。默认空闲时自动换；设成“手动更新”时，用户点了才换。

**结构：** `internal/update` 新增 `Installer`，包住第 1 步的 `Checker`，负责“能不能换、什么时候换、怎么换”。`cmd/riftd` 汇总设备在忙什么，并在正常退出后原地启动新程序。设备页显示状态、更新方式和按钮，三端共用文案。

**技术：** Go 标准库、React、React Native。

**方案：** [auto-update.md](auto-update.md)（功能点 AU-3，3.4、3.5、3.8、3.11、3.12 节）；第 1 步见 [auto-update-step1.md](auto-update-step1.md)

## 全局约束

- 只对 `managed_by` 为 `script` 的 riftd 生效，其他一律不替换自己。
- 更新方式存为设备设置 `auto_update`（布尔，不填表示是）。文案固定为“空闲时自动更新”和“手动更新”。
- 自动更新只在设备空闲时进行，每分钟看一次；用户点“立即更新”时不等空闲。
- 换之前重新核对安装包的大小和 SHA-256（第 1 步审查留下的问题），再运行 `<新程序> version`，输出必须等于目标版本。
- 任何一步失败都保留旧程序，不自动退回旧版本。
- 接口只放行设备主人；不接受请求传来的版本、地址或文件；给其他设备的内容不含本机路径。
- 不改已安装的服务文件，不调用 `launchctl` 或 `systemctl`。
- `protocol.Version` 不变，`shared/types.ts` 同步。
- 提交前跑 `make fmt` 和相关测试，完整检查用 `make e2e-ci`（决策 0166）。

## 重点检查

1. 包下载好后在磁盘上损坏：不安装，删掉重新下载（任务 2）。
2. 替换失败后，不能每分钟重试一次、反复占用机器：等下次定时检查，或用户点“重试”（任务 2）。
3. riftd 是经软链接启动的：替换链接指向的文件，链接保持不变（任务 2）。
4. 正在等空闲时改成“手动更新”：不再自动更新（任务 2）。
5. 点“立即更新”后设备会断线几秒：页面显示“正在更新”，不显示成出错（任务 5）。

## 文件

| 文件 | 职责 |
|---|---|
| `internal/protocol/update.go`、`server.go`、`shared/types.ts` | `UpdateBusy`、两个新状态、`auto_update` |
| `internal/update/installer.go` | 核对、试运行、替换、等空闲 |
| `internal/tasks/busy.go` 等 | 各模块报告正在进行的数量 |
| `cmd/riftd/main.go` | 汇总忙碌情况，退出后启动新程序 |
| `internal/api/update.go` | `POST /v1/update/install` |
| `shared/update.ts` | 状态、忙碌原因的文案和判断 |
| `desktop/src/UpdateBlock.tsx`、`mobile/src/components/settings/update-group.tsx` | 设备页的“后台服务”一节 |

---

### 任务 1：更新方式和忙碌情况

**文件：** 修改 `internal/protocol/update.go`、`internal/protocol/server.go`（`DeviceSettings`）、`internal/protocol/sync_test.go`、`shared/types.ts`、`internal/devicesettings/store.go`、`internal/remoteagent/host.go`、`internal/providers/relay.go`、`internal/agentinstall/install.go`、`internal/terminal/terminal.go`；新建 `internal/tasks/busy.go`；测试放在各包已有的测试文件旁

**对外接口：**

```go
// internal/protocol
const (
	UpdateWaiting    UpdateState = "waiting"    // 已下载，等空闲
	UpdateInstalling UpdateState = "installing"
)

type UpdateBusy struct {
	Tasks         int `json:"tasks,omitempty"`          // 运行中或等你处理
	Background    int `json:"background,omitempty"`     // 一轮结束后还在后台运行的命令和子 Agent
	SideQuestions int `json:"side_questions,omitempty"`
	Hosted        int `json:"hosted,omitempty"`         // 其他设备借用这台的 Agent
	Relays        int `json:"relays,omitempty"`         // 正在替其他设备转发的模型请求
	Installs      int `json:"installs,omitempty"`       // 正在安装的 Agent
	Clones        int `json:"clones,omitempty"`         // 正在下载的项目仓库
	Terminals     int `json:"terminals,omitempty"`
}
// UpdateStatus 新增 Busy *UpdateBusy `json:"busy,omitempty"`，没事在做时不带
// DeviceSettings 新增 AutoUpdate *bool `json:"auto_update,omitempty"`

func (m *tasks.Manager) Busy() (tasks, background, sideQuestions, clones int)
func (h *remoteagent.Host) Running() int
func (s *providers.Service) Relaying() int
func (m *agentinstall.Manager) Running() int
func (m *terminal.Manager) Running() int
func (s *devicesettings.Store) AutoUpdate() bool
```

- 任务运行中时，它自己的后台命令只算进 `Tasks`，不重复算进 `Background`。
- `Hosted` 包括两轮之间保持着的会话，它们空闲 15 分钟后由 `Host` 自己收掉。
- 其他设备打开这台设备上的网页不算忙：重启后重新打开就行。

- [x] **步骤 1：写失败的测试**
  - 每个计数各一条：开始前是 0，进行中是 1，结束、失败、取消后都回到 0。`Relaying` 用一个写到一半停住的假供应商，调用方中途断开后也要归零。
  - `Busy`：一个运行中的任务带一个后台命令，得到 `1, 0, 0, 0`；这一轮结束、命令还在时得到 `0, 1, 0, 0`；等审批的任务算 `Tasks`。
  - `devicesettings`：默认 `AutoUpdate()` 为真；设为 `false` 后重新打开仍是 `false`；设回 `true` 后文件里没有这一项；改别的设置时它不变；没有这一项的旧文件能读。
- [x] **步骤 2：** 运行这几个包的相关测试，失败。
- [x] **步骤 3：实现**，再跑，通过。计数要加 `-race` 跑。
- [x] **步骤 4：提交** `feat(riftd): 设备能说出自己在忙什么，并记住更新方式`

---

### 任务 2：替换程序

**文件：** 新建 `internal/update/installer.go`、`installer_test.go`；修改 `internal/update/checker.go`

**用到：** `Checker`，任务 1 的 `UpdateBusy` 和两个新状态。

**对外接口：**

```go
// Checker 新增：已下载的包和它在清单里的记录；没有时 ok 为 false
func (c *Checker) Package() (path string, f File, ok bool)

type InstallOptions struct {
	Checker *Checker
	Program string                     // 正在运行的 riftd；空表示这台不替换自己
	Busy    func() protocol.UpdateBusy
	Auto    func() bool
	Restart func()                     // 新程序就位后调用一次
	Every   time.Duration              // 看是否空闲的间隔，0 表示 1 分钟
}

var ErrNotReady = errors.New("还没有下载好的新版本")
var ErrNotHere = errors.New("这台设备随桌面端更新")

func NewInstaller(opt InstallOptions) *Installer
func (i *Installer) Run(ctx context.Context)
func (i *Installer) Status() protocol.UpdateStatus
func (i *Installer) Check(ctx context.Context, download bool) error
func (i *Installer) Install(ctx context.Context) error // 返回 nil 表示新程序已就位，随后会重启
```

`Status` 以 `Checker` 的状态为底：正在替换时是 `installing`；替换失败过是 `failed`；`Program` 不为空、更新方式为自动时，`ready` 改成 `waiting`。`Busy` 只在 `ready` 和 `waiting` 时带。

- [x] **步骤 1：写失败的测试。** 安装包用 shell 脚本代替，`version` 时打印指定版本；`Program` 是临时目录里的文件。按决策 0132，试运行的时限给 30 秒。

| 测试 | 断言 |
|---|---|
| `TestInstallReplacesTheProgram` | 内容换成新的，权限 0755，`Restart` 恰好一次，目录里没有临时文件 |
| `TestInstallKeepsTheOldProgram` | 新程序打印别的版本、退出码非 0、不能执行，各一次：旧程序一个字节不变，不重启，状态 `failed`，错误“新版本在这台设备上运行不了” |
| `TestInstallRefusesADamagedPackage` | 磁盘上的包被改过：不替换，包被删掉，错误是 `ErrInvalid`，再检查一次会重新下载 |
| `TestInstallSaysWhenItMayNotWrite` | 程序目录不可写：旧程序不变，错误“没能替换程序：没有写入权限”，不含路径 |
| `TestInstallThroughASymlink` | 链接仍是链接，目标文件换成新的 |
| `TestInstallNeedsAPackage` | 没下载好时返回 `ErrNotReady`；`Program` 为空时返回 `ErrNotHere` |
| `TestInstallOnce` | 并发调用两次只替换、重启一次 |
| `TestWaitsUntilIdle` | `UpdateBusy` 的八项各自不为 0 时都不替换，状态 `waiting` 且带 `busy`；归零后自动替换 |
| `TestManualWaitsForTheUser` | 自动关闭时空闲也不替换，状态 `ready`；`Install` 后替换 |
| `TestSwitchingToManualWhileWaiting` | 忙时等待中改成手动，再变空闲：不替换；改回自动后替换 |
| `TestDoesNotRetryAFailedInstallEveryMinute` | 失败后只试一次；`Check` 成功后可以再试 |

- [x] **步骤 2：** 运行 `go test ./internal/update/`，失败。
- [x] **步骤 3：实现**
  - 新程序先写到 `Program` 的真实路径（`filepath.EvalSymlinks`）所在目录，临时文件名以 `.riftd-update-` 开头；边复制边核对大小和 SHA-256，`Sync` 后试运行，再用 `os.Rename` 替换。
  - 试运行只给 `PATH` 和 `HOME`。
  - 开始前删掉同一目录里以前中断留下的 `.riftd-update-*`。
- [x] **步骤 4：** 加 `-race` 再跑，通过。分别临时去掉哈希核对和版本比较，确认对应用例失败，再改回来。
- [x] **步骤 5：提交** `feat(riftd): 核对并试运行新程序后替换自己`

---

### 任务 3：接口和重启

**文件：** 修改 `internal/api/update.go` 及测试、`internal/devices/devices.go`（`forwardable`）及测试、`cmd/riftd/main.go`、`test/integration/update_test.go`

**对外接口：**

- `api.Updates` 新增 `Install(ctx context.Context) error`。
- `POST /v1/update/install`：成功返回 202 和状态 `installing`；`ErrNotReady`、`ErrNotHere` 返回 409；其他失败返回 500 和状态里的那句原因。鉴权同另外两个更新接口。
- `up` 在需要换程序时返回 `errRestart`；`main` 收到后用 `syscall.Exec(程序路径, os.Args, os.Environ())` 启动新程序。`Exec` 失败就以非零退出，由服务管理器拉起。

`Exec` 必须在 `up` 的全部 `defer` 执行完之后：任务、终端、数据库都已正常关闭。重启前留 1 秒，让 202 送达。

- [x] **步骤 1：写失败的单测。** 三种返回码；被分享用户和代办请求 403 且没有触发安装；`forwardable` 只放行 `POST /v1/update/install`。
- [x] **步骤 2：写失败的集成测试。** 编译 0.1.4 和 0.1.5 两个真实 riftd，假发布源提供 0.1.5，服务文件只写不加载。
  - `TestRiftdUpdatesItselfWhenIdle`：先建一个项目并跑完一个任务 → `/v1/info` 变成 0.1.5，进程号不变，项目和任务还在。
  - `TestRiftdWaitsForItsTasks`：任务等审批时，状态 `waiting`、`busy.tasks` 为 1，版本不变；批准、跑完后更新。
  - `TestRiftdUpdatesOnRequest`：设为手动，空闲时仍是 0.1.4 且状态 `ready`；调用接口后变成 0.1.5。
  - `TestRiftdStaysWhenTheNewOneDoesNotRun`：发布源提供一个跑不起来的程序 → 仍是 0.1.4，状态 `failed`，任务照常能建。
  - 空闲检查的间隔用编译参数 `main.updateEvery` 缩短，只供测试；正式构建不设。
- [x] **步骤 3：** 运行这些测试，失败。
- [x] **步骤 4：实现**，再跑，通过。集成测试连跑 5 遍，确认不偶发失败。
- [x] **步骤 5：提交** `feat(riftd): 空闲时换上新版本并原地重启，也可以立即更新`

---

### 任务 4：共用文案和桌面端

**文件：** 新建 `shared/update.ts`、`desktop/src/UpdateBlock.tsx`、`desktop/src/update.test.tsx`；修改 `shared/routes.ts`、`shared/devices.ts`、`desktop/src/main.ts`、`preload.ts`、`rift.ts`、`web/webrift.ts`、`DeviceDetail.tsx`

**对外接口：**

```ts
export const autoUpdates = (s: DeviceSettings) => s.auto_update !== false;
export function updateText(version: string, u: UpdateStatus): string;
export function updateAction(u: UpdateStatus): 'check' | 'install' | 'retry' | null;
export function busyText(b: UpdateBusy): string; // "2 个任务正在运行，1 个终端开着"
```

| 状态 | `updateText` | 按钮 |
|---|---|---|
| `off` | `0.1.4` | 无 |
| `checking` | `0.1.4 · 正在检查` | 无 |
| `current` | `0.1.4 · 已是最新` | 检查更新 |
| `available` | `0.1.4 · 有新版本 0.1.5` | 检查更新 |
| `downloading` | `0.1.4 · 正在下载 0.1.5` | 无 |
| `waiting`，在忙 | `0.1.4 · 0.1.5 已准备好，等手上的事做完` | 立即更新 |
| `waiting`、`ready`，不忙 | `0.1.4 · 0.1.5 已准备好` | 立即更新 |
| `installing` | `0.1.4 · 正在更新到 0.1.5` | 无 |
| `failed` | `0.1.4 · 没能更新：<原因>` | 重试 |

- [x] **步骤 1：写失败的测试。** 上表每行一条；`busyText` 八项各一条和组合一条；随桌面端安装的显示“随桌面端更新”、没有更新方式；对方太旧（接口 404）时只显示版本号；忙时点“立即更新”先出现确认框，文字是“现在更新会中断正在进行的事”加 `busyText`，按钮“先不更新”“仍然更新”；网页版走同样的路由。
- [x] **步骤 2：** 运行 `npx vitest run src/update.test.tsx`，失败。
- [x] **步骤 3：实现。** 页面打开时每 3 秒读一次状态，离开就停。“更新方式”用现有的 `PickMenu`，保存走已有的 `saveSettings`。点“重试”等于重新检查。更新期间设备离线时，显示“正在更新”最多 2 分钟，之后按平常的离线显示。
- [x] **步骤 4：** 再跑，通过；在 `desktop/e2e/devices.spec.ts` 用 `fake-riftd` 加一条：显示“已准备好”、切换更新方式、忙时确认。
- [x] **步骤 5：提交** `feat(desktop): 设备页显示更新状态，可以选更新方式和立即更新`

---

### 任务 5：手机端

**文件：** 新建 `mobile/src/components/settings/update-group.tsx`；修改 `mobile/src/components/settings/device-settings.tsx`、`mobile/src/__tests__/devices.test.tsx`

**用到：** 任务 4 的 `shared/update.ts` 和 `routes`。

- [x] **步骤 1：写失败的测试。** 状态和按钮；选择更新方式后发出 `{"auto_update": false}`；忙时先确认；点更新后设备离线显示“正在更新”；对方太旧时只有版本号。
- [x] **步骤 2：** 运行 `npx jest src/__tests__/devices.test.tsx`，失败。
- [x] **步骤 3：实现**，放进现有的“后台服务”一组，用已有的 `Fact`、`Entry` 和 `Sheet`。再跑，通过。
- [ ] **步骤 4：** 在模拟器上看手机、折叠屏展开、平板三种宽度。（没看，等负责人真机验收时一起看）
- [x] **步骤 5：提交** `feat(mobile): 设备页显示更新状态，可以选更新方式和立即更新`

---

### 任务 6：文档和收尾

- [x] **步骤 1：** 更新 `docs/design/accounts-and-devices.md`“我的设备”（更新方式）和 `docs/design/testing.md` 发版清单（Linux 设备从上一版自动更新、手动更新各一次），决策 0172 写明第 2 步已实现。
- [x] **步骤 2：** 把新的“后台服务”一节更新到总览画板 `design-overview`，`check` 通过。
- [ ] **步骤 3：** 一次独立审查，修完再用 `make e2e-ci` 跑完整 CI。
- [ ] **步骤 4：** 推到 `dev` 前先问负责人，用 `make land` 推送并等 `dev` 的 CI。
- [ ] **步骤 5：** 写第 3 步（安卓）的实施计划。

真实的 systemd 和 launchd 环境，CI 验证不了；等第一个带自动更新的正式版发出后，用再下一个版本在真实设备上验收。
