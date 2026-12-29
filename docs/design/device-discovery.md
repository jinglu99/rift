# 设备自动发现与零配置组网

> 更新：2026-12-17（3.6 节补充连接方式开始时间和往返耗时；2026-12-15 标注被 relay-and-connectivity.md 取代的部分；此前已按多人分享方案改写，服务端设计见 [sharing-and-server.md](./sharing-and-server.md)；子网服务器见 [subnet-devices.md](./subnet-devices.md)）
> **Tailscale 已停用（2026-12-24，决策 0157）**：设备经服务端发现和中转，本文的 tailnet 部分暂不适用。
> **部分已被取代（2026-12-15）**：第 1 节的设计原则和 3.2–3.6 节（tailnet 是唯一的连接层、鉴权第一关是 tailnet 标签、设备目录取 tailnet 与服务端的交集）已被 [relay-and-connectivity.md](./relay-and-connectivity.md) 取代：设备之间先试 tsnet、不通经服务端中转；每条连接跑 TLS 1.3 双向认证，鉴权第一关是对端公钥和令牌里的公钥哈希；设备目录以服务端为准；tsnet 和访问规则只在服务端配了 Tailscale 凭证时存在（决策 0047–0051）。登录和加入部分另见 accounts-and-devices.md。下面正文保留作历史。
> 目标：一台设备加入之后，自动发现并连上其他设备；不需要在任何设备上手动填写其他设备的地址、端口或密钥。

## 1. 设计原则

> 已被取代，见 [relay-and-connectivity.md](./relay-and-connectivity.md) 第 3 节。

- **tailnet 负责“怎么连”**：地址分配、NAT 穿透、中继兜底、加密，全部由 tailnet 完成。我们不保存任何 IP 或端口配置。
- **服务端负责“谁能用哪台”**：设备归属和分享规则存在 Rift 服务端；tailnet 只区分“是不是 Rift 的设备”。
- **riftd 负责“连谁”**：从 tailnet 成员列表里识别出 Rift 设备，再结合服务端给的“我能用哪些设备”，向它们询问名称和能力。
- **每个请求都校验身份**：tailnet 标签 + 服务端签发的身份令牌，两者都对才放行。

## 2. 整体流程

```
用户点邀请链接 / 安装包扫码
   │ ① 服务端签发一次性加入密钥，设备以标签身份加入 tailnet，并在服务端登记“这台设备属于谁”
   ▼
riftd 和手机订阅 tailnet 成员变化（WatchIPNBus），同时从服务端拉取“我能用的设备”
   │ ② 两份结果取交集
   ▼
向这些设备的固定端口发起握手：GET /v1/info（带身份令牌）
   │ ③ 写入本机设备目录
   ▼
之后按需直连：任务、事件流
```

## 3. 各环节设计

### 3.1 加入 tailnet：由服务端签发密钥

> **已被取代（2026-12-15）**：登录、加入、身份和分享的现行设计见 [accounts-and-devices.md](accounts-and-devices.md) 第 4.3、5.6 节和决策 0061，本节只保留作历史记录。

| 设备 | 加入方式 |
|---|---|
| 电脑（macOS / Windows） | 双击安装包，安装后自动打开邀请页，用已登录的手机扫码确认；服务端签发一次性标签密钥，riftd 以 `tag:rift-device` 加入 |
| 服务器（Linux / Docker） | `riftd up`，终端打印二维码，用已登录的手机扫码确认；或在桌面端“添加设备”页复制一条带一次性密钥的一行安装命令（24 小时有效）：`curl -fsSL <Release 地址>/install.sh | sh -s -- --join '<服务端地址>#<加入码>'`，下载 riftd、校验、加入并注册后台服务（决策 0020） |
| 手机 App | 在桌面端“添加手机”拿到一次性链接 `rift://join?server=<服务端地址>&code=<加入码>`（24 小时有效），App 以 `tag:rift-client` 加入；手机不出现在设备列表里（决策 0022）；不需要 Tailscale 账号 |
| 桌面端 | 不单独加入 tailnet，只连本机 riftd |

加入成功后，riftd / App 用邀请时拿到的令牌向服务端登记自己的 tailnet 设备 ID（StableNodeID），服务端记下“这台设备属于谁”。

为什么都用标签身份：
- 带标签的设备默认**不会过期**，服务器上不用每 180 天重新登录。
- 用户不需要 Tailscale 账号，也不占你的 Tailscale 用户名额。

### 3.2 tailnet 访问规则（服务端自动写入）

> 只在服务端配了 Tailscale 凭证时适用（决策 0047）。

由 Rift 服务端通过 Tailscale API 自动写入并维护（已定），用户不用手动操作。示意：

```jsonc
{
  "tagOwners": {
    // 只挂在 rift-server 的 OAuth 凭证上，不挂在任何设备上
    "tag:rift-server": ["autogroup:admin"],
    "tag:rift-device": ["autogroup:admin", "tag:rift-server"],
    "tag:rift-client": ["autogroup:admin", "tag:rift-server"]
  },
  "grants": [
    // 手机和所有 riftd 都能访问 riftd 的端口；其余端口一律不通
    { "src": ["tag:rift-client", "tag:rift-device"], "dst": ["tag:rift-device"], "ip": ["tcp:7443"] }
    // 有子网服务器时，追加对应网段的 7443 / 22 端口（见 subnet-devices.md）
  ]
}
```

Tailscale 要求 OAuth 凭证签发的密钥带上凭证的全部标签，或只带被凭证标签管理的标签，所以 rift-server 的 OAuth 凭证只挂 `tag:rift-server`，由它管理另外两个标签，才能分别签发设备和手机的密钥（决策 0019）。服务端只补上缺少的管理者，管理员加的其他管理者保留；启动时先同步写一次再开始接受加入请求。

Rift 的设备在 tailnet 上只提供 7443：riftd 内嵌的 tsnet 成员只提供它自己监听的端口，即使管理员保留了放行全部的规则（Tailscale 默认就有），从 tailnet 也连不到这台机器上的其他服务（2026-12-15 实测）。grants 只是在规则收紧的 tailnet 里让 7443 能通。某个用户能不能用某台设备，由 3.5 的应用层校验决定。

### 3.3 发现：监听成员变化，而不是定期扫描

> 已被取代：设备目录以服务端为准，tailnet 成员列表只用来判断能不能走 tsnet（relay-and-connectivity.md 第 7 节，决策 0051）。

- 每个 riftd 和手机 App 订阅 `WatchIPNBus`，从 `Status().Peer` 中筛选出 `Tags` 包含 `tag:rift-device` 的成员。
- 同时从服务端拉取“我能用的设备”（自己的设备 + 别人分享给我的设备 + 子网服务器），分享规则变化时服务端通知客户端重新拉取。
- 两份结果取交集，与本机目录对比：
  - 新出现 → 发起握手（3.4）
  - `Online` 变成 false → 标记为离线，保留记录
  - 从成员列表删除，或分享被取消 → 从目录移除
- 兜底：每 60 秒对在线设备做一次 `/v1/info` 心跳，刷新负载和 Agent 登录状态。一台设备刚连不上、拒绝了请求或刚被服务端标为离线时不等 60 秒：1、2、4、8 秒后再试，之后每 10 秒一次，满 1 分钟恢复成 60 秒一次（连接断了的设备一分钟内会自己连回来，决策 0244；刚重新登录的设备，要等对方取到新的信任快照才会被接受，决策 0159）。

### 3.4 握手：固定端口 + 自描述接口

> 部分已被取代：7443 上先做 TLS 1.3 双向握手；`device_id` 是服务端设备 ID（relay-and-connectivity.md 第 5、9 节）。

每个 riftd 在 tailnet 地址上监听固定端口 `7443`，提供：

```
GET /v1/info
{
  "device_id": "nXXXXCNTRL",        // tailnet StableNodeID，换 IP、改名都不变
  "name": "gpu-box",                // 设备主人决定的显示名
  "owner": "you",                   // 设备主人
  "platform": "linux/amd64",
  "riftd_version": "0.3.0",
  "protocol": 4,                    // 还支持的最旧协议版本；0.1.7 及更早的设备要求它和自己的相等（决策 0256）
  "protocol_latest": 4,             // 支持的最新协议版本；双方范围有重叠就能连，否则提示更新哪一边
  "agents": [
    { "kind": "claude-code", "version": "2.3.1", "logged_in": true, "token_expires_at": "2027-07-14" },
    { "kind": "agy", "version": "1.5.30", "logged_in": false }
  ],
  "workdirs": ["/srv/build"],       // 只返回请求者有权限的目录
  "load": { "cpu": 0.88, "mem_used": 41.2, "mem_total": 64, "disk": 0.37, "running_tasks": 1 }
}
```

- 地址直接用 tailnet IP 或 MagicDNS 名称，不写进任何配置文件。
- 只有设备主人能改名；`agents` 只列出分享给请求者的 Agent。

### 3.5 授权：tailnet 标签 + 身份令牌

> 已被取代，见 relay-and-connectivity.md 5.1 节（决策 0048、0049）。

riftd 收到任何请求时：
1. 用 `LocalClient.WhoIs(remoteAddr)` 查出对方的 tailnet 设备 ID 和标签，必须带 `tag:rift-client` 或 `tag:rift-device`
2. 校验请求带的身份令牌：用服务端公钥验签、未过期；令牌里绑定了签发时的设备 ID，必须和第 1 步查到的一致（令牌被拷到别的设备上也用不了）
3. 按服务端同步下来的分享规则，判断这个用户能否用这台设备、这个 Agent、这个目录
4. 任何一步不通过都直接拒绝，不区分原因

复制技能和 MCP 的 `export` 接口只对本人的其他设备开放，现行规则见 relay-and-connectivity.md 5.1 节（决策 0114）。

本机桌面端走只有当前系统用户能访问的本地连接（Unix socket 权限 0600；Windows 上用命名管道），视为设备主人本人。

### 3.6 设备目录

> 已被取代：目录来自服务端 `accessible-devices`，每台设备带当前连接方式；服务端不可用时的行为见 relay-and-connectivity.md 8.3 节。

- 每个 riftd 在本机 SQLite 里维护设备目录，数据来自 tailnet、服务端和各设备的 `/v1/info`，可以随时重建。
- 手机端在内存里维护目录，回到前台时重新拉一次。
- 桌面端调用本机 riftd 的 `GET /v1/devices` 获取目录；访问其他设备时由本机 riftd 转发。
- 服务端暂时不可用时，沿用本机缓存的分享规则和令牌，直到令牌过期。
- 补充（2026-12-17，决策 0111）：目录里每台在线设备多两项：`path_since`（当前连接方式从什么时候开始，连接方式变了才更新）和 `rtt_ms`（最近一次心跳请求对方 `/v1/info` 的往返耗时，毫秒；离线时清空）。桌面端设备页的拓扑和设备详情用它们显示“方式 · 延迟”。设备名一律以服务端列表为准（决策 0109）。
- 补充（2026-12-25，决策 0198）：`rtt_ms` 包含对方处理 `/v1/info` 的时间，所以 `/v1/info` 不能等 Agent 启动：Agent 的安装、登录状态和模型列表返回上次探测的结果，超过 30 秒在后台更新，只有还没有结果时才等。

### 3.7 运行中加入：本地接口 `POST /v1/join`

> **已被取代（2026-12-15）**：登录、加入、身份和分享的现行设计见 [accounts-and-devices.md](accounts-and-devices.md) 第 6 节（`POST /v1/login`）和决策 0061，本节只保留作历史记录。

桌面端设置页粘贴邀请链接加入服务端，不用敲命令、不用重启 riftd（决策 [0030](../decisions/0030-join-while-running.md)）。

- **只在本地 socket 上提供**；tailnet 监听上没有这个接口，远程请求得到 404。
- 请求：`{"link": "<服务端地址>#<加入码>"}`，格式和 `riftd join` 的参数相同。
- 流程和 `riftd up --join` 相同：向服务端换身份 → 接入 tailnet → 登记设备 → 保存 `identity.json`。成功后 `/v1/devices`、`/v1/devices/{id}/...` 转发、`/v1/devices/join-command` 和 tailnet 监听立即生效。
- 成功返回 200 和最新的 `/v1/info`（`server_url` 为已加入的服务端地址；没加入时 `/v1/info` 不带这个字段）。
- 两个加入请求同时到达时依次处理，只有一个成功，另一个得到 409。
- 失败时关掉 tailnet、不写 `identity.json`，可以换个加入码再试。错误信息里不出现加入码和任何令牌。

| 状态码 | 情况 | 错误信息 |
|---|---|---|
| 200 | 加入成功 | 返回 `Info` |
| 400 | 请求体不是 JSON，或链接不是 `<http(s) 地址>#<加入码>` | 请求格式不对 / 加入命令格式不对，应为 <服务端地址>#<加入码> |
| 409 | 这台设备已经加入过 | 这台设备已经加入过 <地址> |
| 422 | 服务端拒绝了加入码（错误、过期、已用过） | 加入码无效或已过期，请重新生成 |
| 502 | 连不上服务端 | 连不上服务端 <地址>，请检查地址和网络 |
| 502 | 服务端返回其他错误（例如登记设备被拒） | 服务端拒绝了加入：<服务端的说明> |
| 500 | 其他失败（例如接入 tailnet 失败） | 加入失败：<原因> |

## 4. 用户能感知到的效果

1. 新电脑双击安装、手机扫码确认 → 几秒内，自己的手机、电脑和服务器的设备列表里都出现这台机器；分享给别人后，对方的列表里也会出现。
2. 设备关机 → 各端显示“离线 · 最后在线 x 分钟前”；开机后自动恢复。
3. 主人取消分享 → 对方列表里这台设备消失，进行中的请求被拒绝。

## 5. 实现拆分

| 模块 | 内容 | 位置 |
|---|---|---|
| tailnet 接入 | tsnet 启动、用服务端签发的密钥加入、`AdvertiseTags`、状态持久化目录 | riftd `internal/tailnet` |
| 服务端客户端 | 登记设备、续期令牌、拉取分享规则和“我能用的设备” | riftd `internal/server` |
| 发现器 | `WatchIPNBus` 订阅、与服务端结果取交集、离线判断、60 秒心跳 | riftd `internal/discovery` |
| info 接口 | `/v1/info`、设备改名 | riftd `internal/api` |
| 鉴权中间件 | WhoIs 标签 + 身份令牌 + 分享规则；本地连接视为主人 | riftd `internal/auth` |
| 设备目录 | SQLite 表、`/v1/devices`、转发到其他设备的代理 | riftd `internal/devices` |
| 访问规则 | 写入和维护 tailnet 访问规则 | 服务端 |
| 手机端发现 | 原生模块暴露 Status / WatchIPNBus；JS 侧复用同样的筛选逻辑 | mobile `modules/tsnet` |

## 6. 待验证

| # | 问题 | 验证方式 |
|---|---|---|
| D1 | 同一台机器上同时运行官方 Tailscale 客户端和 tsnet 时，会出现两个独立的 tailnet 成员，需要确认不会互相干扰 | 原型 A；未验证，测试机都没装官方客户端 |
| D2 | 服务端用 OAuth 客户端签发的标签密钥加入时，`AdvertiseTags` 是否直接生效，不需要后台额外批准 | 已验证：直接生效，前提见 3.2 |
| D3 | 手机端 React Native 原生模块能否持续收到 `WatchIPNBus` 事件；iOS 切到后台后只能在回到前台时重新拉取 | 原型 C |
| D4 | grants 访问规则在个人免费版上是否可用 | 已验证：可写入并生效 |
