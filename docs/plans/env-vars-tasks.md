# 环境变量 开发步骤

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 凭证单独保存，Agent 用 `rift-env 名字 -- 命令` 按需取值，值不进记忆、对话、日志和服务端。

**Architecture:** 服务端只存变量的名字、说明、设备和版本；值存在持有它的设备上，设备之间按本机记录的设备列表直接推送。`rift-env` 是 riftd 程序的另一个名字，凭任务令牌和批准记录向本机 riftd 取值，只交给子进程并给输出打码。

**Tech Stack:** Go 标准库、SQLite（rift-server）、React（桌面端）、Expo（手机端）。不新增依赖。

**Spec:** [env-vars.md](env-vars.md)。两份一起读；冲突时以方案为准，先改方案再改代码。

## Global Constraints

- 名字：`^[A-Za-z_][A-Za-z0-9_]*$`，最长 64；禁用（不分大小写）`PATH`、`HOME`、`SHELL`、`LD_*`、`DYLD_*`、`ANTHROPIC_*`、`CLAUDE_*`、`RIFT_*`。
- 值最长 32 KiB，不能含 NUL；说明最长 200 字，去掉控制字符。
- 少于 8 个字符的值或行不打码；打码文字是 `[变量名]`。
- `rift-env` 自身出错退出码 125；缺一个变量就都不给，命令不启动。
- 值不出现在服务端、SQLite、日志、错误信息、任务事件和任何管理接口的响应里。
- 任务环境里只放令牌文件路径 `RIFT_TASK_FILE`，不放令牌。
- `protocol.Version` 不变；`shared/types.ts` 和 `internal/protocol` 同步改。
- 界面文案用中文，用词“设备”，不说“节点”；不能写成“Agent 看不到凭证”。
- 每个提交前 `make check` 通过；e2e 只用 `make e2e-ci`。新测试都要亲眼看到失败过。
- 决策编号 0171（开工时再确认没被占用）。

## Review Focus

1. 写服务端时超时，但服务端其实已保存：重连后要认出是自己写的，值不能丢（任务 3，`TestLostAnswerKeepsTheNewValue`）。
2. 从别处粘贴的值末尾带换行：保存时去掉首尾空白行，否则凭证用不了；多行值中间的换行保留（任务 2，`TestValueTrimmed`）。
3. 子进程留下后台程序继续占着输出：主命令结束后 `rift-env` 最多再等 5 秒就退出，不能一直挂着（任务 6，`TestReturnsWhenGrandchildKeepsPipe`）。
4. 命令带引号、换行或 heredoc：识别变量不能崩，也不能把引号里的文字当成批准内容（任务 5，`TestEnvUse`）。
5. 任务开始后才添加变量，或任务恢复后再用：不用新开任务就能用（任务 7，`TestVariableAddedMidTask`）。

## 文件分工

| 文件 | 职责 |
|---|---|
| `internal/protocol/envvar.go` | 全部类型 |
| `internal/server/envvars.go` | 变量信息的存取和版本 |
| `internal/envvars/{name,store,service,sync}.go` | 名字规则；本机文件；增改删；推送、接收、对账 |
| `internal/api/envvars.go` | 本地、远程、任务三类接口 |
| `internal/policy/envuse.go` | 从命令里认出变量 |
| `internal/tasks/envvars.go` | 批准记录、取值、任务环境 |
| `internal/envrun/{run,mask}.go` | `rift-env`；打码 |
| `desktop/src/EnvVars.tsx`、`shared/envvars.ts` | 设置页；状态文案和纯逻辑 |

---

### Task 1: 协议类型和服务端存储

**Files:** Create `internal/protocol/envvar.go`、`internal/server/envvars.go`、`internal/server/envvars_test.go`；Modify `internal/server/server.go`（`migrations` 末尾追加）、`internal/server/http.go`、`internal/server/webapi.go`、`internal/serverclient/serverclient.go`、`shared/types.ts`

**Interfaces — Produces:**

```go
// EnvVarMeta 是服务端存的全部内容。Held：设备编号 → 它报告持有的版本。
type EnvVarMeta struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Note      string           `json:"note"`
	DeviceIDs []string         `json:"device_ids"`
	Revision  int64            `json:"revision"`
	WriteID   string           `json:"write_id"` // 每次写入随机生成，用来认出自己写的那次
	Held      map[string]int64 `json:"held,omitempty"`
	UpdatedAt string           `json:"updated_at,omitempty"`
}
type EnvVarsResponse struct { Vars []EnvVarMeta `json:"vars"` }
type EnvVarHeld struct { Held map[string]int64 `json:"held"` } // 变量编号 → 版本，整体替换本设备的报告
type EnvVarDevice struct {
	DeviceID string `json:"device_id"`
	KeyHash  string `json:"key_hash"` // token.KeyHash(设备公钥)
}
type EnvVarPush struct {
	ID, Name, Note, Value string
	Devices  []EnvVarDevice
	Revision int64
	WriteID  string
} // JSON 用 snake_case
type SaveEnvVarRequest struct {
	Name, Note, Value string // 修改时 Value 为空表示保留
	DeviceIDs []string
	Revision  int64
}
type EnvVarState string // "ready" | "waiting" | "removing"
type EnvVarDeviceState struct {
	DeviceID    string      `json:"device_id"`
	State       EnvVarState `json:"state"`
	NeedsUpdate bool        `json:"needs_update,omitempty"`
}
type EnvVarView struct {
	EnvVarMeta
	HasValue bool                `json:"has_value"`
	Devices  []EnvVarDeviceState `json:"devices"`
}
type EnvVarsView struct { Vars []EnvVarView; Synced bool; SelfDeviceID string }
// EnvVarRef 是给 Agent 和审批卡片看的。Devices 是有值的设备名。
type EnvVarRef struct {
	Name     string   `json:"name"`
	Note     string   `json:"note,omitempty"`
	HasValue bool     `json:"has_value"`
	Devices  []string `json:"devices,omitempty"`
}
type AgentEnvRequest struct { Names []string `json:"names"` }
type AgentEnvResponse struct { Values map[string]string `json:"values"` }
```

`Event` 加 `EnvVars []EnvVarRef `json:"env_vars,omitempty"``。

rift-server：`GET /v1/env-vars`；`PUT /v1/env-vars/{id}`（`Revision` 0 新建，否则必须等于当前版本，成功后加一）；`DELETE /v1/env-vars/{id}?revision=N`；`PUT /v1/env-vars-held`。客户端方法 `EnvVars`、`PutEnvVar`、`DeleteEnvVar`、`PutEnvVarHeld`，签名同 `Providers` 一组。

- [ ] **Step 1: 写失败的测试** `internal/server/envvars_test.go`：
  - `TestEnvVarLifecycle`：新建得版本 1；用旧版本修改得 409；删除后列表为空；**删除后可用同名新建**（新编号）。
  - `TestEnvVarNameTaken`：同账号重名（不分大小写）409，消息含已有设备名；别的账号同名成功。
  - `TestEnvVarRefusesValue`：请求体带 `"value":"x"` 得 400，数据库文件里搜不到 `x` 的标记串。
  - `TestEnvVarDevices`：设备列表为空、含手机、含别人的设备、已移除的新设备，均 400/404；已在列表里、后来被移除的设备保留时不报错。
  - `TestEnvVarHeld`：两台设备分别报告，`Held` 合并；移除设备后不再出现。
  - `TestWebCannotWriteEnvVars`：网页登录经 `/web/api/v1/account/server/env-vars` GET 成功，PUT、DELETE 得 403 或 404。
- [ ] **Step 2: 确认失败** `go test ./internal/server -run EnvVar -v`，预期编译失败。
- [ ] **Step 3: 实现**。迁移：

```sql
CREATE TABLE account_env_vars (user_id TEXT NOT NULL REFERENCES users(id), id TEXT NOT NULL, name TEXT NOT NULL COLLATE NOCASE,
  note TEXT NOT NULL, device_ids_json TEXT NOT NULL, revision INTEGER NOT NULL, write_id TEXT NOT NULL, updated_at TEXT NOT NULL,
  deleted_at INTEGER, PRIMARY KEY (user_id, id));
CREATE UNIQUE INDEX account_env_vars_name ON account_env_vars(user_id, name) WHERE deleted_at IS NULL;
CREATE TABLE account_env_var_devices (user_id TEXT NOT NULL REFERENCES users(id), var_id TEXT NOT NULL, device_id TEXT NOT NULL,
  revision INTEGER NOT NULL, PRIMARY KEY (user_id, var_id, device_id));
```

  写接口用 `readStrictJSON`。设备移除时不改列表、不升版本。
- [ ] **Step 4: 测试通过**，`shared/types.ts` 同步后 `make check`。
- [ ] **Step 5: 提交** `feat(server): 存环境变量的名字、说明、设备和版本，不存值`

### Task 2: 名字规则和本机存储

**Files:** Create `internal/envvars/{name,store}.go` 及测试

**Interfaces — Produces:**

```go
func CheckName(name string) error  // 返回中文用户提示
func CleanValue(v string) (string, error)
func CleanNote(n string) string
type Record struct {
	ID, Name, Note, Value string
	Devices  []protocol.EnvVarDevice
	Revision int64
	WriteID  string
	Leaving  bool    // 本机已取消勾选，等另一台确认收到后删除
	Prev     *Record // 正在写服务端的那次修改之前的内容；nil 表示已确认
}
type Store struct{ … }
func NewStore(path string) *Store
func (s *Store) All() (map[string]Record, error)
func (s *Store) Put(r Record) error
func (s *Store) Delete(id string) error
func (s *Store) Clear() error
```

- [ ] **Step 1: 写失败的测试**：`TestCheckName`（表驱动：合法 `ACME_APP_KEY`、`_x`；非法 `1A`、`A-B`、65 位、空；禁用清单每条一个，含小写 `path`）；`TestValueTrimmed`（`"k\n"`→`"k"`，`"-----A\nB\n"` 中间换行保留，NUL 和 32 KiB+1 报错，全空白报错）；`TestStoreFile`（写后权限 0600；0644 拒绝读取；损坏时报错且文件不被覆盖；`Prev` 能存取）。
- [ ] **Step 2: 确认失败** `go test ./internal/envvars -v`
- [ ] **Step 3: 实现**，文件写法照 `internal/providers/secrets.go`（临时文件、0600、改名）。
- [ ] **Step 4: 通过** · **Step 5: 提交** `feat(riftd): 环境变量的名字规则和本机存储`

### Task 3: 增改删、推送、接收、对账

**Files:** Create `internal/envvars/{service,sync}.go`、`service_test.go`、`sync_test.go`

**Interfaces — Consumes:** Task 1 客户端方法，Task 2 `Store`。**Produces:**

```go
type Backend interface { EnvVars(ctx) (protocol.EnvVarsResponse, error); PutEnvVar(ctx, protocol.EnvVarMeta) (protocol.EnvVarMeta, error); DeleteEnvVar(ctx, id string, revision int64) error; PutEnvVarHeld(ctx, protocol.EnvVarHeld) error }
type Service struct {
	Store   *Store
	Account func() (b Backend, selfDeviceID string, ok bool)
	Devices func() []protocol.Device
	// DeviceKey 是本机固定下来的那台设备的公钥指纹（peers.json）；SelfKey 是自己的。
	DeviceKey func(deviceID string) (string, error)
	SelfKey   func() string
	Dial      func() http.RoundTripper
	RetryEvery time.Duration // 0 为 1 分钟
}
func (s *Service) List(ctx context.Context) (protocol.EnvVarsView, error)
func (s *Service) Create(ctx context.Context, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error)
func (s *Service) Update(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error)
func (s *Service) Delete(ctx context.Context, id string, revision int64) error
func (s *Service) Replace(ctx context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) // 重新填写
func (s *Service) Receive(ctx context.Context, fromDevice, fromKeyHash string, p protocol.EnvVarPush) error
func (s *Service) Sync(ctx context.Context)   // 对账、报告持有版本、推送
func (s *Service) Values(names []string) (values map[string]string, missing []string, err error)
func (s *Service) Refs(ctx context.Context) ([]protocol.EnvVarRef, error)
func (s *Service) SoleValues(ctx context.Context) (int, error) // 只有本机有值的变量数
func (s *Service) Forget() error
type Error struct { Status int; Msg string }
```

对账规则（本机记录 L，服务端记录 S，`self` 为本机）：

| 情况 | 处理 |
|---|---|
| `L.Prev != nil` 且 `S.WriteID == L.WriteID` | 写入已生效，清掉 `Prev` |
| `L.Prev != nil` 且不等 | 恢复成 `L.Prev`；没有可恢复的（新建）则删除 L |
| S 不存在（已删除） | 删除 L |
| `S.Revision > L.Revision` 且 self 不在 `S.DeviceIDs` | 删除 L |
| `S.Revision > L.Revision` 且 self 在列表 | 保留旧值，等推送；期间照常可用 |
| `L.Leaving` 且已有一台确认收到 | 删除 L |
| 服务端读不到 | 什么都不改 |

- [ ] **Step 1: 写失败的测试**（内存假 `Backend`，假 `RoundTripper` 记录推送）：
  - `TestCreateDefaultsToSelf`：`DeviceIDs` 为空时只有本机。
  - `TestPushGoesByLocalList`：服务端列表多出一台 `evil`，不推送给它。
  - `TestPushChecksKey`：`DeviceKey` 返回的指纹和记录不同，不推送。
  - `TestReceive` 表驱动：自己不在列表 403；指纹不是自己的 403；已有变量但来源不在本机列表 403；来源编号对、指纹错 403；版本不高于本机时返回 nil 且不变；正常则保存。
  - `TestConflictRestores`：服务端 409，本机值和设备列表恢复原样，错误消息“刚在另一台设备上改过，收到最新内容后请重试”。
  - `TestLostAnswerKeepsTheNewValue`：`PutEnvVar` 已生效但返回网络错误；下次 `Sync` 后值是新的、`Prev` 为空。反例：没生效则恢复旧值。
  - `TestUpdateNeedsCurrentRevision`：本机版本较旧时 409；没有值的设备 `Update` 409，`Delete` 和 `Replace` 成功。
  - `TestRemoveSelf`：没有其他勾选的设备在线 409；有则对方确认后本机才删除；中途推送失败值仍在。
  - `TestReconcile`：上表逐行。
  - `TestStates`：`ready`、`waiting`、`removing`（不在列表但 `Held>0`），已不在账号里的设备不出现；推送得到 404 时 `NeedsUpdate`。
  - `TestSyncKeepsValuesOutOfLogs`：所有失败路径下 `log` 输出里没有值。
- [ ] **Step 2: 确认失败** · **Step 3: 实现**，推送、重试和确认记录照 `internal/providers/keysync.go`，记录文件 `env-vars-sync.json`；推送地址 `PUT /v1/env-var/{id}`。
- [ ] **Step 4: 通过**，加 `-race` 再跑一遍 · **Step 5: 提交** `feat(riftd): 环境变量按本机记录的设备列表在设备之间送达`

### Task 4: 接口和 riftd 接入

**Files:** Create `internal/api/envvars.go`、`envvars_test.go`、`test/integration/envvars_test.go`；Modify `internal/api/api.go`、`internal/auth/auth.go`（`Principal` 加 `KeyHash string`，`check` 里填 `claims.Key`）、`internal/devices/devices.go`（`forwardable` 只加 `GET /v1/env-vars`）、`cmd/riftd/main.go`

**Interfaces — Produces:** 本地 `GET/POST /v1/env-vars`、`PUT/DELETE /v1/env-vars/{id}`、`POST /v1/env-vars/{id}/replace`、`GET /v1/env-vars-sole` → `{"count":N}`；远程 `GET /v1/env-vars`、`PUT /v1/env-var/{id}`（`ownComputer` 守卫，`decodeStrict`，把 `Principal.Device`、`KeyHash` 传给 `Receive`）。

- [ ] **Step 1: 写失败的测试**
  - 单测：远程监听上 POST、PUT、DELETE `/v1/env-vars` 都是 404；手机、网页网关、被分享用户、代办请求推送 403；响应里搜不到值。
  - 集成 `TestEnvVarsFollowTheirDevices`（仿 `keysync_test.go`，desk、box、rack 三台）：只勾 desk 时 box、rack 的 `env-vars.json` 里没有值；勾上 box 后送达；rack 关机时勾上再取消，开机后没有值；desk 取消自己后 box 仍有值。最后用 `holdsAny` 检查服务端数据目录、日志和三台 riftd 日志里没有值。
  - 集成 `TestServerCannotSendAValueElsewhere`：直接改服务端数据库，把 rack 塞进 `device_ids_json` 并升版本，等几次刷新，rack 始终没有值。
- [ ] **Step 2: 确认失败** · **Step 3: 实现**。`main.go`：`DeviceKey` 用 `Dialer.CheckPin` 核对目录里的公钥后取 `token.KeyHash`；`Refreshed` 里同时调用 `Sync`；`Switch` 和 `Stopped` 里调用 `Forget`；存储文件读不出来时打一行日志并让接口返回原因，riftd 照常启动。
- [ ] **Step 4: 通过** `go test ./internal/api ./test/integration -run 'EnvVar|ServerCannotSend' -v`
- [ ] **Step 5: 提交** `feat(riftd): 环境变量的管理接口和设备间推送`

### Task 5: 认出变量、审批、按任务取值

**Files:** Create `internal/policy/envuse.go`、`internal/tasks/envvars.go` 及测试；Modify `internal/tasks/tasks.go`（`decide`、`permissionRequest`、`Respond`）、`internal/api/envvars.go`

**Interfaces — Produces:**

```go
// EnvUse 找出 cmd 里所有 `rift-env 名字… --`。inner 是去掉这些前缀后的命令；ok 为 false 表示有认不出的写法。
func EnvUse(cmd string) (names []string, inner string, ok bool)
// tasks.Options 新增
EnvVars interface { Values([]string) (map[string]string, []string, error); Refs(context.Context) ([]protocol.EnvVarRef, error) }
func (m *Manager) EnvValues(ctx context.Context, token string, names []string) (map[string]string, error)
func (m *Manager) EnvRefs(ctx context.Context, token string) ([]protocol.EnvVarRef, error)
```

本地接口 `POST /v1/agent/env`、`GET /v1/agent/env`，令牌放 `Authorization`，同 `publishImage`。

- [ ] **Step 1: 写失败的测试**
  - `TestEnvUse` 表驱动：

    | 命令 | names | inner | ok |
    |---|---|---|---|
    | `rift-env A -- python q.py` | A | `python q.py` | true |
    | `rift-env A B -- x && rift-env C -- y` | A,B,C | `x && y` | true |
    | `/p/bin/rift-env A -- x` | A | `x` | true |
    | `rift-env $N -- x`、`rift-env "$N" -- x`、`rift-env A x` | 空 | 原样 | false |
    | `echo 'rift-env A -- x'`、`sh -c 'rift-env A -- x'` | 空 | 原样 | true |
    | 未闭合引号、含 heredoc、空串 | 空 | 原样 | 不崩溃 |
    | `rift-env --list` | 空 | 原样 | true |
    | `python q.py` | 空 | 原样 | true |
  - 任务测试：`TestEnvAskedOncePerTask`（首次询问并带 `env_vars`；批准后同变量按里面的命令走现有规则；另一个变量再次询问；另一个任务重新询问）；`TestAlwaysPrefixSkipsRiftEnv`（建议前缀是 `python`；没批准的变量即使前缀匹配也询问）；`TestEnvDenied`（拒绝后取值 403）；`TestEnvFullAccess`（不询问，直接取值成功，识别不出的写法也成功）；`TestEnvPlanMode`（完全放行 + 计划模式仍询问，取值需批准）；`TestEnvSharedUser`（`EnvValues`、`EnvRefs` 都拒绝）；`TestEnvValueErrors`（令牌错、任务没有运行中的会话 404；缺一个变量时 404 且响应里没有其他值）；`rift-env --list` 自动放行。
- [ ] **Step 2: 确认失败** · **Step 3: 实现**。批准记录 `t.envOK map[string]bool` 只在内存；`SuggestedPrefix` 由 `permissionRequest` 按 `inner` 重算；`Respond` 校验 `AlwaysPrefix` 时也用 `inner`。
- [ ] **Step 4: 通过** `go test ./internal/policy ./internal/tasks ./internal/api -race`
- [ ] **Step 5: 提交** `feat(riftd): 任务第一次用某个环境变量时询问，批准后才能取值`

### Task 6: `rift-env` 和打码

**Files:** Create `internal/envrun/{run,mask}.go` 及测试；Modify `cmd/riftd/main.go`、`internal/tasks/tasks.go`（`spec`）、`internal/tasks/envvars.go`、`internal/agent/agent.go`、`internal/agent/claude/claude.go`、`test/integration/envvars_test.go`

**Interfaces — Consumes:** `POST/GET /v1/agent/env`。**Produces:**

```go
type Options struct { TaskFile string; Environ []string; Stdin io.Reader; Stdout, Stderr io.Writer }
func Run(ctx context.Context, args []string, o Options) int
type Masker struct{ … } // 并发安全
func NewMasker(w io.Writer, values map[string]string) *Masker
func (m *Masker) Write(p []byte) (int, error)
func (m *Masker) Flush() error
// agent.SessionSpec 新增：这些命令即使用户设置里放行也必须询问
AskCommands []string
```

- [ ] **Step 1: 写失败的测试**
  - `TestMask`：值按每个可能的位置切成两次写入都能打码；多行值整段和单行；7 个字符不打码、8 个打码；一个值是另一个的前缀时先换长的；二进制内容原样通过；没有疑似前缀时 `Write` 返回前已全部写出。
  - `TestRun`（用测试程序自身当子进程）：退出码 0、7 原样返回；被信号终止返回 128+n；标准输入传到；`SIGTERM` 转给子进程；命令不存在 127；参数写错、没有 `RIFT_TASK_FILE`、连不上、403、404 均 125 且子进程没启动；错误信息不含值；子进程环境里没有 `RIFT_TASK_FILE` 以外新增的 Rift 内容。
  - `TestReturnsWhenGrandchildKeepsPipe`：子进程留下占着输出的 `sleep 60`，`Run` 在 10 秒内返回。
  - `TestAskCommands`（claude）：`settingsJSON` 含 `"permissions":{"ask":["Bash(rift-env:*)"]}`；为空时没有 `permissions`。
  - 集成 `TestRiftEnvEndToEnd`：给 `fakeclaude` 加 `[[run 命令]]`，先发审批，批准后**真的执行**并把输出作为工具结果。运行 `rift-env ACME_APP_KEY -- sh -c 'echo $ACME_APP_KEY'`，事件里是 `[ACME_APP_KEY]`，`riftd.db` 和日志里没有值；`env` 的输出里没有任务令牌。
- [ ] **Step 2: 确认失败** · **Step 3: 实现**
  - `main` 最开头：`filepath.Base(os.Args[0]) == "rift-env"` 时走 `envrun.Run`。
  - riftd 启动时建 `<数据目录>/bin`（0700）和链接，目标不对就重建；建不成只打日志。
  - `spec`：设备主人、本机 Agent 的任务才设 `BaseEnv`（为 nil 时取 `os.Environ()`），`PATH` 最前加 `bin`，加 `RIFT_TASK_FILE`，并设 `AskCommands`；要在供应商读取 `spec.BaseEnv` 之前做。
  - 子进程 `cmd.WaitDelay = 5 * time.Second`。
- [ ] **Step 4: 通过** · **Step 5: 提交** `feat(riftd): rift-env 按需把环境变量交给一条命令，输出打码`

### Task 7: 让两个 Agent 知道变量

**Files:** Modify `internal/agenttools/agenttools.go` 及测试、`internal/policy/{answers,policy}.go`、`internal/agent/agy/agy.go` 及测试、`cmd/riftd/main.go`（`mcp` 加 `--only`）、`test/fake-agents/fakeagy/main.go`、`test/integration/envvars_test.go`

**Interfaces — Produces:**

```go
type Tools struct { Publish Publisher; EnvRefs func(context.Context) ([]protocol.EnvVarRef, error); Only string }
func Serve(ctx context.Context, r io.Reader, w io.Writer, t Tools) error
const ListEnv = "mcp__rift__list_env" // internal/policy，自动放行
```

- [ ] **Step 1: 先查 agy**：在能登录 agy 的设备上确认三件事并写进 `docs/research/agent-integration.md`：命令行工具能否找到 `rift-env`；用户 `settings.json` 能否让命令不经审批就运行；是否使用 MCP 的 `instructions`。没有可用设备时写明“未验证”，不猜；这时行为是取值被拒绝，不会泄露。能跳过审批时，在 `prepareHome` 复制 `settings.json` 时去掉对应的放行项。
- [ ] **Step 2: 写失败的测试**
  - `instructions`：没有变量时没有这个字段；有变量时含名字、说明、“这台设备没有这个值，Work 上有”、`rift-env 名字 -- 命令`、单引号写法、“不要把凭证的值写进记忆、文件或回复，写变量名”；变量很多时总长不超过 3500 字、用法完整保留、写明还有几个并提示 `list_env`；取列表失败时照常初始化。
  - `tools/list`：默认两个工具；`--only list_env` 时只有一个，调用 `send_image` 报未知工具。
  - agy：`ToolsConfig` 里的服务带 `--only list_env` 传给 `session/new` 和 `session/load`；`call_mcp_tool`（`ServerName: rift`、`ToolName: list_env`）归一成 `mcp__rift__list_env` 并自动放行；其他服务的同名工具照常询问。
  - 集成 `TestVariableAddedMidTask`：任务运行后再加变量，`list_env` 能看到，`rift-env` 经批准能用；riftd 重启、任务恢复后也能用，但要重新批准。
- [ ] **Step 3: 确认失败** · **Step 4: 实现** · **Step 5: 通过，提交** `feat(riftd): 告诉 Claude Code 和 agy 有哪些环境变量、怎么用`

### Task 7b: Agent 申请变量、保存系统里已有的凭证（2026-12-24 追加）

- [x] `request_env` 工具、`rift-env --set`、`PUT /v1/agent/env`、事件字段 `env_saves`，测试 `TestAgentAsksForAVariable`、`TestAgentSavesAVariable`、`TestEnvSets`、`TestSet`、`TestSaveFromAnAgent` 和 `TestRiftEnvEndToEnd`。
- [x] 提交 `feat(riftd): Agent 可以申请环境变量，也可以把已有的凭证直接存进来`

### Task 8: 界面画板（负责人确认后才能做 Task 9、10）

- [ ] **Step 1:** 用 Open Artifacts 建 `design/artboard/env-vars/`，画：设置里的列表（已就绪、等待送达、上线后删除、没有设备保存着值、需要更新 Rift、空状态）；添加和修改表单（设备勾选、短值提示、不要把凭证写进说明）；没有值的设备上的只读状态和“重新填写”；桌面端和手机端审批卡片（一个变量、三个变量、这台没有值）；退出登录提示。
- [ ] **Step 2:** `check` 通过，把链接发给负责人，**等确认**。按意见改完再继续。
- [ ] **Step 3: 提交** `docs(docs): 环境变量的界面设计`

### Task 9: 桌面端和网页版

**Files:** Create `desktop/src/EnvVars.tsx`、`shared/envvars.ts`、`desktop/src/envvars.test.ts`、`desktop/e2e/env-vars.spec.ts`；Modify `shared/{types,routes,settingsnav}.ts`、`desktop/src/{SettingsView,TaskView,AccountViews}.tsx`、`desktop/src/{preload,main}.ts`、`desktop/src/web/webrift.ts`、`desktop/e2e/fake-riftd.ts`

**Interfaces — Produces:** `shared/envvars.ts`：`envVarStateText(v: EnvVarView, d: EnvVarDeviceState, name: (id: string) => string): string`、`checkEnvName(name: string): string`（和 Go 的规则、提示一致）、`isShortValue(value: string): boolean`；设置分类 `{ cat: 'envvars' }`，名称“环境变量”。

- [ ] **Step 1: 写失败的测试**：vitest 覆盖上面三个函数（名字用例和 `TestCheckName` 相同）；e2e 覆盖添加、修改说明时不用重填值、改设备、删除确认、409 提示、保存后页面里搜不到值、审批卡片显示变量、退出登录提示数量、网页版只读。
还要覆盖：Agent 申请时先保存再批准，保存失败不批准；任务在另一台设备上时等它就绪；保存类命令的卡片。
- [ ] **Step 2: 确认单测失败** · **Step 3: 按确认的画板实现**。值输入框用密码框，保存或离开后清空，不写进 `localStorage`。
- [ ] **Step 4:** `make check`，再 `make e2e-ci`；启动应用看过主要状态。**不能直接运行打包出来的 Rift**，会重启正在用的后台服务；用 `RIFT_APP_VARIANT=test`。
- [ ] **Step 5: 提交** `feat(desktop): 设置里管理环境变量，审批卡片显示会用到的变量`

### Task 10: 手机端审批卡片

**Files:** Modify `mobile/src/components/approval-card.tsx`、`mobile/src/__tests__/task-detail.test.tsx`

- [ ] **Step 1: 写失败的测试**：带 `env_vars` 时显示名字和说明；`has_value: false` 显示“这台设备没有这个值”；没有 `env_vars` 时和现在一样；`env_saves` 显示会保存或替换；`request_env` 只能拒绝，并提示到电脑上填写。
- [ ] **Step 2: 确认失败** · **Step 3: 按画板实现**，看过手机、折叠屏展开、平板三种宽度 · **Step 4:** `make mobile-check` · **Step 5: 提交** `feat(mobile): 审批卡片显示会用到的环境变量`

### Task 11: 文档、真实验证、合入

- [ ] **Step 1:** 写 `docs/decisions/0171-env-vars.md`（重要，负责人 2026-12-24 确认）并登记；更新方案第 7 节列出的文档和 `AGENTS.md` 目录表；画板并入 `design-overview`，`check` 通过。
- [ ] **Step 2:** 真实 Claude Code 跑一次方案第 1 节的演示，用假凭证；能用 agy 时也跑一次。结果写进回复，没跑的明说。
- [ ] **Step 3:** 变基到最新 `origin/dev`，`make check`、`make e2e-ci`，贴结果。
- [ ] **Step 4:** 推送 `dev` 和之后进 `main` 按 `AGENTS.md`“分支与集成”，进 `main` 前要负责人确认。rift-server 要先于各设备更新，升级和重启由负责人执行，我准备命令。
- [ ] **Step 5:** 负责人在界面里填好 ACME 凭证后，把那条记忆改成只写变量名，并建议更换一次凭证，因为旧值曾以明文存在记忆里。
