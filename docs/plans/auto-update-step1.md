# 自动更新第 1 步：发布流程、检查和下载 实施计划

> 更新：2026-12-24
> 状态：已完成，已合入 dev
>
> **执行者：** 用 superpowers:subagent-driven-development 或 superpowers:executing-plans 按任务逐个做，做完勾选。

**目标：** 正式 Release 带签名清单、传齐才公开；riftd 能发现新版、验签并下载好，经接口报告状态。这一步不安装任何东西。

**结构：** 新包 `internal/update` 负责清单、验签和下载，riftd 现在用，手机节点第 3 步用。新命令 `cmd/rift-release` 给发布流水线生成密钥和签名清单，和客户端共用同一套校验。

**技术：** Go 标准库、GitHub Actions、`gh`。

**方案：** [auto-update.md](auto-update.md)（功能点 AU-1、AU-2，3.2、3.3、3.8、3.11、3.12 节）

后续三步（riftd 安装和更新方式、安卓、Mac）等前一步做完再各写一份，接口以届时的代码为准。

## 全局约束

- 只用 Go 标准库，不加依赖。`context.Context` 作第一个参数，错误用 `%w` 包装，不用可变的包级变量。
- 清单文件名 `update.json`，签名 `update.json.sig`；签名是 Ed25519，对文件原始字节签，存成标准 base64。
- 只接受比自己新的 `x.y.z`。更新地址和公钥只在编译时写入，运行时没有任何办法改。
- 没有写入地址的程序（测试版、本地编译）状态是 `off`，不发任何请求。
- 每 6 小时检查一次；安装包放 `<数据目录>/update/`（0700），只留最新一个。
- 界面文案用中文；日志、错误、清单里不出现私钥。
- `protocol.Version` 不变；`shared/types.ts` 同步。
- 提交前跑 `make fmt` 和相关测试，完整检查用 `make e2e-ci`（决策 0166）。提交格式 `<类型>(<范围>): <说明>`。

## 重点检查

方案没有明说、但用户最可能碰到的五种情况，测试写在对应任务里：

1. 公共 Wi-Fi 的登录页用 200 返回一段 HTML：当作校验不过，不崩溃，不写文件（任务 1、3）。
2. 重启 riftd 时包已经下好：核对后直接是 `ready`，不重新下载（任务 3）。
3. 已经 `ready`，之后断网：保持 `ready`，不变成失败（任务 3）。
4. 包下好后又发了新版：换成新的，旧包删掉（任务 3）。
5. 连点两次“检查更新”，或下载时退出 riftd：只下载一次；没下完的文件不会被当成好的（任务 3）。

## 文件

| 文件 | 职责 |
|---|---|
| `internal/update/manifest.go` | 清单结构、签名、验签、版本比较 |
| `internal/update/asset.go` | 这台设备该下哪个文件 |
| `internal/update/release.pub`、`key.go` | 正式公钥 |
| `internal/update/checker.go` | 检查、下载、状态、定时 |
| `cmd/rift-release/main.go` | `keygen`、`manifest` 两个子命令 |
| `internal/protocol/update.go`、`shared/types.ts` | `UpdateStatus` |
| `internal/api/update.go` | 两个接口 |
| `.github/workflows/release.yml`、`Makefile` | 草稿发布、写入更新地址 |

---

### 任务 1：签名清单

**文件：** 新建 `internal/update/manifest.go`、`internal/update/asset.go`、`internal/update/key.go`、`internal/update/release.pub`（先是空文件）；测试 `manifest_test.go`、`asset_test.go`

**对外接口：**

```go
const ManifestName, SignatureName = "update.json", "update.json.sig"

type File struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"` // 小写十六进制
}
type Manifest struct {
	Version string          `json:"version"`
	Files   map[string]File `json:"files"`
}

var ErrInvalid = errors.New("更新包校验没通过")

func Sign(raw []byte, key ed25519.PrivateKey) []byte
func Parse(raw, sig []byte, key ed25519.PublicKey) (Manifest, error)
func Newer(candidate, current string) bool

// key 为空时用内置的 release.pub
func PublicKey(key string) (ed25519.PublicKey, error)

// 没有适合的包时返回 ""
func Asset(managedBy, goos, goarch, version string) string
```

- [x] **步骤 1：写失败的测试**

`TestParse` 表驱动，每个失败用例都断言 `errors.Is(err, ErrInvalid)`：

| 用例 | 结果 |
|---|---|
| `Sign` 过的清单 | 版本和文件原样读出 |
| 清单改了一个字节 | 失败 |
| 别的密钥签的 | 失败 |
| 签名为空、不是 base64、长度不对 | 失败，不 panic |
| 清单和签名都是 `<html>…` | 失败 |
| 签名正确，但版本是 `v0.1.5`、`0.1`、`0.1.5-rc1`、`01.1.5` | 失败 |
| 签名正确，但 `size` ≤ 0，或 `sha256` 不是 64 位小写十六进制 | 失败 |
| 签名正确，但文件名含 `/`、`\` 或为 `..` | 失败 |

```go
func TestNewer(t *testing.T) {
	for _, c := range []struct {
		candidate, current string
		want               bool
	}{
		{"0.1.5", "0.1.4", true}, {"0.1.10", "0.1.9", true}, {"1.0.0", "0.99.99", true},
		{"0.1.4", "0.1.4", false}, {"0.1.3", "0.1.4", false}, {"0.1.5", "dev", false}, {"x", "0.1.4", false},
	} {
		if got := Newer(c.candidate, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.candidate, c.current, got)
		}
	}
}
```

`TestAsset`：

| managedBy | 系统 | 版本 0.1.5 的结果 |
|---|---|---|
| `desktop` | darwin/arm64 | `rift-0.1.5-macos-arm64.zip` |
| `script` | linux/amd64、linux/arm64、darwin/arm64 | `riftd-<系统>-<架构>` |
| `script` | darwin/amd64 | `""` |
| `desktop` | linux/amd64 | `""` |
| `manual` | 任意 | `""` |

`TestPublicKey`：传入的 base64 公钥能用；长度不对报错；空字符串且 `release.pub` 为空时报错。

- [x] **步骤 2：** 运行 `go test ./internal/update/`，因函数不存在而失败。
- [x] **步骤 3：实现。** `Parse` 先验签、后解析 JSON。`release.pub` 用 `go:embed`，内容是一行 base64 公钥。
- [x] **步骤 4：** 再跑，通过。把 `Parse` 里的验签临时去掉，确认篡改用例失败，再改回来。
- [x] **步骤 5：提交** `feat(riftd): 更新清单的签名和校验`

---

### 任务 2：发布工具和流水线

**文件：** 新建 `cmd/rift-release/main.go`、`cmd/rift-release/main_test.go`；修改 `.github/workflows/release.yml`、`Makefile:8`

**用到：** 任务 1 的 `Sign`、`Parse`、`PublicKey`、`Manifest`。

**对外接口：**

```text
rift-release keygen <私钥文件>
    私钥（base64 的 32 字节种子）写入新文件，权限 0600；文件已存在就报错；公钥打印到标准输出
rift-release manifest --version 0.1.5 --dir <附件目录>
    从环境变量 UPDATE_SIGNING_KEY 读私钥，在该目录写 update.json 和 update.json.sig
```

`cmd/` 放得下这个命令：它要用 `internal/update`，写成 shell 会让签名和验签各有一份实现。它不进 `make dist`，不随 Release 发布。

- [x] **步骤 1：写失败的测试**
  - `TestKeygenThenManifest`：生成密钥 → 在临时目录放好五个包 → 生成清单 → 用打印的公钥 `Parse` 成功，大小和哈希与文件一致。
  - `TestManifestNeedsEveryPackage`：五个包各缺一次、各为空文件一次，都报错且错误里有文件名，不留下 `update.json`。五个包是 `riftd-linux-amd64`、`riftd-linux-arm64`、`riftd-darwin-arm64`、`rift-<版本>-macos-arm64.zip`、`rift-<版本>-android-arm64.apk`。
  - `TestManifestRefusesAKeyTheAppsDoNotTrust`：私钥与内置公钥不配对时报错。为了能测，把主体写成 `writeManifest(dir, version, seed string, trusted ed25519.PublicKey) error`，`main` 传 `PublicKey("")` 的结果。
  - `TestKeygenKeepsAnExistingKey`：目标文件已存在时报错，内容不变，且权限是 0600。
  - 任何错误文本里都不含私钥内容。
- [x] **步骤 2：** 运行 `go test ./cmd/rift-release/`，失败。
- [x] **步骤 3：实现**，再跑，通过。
- [x] **步骤 4：改 `Makefile`**，让 riftd 带上更新地址：

```make
# Where installed apps look for new releases; only the release workflow sets it, so no other build updates itself.
UPDATE_URL ?=
LDFLAGS := -X main.version=$(VERSION) -X main.releaseTag=$(RELEASE_TAG) -X main.variantName=$(RIFT_APP_VARIANT) -X main.updateURL=$(UPDATE_URL)
```

- [x] **步骤 5：改 `release.yml`**
  - 工作流顶层加 `env: UPDATE_URL: https://github.com/jinglu99/rift/releases`，`release` 和 `desktop-mac` 两个任务都会编译 riftd。
  - `gh release create` 加 `--draft`。
  - `release` 任务在打包前检查 `UPDATE_SIGNING_KEY` 不为空，缺了立即失败。
  - 新增任务：

```yaml
  # Nothing is public until every package is there and the manifest that lists them is signed.
  publish:
    needs: [release, desktop-mac, android]
    runs-on: ubuntu-latest
    timeout-minutes: 10
    env:
      GH_TOKEN: ${{ github.token }}
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - run: gh release download "$GITHUB_REF_NAME" --dir release
      - run: go run ./cmd/rift-release manifest --version "$(cat VERSION)" --dir release
        env:
          UPDATE_SIGNING_KEY: ${{ secrets.UPDATE_SIGNING_KEY }}
      - run: gh release upload "$GITHUB_REF_NAME" release/update.json release/update.json.sig --clobber
      - run: gh release edit "$GITHUB_REF_NAME" --draft=false --latest
```

- [x] **步骤 6：核对流水线。** 在 `cmd/rift-release/main_test.go` 加 `TestReleaseStaysADraftUntilSigned`：读 `release.yml`，断言创建时带 `--draft`，`publish` 依赖三个任务，`--draft=false` 只出现一次且在 `rift-release manifest` 之后。草稿的上传和下载只能等第一次正式发版验证。
- [x] **步骤 7：提交** `feat(riftd): 正式 Release 传齐并签名后才公开`

**需要负责人做一次（不阻塞任务 3、4，发版前必须完成）：** 在自己电脑上运行，私钥不发到对话里：

```bash
go run ./cmd/rift-release keygen ~/rift-update.key
gh secret set UPDATE_SIGNING_KEY --repo jinglu99/rift < ~/rift-update.key
```

把 `~/rift-update.key` 离线另存一份，再把打印出来的公钥发给我，我写进 `release.pub` 并提交。公钥可以公开。

---

### 任务 3：检查和下载

**文件：** 新建 `internal/update/checker.go`、`checker_test.go`、`internal/protocol/update.go`；修改 `internal/protocol/sync_test.go`、`shared/types.ts`

**用到：** 任务 1 的全部接口。

**对外接口：**

```go
// internal/protocol/update.go
type UpdateState string

const (
	UpdateOff         UpdateState = "off"
	UpdateChecking    UpdateState = "checking"
	UpdateCurrent     UpdateState = "current"
	UpdateAvailable   UpdateState = "available"
	UpdateDownloading UpdateState = "downloading"
	UpdateReady       UpdateState = "ready"
	UpdateFailed      UpdateState = "failed"
)

type UpdateStatus struct {
	State  UpdateState `json:"state"`
	Latest string      `json:"latest,omitempty"`
	Size   int64       `json:"size,omitempty"`
	Error  string      `json:"error,omitempty"`
	File   string      `json:"file,omitempty"` // 只在本机接口返回
}

// internal/update/checker.go
type Options struct {
	URL     string                      // 如 https://github.com/jinglu99/rift/releases；空表示关闭
	Key     ed25519.PublicKey
	Version string                      // 正在运行的版本
	Asset   func(version string) string // 返回 "" 表示没有适合的包
	Dir     string
	Client  *http.Client
	Every   time.Duration               // 0 表示 6 小时
	// AutoDownload 为 false 时，定时检查只报告 available；nil 表示总是下载。
	AutoDownload func() bool
}

func New(opt Options) *Checker
func (c *Checker) Run(ctx context.Context)                       // 先查一次，之后按 Every；URL 为空立即返回
func (c *Checker) Check(ctx context.Context, download bool) error
func (c *Checker) Status() protocol.UpdateStatus
```

`waiting`、`installing` 和 `busy` 等第 2 步有了安装再加。

- [x] **步骤 1：写失败的测试。** `httptest` 假发布源提供 `/latest/download/update.json`、`.sig` 和 `/download/v<版本>/<文件>`，记录每个路径被请求的次数。

| 测试 | 断言 |
|---|---|
| `TestDownloadsANewerRelease` | 状态 `ready`，`File` 的内容正确，目录 0700、文件 0600 |
| `TestStaysOnTheSameOrOlderVersion` | `current`，没有请求安装包，之前留下的包被删掉 |
| `TestOffWithoutAnAddress` | `off`，零请求 |
| `TestOnlyTellsWhenItMayNotDownload` | `available`，带版本和大小，没有请求安装包；再 `Check(ctx, true)` 后 `ready` |
| `TestRefusesABadPackage` | 内容不符、比清单短、比清单长各一次：`failed`，错误“更新包校验没通过”，目录里没有文件；过长时读到上限就停 |
| `TestRefusesACaptivePortal` | 所有地址都 200 返回 HTML：`failed`，没有文件 |
| `TestKeepsAFinishedDownload` | 用同一目录新建 `Checker` 再查：`ready`，安装包总共只请求一次；把文件改坏后再查会重新下载 |
| `TestStaysReadyOffline` | `ready` 后关掉发布源再查：`Check` 返回错误，状态仍是 `ready`，`Error` 为空 |
| `TestReplacesAnOlderDownload` | 换成更新的版本后目录里只剩新包 |
| `TestOneDownloadAtATime` | 两个并发 `Check` 只请求一次安装包 |
| `TestStoppedDownloadLeavesNothingUsable` | 下载中取消 `ctx`：没有正式文件名的文件，下次能下完 |
| `TestNoPackageForThisDevice` | `Asset` 返回空或清单里没有：`failed`，错误“新版本没有适合这台设备的安装包” |
| `TestLeavesFoldersAlone` | 清理旧包时，`Dir` 里的子目录不动（第 4 步放解压结果和旧应用） |

- [x] **步骤 2：** 运行 `go test ./internal/update/ ./internal/protocol/`，失败。
- [x] **步骤 3：实现**
  - 先写 `<文件名>.part`，大小和哈希都对才改名。
  - 清单和签名各最多读 64 KiB。连接一分钟没有动静就放弃，不限总时长。
  - 连不上时错误为“连不上 GitHub，稍后会再试”；写文件失败为“没能保存更新包：<原因>”。
  - 并发的 `Check` 等正在进行的那次，返回同一个结果。
- [x] **步骤 4：** 用 `go test -race ./internal/update/` 再跑，通过。把哈希比较临时去掉，确认 `TestRefusesABadPackage` 失败，再改回来。
- [x] **步骤 5：提交** `feat(riftd): 检查新版本并下载校验`

---

### 任务 4：接进 riftd

**文件：** 新建 `internal/api/update.go`、`internal/api/update_test.go`、`test/integration/update_test.go`；修改 `internal/api/api.go`（`Services`、`Handler`）、`internal/devices/devices.go:145`（`forwardable`）及其测试、`cmd/riftd/main.go`

**用到：** `update.New`、`Checker.Run/Check/Status`、`update.Asset`、`update.PublicKey`、`service.Info` 的 `ManagedBy`。

**对外接口：**

```go
// internal/api
type Updates interface {
	Status() protocol.UpdateStatus
	Check(ctx context.Context, download bool) error
}
// Services 新增字段 Updates Updates；nil 时不挂接口

// cmd/riftd，由 -ldflags 写入
var updateURL = "" // 更新地址
var updateKey = "" // 只有集成测试写入；空表示用内置公钥
```

- `GET /v1/update` 返回 `UpdateStatus`。
- `POST /v1/update/check` 在后台开始检查，立即返回 202 和当前状态；下载可能要几分钟，不占着请求。检查用 riftd 自己的 `ctx`，不跟着请求取消。
- 两个接口本地和远程都挂，用 `ownerGuard("只有设备主人能更新这台设备")`。`Remote` 时去掉 `File`。

- [x] **步骤 1：写失败的单测**
  - 设备主人本地能读，带 `file`；从自己的其他设备能读，不带 `file`。
  - 被分享的用户和代办请求，两个接口都是 403，且没有触发检查。
  - `POST` 在假的 `Check` 还没返回时就已经回了 202。
  - `forwardable`：放行 `GET /v1/update`、`POST /v1/update/check`；不放行 `POST /v1/update`、`GET /v1/update/check`。
- [x] **步骤 2：写失败的集成测试** `TestRiftdDownloadsANewRelease`
  - 用 `-X main.version=0.1.4 -X main.updateURL=<假发布源> -X main.updateKey=<测试公钥>` 编译 riftd，写好指向它的服务文件，让 `managed_by` 是 `script`。启动后等到 `ready`，核对下载的文件。
  - 手动启动的同一个程序，以及没有写入地址的程序：状态 `off`，假发布源零请求。
  - 测试 `HOME` 用临时目录，只写服务文件，不调用 `launchctl` 或 `systemctl`。
- [x] **步骤 3：** 运行 `go test ./internal/api/ ./internal/devices/` 和 `go test -count=1 -run TestRiftdDownloadsANewRelease ./test/integration/`，失败。
- [x] **步骤 4：实现。** `cmd/riftd` 在得到 `installed` 之后建 `Checker`；`update.Asset` 为空时把 `URL` 置空。公钥无效时记日志并关闭更新，不影响 riftd 启动。`go checker.Run(ctx)`。
- [x] **步骤 5：** 再跑步骤 3 的命令，通过。
- [x] **步骤 6：提交** `feat(riftd): 报告有没有新版本，下载好等着安装`

---

### 任务 5：文档和收尾

**文件：** 新建两条决策记录（编号取当时的下一个）；修改 `docs/decisions/README.md`、`docs/product/requirements.md`、`docs/plans/device-settings.md`、`docs/README.md`、`AGENTS.md`

- [x] **步骤 1：写决策记录**
  - “正式 Release 传齐并签名后才公开，客户端只认签名清单”：清单格式、密钥存放、丢失的后果、防不住 GitHub 账号被盗。
  - “各端怎么更新”：以 GitHub 最新正式 Release 为准；riftd 空闲时自动更新，可设成手动；Mac 不买账号、自己替换；测试版不更新。写明取代 DS-4b。
- [x] **步骤 2：同步文档。** `requirements.md` 第 4、7 节的自动更新改成新方案，旧说法标明已被取代；DS-4b 指向 `auto-update.md`；`AGENTS.md` 的目录表加 `internal/update` 和 `cmd/rift-release`，`make release` 一行说明清单由流水线生成。
- [x] **步骤 3：** 运行 `make fmt` 和这一步涉及的测试，全部通过。
- [x] **步骤 4：提交** `docs(docs): 记录自动更新的决策`
- [x] **步骤 5：** 变基到最新的 `dev`，用 `make e2e-ci` 跑完整 CI。用 `make land` 推到 `dev` 前先问负责人。
- [x] **步骤 6：** 写第 2 步（riftd 安装和更新方式）的实施计划。

**这一步合进 `dev` 后先不发正式版**：四步都完成再发，各端只需手动装一次。
