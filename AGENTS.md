# Rift 项目规范

Rift 让用户在任何地方使用自己所有的设备和 Agent：每台设备跑一个 `riftd`，经服务端互相发现、由服务端中转端到端加密的流量（Tailscale 直连已停用，代码保留，决策 0157）；手机和桌面端在任意设备上发起、操作任务；用户可以把设备和 Agent 额度分享给信任的人，或借用别人分享的额度（按 Cindy 的 provider 设计）。

动手前先读和任务相关的设计文档，文档和代码冲突时以文档为准，并在回复里指出冲突：

| 文档 | 内容 |
|---|---|
| `docs/README.md` | 文档索引和目录规则 |
| `docs/product/milestones.md` | 开发里程碑：当前在做哪个、范围和完成标准、迭代流程 |
| `docs/plans/` | 每个迭代的技术方案（开工前必须写好） |
| `docs/decisions/` | 开发决策记录，是开发规范的一部分 |
| `docs/releases/` | 每个正式版的发版说明 |
| `docs/product/requirements.md` | 需求、迭代计划、决策记录（第 7 节是已定事项，不要推翻） |
| `docs/design/accounts-and-devices.md` | 账号、登录、我的设备、分享、任意组合 |
| `docs/design/relay-and-connectivity.md` | 服务端中转、可选 tailnet（已停用，决策 0157）、设备密钥双向 TLS 1.3 |
| `docs/design/sharing-and-server.md` | 用户、邀请、分享规则、身份令牌、rift-server 职责 |
| `docs/design/device-discovery.md` | tailnet 加入、访问规则、发现、握手、鉴权 |
| `docs/design/subnet-devices.md` | 子网服务器（V1.1） |
| `docs/design/testing.md` | 测试分层、假 Agent、e2e、人工检查清单 |
| `docs/research/cindy-remote-provider.md` | 借用其他设备的 Agent 额度（方案来源） |
| `docs/research/agent-integration.md` | Claude Code、agy、tsnet 接入调研 |
| `design/artboard/design-overview/` | 最新界面设计总览（手机端、桌面端、设置、设计文档摘要），每个迭代收尾时更新（决策 0106、0128） |

## 目录

| 路径 | 职责 |
|---|---|
| `cmd/riftd` | 设备后台服务入口：`riftd up` / `join` / `workdir` / `service` / `code` / `version` |
| `cmd/rift-server` | 服务端入口 |
| `cmd/rift-release` | 发布工具，只给 `release.yml` 用：生成更新签名密钥、给安装包写签名清单，不随 Release 发布（决策 0171） |
| `internal/protocol` | 所有跨进程、跨设备的数据结构（唯一来源） |
| `internal/agent` | 引擎无关的 `Adapter` / `Session` 接口；`claude/`、`agy/` 是各引擎实现 |
| `internal/api` | riftd 的 HTTP API |
| `internal/token` | rift-server 签发、riftd 校验的身份令牌（决策 0013） |
| `internal/sysload` | 本机 CPU、内存、磁盘负载（决策 0016） |
| `internal/service` | 把 riftd 注册为后台服务（macOS launchd、Linux systemd 用户服务） |
| `internal/extensions` | 技能和 MCP 库：扫描本机各 Agent 装的、链接导入、从其他设备复制导入、按设备开关算出任务要加载的（决策 0114） |
| `internal/portmap` | 在其他设备上打开本机网页：执行侧只连回环地址，发起侧在本机监听并按连接转发；riftd 和手机节点共用（决策 0167） |
| `internal/netproxy` | 按模型供应商和 Agent 账号选的代理：解析地址、经代理发请求，以及给登录的 Agent 用的本机代理入口（决策 0202） |
| `internal/devicesettings` | 本机的设备设置（是否加载宿主机的技能和 MCP、按供应商是否替其他设备转发、是否允许从其他设备打开终端和本机网页、按供应商和 Agent 账号的代理），存 `device-settings.json`，修改只改发来的字段（决策 0116） |
| `internal/keepawake` | 插着电源时不让这台 Mac 自动睡眠，由设备设置里的开关控制（决策 0211） |
| `internal/wake` | 看出这台电脑睡过、网络有没有恢复，给被打断的任务用（决策 0223） |
| `internal/localsettings` | 没登录时代替服务端账号：本机的模型供应商和模型偏好，登录后加入账号（决策 0187） |
| `internal/envvars` | 环境变量：名字规则、本机保存的值、按勾选的设备在设备之间送达；不保密的“普通”变量送到自己的所有电脑和服务器（决策 0180、0188） |
| `internal/envrun` | `rift-env`：按需取值运行一条命令并给输出打码，也用来保存已有的凭证（决策 0180） |
| `internal/boss` | 分类和总管：每个分类管哪些项目、总管的名字和做法、交给总管的说明（决策 0204）；每个分类能在哪些设备上做，在自己的设备之间核对（决策 0207）；是否自动清理做完的任务、还多清哪些（决策 0222、0241，核对和清理在 `internal/tasks`） |
| `internal/projectmarks` | 归哪位总管、名字、免打扰：按“同一个项目”记，在自己的设备之间合并（决策 0272）；怎样落到本机的项目上在 `internal/tasks/projectmarks.go` |
| `internal/works` | 工作：登记哪些项目、任务和对话放在一起，谁占着哪份文件夹，建和归档做到哪一步，存 `works.json`（决策 0296）；起任务、跑 git、总管的工具在 `internal/tasks` 的 `work*.go`，界面和后台共用的状态规则在 `shared/works.ts` |
| `internal/hub` | 跨设备派活：调用自己的其他电脑和服务器、列出本机有什么工具（决策 0208）；选设备和把关在 `internal/tasks` |
| `internal/memory` | 记忆：归属范围、存取、凭证检查、交给 Agent 的规则和目录、导入 Claude Code 以前的记忆、在设备之间合并和交接（决策 0185）；项目的记忆该放在哪几台、传之前的核对、开始前的清单（决策 0277，归属怎么判断在 `internal/tasks/memoryplaces.go`） |
| `internal/deviceaddr` | 设备上报的自己的地址：tailnet 地址在前，然后是各网卡和 VPN 的 IPv4 地址（决策 0121） |
| `internal/auth` | 判断请求来自谁：本地连接 = 设备主人（Agent 的命令除外，决策 0203）；远程 = 双向 TLS 设备公钥 + 身份令牌 + 信任快照（走 tailnet 时额外检查标签） |
| `internal/peerlink` | 设备 Ed25519 密钥、双向 TLS 1.3 加固与公钥固定、tsnet / 中转选路拨号、监听合并（决策 0048、0051） |
| `internal/relay` | 服务端中转中心与设备中转客户端（控制连接 + 每流 WebSocket，决策 0050、0052） |
| `internal/tailnet` | tailnet 接口；`ts/` 是 tsnet 实现，正式编译不接入（决策 0157）；`fake/` 是测试用假实现 |
| `internal/variant` | 正式版和测试版各自的数据目录、默认文件夹、后台服务名；桌面端和手机端的对应部分在 `shared/variant.ts`（决策 0156） |
| `internal/update` | 检查 GitHub 上的新版本，验签、下载本机对应的安装包（决策 0171、0172） |
| `internal/discovery` | 监听 tailnet 成员和服务端设备列表 |
| `internal/devices` | 本机设备目录 |
| `internal/mobilenode` | 手机里的 Rift 节点：加入、发现、转发，经带密钥的回环接口给 App 用（决策 0025） |
| `internal/store` | SQLite 持久化 |
| `internal/serverclient` | riftd 调用 rift-server |
| `internal/server` | rift-server 的实现 |
| `internal/server/web` | 嵌进 rift-server 的网页版静态文件（`dist/` 由 `make web` 生成，仓库只放占位，决策 0077） |
| `desktop/` | Electron Forge + Vite + React + Tailwind |
| `desktop/src/web` | 网页版的 `window.rift` 实现（fetch、事件流、终端 WebSocket、浏览器通知），界面复用桌面端渲染进程代码（决策 0076、0077） |
| `mobile/` | Expo + expo-router；另见 `mobile/AGENTS.md` |
| `mobile/src/layout` | 手机端按窗口宽度分栏、列表收起、界面重建后恢复所在页面（决策 0145） |
| `mobile/native/riftbind` | gomobile 绑定入口，把 `internal/mobilenode` 包成 Android 库（决策 0027） |
| `shared/` | 桌面和手机共用的纯 TS：协议类型、状态归约、格式化；不能引用 Node、Electron、React Native 或任何 npm 包（决策 0024） |
| `test/integration` | 集成测试：编译真实 riftd 并经本地 socket 调用 |
| `test/fake-agents` | 代替真实 `claude` / `agy` 的脚本，供集成测试和 e2e 使用 |
| `test/fake-tsapi` | 假 Tailscale API 程序，供桌面端多设备 e2e 使用 |
| `test/fake-anthropic` | 假的供应商接口（模型列表、Anthropic Messages、OpenAI Responses），只监听回环地址，供获取模型列表和测试连接的集成测试、e2e 使用 |
| `test/fake-gh` | 假的 GitHub CLI，供 `scripts/ci-watch.sh` 的集成测试使用 |
| `desktop/e2e` | 桌面端 e2e（Playwright） |
| `deploy/` | 一行安装脚本 `install.sh`（随 Release 发布） |
| `design/` | 要留下的 Open Artifacts 作品：画板 `artboard/<id>/`、设计文档 `document/<id>/`，用法见「设计稿和作品」（决策 0128） |
| `assets/readme/` | README 用的界面截图：真实界面加演示数据，不放真实的任务、设备名和账号 |
| `assets/icon/` | 应用图标的 SVG 源稿（由 `make icons` 生成，设计写在 `scripts/icons.cjs`） |
| `scripts/` | Makefile 用到的脚本 |

新代码放进职责对应的包；没有合适的包时先在回复里说明再新建。

## 命令

所有操作走 `Makefile`，不要自己拼等价命令。加上环境变量 `RIFT_APP_VARIANT=test` 时，riftd、桌面端、安卓包和 `install.sh` 打出来的都是测试版，可以和正式版装在同一台设备上，数据互不影响；不设就是正式版（决策 0156）：

| 命令 | 作用 |
|---|---|
| `make setup` | 安装桌面端和手机端依赖（`setup-desktop` / `setup-mobile` 只装一端，CI 用） |
| `make check` | gofmt、go vet、go 单测和集成测试；桌面端类型检查、lint、vitest；手机端类型检查、jest。不在本机跑完整的，由 `make e2e-ci` 在 GitHub 上跑（决策 0166） |
| `make e2e` | 编译 riftd 和带网页的 rift-server、打包桌面端，用 Playwright 跑 e2e（含网页版）；只由 CI 的 Linux 和 macOS e2e 任务调用，不在本机跑（决策 0068、0074） |
| `make e2e-ci` | 把当前工作区（含未提交改动）推到临时分支，等 GitHub Actions 跑完 check 和 e2e 后打印结果并删分支；不跑 macOS e2e（决策 0164）。推送前先取最新 `origin/dev`，当前提交没包含它就列出 dev 上的新提交并停下，不推不跑；确需在旧基线上跑时加 `STALE=1`（决策 0091） |
| `make land` | 把通过了 `make e2e-ci` 的当前分支推到 `dev`：自动变基到最新的 `origin/dev` 再快进推送，被抢先就重来；改动没通过 CI、有冲突、`dev` 上 CI 失败时停下，推的就是修复时加 `FIX=1`（决策 0164） |
| `make batch BRANCHES="甲 乙"` | 把几个已提交的分支依次接到最新的 `origin/dev` 上，只跑一次完整检查，通过后一起推到 `dev`；有冲突、有没提交的改动、检查没过、检查期间分支又变了都会停下，`dev` 和各分支不变（决策 0205） |
| `make ci-watch BRANCH=<分支>` | 等某个分支（默认 `dev`）最新提交的 CI；加 `FULL=1` 还要求 macOS e2e 通过，GitHub 分不到 Mac 时改由局域网测试 Mac 跑（进 main 前用） |
| `make e2e-lan COMMIT=<提交>` | 在局域网测试 Mac 上的 e2e 队列里排队跑某个提交的 e2e（默认 `HEAD`），只作进 main 前 GitHub 分不到 Mac 时的后备 |
| `make lan-ci-install` | 在测试 Mac 上安装或更新 e2e 队列（多个任务同时要跑时按先后排队，决策 0074） |
| `make desktop-riftd` | 按 `VERSION` 编译要放进桌面端安装包的 riftd 到 `bin/app/riftd`（决策 0029） |
| `make desktop-package` | 编好 riftd 后打出桌面端安装包到 `desktop/out/make/` |
| `make desktop-mac-zip` | 打出 Apple 芯片 Mac 的桌面端 zip 到 `bin/`，在 Linux 上也能打（需要 rcodesign 补签名，决策 0075） |
| `make desktop-mac-dmg` | 打出正式版的 zip，再用同一个应用打出 dmg，只能在 Mac 上跑；dmg 给人下载安装，zip 给自动更新用（决策 0197） |
| `make go-check` / `desktop-check` / `mobile-check` | 只检查一部分 |
| `make fmt` | 自动格式化 Go 和桌面端 |
| `make build` | 编译 Go 程序到 `bin/` |
| `make web` | 构建网页版并拷进 `internal/server/web/dist`，之后编译的 rift-server 就带网页；`make dist`、`make e2e` 会先跑它 |
| `make dist` | 编译 Linux amd64、Linux arm64 和 macOS arm64 的 riftd、rift-server 到 `bin/<系统>-<架构>/`，用于部署 |
| `make release` | 在 `make dist` 基础上把二进制、`install.sh` 和 `SHA256SUMS` 整理到 `bin/release/`；`install.sh` 和 rift-server 生成的安装命令都指向 `RELEASE_TAG`（默认 `dev-build` 测试包页面，推送 `v<版本>` 标签后 GitHub Actions 传 `v<版本>` 发布正式 Release，决策 0094）。正式版的签名清单由 `release.yml` 在安装包传齐后生成，之后才公开 Release（决策 0171） |
| `make icons` | 按 `scripts/icons.cjs` 里的设计重新生成桌面端和网页版（`desktop/assets/`）、手机端（`mobile/assets/images/` 和安卓通知小图标）的全部图标，仅 macOS |
| `make dev-riftd` | 启动本机 riftd（本地 socket `~/.rift/riftd.sock` + 调试端口 `127.0.0.1:17443`） |
| `make mobile-native` | 用 gomobile 把手机节点打成 AAR（需要 Android SDK/NDK、JDK 17；不进 check 和 CI，下载不通时设 `GOPROXY`） |
| `make mobile-apk` | 打出签名的 Android release 安装包 `bin/rift-<版本>-android-arm64.apk`；签名配置由 `RIFT_ANDROID_SIGNING` 指定（本地和 `release.yml` 共用，正式版 CI 用 `ANDROID_RELEASE_*` Secrets，决策 0026、0117），不进 check；正式版的证书和 `mobile/release-cert.sha256` 登记的不一致就报错，公开前还会和上一个正式版再比一次（决策 0224）；`RIFT_APP_VARIANT=test` 时打包名独立的测试版 `bin/rift-<版本>-test-android-arm64.apk`（`dev-build.yml` 强制用 `ANDROID_TEST_*` 专用测试密钥签名，本地不传 `RIFT_ANDROID_SIGNING` 时才退回调试密钥，决策 0075、0117） |
| `make dev-desktop` / `make dev-mobile` | 启动桌面端 / Expo 开发服务器 |

## 开工前

每个迭代（`docs/product/milestones.md` 的里程碑）开始前，必须先按 `docs/plans/TEMPLATE.md` 写好该迭代的技术方案 `docs/plans/m<编号>-<英文名>.md`：细化功能点和验收标准、协议和接口、数据存储、安全、失败情况、测试计划。方案写完才开始写正式代码；开发中方案要变，先改方案再改代码。

## 设计稿和作品

本项目用 Open Artifacts 做画板、设计文档和其他给人看的作品，不用 Artideck（项目的 `.claude/settings.json` 已关掉 Artideck 插件，决策 0128）：

- 要留下的放进 `design/`：画板 `design/artboard/<id>/`，设计文档 `design/document/<id>/`，其他类型 `design/<类型>/<id>/`；新建时用 `folder` 指定这个位置，`<id>` 用英文小写加连字符。没给 `folder` 的新作品会建在当前 worktree 的 `design/<名字>/`（`.agents/open-artifacts/settings.json`）。验收报告这类只在本机看的不放这里。
- 当前 worktree 第一次改某份作品，先 `Artifact {action: "adopt", folder: "design/<类型>/<id>"}` 登记，再直接改；改完跑它的 `check`，没有问题后把 `design/` 的改动一起提交（`.artifact.json`、`_agent/`、`history/` 是本机状态，作品自带的 `.gitignore` 已排除）。
- 读设计文档用 Open Artifacts 文档的 `read` 或 `export`（导出 Markdown），不要直接解析 `doc/` 下的 JSON。

## 决策

- 确认项分两级（定义见 `docs/decisions/README.md`）：**重要**的（改动已定决策或里程碑范围、安全红线、外部服务和费用、不兼容的协议改动、不可逆的数据迁移、重量级依赖或换技术栈）先问用户；**一般**的自己判断，直接做并记录，不要停下来等确认。拿不准时按重要处理。
- 开发中做出的技术和流程决策写进 `docs/decisions/NNNN-*.md` 并登记索引；这些记录是开发规范，写代码前先看相关条目，和代码冲突时以记录为准。
- 推翻已有决策要新写一条，旧的标记为“已被取代”，不删除。

## 完成标准

一个改动只有满足以下条件才能说“完成”：

1. 完整检查（三端单测、集成测试和 Linux e2e）用 `make e2e-ci` 在 GitHub 上通过，并在回复里贴出结果；**不在本机跑完整的 `make check`**，本机只跑 `make fmt` 和直接相关的几个测试（决策 0166）。只改文档和设计稿（`docs/`、`design/`、`AGENTS.md` 等，不含任何代码、配置、脚本）的改动不跑测试、不跑 CI，直接提交（决策 0113）。
2. 每个功能都要有测试覆盖：正常流程、出错流程、拒绝或越权流程都要测到；只有纯界面靠 e2e 或人工验收，只做参数解析和组装的入口（`cmd/`、Electron `main.ts`）靠集成测试覆盖。测试要亲眼看到它失败过：修 bug 先写一个在旧代码上失败的测试；补测试时把被测代码临时改坏，确认测试会失败。纯文案、样式、配置、重命名不需要新测试。
3. 改了界面或桌面端与 riftd 之间的链路，用 `make e2e-ci`（或推送后看 CI）确认 GitHub Actions 上的 e2e 通过并贴出结果（写明 macOS e2e 是否跑了），不在本机跑 e2e；e2e 覆盖不到的界面，实际启动应用看过；看不了就明说没验证。
4. 测试不依赖网络、Agent 登录状态或本机已安装的 CLI；需要 Agent 时用 `test/fake-agents/`。
5. 改了已定的设计或决策，同步更新 `docs/design/` 里对应的文档；新做的技术决策写进 `docs/decisions/`，产品层面的决策写进 `docs/product/requirements.md` 第 7 节；新文档按 `docs/README.md` 的规则放置并登记。
6. 改了界面的迭代，把定稿并实现的界面更新到总览画板 `design-overview`（对应页签和分组，被取代的移到「没选的方案和旧版」；有设计文档的在「文档」页签加摘要卡），Open Artifacts 的 `check` 通过后连同 `design/` 一起提交。需求沟通阶段另起画板，不在总览里画草稿（决策 0106、0128）。

测试分层和人工检查清单见 `docs/design/testing.md`。

## Go 规范

- 只用标准库，除非有明确理由；新增依赖要在回复里说明原因（tsnet 已确定使用）。
- `context.Context` 作为第一个参数；错误用 `fmt.Errorf("...: %w", err)` 包装，不吞错误。
- 不用包级可变全局状态；依赖通过构造函数传入。
- 测试和代码放在同一个包，文件名 `*_test.go`；多个用例时用表驱动。
- 注释只写“为什么”，不写“做了什么”；导出类型和函数的文档注释保持一行。

## 协议

- 跨进程的数据结构只定义在 `internal/protocol`；JSON 字段用 snake_case。
- 至少和往前 3 个正式版的设备一起用（决策 0256）：个数只在 `protocol.CompatibleReleases` 一处调，`make check` 按它核对。新字段、新接口、新消息都要考虑对方还没升级，新旧两个方向都看。
- 不兼容的改动要把 `protocol.Version` 加一，同时保留旧做法；`protocol.MinVersion` 等更旧的版本都出了范围才往上调，并删掉旧做法。
- `shared/types.ts` 是 `internal/protocol` 的 TypeScript 镜像，改一边必须同步另一边。

## 安全红线

- **OAuth 订阅路径**（Claude Code 订阅、agy 登录等）：凭证和模型请求不离开所在设备；**严格不设置 `ANTHROPIC_BASE_URL`，不转发 OAuth token（用单测硬校验）**。连到谁、用哪个凭证以用户自己的和 Rift 的设置为准，不采用项目里的，启动 Claude Code 一律走 `internal/agent/claude/route.go` 的判断（决策 0265）。**第三方 API Key / 本地模型供应商**：允许在宿主机本机指向用户配置的端点或本机 `127.0.0.1` 代理；服务端（`rift-server`）绝不存任何 API Key 或令牌（决策 0071）。
- 日志、SQLite、错误信息里不出现任何令牌或凭证。任务里 Agent 说的话一律经 `tasks` 的 `emit` 入库，由它遮掉本机的密钥（决策 0230）。
- riftd 对外（tailnet 和服务端中转）监听的所有接口必须经过双向 TLS 1.3 与 `auth.Remote`；新接口默认拒绝。只有本地 socket 视为设备主人；其中 Agent 的命令发来的请求要先经用户批准，新接的 Agent 启动进程后必须登记（决策 0203）。
- 文件和命令操作必须检查工作目录白名单和分享规则。例外：Rift 注入的技能目录（和开关打开时宿主机上 Agent 的技能、插件目录）对只读工具放行，写入不放行（决策 0114）；设备主人的对话不检查白名单，设备主人的项目任务读白名单外的路径时问设备主人、可记住为只读目录（决策 0115）；设备主人的任务选了“完全放行”时，文件工具不检查白名单（决策 0142）。Rift 自己存密钥的文件是例外中的例外：任何档位、任何人的任务都直接拒绝读写，riftd 新增存凭证的文件时要加进 `internal/policy/guard.go` 的名单（决策 0230）。“自动”档里命令默认要问，只有固定清单里只看不改、只看本项目的不问；往清单里加命令前，先确认它的每个选项都不会写文件、运行程序或读到项目外（决策 0210）。

## 桌面端

- 渲染进程不直接访问 Node 或 riftd；一律经 `preload.ts` 暴露的 IPC，由主进程（`src/riftd.ts`）访问本地 socket。
- 颜色、字体只用 `src/index.css` 的 `@theme` 变量，不写裸色值；界面以总览画板 `design-overview` 为准。
- 格式和 lint 用 oxfmt / oxlint（`make fmt` 自动修复）。

## 手机端

- 遵守 `mobile/AGENTS.md`：Expo API 以当前 SDK 的文档为准，不凭记忆；装包用 `npx expo install`。
- 装包一律加 `--registry https://registry.npmjs.org`（桌面端也一样，`make setup` 已处理）。本机默认的 npm 源是公司内部镜像，不加的话锁文件会写进内部地址，公开仓库会泄露，CI 也装不上；提交前确认锁文件里的 `resolved` 地址全部以 `https://registry.npmjs.org/` 开头。
- 颜色、间距、圆角只用 `src/theme/tokens.ts`。
- 格式和 lint 同桌面端用 oxfmt / oxlint。
- `npx expo install` 透传给 npm 的源要写成 `-- --registry=https://registry.npmjs.org`（带等号，否则参数会被拆错）；它总装进 `dependencies`，开发依赖装完要手动移到 `devDependencies` 再 `npm install` 同步锁文件。

## 界面文案

- 面向用户的文案用中文，按不懂技术的用户来写。
- 统一用词：设备、执行设备、额度设备、分享、用户、管理员；不说“节点”。

## 提交

- 格式：`<类型>(<范围>): <说明>`，类型用 feat / fix / refactor / test / docs / chore，范围用 riftd / server / protocol / desktop / mobile / docs。例：`feat(riftd): 接入 Claude Code stream-json`。
- 一个提交只做一件事；提交前跑 `make fmt` 和直接相关的几个测试（如 `go test ./<包> -run <用例>`、`npx vitest run <文件>`、`npx jest <文件>`），完整检查交给 `make e2e-ci`（决策 0166）。只改文档和设计稿的提交例外：不跑测试，也不跑 CI，直接提交；GitHub 上的 CI 也会自动跳过它，`make ci-watch` 遇到它时沿用最近一个改了代码的提交的结果（决策 0113）。

## 分支与集成（决策 0069）

开发分支 → `dev` → `main`，每一步都要 CI 全绿（Go / 桌面端 / 手机端检查 + Linux e2e；macOS e2e 只在 `dev` 和 `main` 上跑，分到机器就要通过，分不到不阻塞，只有进 `main` 前必须通过，决策 0074、0164）：

1. 在自己的开发分支上完成开发并提交，先 `git fetch origin` 再变基到最新的 `origin/dev`。
2. 用 `make e2e-ci`（或推送开发分支）跑完整 CI；全部通过才能进下一步。`make e2e-ci` 发现 dev 上有新提交会直接停下（决策 0091），回第 1 步变基；改用推送开发分支跑 CI 时，推送前自己确认 `git log HEAD..origin/dev` 为空。
3. 用 `make land` 推到远端 `dev`（决策 0164）。CI 期间 dev 进了新提交时它会变基到新的 `origin/dev`，没有冲突就直接推，**不重跑开发分支 CI**，由第 4 步兜底；有冲突会停下，解完再 `make land`：没改代码（只动了文档、设计稿或整行注释）就直接推，代码变了它会让你回第 2 步重跑完整 CI（决策 0091、0174，负责人确认）。第 2 步是推送开发分支跑的 CI 时 `make land` 不认，按同样的规则手动变基后 `git push origin HEAD:dev`，不强推。`dev` 是专用的集成分支。推送后 GitHub Actions 同时把测试包（全部是测试版，决策 0156）发到 Releases 的 `dev-build` 预发布页（决策 0075）。
4. `dev` 上的这次推送再跑一遍完整 CI（`make ci-watch BRANCH=dev`），验证合到一起之后的结果。
5. `dev` 通过后跑完整测试 `make ci-watch BRANCH=dev FULL=1`（要求 macOS e2e 通过，GitHub 超过 15 分钟分不到 Mac 时由局域网测试 Mac 代跑），把结果报告负责人，**负责人确认后**才把 `dev` 快进推送到 `main`；不从开发分支直接推 `main`。

几个分支都差不多做完时凑成一批（决策 0205）：各自提交好、跑过直接相关的测试后，由一个人用 `make batch BRANCHES="甲 乙"` 代替第 2、3 步，整批只跑一次完整检查，不要求每个分支单独通过；没过就修好或拿出有问题的分支，再重新合。接着照常做第 4、5 步。在 Rift 里合并前先用 `claim_shared` 占住。

任一步 CI 失败：在开发分支上修好，从第 1 步重来；不在 `dev` 或 `main` 上直接改。第 4 步 `dev` 上的 CI 失败由触发这轮的推送者负责修，修好前其他任务先不往 `dev` 推（决策 0091，`make land` 会检查；推修复用 `make land FIX=1`）。

## 发版（决策 0171、0195、0196）

1. 在开发分支上改 `VERSION`，同步桌面端、手机端的版本号（决策 0012），并写好发版说明 `docs/releases/v<版本>.md`：必须有“## 新增功能”和“## 修复的问题”两节，没有就写“无”；有不兼容或要手动操作的，在最前面加“## 升级前必读”。按上一个正式版以来的提交写用户能感觉到的变化，本版新功能在开发中修掉的问题不算修复。
2. 按「分支与集成」合到 `dev`，跑完整测试，负责人确认后推到 `main`。
3. 负责人确认后，在 `main` 的这个提交上打 `v<版本>` 标签并推送，`release.yml` 打包、签名并公开 Release；Mac 正式包必须在 Mac 机器上打，不改到 Linux 上（决策 0196）。它不检查提交是否在 `main` 上，打标签前自己确认。已经公开的 Release 不再改动，有问题就升版本号重发。
