# 设置页改版、设备设置与模型供应商 总体技术方案

> 更新：2026-12-17
> 状态：已完成（2026-12-17），第 1–7 步已实现；第 8 步远程更新（DS-4b）没做，等负责人单独确认
> 里程碑：[milestones.md](../product/milestones.md) 中 M4.5（账号与多设备）的补充功能 + M5-B（模型供应商）的改进
> 分方案：[device-rename.md](device-rename.md)、[device-settings.md](device-settings.md)、[provider-proxy-and-key-sync.md](provider-proxy-and-key-sync.md)；本文件讲整体和跨方案的部分，细节以分方案为准
> 界面稿：Artideck 画板 `settings-redesign`（方向 A、设备连接拓扑、第 2 轮单台设备）

## 1. 背景与目标

负责人 2026-12-17 提出的要求：

| # | 要求 | 落在哪 |
|---|---|---|
| 1 | 借用别的设备的模型时，Agent 不像在本地一样工作（找不到文件、环境变了、skills 不可用） | 模型供应商：Agent 一律在执行设备运行，模型请求转发 |
| 2 | 模型 API 密钥可以同步到远程设备；不要按钮，默认自动同步，使用方式默认转发，可手动改本机直连 | 模型供应商：自动同步密钥 |
| 3 | 设置页（设备、模型供应商、Agent 配置）重新设计，更好看 | 设置页改版，已选方向 A |
| 4 | 可以修改设备名 | 修改设备名 |
| 5 | 点开设备页可以修改那台设备的设置（模型供应商、移除项目、后台服务、对话文件夹，参考 Cindy 补充） | 设备设置 |
| 6 | 本机到其他设备的连接拓扑（直连 / Tailscale 中转 / 服务端中转） | 设备设置 DS-6 |
| 7 | 网页版和桌面端一致，能看到模型供应商和 Agent 配置 | 网页版一致 |
| 8 | 每次迭代把最新界面更新到总览画板，需求沟通另起画板 | 决策 0106（已写） |

演示（全部做完后）：在 Mac 上打开「设置 → 设备」，切到「拓扑」看到 gpu-box 点对点直连 16 ms → 点进 gpu-box，改名为「家里的 4090」，移除一个不用的项目，把对话文件夹改到 `/data/rift/chats`，看到智谱 glm“经 mbp 转发 · 这台已有密钥”并改成「本机直连」→ 在 gpu-box 的项目里新建任务，Claude Code 在 gpu-box 本机运行、能用项目里的 skills → 用浏览器登录网页版，「设置」里的设备、模型供应商、Agent 配置和桌面端一样。

## 2. 范围

| 部分 | 功能点 | 分方案 | 界面稿 | 决策 |
|---|---|---|---|---|
| 设置页改版 | 设置各页按方向 A 重画（设备、项目、Agent 配置、模型供应商等），只改界面 | 本文件第 6 节第 7 步 | `settings-redesign` 方向 A | — |
| 修改设备名 | DR-1～DR-5 | device-rename.md | 第 2 轮 `r2-other`、`r2-rename` | 0109 |
| 设备设置 | DS-1 远程移除项目、DS-2 设备页的供应商、DS-3 远程对话文件夹、DS-4a 后台服务信息、DS-5 远程终端开关、DS-6 连接拓扑 | device-settings.md | 第 2 轮 `r2-*`、`topo-graph` | 0111 |
| 远程更新 riftd（第二步） | DS-4b，只对安装脚本装的服务器 | device-settings.md | `r2-updating` | 0112 |
| 模型供应商 | PX-1～PX-3 转发、PX-4 自动同步密钥、PX-5 路由选项、PX-6 移除旧借用方式 | provider-proxy-and-key-sync.md | 方向 A 供应商页、第 2 轮供应商区块 | 0107、0108 |
| 网页版一致 | PX-7 供应商和 Agent 配置；设备页的远程接口对网页网关开放 | provider-proxy-and-key-sync.md、device-settings.md | 与桌面端相同 | 0110 |

### 不做的事

- 订阅（Claude Code 登录、agy 登录）跨设备共享：长期方向，走 Cindy 或 magpie 路线，届时另写方案（provider-proxy-and-key-sync.md“长期方向”）。
- 经某台设备中转连接 SSH 服务器：长期方向，已记入 milestones.md。
- 远程休眠、重启、网络唤醒（V1.1）；分享用量和额度上限（V1.1）；远程桌面。
- 手机端：不加改名、设备设置、供应商管理入口；显示的名字和路由跟着变。
- 网页版填写密钥、添加供应商：服务端不经手密钥（安全红线）。

## 3. 整体架构

```mermaid
flowchart LR
  subgraph 用户界面
    D[桌面端]
    W[网页版]
  end
  subgraph 服务端
    S[rift-server<br/>设备名 name_custom<br/>供应商元数据 + key_revision]
    G[网页网关<br/>身份 web-gateway]
  end
  subgraph 本机
    RA[本机 riftd]
  end
  subgraph 其他设备
    RB[gpu-box 的 riftd]
    CC[gpu-box 上的 Claude Code]
  end
  P[模型供应商]
  D -- 本地 socket --> RA
  W -- HTTPS 会话 --> G
  RA -- 设备凭证：改名、路由、元数据 --> S
  G -- 账号接口转发 --> S
  RA -- 设备代理 forwardable：设置、供应商读写 --> RB
  G -- 设备代理 forwardable --> RB
  RA <-- peerlink 双向 TLS：provider-key 推送 --> RB
  CC -- 127.0.0.1 令牌 --> RB
  RB -- peerlink：provider-relay --> RA
  RA -- 本机密钥 --> P
```

三条通道：

1. **界面 → 设备**：桌面端经本机 riftd 的设备代理、网页版经服务端网页网关、手机经手机节点，都走同一张转发白名单 `internal/devices.forwardable`，到达对方 riftd 后由 `auth.Remote` 判断身份。本次新增的设置和供应商接口都走这条；手机端没有入口，5.1 表里手机一列的 ✓ 就是因为这张表是共用的。
2. **设备 ↔ 设备**：只在 riftd 之间直接调用、不进转发白名单的接口：`/v1/provider-relay/...`（转发模型请求）和 `/v1/provider-key/...`（推送密钥）。经服务端中转时仍是端到端双向 TLS，服务端看不到内容。
3. **设备 / 网页 → 服务端**：设备名、供应商元数据和路由、`key_revision`；不含任何密钥。

## 4. 跨方案的变更汇总

### 4.1 协议（`internal/protocol`，`shared/types.ts` 同步；都只新增，`protocol.Version` 不变）

| 类型 | 新增 | 方案 |
|---|---|---|
| `RenameDeviceRequest` | `name` | DR |
| `ProviderConfig` | `key_revision`、`key_cleared` | PX-4 |
| `ProviderKeyPush` | `api_key`、`key_revision`、`base_url`（密钥保存时的服务地址；只在设备之间） | PX-4 |
| `Info` | `service`（`ServiceInfo`：`installed`、`managed_by`） | DS-4a |
| `Device` | `path_since`、`rtt_ms` | DS-6 |
| `DeviceSettings` | `relay_providers`、`remote_terminal`；和「技能和 MCP」的 `host_extensions`（决策 0114）合成一份（决策 0116） | DS-2、DS-5 |
| `UpdateStatus`（第二步） | 当前版本、最新版本、状态、原因 | DS-4b |

### 4.2 riftd 接口

| 接口 | 监听 | 谁能调 | 方案 |
|---|---|---|---|
| `DELETE /v1/workdirs` | 本地 + 远程（新） | 设备主人 | DS-1 |
| `GET/PUT /v1/chat-root` | 本地 + 远程（新） | 设备主人 | DS-3 |
| `GET/PUT /v1/device-settings` | 本地 + 远程（新接口）；`PUT` 只改发来的字段（决策 0116） | 设备主人 | DS-2、DS-5 |
| `PUT/DELETE /v1/providers/{id}`、`POST /v1/providers/test`、`POST /v1/providers/models`、`PUT /v1/providers/{id}/route` | 本地 + 远程（新） | 设备主人；远程不能带密钥字段 | PX-7 |
| `POST /v1/providers` | 只本地（不变） | 设备主人 | — |
| `POST /v1/provider-relay/{id}/v1/messages`（及 `count_tokens`） | 只远程（新） | 自己的电脑或服务器 | PX-1 |
| `PUT /v1/provider-key/{id}` | 只远程（新） | 自己的电脑或服务器 | PX-4 |
| `GET /v1/tasks/{id}/terminal` | 不变 | 远程时检查 `remote_terminal` | DS-5 |
| `GET/POST/DELETE /v1/update`（第二步） | 本地 + 远程 | 设备主人 | DS-4b |
| 执行设备本机入口 `127.0.0.1:随机端口` | 回环，不属于 riftd API | 持任务令牌的 Claude Code | PX-2 |

转发白名单 `forwardable` 新增：`DELETE /v1/workdirs`、`GET/PUT /v1/chat-root`、`GET/PUT /v1/device-settings`、PX-7 的五条；第二步加 `/v1/update`。账号转发白名单 `AccountForwardAllowed` 新增 `PATCH devices/{id}`（DR-4）。

### 4.3 服务端

| 变更 | 方案 |
|---|---|
| `devices` 表加 `name_custom INTEGER NOT NULL DEFAULT 0`；`PATCH /v1/devices/{id}`；`Register` 不覆盖改过的名字 | DR |
| `account_providers` 表加 `key_revision INTEGER NOT NULL DEFAULT 0`、`key_cleared INTEGER NOT NULL DEFAULT 0`；`PUT /v1/providers/{id}` 不允许版本回退 | PX-4 |

都是可逆的加列迁移；服务端仍不存任何密钥。

### 4.4 riftd 本地数据（`<数据目录>`，0600）

| 文件 | 内容 | 方案 |
|---|---|---|
| `provider-secrets.json` | 每条改为“密钥 + `key_revision`”，旧文件读成版本 0 | PX-4 |
| `provider-key-sync.json`（新） | 已确认推送成功的 `{供应商: {设备: 版本}}` | PX-4 |
| `device-settings.json`（新） | 转发开关、远程终端开关，和「技能和 MCP」的开关是同一份（决策 0116） | DS-2、DS-5 |
| `update.json`、`update/`（第二步） | 更新状态、下载临时文件 | DS-4b |

## 5. 安全

### 5.1 谁能做什么

| 能力 | 本地 socket | 自己的电脑 / 服务器 | 自己的手机 | 网页网关 | 被分享用户 | 代办请求 |
|---|---|---|---|---|---|---|
| 看供应商、改路由、测试、改名称 / 地址 / 模型、删除 | ✓ | ✓ | ✓ | ✓ | ✗ | ✗ |
| 添加供应商、填写或清除密钥 | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ |
| 接收同步的密钥 | — | ✓ | ✗ | ✗ | ✗ | ✗ |
| 经这台转发模型请求 | — | ✓（开关打开时） | ✗ | ✗ | ✗ | ✗ |
| 移除项目、改对话文件夹、改设备开关 | ✓ | ✓ | ✓ | ✓ | ✗ | ✗ |
| 打开终端 | ✓ | ✓（开关打开时） | ✓（同左） | ✓（同左） | ✗ | ✗ |
| 改设备名（经服务端） | ✓ | ✓ | ✓ | ✓ | ✗ | ✗ |
| 远程更新（第二步） | ✓ | ✓ | ✓ | ✓ | ✗ | ✗ |

“自己的电脑 / 服务器”的判断：`auth.Remote` 得到 `Owner && !Delegated`，且 `Device` 不是 `web-gateway`，且在设备目录里是 `Mine` 的 `computer` / `server`。

### 5.2 红线对照

- **OAuth 订阅**：本次不碰订阅路径；`CustomProvider=false` 不设 `ANTHROPIC_BASE_URL` 的单测保留。
- **服务端不存密钥**：只存 `key_revision`、`key_cleared`；密钥只在设备之间经 peerlink 传。
- **日志、SQLite、错误信息不含密钥**：转发和同步只记 id、版本号、状态码、耗时；新增“服务端库和 riftd 日志里找不到同步过的密钥”的测试。
- **对外接口默认拒绝**：所有新远程接口都经 `auth.Remote`，并按 5.1 收紧。
- **已知风险**：服务端被入侵、往账号里塞假设备时，密钥会被自动推给它（负责人已确认不要确认码，记入 0108）；同级风险下攻击者本来已能在设备上开终端。

## 6. 开发顺序

每一步单独提交、单独过 CI（决策 0069），做完一步能单独验收：

| 步 | 内容 | 依赖 |
|---|---|---|
| 1 | 协议和服务端：4.1 的新增字段（`UpdateStatus` 属第二步，到时再加），4.3 两组迁移，`PATCH /v1/devices/{id}` 和它的转发白名单（DR-1、DR-2、DR-4） | — |
| 2 | 改名 riftd 侧（DR-3，DR-4 里改名成功后刷新设备目录） | 1 |
| 3 | 转发（PX-1～PX-3、PX-6） | 1 |
| 4 | 自动同步密钥（PX-4）和路由选项（PX-5 的逻辑部分） | 3 |
| 5 | 设备设置 riftd 侧（DS-1、DS-3、DS-4a、DS-5、DS-6 数据、DS-2 转发开关） | 1 |
| 6 | 网页版一致（PX-7）：放开接口、网页版读写改走设备 | 4、5 |
| 7 | 界面：设置页按方向 A 改版；设备详情按第 2 轮（含改名 DR-5、供应商区块、拓扑）；桌面端和网页版一起；e2e 补齐 | 2、4、5、6 |
| 8 | 第二步：远程更新（DS-4b），另走确认和 CI | 7 |

收尾：按决策 0106 把定稿界面更新到总览画板 `design-overview`；写决策 0107～0111（第二步写 0112；哪个决策随实现它的那一步一起写，并给被取代的旧决策打上标记）；更新第 9 节列出的长期文档。

## 7. 测试策略

| 层 | 重点 |
|---|---|
| 单测 | 每个新远程接口的正常、出错、拒绝三类（尤其 5.1 每一格的 ✗）；`key_revision` 不回退；远程调用带密钥字段 400；派生路由不看本机密钥 |
| 集成测试（`test/integration`） | 两到三个 riftd + 假 tailnet + `fake-anthropic`：转发一轮、自动同步（离线后上线补推、改密钥跟随、清除全删）、远程移除项目、远程改对话文件夹、改名后重启不变；网页网关调接口拿不到密钥 |
| e2e（CI，决策 0074） | 设备页改名、改路由为本机直连、切拓扑；网页版供应商页和 Agent 配置能选供应商 |
| 人工 | 真机 Mac + Linux 服务器跑第 1 节演示 |

测试都不依赖网络和真实 Agent，用 `test/fake-agents/`、`test/fake-anthropic`。

## 8. 确认项汇总

| # | 问题 | 级别 | 结论 | 决策 |
|---|---|---|---|---|
| 1 | 供应商借用改为转发模型请求，Agent 在执行设备运行 | 重要 | 负责人确认 | 0107 |
| 2 | 密钥默认自动同步到自己的电脑和服务器，无按钮、无确认码；默认转发，可改本机直连 | 重要 | 负责人确认 | 0108 |
| 3 | 修改设备名，服务端为准 | 一般 | 负责人确认方案 | 0109 |
| 4 | 网页版供应商和 Agent 配置与桌面端一致（修改 0077、0103） | 重要 | 负责人要求；填写密钥仍只在桌面端 | 0110 |
| 5 | 在设备页修改其他设备的设置，移除项目可以远程做（取代 0105 的限制） | 重要 | 负责人确认 | 0111 |
| 6 | riftd 远程自更新拆成第二步，只对安装脚本装的服务器 | 重要 | 负责人确认 | 0112 |
| 7 | 设置页改版走方向 A；第 2 轮单台设备页 | 一般 | 负责人确认 | — |
| 8 | 拓扑只看本机视角、按参考图样式 | 一般 | 负责人确认 | 0111 |
| 9 | 界面统一收进总览画板，需求沟通另起画板 | 重要 | 负责人要求，已写 | 0106 |

分方案里标“自定”的一般确认项见各分方案第 5 节。

## 9. 对长期文档的影响

- `docs/design/accounts-and-devices.md`：设备名可改；设备页可改那台设备的设置；供应商任务的 Agent 在执行设备运行，密钥自动同步；网页版与桌面端一致。
- `docs/design/sharing-and-server.md`：服务端存 `name_custom`、`key_revision`，仍不存密钥。
- `docs/design/device-discovery.md`：心跳记往返耗时、连接方式开始时间。
- `docs/product/requirements.md` 第 7 节：模型供应商借用方式、网页版一致。
- `docs/product/milestones.md`：M4.5 补充、M5-B 改进。

## 10. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-17 | 初稿：汇总三份分方案和负责人当天的要求 |
| 2026-12-17 | 开工前按负责人的决定和代码核对调整：本次不考虑新旧版本兼容（旧版 rift-server、旧版 riftd 混用不处理）；`UpdateStatus` 挪到第二步；DR-4 的转发白名单随第 1 步做；`ProviderKeyPush` 带 `base_url`；转发白名单有三个使用方（桌面端、网页网关、手机节点）；`docs/README.md` 已登记；决策随实现它的那一步写 |
| 2026-12-17 | 第 1–7 步开发完成：手动启动的 riftd 报 `managed_by: manual`；拓扑只在桌面端，包含别人分享给你的设备和手机，线上的文字放在线的上方或下方；设备页的分享区保留完整的分享管理（没做“分享给 N 人 / 管理分享”的子页）；第 8 步远程更新没做，等负责人确认 |
| 2026-12-17 | 变基到 dev 后收尾：两份设备设置合成一份（决策 0116，0111、0114 的存储和接口部分被取代），第 4 章的三行已按此更新；拓扑节点整块都是点击区——svg 分组默认只在画了东西的地方接收点击，方块和文字之间是死角，Linux 上节点正中落在死角里，e2e 点不中 |
| 2026-12-18 | 部署到测试环境后排查出 Astra 加不进 tailnet：主机上的 mihomo 透明代理用虚构地址，而 tsnet 默认把连接绑到物理网卡，连不上 Tailscale 的控制服务器，设备静默退回服务端中转。按负责人决定，riftd 里的 tsnet 改为按系统路由走（决策 0119） |
