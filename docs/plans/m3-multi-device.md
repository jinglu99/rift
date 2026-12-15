# M3 多设备 技术方案

> 更新：2026-12-15
> 状态：已完成（Docker 镜像、rift-server 正式部署位置和 HTTPS 推迟到 M7）
> 里程碑：[milestones.md](../product/milestones.md) 中的 M3

## 1. 目标与演示场景

管理员自己的多台设备经 tailnet 互相发现，桌面端能选另一台设备作为执行设备跑任务。本迭代只有一个用户（管理员），邀请别人和分享规则在 M6。

演示：部署 rift-server → `rift-server init` 打印第一条加入命令 → 在 Mac 上运行它，Mac 加入 tailnet → 桌面端“添加设备”复制一条新的加入命令 → 在 Linux 服务器上运行 → 几秒内 Mac 桌面端的设备列表出现这台服务器，显示在线、CPU、内存、Agent 状态 → 新建任务选它作为执行设备 → 在 Mac 上看到流式输出并批准一次命令 → 服务器关机后列表显示“离线 · 最后在线 x 分钟前”。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| M3-0 | tsnet 验证（M1-A5～A7） | D1、D2、D4 | 按 m1-prototypes.md 第 2 节的方法验证：与官方客户端共存；OAuth 签发的标签密钥加入后直接带 `tag:rift-device`；grants 规则下 7443 通、其他端口不通。结论写回 m1 方案和 agent-integration.md |
| M3-1 | rift-server 存储与签名密钥 | — | SQLite（modernc）存用户、设备、加入码；首次启动生成 Ed25519 签名密钥，私钥文件权限 0600；`GET /v1/pubkey` 返回公钥 |
| M3-2 | 管理员初始化 | — | `rift-server init --admin <名字>` 创建管理员并打印一条加入命令；已初始化时再运行只打印新的加入命令，不重复建用户 |
| M3-3 | 加入码与设备登记 | F1 | 加入码一次性、24 小时有效、只存哈希；`riftd up --join <服务端地址>#<加入码>` 用它换到：tailnet 加入密钥、设备凭证、服务端公钥；tsnet 上线后用设备凭证登记 StableNodeID、名称、平台；过期、用过、伪造的加入码都被拒绝，且不消耗 Tailscale 密钥 |
| M3-4 | Tailscale 加入密钥 | F1 | 服务端用 OAuth client 换 API 令牌，签发一次性、预授权、带 `tag:rift-device`、1 小时过期的密钥；Tailscale API 出错时加入失败并给出中文原因，加入码不作废 |
| M3-5 | 自动写入 tailnet 访问规则 | D4 | 服务端启动时读取 ACL，只增改 Rift 的 `tagOwners` 条目和带 Rift 标记的 grant，其余原样保留；用 `If-Match` 防并发覆盖；每 10 分钟检查一次，被改动就补回 |
| M3-6 | 身份令牌 | F9a | 服务端用私钥签发 1 小时的身份令牌，内容：用户 ID、设备 StableNodeID、签发和过期时间；riftd 在过期前一半时间续期；服务端不可用时沿用到过期 |
| M3-7 | riftd 加入 tailnet | F1 | `internal/tailnet` 用 tsnet 加入，状态目录 `~/.rift/tailnet/`，重启后不需要再加入；在 tailnet 地址监听 7443，所有请求经 `auth.Remote` |
| M3-8 | 远程鉴权 | F9a | `auth.Remote` 依次检查：WhoIs 带 `tag:rift-device` 或 `tag:rift-client`；令牌验签通过、未过期；令牌绑定的设备 ID 等于 WhoIs 查到的；令牌里的用户是本设备主人（M3 只允许主人，M6 再加分享规则）。任何一步不通过返回 403，响应不区分原因 |
| M3-9 | 发现与设备目录 | F1a、F4 | 订阅 tailnet 成员变化，与服务端“我能用的设备”取交集；新设备握手 `GET /v1/info`；离线标记、保留最后在线时间；在线设备每 60 秒心跳刷新负载；`GET /v1/devices` 返回目录（含本机） |
| M3-10 | `/v1/info` 补全 | F4 | 返回 device_id、name、platform、Agent 状态、请求者可用的工作目录、负载（CPU、内存、磁盘、运行中任务数） |
| M3-11 | 转发到其他设备 | F22 | 本地 API `/v1/devices/{id}/...` 把任务相关接口（建任务、发消息、审批、中断、权限、事件流）转发到目标设备，自动带上本机身份令牌；目标离线返回 502 和中文提示 |
| M3-12 | 部署 | F2 | `riftd service install` 注册后台服务并启动：macOS 写 launchd plist，Linux 写 systemd 用户服务（建议非 root 用户）；Linux 一行安装脚本只下载二进制再调用它；Docker 镜像（riftd 和 rift-server 各一个），文档写清挂载目录和 Agent 登录状态 |
| M3-13 | 桌面端设备管理 | F25 | 设备页：在线状态、最后在线、CPU / 内存 / 磁盘、运行中任务数、Agent 版本和登录状态；“添加设备”向服务端要一条加入命令并可复制；以画板为准 |
| M3-14 | 桌面端选择执行设备 | F24 | 新建任务的“执行设备”列出目录里在线的设备；任务列表合并各设备的任务并标出设备名；事件流经本机 riftd 转发 |

### 不做的事

- 邀请其他用户、分享规则、多人（M6）；手机加入（M4）；借用额度（M5）；Windows（M6）。
- 安装包和自动更新（M7）；服务端推送。
- 设备改名界面（只在加入时用 `--name`）。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant C as 新设备 riftd
  participant S as rift-server
  participant T as Tailscale API
  participant P as 已有设备 riftd
  C->>S: POST /v1/join {code}
  S->>T: 签发带标签的一次性密钥
  S-->>C: authkey + 设备凭证 + 服务端公钥
  C->>C: tsnet 加入 tailnet
  C->>S: POST /v1/devices/register {node_id, name, platform}（设备凭证）
  C->>S: POST /v1/token（设备凭证）→ 身份令牌
  P->>P: 成员变化：出现带 tag:rift-device 的新成员
  P->>S: GET /v1/devices（设备凭证）→ 包含新设备
  P->>C: GET /v1/info（身份令牌）→ WhoIs + 验签 + 主人检查
  P-->>P: 写入设备目录
```

### 3.2 协议和接口变更

`internal/protocol` 新增（都是新增字段或新类型，不改旧字段，`protocol.Version` 不变）：

- `JoinRequest{code}`、`JoinResponse{auth_key, device_credential, server_pubkey, user_id, user_name}`
- `RegisterDeviceRequest{node_id, name, platform}`
- `TokenResponse{token, expires_at}`
- `ServerDevice{device_id, name, owner_id, platform, registered_at}`
- `Device{info: Info, online, last_seen, local, error}`（riftd 目录项）
- `JoinCommandResponse{command, expires_at}`

rift-server 接口（HTTPS；设备凭证放 `Authorization: Bearer`）：

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| GET | `/healthz` | 无 | 已有 |
| GET | `/v1/pubkey` | 无 | Ed25519 公钥（base64） |
| POST | `/v1/join` | 加入码 | 换 authkey、设备凭证；加入码错误、过期、已用一律 401 |
| POST | `/v1/devices/register` | 设备凭证 | 登记或更新 StableNodeID；同一 node_id 已属于别人返回 409 |
| POST | `/v1/token` | 设备凭证 | 签发身份令牌；设备未登记返回 409 |
| GET | `/v1/devices` | 设备凭证 | 我能用的设备（M3：自己的） |
| POST | `/v1/join-codes` | 设备凭证 | 为同一用户签发新加入码，返回完整加入命令 |

riftd 新增本地接口：`GET /v1/devices`、`POST /v1/devices/join-command`（向服务端要命令）、`/v1/devices/{id}/v1/...` 转发。M3 之后又加了只在本地 socket 上的 `POST /v1/join`（运行中加入，见 device-discovery.md 3.7、决策 0030）。tailnet 监听：`GET /v1/info` 和任务接口，全部经 `auth.Remote`。

身份令牌格式：`base64url(payload).base64url(ed25519 签名)`，payload 为 JSON `{"uid","dev","iat","exp"}`。用标准库实现，不引入 JWT 库。请求头 `Authorization: Rift <token>`。

`desktop/src/types.ts` 同步新增类型。

### 3.3 数据存储

rift-server（`/var/lib/rift-server/server.db`，迁移方式同 riftd）：

- `users(id, name, is_admin, created_at)`
- `devices(node_id PK, user_id, name, platform, credential_hash, registered_at, last_seen)`
- `join_codes(hash PK, user_id, expires_at, used_at)`
- 签名私钥、Tailscale OAuth client secret 只在文件或环境变量里，不进数据库，不写日志。

riftd：

- `~/.rift/identity.json`（0600）：服务端地址、设备凭证、服务端公钥。凭证不进 SQLite、不写日志。
- `~/.rift/tailnet/`：tsnet 状态目录（0700）。
- 设备目录只放内存：riftd 启动后几秒内由发现重新建立，不需要持久化（原计划的 SQLite 表取消，“最后在线”只在 riftd 运行期间有效）。
- 身份令牌只在内存里。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/server` | rift-server：存储、加入码、设备登记、令牌签发、ACL 维护 |
| `internal/server/tsapi` | Tailscale API 客户端（OAuth 换令牌、签发密钥、读写 ACL）。单独一个子包，方便测试时换成假的 HTTP 服务 |
| `internal/token` | 令牌编码、签名、校验。服务端和 riftd 都要用，放 `server` 或 `auth` 会造成依赖方向别扭 |
| `internal/tailnet` | tsnet 接入；对外暴露 `Network` 接口（`Listen`、`Dial`、`WhoIs`、`Peers`、`Watch`），另有只在测试构建里存在的假实现 |
| `internal/serverclient` | join、register、token 续期、devices、join-codes |
| `internal/auth` | `Remote` 实现 3.5 的四步检查 |
| `internal/discovery` | 成员变化 + 服务端设备列表取交集、握手、心跳 |
| `internal/devices` | 设备目录（SQLite）、`/v1/devices`、转发 |
| `internal/api` | 挂载新接口；`/v1/info` 补全 |
| `cmd/riftd` | `--join`、`--name`、`service install/uninstall` |
| `cmd/rift-server` | `init`、`serve`；读取 OAuth client 的环境变量 |
| `internal/service` | 生成 launchd plist 和 systemd unit 并注册（新包，已登记到 AGENTS.md） |
| `deploy/` | 一行安装脚本 `install.sh`、Dockerfile（登记到 AGENTS.md 目录表） |
| `desktop/src` | 设备页、添加设备、新建任务选设备、按设备合并任务和事件流 |

### 3.4.1 一行安装与发布

下载来源用 GitHub Releases（负责人 2026-12-15 确认，决策 0020）。

- 发布：推送 `v<版本>` 标签后，GitHub Actions 运行 `make release`，把 `riftd`、`rift-server`（linux-amd64、linux-arm64、darwin-arm64）、`install.sh` 和 `SHA256SUMS` 上传到同名 Release。资源名为 `riftd-<系统>-<架构>`。
- 加入命令改为一行安装：`curl -fsSL <下载地址>/install.sh | sh -s -- --join '<服务端地址>#<加入码>'`。下载地址默认是 rift-server 自己版本对应的 Release（`https://github.com/jinglu99/rift/releases/download/v<版本>`），开发版用 `latest`，可用 `--download-url` 改。这样新设备装的 riftd 和服务端同一版本。
- `install.sh`（POSIX sh，Linux 和 macOS 通用）：识别系统和架构 → 下载 riftd 和 `SHA256SUMS` → 校验通过才放到 `~/.local/bin/riftd` → 有 `--join` 时运行 `riftd join` → 运行 `riftd service install`。以 root 运行时只提示建议用普通用户，不拒绝。已加入的设备重跑脚本（不带 `--join`）就是升级：替换二进制并重启服务。
- 新增 `riftd join <服务端地址>#<加入码> [--name 设备名]`：完成加入、接入 tailnet、登记后退出，不常驻；`riftd up --join` 保留。
- 环境变量 `RIFT_DOWNLOAD_URL`、`RIFT_INSTALL_DIR`、`RIFT_NO_SERVICE` 只用于测试和 Docker，不写进用户文档。

### 3.5 安全

- 凭证不离开设备：本迭代不涉及 Agent 凭证的传输；转发的只是任务接口，Agent 仍在执行设备本地运行。
- 令牌和凭证：加入码、设备凭证只存哈希（服务端）或 0600 文件（riftd）；日志里只打印设备名和 node_id；错误信息不带令牌原文。有测试检查日志输出里不出现令牌。
- 远程接口：tailnet 监听器只挂一个 handler，外面套 `auth.Remote`；新加的远程路由在 `auth_test` 的“默认拒绝”表里登记。转发时本机 riftd 带的是自己的身份令牌，远端照常做四步检查。
- 白名单：远程建任务仍走执行设备的工作目录白名单；`/v1/info` 只返回请求者可用的目录（M3 只有主人，返回全部）。
- 服务端 OAuth client 有改访问规则的权限：secret 只从环境变量或 0600 文件读，部署文档写明。
- 安装脚本只经 HTTPS 下载，校验 `SHA256SUMS` 不通过就不安装；加入码只作为参数传给 `riftd join`，脚本不写进文件或日志。校验和与二进制来自同一 Release，防的是下载损坏和换包不全，防不了 Release 本身被篡改（签名留到 M7 安装包时一起考虑）。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 服务端不可用 | 已加入的设备沿用缓存的目录和令牌，直到令牌过期；之后远程请求失败，界面提示“连不上服务端” |
| 令牌过期 / 时钟偏差 | 校验时允许 2 分钟偏差；续期失败每 30 秒重试 |
| 设备离线 | 目录标离线、保留最后在线时间；转发请求返回 502“这台设备现在离线” |
| 加入时 Tailscale API 失败 | 加入码不作废，可以重试 |
| 同一 node_id 重复登记 | 同一用户：更新名称；其他用户：409 |
| 转发的 SSE 断开 | 本机 riftd 对每台远程设备维持一条事件流，按 seq 补拉，规则同 M2 |
| 远端 riftd 协议版本不同 | 目录里标记“需要升级”，不转发 |

## 4. 测试计划

tailnet 用假实现：`internal/tailnet/fake`，只在 `-tags rifttest` 时编译进 riftd。每台假设备在共享目录里有一个 unix socket，连接时先写入调用方的 node_id 和标签，`WhoIs` 就读这个值；成员列表来自同一目录下的 JSON 文件。正式构建里不存在这段代码，所以不能被用来伪造身份。Tailscale API 用 `httptest` 假服务。

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| M3-0 | | | 人工按 m1 方案验证；结果见 agent-integration.md 7.4 |
| M3-1/2 | 迁移；私钥文件权限；重复 init 不重复建用户 | `rift-server init` 打印命令 | |
| M3-3/4 | 加入码一次性、过期、伪造；Tailscale API 出错不作废加入码；只存哈希 | 真实 rift-server + 假 Tailscale API + 两个 riftd（假 tailnet）完成加入 | |
| M3-5 | 合并 ACL：保留无关规则、补回被删条目、`If-Match` 冲突重试 | | 人工在真实 tailnet 上看一遍 |
| M3-6 | 签发和校验；过期；篡改 payload；换公钥；时钟偏差 | | |
| M3-8 | 无标签、令牌过期、设备 ID 不符、伪造签名、不是主人，全部 403 且响应相同 | 设备 B 用 A 的令牌访问 C 被拒 | |
| M3-9 | 取交集、上下线、删除、心跳 | 设备 B 上线后 A 的目录 10 秒内出现 B；B 停止后标离线 | |
| M3-11 | 转发路径解析、离线 502、只转发白名单内的路径 | 经 A 在 B 上建任务、审批、事件流补拉 | e2e：设备页、选另一台设备跑任务 |
| M3-12 | 生成的 plist / unit 内容 | 安装脚本：从本地假 Release 下载、校验和不符时不安装、带 `--join` 加入后能上线；`riftd join` 加入后 `riftd up` 直接上线 | 人工：Mac 和 Linux 各装一次（2026-12-15 已通过）；发布后用一行命令在测试服务器上重装一次 |
| M3-13/14 | 状态归约：多设备任务合并、离线显示 | | e2e + 对照画板 |

发版清单里的“两台真实设备经 tailnet 互相发现”第一次人工通过。（2026-12-15 已通过：三台真实设备互相发现，桌面端在开发机上选测试服务器为执行设备，新建任务、审批、完成）

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | tsnet 验证和演示需要负责人的 Tailscale 账号、带“修改访问规则”和“签发密钥”权限的 OAuth client、一台 Linux 服务器 | 重要（外部账号） | 负责人确认（2026-12-14）：先只做本地能验证的部分；同日负责人提供了测试服务器 192.168.0.8、测试 Mac 192.168.2.6 和 OAuth client（凭证只存在测试服务器的 `~/.rift-test/ts-oauth.env`），改为连真实 Tailscale 一起测。访问规则已先备份 | 0017 |
| 2 | rift-server 部署在哪里、用什么域名和 HTTPS 证书 | 重要（外部服务和费用） | 负责人确认（2026-12-15）：推迟到 M7；M3 期间 rift-server 在测试服务器上以 HTTP 运行 | — |
| 3 | Linux 安装脚本从哪里下载二进制（如 GitHub Releases） | 重要（外部服务） | 负责人确认（2026-12-15）：用 GitHub Releases；rift-server 的正式部署位置和 HTTPS 另行告知 | 0020 |
| 4 | 新增依赖 `tailscale.com`（tsnet），依赖很多 | 重要（重量级依赖） | 需求文档已定使用 tsnet，不再单独确认 | — |
| 5 | 身份令牌用自定义的 Ed25519 紧凑格式，不用 JWT 库 | 一般 | 自定：标准库实现，字段少，避免 JWT 的算法混淆问题 | 0013 |
| 6 | tailnet 假实现用构建标签隔离 | 一般 | 自定：`-tags rifttest`，正式构建不含 | 0014 |
| 7 | 第一个用户（管理员）的设备如何加入：`rift-server init` 打印加入命令；后续设备由已加入的设备签发加入命令（代替设计文档中的手机扫码，手机在 M4） | 一般 | 自定；M4 加上扫码确认 | 0015 |
| 10 | Tailscale 的访问规则文件是 HuJSON（可带注释），经 API 以 JSON 读出再写回会丢掉注释和格式 | 重要（会改动负责人的 tailnet 配置） | 改用 HuJSON 补丁，只加缺少的 Rift 条目，注释和其他内容保留；对负责人真实规则文件离线试算确认 | 0018 |
| 8 | 新增 `internal/token`、`internal/server/tsapi`、`deploy/` | 一般 | 自定，理由见 3.4 | — |
| 11 | OAuth 凭证签发的密钥必须带上凭证的全部标签，只签设备密钥被拒 | 重要（改动已定的访问规则） | 负责人确认（2026-12-15）：加管理标签 `tag:rift-server` 挂在凭证上，管理另外两个标签 | 0019 |
| 9 | F8（agy 接入）排期 | 重要（里程碑范围） | 负责人确认（2026-12-15）：放进 M5 | — |
| 12 | Docker 镜像要在测试服务器上构建，账号没有 Docker 权限 | 重要（改动负责人的机器） | 负责人确认（2026-12-15）：Docker 镜像推迟到 M7 | — |
| 13 | 与官方 Tailscale 客户端共存（M1-A5） | 重要（在负责人机器上装软件、加入 tailnet） | 负责人确认（2026-12-15）：先不测，记为未验证 | — |

## 6. 对长期文档的影响

- `docs/design/device-discovery.md`：M3 用“已加入设备签发加入命令”代替扫码；令牌格式；假 tailnet
- `docs/design/sharing-and-server.md`：服务端接口表、数据表
- `docs/design/testing.md`：假 tailnet、假 Tailscale API、多设备集成测试
- `docs/research/agent-integration.md`、`docs/plans/m1-prototypes.md`：A5～A7 结论
- `AGENTS.md`：目录表加 `internal/token`、`deploy/`
- `docs/decisions/`：第 5 节新增的记录

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-14 | 草稿 |
| 2026-12-14 | 负责人确认先只做本地能验证的部分；部署位置、下载来源随之推迟 |
| 2026-12-14 | 第 5 节新增第 10 项：写回访问规则可能丢掉注释 |
| 2026-12-14 | M3-12：Linux 的 systemd 注册也放进 `riftd service install`（以后的安装脚本只负责下载二进制再调用它），两边共用 `internal/service`；加 `--dry-run` 便于查看和测试。一行安装脚本（需要下载来源）和 Docker 镜像（本机没有 docker 无法验证）随第一阶段推迟 |
| 2026-12-14 | M3-13 第一阶段：设备页显示我的设备（在线状态、最后在线、CPU / 内存 / 磁盘、运行中任务数、Agent 版本和登录状态）和“添加设备”（生成并复制加入命令，提示加入后运行 `riftd service install`）。画板里的 tailnet 地址、分享设置、“别人分享给我”、一行安装命令和子网服务器不在本阶段：协议里没有地址字段，分享在 M6，安装脚本随下载来源推迟，子网服务器在 V1.1 |
| 2026-12-14 | 设备目录改为只放内存，不建 SQLite 表：可随时重建，持久化只多出跨重启的“最后在线”时间，不值得一张表和迁移 |
| 2026-12-14 | M3-14：桌面端主进程用 `StreamHub` 为本机和每台在线的其他设备各开一条事件流（远程的经本机 riftd 的 `/v1/devices/{id}/events` 转发），任务按“设备/任务 ID”区分；新建任务的执行设备只列在线设备，工作目录按所选设备实时读取，只有本机能在这里添加目录 |
| 2026-12-14 | M3-7：真实实现放在 `internal/tailnet/ts`（tsnet，关闭日志上传），用 tailscale.com 的 testcontrol 在进程内测试；访问规则改为 HuJSON 补丁写入。依赖 tailscale.com v1.106.5，Go 版本随之升到 1.27.4 |
| 2026-12-15 | 真实 Tailscale 联调：签发设备密钥被拒，改为凭证只挂 `tag:rift-server` 并由它管理另外两个标签；rift-server 启动时先同步写访问规则；假 Tailscale API 按真实规则检查签发 |
| 2026-12-15 | 真实 Tailscale 联调发现两个问题并修复：对方 riftd 重启后第一个转发的写请求复用旧连接失败（写请求改为不复用连接）；新设备白名单为空时 riftd 返回 `null`，桌面端新建任务白屏（改为返回 `[]`）。M3-0 结果写进 agent-integration.md 7.4：A6、A7 通过，A5 与官方客户端共存因测试机没装官方客户端未验证 |
| 2026-12-15 | M3-12 人工验证：测试 Mac 上 `riftd service install` 后由 launchd 运行，强制结束后自动拉起；测试服务器上由 systemd 用户服务运行，强制结束后自动拉起，执行提示的 `loginctl enable-linger` 后未登录也常驻 |
| 2026-12-15 | 负责人确认：安装脚本从 GitHub Releases 下载（新增 3.4.1）；Docker 镜像在测试服务器上验证；在测试 Mac 上验证与官方客户端共存；F8 放进 M5 |
| 2026-12-15 | M3-12 一行安装：新增 `riftd join`、`deploy/install.sh`、`make release` 和发布工作流；rift-server 的加入命令改为一行安装命令，桌面端“添加设备”说明随之简化；Linux 重装服务改为 restart 以便升级生效。与官方客户端共存负责人决定先不测。已知限制：不带 `--name` 重跑脚本升级时设备名回到主机名 |
| 2026-12-15 | 新增 `riftd workdir list|add|remove`：Linux 服务器和容器里没有桌面端，主人经本地 socket 管理工作目录（决策 0021） |
| 2026-12-15 | Docker 镜像推迟到 M7（负责人确认）。草稿思路留给 M7：用 `make dist` 的静态二进制，riftd 镜像基于 node 装 Claude Code、以非 root 用户运行，`CLAUDE_CONFIG_DIR` 指到单独的卷，入口脚本有 `RIFT_JOIN` 时先 `riftd join`；工作目录用 `riftd workdir` 添加。首个 Release v0.1.0 已推送 |
| 2026-12-15 | v0.1.0 发布验证：GitHub Actions 生成 Release（9 个文件）。测试 Mac 上用真实一行命令升级成功下载并校验，但服务已加载时 `launchctl bootstrap` 紧跟 bootout 会报错 5，已改为重试等待旧进程退出并在测试 Mac 上验证；v0.1.0 的安装脚本在 macOS 升级时仍有这个问题，下个版本修复。测试服务器访问 GitHub 下载不稳定（网络原因），未能在那台机器上用真实一行命令验证 |
| 2026-12-15 | 发布 v0.1.1，带上 macOS 升级修复。负责人确认 rift-server 的正式部署位置和 HTTPS 推迟到 M7，M3 收尾 |
| 2026-12-15 | 桌面端体验反馈 2：新增本地接口 `POST /v1/join`，riftd 运行中加入服务端，不用重启（决策 0030） |
