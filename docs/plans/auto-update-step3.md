# 自动更新第 3 步：安卓更新 实施计划

> 更新：2026-12-24
> 状态：已完成
>
> **执行者：** 用 superpowers:executing-plans 按任务逐个做，做完勾选。

**目标：** 安卓 App 自己发现新版，在非计费网络下载好，用户点“安装”后更新；更新后通知用户，并恢复“后台保持连接”。

**结构：** 手机节点（Go）用第 1 步的 `internal/update` 检查、验签、下载，经回环接口报告状态。原生模块（Kotlin）用系统的 `PackageInstaller` 安装。界面在首页和关于页。

**方案：** [auto-update.md](auto-update.md)（功能点 AU-5，3.7、3.8、3.12 节），决策 0171、0172

## 全局约束

- 更新地址、公钥、版本在编译时写进节点（`make mobile-native`），只有 `release.yml` 传更新地址；测试版、本地编译和 iOS 状态为 `off`。
- 计费网络只检查不下载，用户点“下载”才下。
- 安装前重新核对大小和 SHA-256。安装包放在 App 私有目录，不经过界面层传路径。
- Android 12 及以上请求免确认安装；系统仍要确认时弹系统的确认框。
- 更新完成的通知只在由 App 自己发起的更新之后发。
- 提交前跑相关测试；完整检查用 `make e2e-ci`。`make mobile-native` 和 APK 不进 CI，在本机编译并在模拟器上真实更新一次。

## 重点检查

1. 用户没允许 Rift 安装应用：先说明，再带去系统设置，回来能接着装（任务 3、4）。
2. 用户在系统确认框点取消：不算出错，按钮可以再点（任务 3、4）。
3. 手机空间不够、签名不一致：说清原因，旧版照常能用（任务 3）。
4. 更新前开着“后台保持连接”：更新后不打开 App 也继续收到通知（任务 3、5）。
5. 两处同时检查、其中一处被取消：另一处不受影响（任务 1，第 1 步审查留下的问题）。

---

### 任务 1：手机节点检查和下载

**文件：** 修改 `internal/update/checker.go`、`asset.go`、`cmd/rift-release/main.go`、`internal/mobilenode/mobilenode.go`、`mobile/native/riftbind/riftbind.go`、`scripts/mobile-native.sh`；新建 `internal/mobilenode/update.go`、`mobile/native/riftbind/update.go`；各自的测试

**对外接口：**

```go
// internal/update
func PhoneAsset(version string) string // rift-<版本>-android-arm64.apk
// 重新核对已下载的包；没有时 ErrNotReady，坏了就删掉并返回 ErrInvalid
func (c *Checker) Verified() (path string, err error)

// internal/mobilenode
type Options struct { …; Updates update.Options } // Dir、Asset 由节点填；URL 为空表示关闭
func (n *Node) UpdatePackage() (string, error)

// riftbind，编译时用 -ldflags 写入
var version, updateURL, updateKey string
type Network interface { MayDownload() bool } // 原生模块实现：不是计费网络
func (b *Node) WatchNetwork(n Network)
func (b *Node) UpdatePackage() (string, error)
```

回环接口：`GET /v1/update`；`POST /v1/update/check`，可带 `{"download": true}`，不带时按当前网络决定下不下载。都要带节点密钥，没登录也能用。状态里不带 `file`。

- [x] 步骤 1：写失败的测试：下载好后是 `ready`；计费网络是 `available`，带 `download` 后 `ready`；没有地址时 `off` 且零请求；没有密钥的请求 401；`UpdatePackage` 对被改过的包返回错误并删掉；节点关闭后不再检查；等待中的检查不受别人取消影响。
- [x] 步骤 2：确认失败，实现，再确认通过。
- [x] 步骤 3：`mobile-native.sh` 把 `VERSION`、`UPDATE_URL`、`UPDATE_KEY` 传给 `gomobile bind -ldflags`。
- [x] 步骤 4：提交 `feat(mobile): 手机节点检查新版本并下载安装包`

### 任务 2：状态文案

**文件：** 修改 `shared/update.ts`、`desktop/src/update.test.tsx`

- `available` 的操作改成 `download`，文案“下载”；提示写成 `有新版本 0.1.5（50 MB）`。
- 新增 `phoneAction`：手机上 `install` 的文案是“安装”。

### 任务 3：原生安装

**文件：** 新建 `mobile/modules/rift-node/android/src/main/java/rift/node/Update.kt`；修改 `RiftNodeModule.kt`、`Watch.kt`、`AndroidManifest.xml`、`index.ts`

```ts
mayInstall?(): boolean;
askToInstall?(): void;             // 打开系统的“安装未知应用”设置
installUpdate?(): Promise<boolean>; // false：用户取消；失败时带原因拒绝；成功时系统会结束 App
```

- 清单新增 `REQUEST_INSTALL_PACKAGES`、`UPDATE_PACKAGES_WITHOUT_USER_ACTION`，以及接收安装结果和 `MY_PACKAGE_REPLACED` 的接收器（不对外开放）。
- 开始前放弃自己以前没完成的安装会话。
- 收到 `MY_PACKAGE_REPLACED`：开着“后台保持连接”就启动 `WatchService`；是 App 自己发起的更新就通知“Rift 已更新到 x”，点开进 App。
- “后台保持连接”是否开着，由 `watch` / `unwatch` 存进 `SharedPreferences`。

### 任务 4：界面

**文件：** 修改 `mobile/src/rift/node.ts`、`session.tsx`、`mobile/src/components/settings/about-page.tsx`、`home.tsx`；新建 `mobile/src/rift/use-app-update.ts`、`mobile/src/components/update-banner.tsx`；测试 `mobile/src/__tests__/app-update.test.tsx`

- 首页顶部：`ready` 时显示“新版本 0.1.5 已准备好”和“安装”。平板和折叠屏在左侧列表顶部。
- 关于页：版本一行显示状态，下面是操作按钮。
- 没允许安装应用时先弹说明“需要先允许 Rift 安装应用”，按钮“去设置”。
- 测试：各状态；允许和不允许；取消不报错；失败显示原因；iOS 只显示版本。

### 任务 5：真实更新

- 用同一把测试密钥打两个测试版 APK（0.1.90、0.1.91），本机起一个假发布源，在模拟器上装旧版，走完：发现 → 下载 → 允许安装 → 安装 → 通知 → 打开是新版 → 后台服务已恢复。截图留在本机，不提交。

### 任务 6：文档和收尾

- 决策 0172、`docs/design/testing.md` 发版清单、总览画板（首页提示条、关于页）。
- 和第 4 步一起做独立审查、`make e2e-ci`、`make land`。
