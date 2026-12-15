# M4 手机 App 技术方案

> 更新：2026-12-15
> 状态：开发中（第 5 节的重要确认项都已确认）
> 里程碑：[milestones.md](../product/milestones.md) 中的 M4

## 1. 目标与演示场景

手机上能完成桌面端的核心操作：看设备、看任务、审批、对话、新建任务。

演示：桌面端“添加手机”显示二维码 → 手机扫码打开 Rift，几秒内设备页出现自己的所有设备 → 在手机上给 rift-server-test 新建一个任务 → 任务列表“等你处理”里出现一条命令审批，直接在列表里批准 → 桌面端同一张审批卡片同步消失 → 锁屏几分钟后打开 → 自动重连，补齐锁屏期间漏掉的输出。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| M4-0 | 原型 C 结论 | R1、R6、D3 | 真机上加入、发现、回前台 5 秒内能请求到设备；结论写回 m1 方案和 agent-integration.md（模拟器已通过，见 m1 方案 3.7） |
| M4-1 | 手机加入密钥 | F15 | 服务端加入码分“设备”和“手机”两种；手机加入码签发 `tag:rift-client` 的一次性密钥；手机登记后能取身份令牌，但不出现在任何人的“我能用的设备”里；旧的加入码默认是“设备” |
| M4-2 | 桌面端“添加手机” | F25 | 设备页新增“添加手机”：向服务端要一个手机加入码，显示二维码和可复制的链接 `rift://join?server=<地址>&code=<加入码>`；加入码 24 小时有效、一次性 |
| M4-3 | 手机内的 Rift 节点 | F15、F21 | Go 包经 gomobile 打成 Android 库：tsnet 接入、发现（复用 `internal/discovery`）、设备目录和转发（复用 `internal/devices`）；只有 `/v1/devices` 和 `/v1/devices/{id}/v1/...`，没有本机任务 |
| M4-4 | 本机回环接口 | F15 | 节点在 `127.0.0.1` 随机端口提供 HTTP；每次启动生成随机密钥，只通过原生模块交给 JS，请求不带 `Authorization: Local <密钥>` 一律 401；端口和密钥不写日志 |
| M4-5 | 加入流程 | F15 | 扫码、点链接或粘贴都能打开加入页；加入成功后保存身份，重启 App 不用重新加入；加入码无效、过期、网络不通各有中文提示 |
| M4-6 | 设备页 | F15 | 列出在线和离线设备：在线状态、最后在线、CPU / 内存 / 磁盘、运行中任务数、Agent 状态；以画板为准 |
| M4-7 | 任务列表 | F16 | 合并所有在线设备的任务，按 等你处理 / 运行中 / 出错 / 今天完成 分组；“等你处理”的任务在列表里直接批准或拒绝 |
| M4-8 | 任务详情 | F17 | 流式输出；工具调用折叠；diff 高亮 |
| M4-9 | 对话 | F18 | 追加消息、运行中插话、中断 |
| M4-10 | 审批卡片 | F19 | 显示要执行的命令或修改的文件，一键批准或拒绝；手机和桌面同时审批同一请求只生效一次，后到的一方看到“已被处理” |
| M4-11 | 新建任务 | F20 | 选执行设备、引擎、工作目录和权限，输入指令（模型见变更记录）；额度设备一栏显示“与执行设备相同”，M5 再开放 |
| M4-12 | 断线补拉 | F21 | 回到前台后自动恢复：tailnet 重连，事件流按每个任务已知的最后 seq 补拉，不重复、不遗漏；补拉期间界面显示“正在同步” |
| M4-13 | Android 安装包 | — | `make mobile-apk` 在负责人电脑上打出签名的 release APK（只含 arm64）；签名密钥只在这台电脑上，CI 不打包、不签名（决策 0026） |

### 不做的事

- iOS（等有签名再做，见第 5 节）；推送通知；后台常驻连接（Android 也只保证前台在线）。
- 借用额度（M5）；分享和多人（M6）；自动更新（M7）。
- 手机端的工作目录白名单管理（只能在设备本机或 `riftd workdir` 管理）。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant UI as 手机 JS
  participant N as 手机内 Rift 节点（Go）
  participant S as rift-server
  participant D as 设备 riftd
  UI->>N: joined(数据目录)（原生模块）→ 是否加入过
  UI->>N: start(数据目录, 链接)（原生模块；首次带扫到的链接，之后为空）
  N->>S: /v1/join（手机加入码）→ tag:rift-client 密钥 + 凭证（仅首次）
  N->>N: tsnet 上线、登记（仅首次）、取身份令牌
  N-->>UI: 回环地址 + 本次密钥
  N->>S: GET /v1/devices → 我能用的设备
  N->>D: GET /v1/info（Rift 令牌）握手
  UI->>N: GET /v1/devices
  UI->>N: GET /v1/devices/{id}/v1/events?since=…（SSE）
  N->>D: 转发并带上身份令牌
```

手机节点就是“没有本机任务的 riftd”：目录、发现、令牌转发都复用 M3 的包。JS 侧调用的接口和桌面主进程调用本机 riftd 的接口完全相同，只是所有任务都在“其他设备”下。

### 3.2 协议和接口变更

- `JoinCommandRequest{kind: "device" | "client"}`（新类型，缺省 `device`）；`JoinCommandResponse` 新增 `link`（手机加入链接，`kind=client` 时有）。
- rift-server：`POST /v1/join-codes` 接受上面的请求体；`/v1/join` 按加入码的种类签发对应标签的密钥；`/v1/devices` 只返回 `kind=device` 的登记。
- riftd 本地接口：`POST /v1/devices/join-command` 透传 `kind`。
- 手机节点回环接口：只有 `GET /v1/devices` 和 `/v1/devices/{id}/v1/...`（同 riftd）。加入和“是否已加入”走原生模块的 `start(数据目录, 链接)` / `joined(数据目录)`：加入前节点还没上线，没有回环端口可调。
- 都是新增，`protocol.Version` 不变；`shared/types.ts`（原 `desktop/src/types.ts`，决策 0024）同步。

### 3.3 数据存储

- rift-server：`join_codes`、`devices` 各加一列 `kind TEXT NOT NULL DEFAULT 'device'`（迁移只加列，旧数据都是设备）。
- 手机：App 私有目录下 `rift/identity.json`（0600，同 riftd）和 `rift/tailnet/`。回环密钥和身份令牌只在内存。
- 任务和事件不在手机落盘：回到前台按 seq 补拉，冷启动全量拉。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/server`、`internal/serverclient` | 加入码种类、手机登记不进设备列表 |
| `internal/mobilenode` | 新包：手机节点（tsnet + 发现 + 目录 + 转发 + 回环接口和密钥检查）。不放进 `cmd/riftd`，因为没有任务和 Agent；纯 Go，可在桌面上用假 tailnet 测试 |
| `mobile/native/riftbind` | gomobile 绑定入口，只把 `internal/mobilenode` 包成 `Start/Stop` 和字符串接口（gomobile 不能直接绑定 internal 包） |
| `mobile/modules/rift-node` | Expo 原生模块（Kotlin），包装 AAR；iOS 留空 |
| `shared/` | 桌面和手机共用的纯 TS：协议类型、状态归约、事件补拉 |
| `mobile/src` | 加入、设备、任务列表、任务详情、新建任务；以画板为准 |
| `desktop/src` | “添加手机”二维码 |
| `Makefile` | `make mobile-native`（gomobile AAR）、`make mobile-apk`；不进 `make check` 和 CI |

### 3.5 安全

- 凭证不离开设备：手机只转发任务接口，Agent 在执行设备上运行。
- 令牌：设备凭证 0600、身份令牌和回环密钥只在内存；日志不打印令牌、加入码、密钥。
- 远程接口：手机以 `tag:rift-client` 访问 riftd，照常经 `auth.Remote`（M3 已允许该标签）；手机节点不在 tailnet 上监听任何端口。
- 回环接口：其他 App 也能连 `127.0.0.1`，所以每个请求都要带本次启动的随机密钥，比较用常量时间；只监听回环地址。
- 白名单：新建任务的工作目录由执行设备按白名单校验，手机只显示 `/v1/info` 给出的目录。
- 加入链接：`rift://join` 可能来自任何人（网页、聊天），所以打开链接只进加入页并显示服务端地址，用户点“加入”后才真正加入；已加入的手机不接受新的加入链接。
- 相机只用来扫二维码，不申请麦克风（`recordAudioAndroid: false`）。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 切到后台 | 事件流断开；回前台时先等 tailnet 恢复（最多 5 秒提示“正在重连”），再按 seq 补拉。原型 C 真机上回前台的第一个请求可能挂在旧连接上，所以手机节点转发时单次请求超时 3 秒并重试，不能一次等十几秒 |
| App 被系统杀掉 | 冷启动：自动上线（已加入），全量拉任务 |
| rift-server 不可用 | 沿用缓存的身份令牌和上次的设备列表直到令牌过期；过期后提示“连不上服务端” |
| 设备离线 | 设备页显示离线和最后在线；任务列表保留该设备已知的任务并标“设备离线” |
| 两端同时审批 | riftd 只接受第一次回复，第二次返回 409 并带上第一次的结果（M2 已实现），界面显示“已在其他设备上批准 / 拒绝” |
| 重复点击发送 | 消息带 `client_msg_id`，riftd 去重（M2 已有） |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| M4-1 | 服务端：手机加入码签发 client 标签、不出现在设备列表、旧请求缺省为设备 | 真实 rift-server + 假 Tailscale API | |
| M4-3/4 | mobilenode：无密钥 401、错密钥 401、转发带令牌、目录 | 假 tailnet 上起 riftd 和 mobilenode，经回环接口建任务、审批 | 真机 |
| M4-5~11 | 手机端 jest：状态归约、分组、审批状态、加入链接解析 | | 真机按发版清单走一遍 |
| M4-10 | 手机端：收到 409 时按返回的结果更新卡片 | 手机节点和本机 riftd 同时审批同一请求，只生效一次 | |
| M4-12 | 补拉：断开后按 seq 续拉、不重复 | | 真机锁屏 5 分钟 |
| M4-2 | 桌面：二维码内容 | | 桌面 e2e |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | M4 只做 Android，iOS 等有签名再做（里程碑原写 iOS 和 Android 都过发版清单） | 重要（改里程碑范围） | 负责人 2026-12-15 确认：M4 只做 Android | — |
| 2 | 手机内嵌 Go 节点 + 回环接口（带每次启动的随机密钥），JS 用和桌面相同的接口 | 重要（安全） | 负责人 2026-12-15 确认 | 0025 |
| 3 | Android release 签名密钥放哪里、APK 怎么分发（建议：密钥只在负责人电脑上，APK 作为 GitHub Release 附件） | 重要（凭证、外部服务） | 负责人 2026-12-15 确认：密钥只放在负责人电脑上，本地打包；CI 不签名 | 0026 |
| 4 | 加入码分种类，手机用 `tag:rift-client` 且不进设备列表 | 一般 | 自定：按 3.2 实现；字段新增，不升协议版本 | 0022 |
| 5 | 桌面和手机共用纯 TS 代码的方式 | 一般 | 自定：`shared/` 目录，桌面用相对路径、手机用 `@shared/*`（Metro `watchFolders`） | 0024 |
| 6 | gomobile 需要 `golang.org/x/mobile`；本机访问不到 golang.org | 一般 | 自定：只在 `make mobile-native` 里临时加入 go.mod（同原型做法），不进项目依赖；网络不通时用 `GOPROXY` 环境变量指定镜像 | 0027 |
| 7 | Android 上 tsnet 需要 `feature/androidbin`，并设置 `TS_LOGS_DIR`、`TMPDIR` | 一般 | 自定：按原型做法 | — |
| 8 | 扫码用什么 | 一般 | 自定：`expo-camera` 的 `CameraView`（Expo 官方包）；不用系统扫码器 `launchScanner`，它依赖 Google Play 服务，国内手机常没有 | — |
| 11 | release 版禁止明文 HTTP，JS 访问回环接口被拦 | 一般 | 自定：配置插件 `mobile/plugins/with-loopback-cleartext.js` 写网络安全配置，只对 `127.0.0.1`、`localhost` 放行明文，其他地址仍只能走 HTTPS；不全局打开 `usesCleartextTraffic`。模拟器真实加入测试服务器时发现（原型 C 的请求在 Kotlin 里发，没碰到） | — |
| 10 | 手机怎么读事件流 | 一般 | 自定：RN 的 fetch 不能边收边读，用 XHR 的 `onprogress` 增量读 SSE；SSE 解析和按任务记 seq 抽到 `shared/sse.ts`（`EventCursor`），桌面端 `stream.ts` 也改用它；3 秒内没有响应头就放弃重连（原型 C 的旧连接问题） | — |
| 9 | 加入码无效、过期、已用过要不要分开提示 | 一般 | 自定：服务端三者都回 401，不区分；手机统一提示“加入码无效或已过期（24 小时内有效，只能用一次）”，网络不通单独提示 | — |

## 6. 对长期文档的影响

- `docs/design/device-discovery.md`：手机加入方式（加入码种类、链接格式、二维码）。
- `docs/design/sharing-and-server.md`：`/v1/join-codes` 的种类参数。
- `docs/research/agent-integration.md`：原型 C 结论。
- `docs/design/testing.md`：发版清单的手机项。
- `AGENTS.md`：新目录 `internal/mobilenode`、`mobile/native`、`shared/`，新命令 `make mobile-native`、`make mobile-apk`。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-15 | 草稿 |
| 2026-12-15 | 负责人确认 M4 只做 Android（风险 #1） |
| 2026-12-15 | 负责人确认手机内嵌 Go 节点 + 带密钥的回环接口（风险 #2） |
| 2026-12-15 | 负责人确认签名密钥只放在负责人电脑上、本地打包（风险 #3） |
| 2026-12-15 | 加入和“是否已加入”从回环接口改到原生模块的 `start` / `joined`（加入前没有回环端口）；回环接口只剩设备列表和转发 |
| 2026-12-15 | 加入流程：链接只打开加入页、确认后才加入；扫码用 expo-camera（风险 #8）；加入失败的提示（风险 #9） |
| 2026-12-15 | 修复：没有任务的设备只回响应头、要等心跳才有响应体，手机端原来要收到响应体才算连上，3 秒后当成卡住反复重连；改为收到 200 响应头就算连上（“正在同步”在模拟器上一直不消失时发现） |
| 2026-12-15 | 安装包：`make mobile-apk`（`scripts/mobile-apk.sh`）只含 arm64；签名配置文件由 `RIFT_ANDROID_SIGNING` 指定、Gradle 运行时读取（配置插件 `with-release-signing`），脚本拒绝仓库内路径并检查不是调试签名，用法补在决策 0026；`versionCode` 由 `VERSION` 推出（决策 0028）；用临时测试密钥走通，正式密钥由负责人自己生成 |
| 2026-12-15 | 断线补拉：切到后台时主动断开各设备的事件流，回到前台按每个任务已知的最后 seq 立即重连（不等重试间隔，也不重放全量）；任意一台设备的事件流在重连时，任务列表标题下显示“正在同步…”，任务详情只在自己所在设备重连时显示；回前台后 5 秒内，切后台前在线的设备即使暂时被报离线也按在线处理（手机的 tailnet 还在重连，模拟器上实测会闪一下“设备离线”）；设备离线时保留它的事件流游标，重新上线后同样按 seq 续拉；冷启动仍全量拉 |
| 2026-12-15 | 新建任务：不做模型选择，和桌面一致（`model` 可省略，由 Agent 用默认模型），M4-11 的“模型”一项去掉；额度设备一栏固定为“同执行设备”，M5 再开放；工作目录经手机节点读执行设备的 `GET /v1/workdirs`，为空时提示在那台设备上运行 `riftd workdir add`；创建成功后直接进入任务详情 |
| 2026-12-15 | 审批卡片：有待审批请求时卡片替换输入框，显示命令/文件/网址、编辑的 diff（最多 20 行）、执行设备和工作目录；批准一次、本任务内总是允许（有建议前缀时）、带理由拒绝；409 时按返回的决定说明“已经在别处批准/拒绝了”，提示在卡片关闭后仍保留；`requestDetail` / `requestField` / `resolvedText` 放到 `shared/state.ts`；集成测试 `TestPhoneAndDesktopApproveOnce`（`-tags rifttest`，进程内手机节点 + 真实 riftd）验证同时审批只生效一次 |
| 2026-12-15 | 对话：详情页底部输入框，Agent 空闲时是继续对话、运行中是插话，运行中显示中断按钮；有待审批请求或设备离线时锁住输入（和桌面一致，先处理审批）；键盘弹出时整页上移 |
| 2026-12-15 | 任务详情：列表和详情共用一份任务状态（`TasksProvider`，每台设备一条事件流）；工具调用默认折叠，点开看编辑的 diff 或最后 40 行输出；`editDiff` 移到 `shared/state.ts`；详情页的审批按钮随 M4-10 审批卡片一起做，之前先提示回列表处理 |
| 2026-12-15 | 回环接口放行明文（风险 #11）；测试服务器升级到 0.1.1 后，模拟器真实加入、设备页、任务列表走通 |
| 2026-12-15 | 任务列表：事件流用 XHR + `shared/sse.ts`（风险 #10）；shared 里有了运行时代码，手机端 Jest `modulePaths` 和 Metro `nodeModulesPaths` 指向 `mobile/node_modules` 以解析 Babel 辅助函数 |
