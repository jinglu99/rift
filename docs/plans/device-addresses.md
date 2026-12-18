# 设备信息和拓扑图展示 IP 地址 技术方案

> 更新：2026-12-18
> 状态：已完成（2026-12-18）
> 里程碑：[milestones.md](../product/milestones.md) 中 M4.5（账号与多设备）的补充功能
> 界面稿：需求沟通画板 `.artideck/artifacts/artboard/settings-redesign` 第 3 轮（`addr-a`、`addr-b`、`addr-topo`、`addr-states`）；设备页「IP 地址」一行按推荐的 A（小标签）实现；实现后截图给负责人确认，并更新总览画板

## 1. 目标与演示场景

设备页和拓扑图现在都不显示地址：设备汇报的信息里没有任何地址，tailnet 的内部状态里有 tailnet 地址但没有对外提供，局域网和 VPN 的地址（比如 Astra 的 `192.168.0.6`、开发机的 `10.7.7.5`）没有任何地方记录。负责人要求在设备信息和拓扑图上展示 IP 地址（2026-12-18）。

演示：桌面端「设置 → 设备 → Astra」，“状态”区块多一行「IP 地址」，依次是 tailnet 地址 `100.84.231.14`、`fd7a:115c:a1e0::…` 和网卡地址 `192.168.0.6`（ens18），点一下就复制；「连接方式」一行在直连时末尾是对端地址 `192.168.0.6:34599`。切到「拓扑」，节点名字下面是它的 tailnet 地址，点一下复制，直连的那条线上第二行写着 `192.168.0.6:34599`。被分享的用户打开同一台设备，只看得到 tailnet 地址。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| DA-1 | 设备上报自己的地址 | `/v1/info` 多一个 `addresses`：tailnet 地址在前（IPv4、IPv6），然后是本机各网卡和 VPN 的 IPv4 地址，带网卡名；不收回环网卡上的、链路本地的、`198.18.0.0/15` 里的和与本设备 tailnet 地址重复的；网卡地址最多 6 个，按网卡的顺序；一个地址都没有时省略这个字段 |
| DA-2 | 网卡地址只给设备主人看 | 设备主人（本机 socket、自己的其他设备、网页版）调 `/v1/info` 得到全部地址；被分享的用户和代办请求只得到 tailnet 地址 |
| DA-3 | 记下直连时在用的对端地址 | 本机经 tailnet 直连某台设备时，设备目录里那台设备的 `direct_addr` 是对端地址（`ip:port`）；经 Tailscale 中转、经服务端中转或离线时为空 |
| DA-4 | 设备页显示地址 | 「状态」区块多一行「IP 地址」：tailnet 地址标“tailnet”，网卡地址后带网卡名，点击复制；地址靠右排，多了自动换行；没有地址时不显示这一行；「连接方式」一行在直连时末尾带上对端地址（只是文字，不能点） |
| DA-5 | 拓扑图显示地址 | 节点名字下面显示首选地址（tailnet IPv4，没有就取第一个网卡地址），点一下复制，点节点的其他地方照旧打开设备；离线节点和没有地址的节点不显示；直连的线上文字分两行，第二行是对端地址 |
| DA-6 | 协议和前端类型同步 | `shared/types.ts` 同步 `DeviceAddress`、`Info.addresses`、`Device.direct_addr`；`protocol.Version` 不变 |

### 不做的事

- 手机 App 不显示地址（手机不在设备列表里，也没有拓扑图）；手机作为设备时不涉及。
- 不显示公网出口地址：设备在 NAT 后面探不到，要靠外部服务器。
- 网卡的 IPv6 地址暂不显示：临时地址经常变，列表会很长。tailnet 的 IPv6 地址照常显示。
- 不在设备列表（列表视图的每一行）里显示地址，不加 ping 或连接测试按钮。
- 网卡地址不按用途筛选：虚拟网卡和网桥的地址照常列出，靠网卡名区分。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant B as 对方 riftd
  participant A as 本机 riftd
  participant D as 桌面端
  A->>B: 心跳 GET /v1/info（每 60 秒）
  B->>B: 取自己的 tailnet 地址和各网卡的 IPv4 地址
  Note over B: 调用方不是设备主人时，只留 tailnet 地址
  B-->>A: info.addresses
  A->>A: 存进设备目录；直连时一并记下对端地址
  D->>A: GET /v1/devices
  A-->>D: 每台设备的 info.addresses、direct_addr
```

地址随现有的心跳带过来，不需要新的接口，也不经过 rift-server。本机自己的地址在回答 `/v1/devices` 时现算。

### 3.2 协议和接口变更

- `internal/protocol` 新增：

  ```go
  // DeviceAddress is one address of a device: its tailnet address, or an address of one of its network interfaces
  // (decision 0121).
  type DeviceAddress struct {
      // Kind says which of the two it is.
      Kind AddressKind `json:"kind"`
      // IP is the address, without a prefix or a port.
      IP string `json:"ip"`
      // Interface names the network interface a lan address is on; empty for a tailnet address.
      Interface string `json:"interface,omitempty"`
  }
  ```

  `AddressKind` 是 `lan`（网卡或 VPN 上的地址）或 `tailnet`。

  `Info` 多一个 `Addresses []DeviceAddress \`json:"addresses,omitempty"\``；`Device` 多一个 `DirectAddr string \`json:"direct_addr,omitempty"\``（直连时在用的对端地址，没有直连时省略）。

  `/v1/info` 里的样子：

  ```json
  "addresses": [
    { "kind": "tailnet", "ip": "100.101.102.103" },
    { "kind": "tailnet", "ip": "fd7a:115c:a1e0::1234:5678" },
    { "kind": "lan", "ip": "192.168.0.6", "interface": "ens18" }
  ]
  ```

- `GET /v1/info` 没有新接口，行为有一处变化：调用方不是设备主人时，`addresses` 里只留 `kind` 为 `tailnet` 的。判断沿用现有的 `svc.caller`：本机 socket 和设备主人是主人；被分享用户、代办请求不是；网页网关以设备主人的身份调用（决策 0076），看得到全部。
- 只新增，`protocol.Version` 不变。旧版 riftd 不带这些字段，界面按“没有地址”处理。
- `shared/types.ts` 同步：`DeviceAddress`、`AddressKind`、`Info.addresses?: DeviceAddress[]`、`Device.direct_addr?: string`。

### 3.3 数据存储

不新增落盘，rift-server 不存地址。地址只在 riftd 内存里的设备目录中，随心跳更新；设备离线时保留最后一次拿到的，但界面不在离线设备上显示（DA-4、DA-5）。地址不是凭证。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `DeviceAddress`、`AddressKind`（`AddressLAN`、`AddressTailnet`）；`Info.Addresses`；`Device.DirectAddr` |
| 新包 `internal/deviceaddr` | 把本机的网卡列表和自己的 tailnet 地址整理成 `protocol.DeviceAddress`：`FromInterfaces` 是纯函数，规则都在这里；`Local` 用系统的网卡列表调用它 |
| `internal/tailnet`、`internal/tailnet/ts` | `Peer` 多 `IPs`（tailnet 地址，IPv4 在前）和 `DirectAddr`（直连时的对端地址）；tsnet 实现从成员状态里填，`Self()` 也带 `IPs`；测试用的假实现留空 |
| `internal/discovery`、`internal/devices` | 每轮刷新时，经 tailnet 直连的设备把对端地址写进设备目录（`Meta` 多 `DirectAddr`）；离线时清空 |
| `internal/api` | `/v1/info` 对不是设备主人的调用方只留 tailnet 地址 |
| `cmd/riftd` | `info` 里填 `Addresses`：tailnet 地址取当前会话的 `Network().Self().IPs`，网卡地址用 `deviceaddr.Local` |
| `shared/` | 类型同步；`topoLabel`、首选地址和地址文字的纯函数；`topology()` 给每个节点多一个首选地址和对端地址 |
| `desktop/src` | 设备页「IP 地址」一行（点击用现有的 `Rift.copy` 复制，网页版同样可用）和「连接方式」一行；拓扑图节点的地址小字和线上的第二行；样式 |

新建 `internal/deviceaddr` 的原因：现有包没有“本机网络地址”这个职责。`internal/sysload` 管的是负载，`internal/tailnet` 是 tailnet 的抽象，网卡地址不属于其中任何一个；整理规则需要能脱离真实网卡来测，所以把纯函数单独放一个包。

### 3.5 安全

- 凭证不离开设备：地址不是凭证，上报它不涉及任何密钥和令牌；OAuth 订阅路径不受影响。
- 日志、SQLite、错误信息里没有令牌：不新增日志，也不落盘。
- 远程接口经过 `auth.Remote`，新接口默认拒绝：没有新接口；`/v1/info` 是现有接口，远程访问照旧经过 `auth.Remote`。
- 白名单和分享规则：网卡和 VPN 地址是设备所在网络的内部信息，只给设备主人。被分享的用户和代办请求只拿到 tailnet 地址，而 tailnet 地址本来就是 tailnet 成员都能看到的；rift-server 和网页会话的存储都不涉及。
- AGENTS.md 安全红线里的文件和命令例外不涉及。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 对方是旧版 riftd | 没有 `addresses`：设备页不显示「IP 地址」一行，拓扑图节点不显示地址 |
| 本机没有加入 tailnet | 没有 tailnet 地址，只有网卡地址；拓扑图照常显示中转的线 |
| 设备离线 | 设备页离线时不显示“状态”区块；拓扑图的离线节点不显示地址；`direct_addr` 清空 |
| 地址变了（VPN 连上或断开、换了网络） | 最迟在下一次心跳（约 60 秒）后其他设备看到新的；本机自己的地址即时 |
| 网卡很多（虚拟网卡、网桥） | 最多 6 个网卡地址，按网卡顺序取前面的 |
| 直连刚建立 | 对端地址最迟在下一轮刷新时出现，之前那一轮还没有直连 |
| 本机同时跑着官方 Tailscale 客户端 | 它的接口地址和本设备的 tailnet 地址相同时只留一个；官方客户端自己的 tailnet 地址会作为网卡地址列出 |
| 被分享设备的主人升级后 | 被分享用户看到的仍然只有 tailnet 地址 |
| 调用 `/v1/info` 时取网卡列表失败 | 返回能拿到的部分（只有 tailnet 地址），不报错 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 / e2e |
|---|---|---|
| DA-1 | `deviceaddr.FromInterfaces` 表驱动：tailnet 在前且 IPv4 在 IPv6 前；回环、链路本地、`198.18.0.0/15`、本设备的 IPv6 网卡地址被排除；和 tailnet 地址重复的网卡地址被排除；超过 6 个时截断；没有地址时返回空。`peer()` 把成员状态里的 tailnet 地址和对端地址填进 `Peer` | 两个真实 riftd：各自 socket 上的 `/v1/info` 带本机的网卡地址，每一条都是合法的 IPv4 |
| DA-2 | `/v1/info`：设备主人得到全部；被分享用户、代办请求只得到 tailnet 地址；旧版没有地址的设备不受影响 | 同账号两台设备、被分享的用户各调一次 `/v1/info` |
| DA-3 | 发现流程：经 tailnet 直连时记下对端地址，中转和离线时为空；设备目录在离线时清空它 | — |
| DA-4 | 地址文字、首选地址、连接方式文字的纯函数 | e2e（CI）：另一台设备的设备页有「IP 地址」一行，里面至少有一个 IPv4；连接方式一行的文字 |
| DA-5 | `topology()`：在线节点带首选地址，离线节点不带；线上第二行只在本机到那台设备是直连时出现 | e2e（CI）：拓扑图里至少有一个节点下面显示 IPv4；节点仍然能点开设备 |
| DA-6 | `internal/protocol` 的同步测试：`DeviceAddress` 登记进 `protocolTypes`，和 `shared/types.ts` 逐字段对上；`AddressKind` 的两个值和前端类型一致 | — |

不新增假 Agent 素材和测试工具。每个测试先在旧代码上看到失败：DA-2 去掉过滤、DA-3 不记对端地址、DA-1 改坏一条过滤规则时，对应的测试都会失败。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 显示哪些地址 | 重要 | 负责人确认（2026-12-18）：tailnet 地址和本机网卡、VPN 的地址都显示，tailnet 在前 | 0121 |
| 2 | 网卡地址给谁看 | 重要 | 负责人确认（2026-12-18）：只给设备主人；被分享的用户只看到 tailnet 地址 | 0121 |
| 3 | 拓扑图上直连的线是否标出对端地址 | 一般 | 负责人确认（2026-12-18）：标 | 0121 |
| 4 | 网卡地址只收 IPv4 | 一般 | 自定：IPv6 临时地址经常变，列表会很长；需要时再加 | 0121 |
| 5 | 网卡地址最多 6 个，不按用途筛选虚拟网卡和网桥 | 一般 | 自定：够用，靠网卡名区分；用得着再按用途筛 | 0121 |
| 6 | 拓扑节点显示首选地址（tailnet IPv4，没有就取第一个网卡地址），离线节点不显示 | 一般 | 自定：节点空间有限，一个地址够认出设备；离线设备的地址可能已经变了 | — |
| 7 | 新建包 `internal/deviceaddr` | 一般 | 自定：见 3.4 | — |
| 8 | 手机 App 不显示地址 | 一般 | 自定：手机不在设备列表里，也没有拓扑图 | — |
| 9 | 界面改动画不画界面稿 | 一般 | 先定的是不另画；负责人要求先看界面稿（2026-12-18），已画在 `settings-redesign` 第 3 轮 | — |
| 10 | 设备页「IP 地址」一行用哪种样子 | 一般 | 界面稿给了 A 小标签（每个地址一个，带网卡名，点一下复制）和 B 文字列表（和「连接方式」一样的灰字）。负责人看过界面稿后同意开始实现，没有另选，按推荐的 A 做 | — |
| 11 | 回环网卡上的其他地址算不算 | 一般 | 实现时在开发机上发现：VPN 客户端在 `lo0` 上加了一个 `172.30.x.x` 地址，只排除 `127.0.0.0/8` 会把它列成设备地址。自定：整个回环网卡都不收，这是 DA-1「不含回环」的原意 | 0121 |

## 6. 对长期文档的影响

- `docs/design/accounts-and-devices.md` 第 6 节：`/v1/info` 带 `addresses`，不是设备主人的调用方只得到 tailnet 地址；设备目录里直连的设备带对端地址。
- 新增决策 0121（设备上报自己的地址，网卡地址只给设备主人看，直连时记下对端地址），登记索引。
- `docs/product/milestones.md`：M4.5 的补充里加一条。
- 总览画板 `design-overview`：`device` 加「IP 地址」一行和连接方式末尾的对端地址，`topo-graph` 节点下加地址、直连的线加第二行（决策 0106）。
- AGENTS.md 的目录表加 `internal/deviceaddr`。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-18 | 初稿。负责人确认了三项：两类地址都显示、网卡地址只给设备主人看、拓扑图上直连的线标出对端地址 |
| 2026-12-18 | 按负责人要求补了界面稿（`settings-redesign` 第 3 轮）：设备页这一行的 A、B 两种样子，拓扑图和其他情况；拓扑图上的地址也可以点一下复制，「连接方式」里的对端地址只是文字 |
| 2026-12-18 | 负责人确认方案并要求开始实现；设备页这一行按推荐的 A 做 |
| 2026-12-18 | 实现中在开发机上发现回环网卡 `lo0` 上有 VPN 客户端加的地址，改为整个回环网卡都不收（第 5 节第 11 项） |

## 8. 实现结论

验收报告：`.artideck/artifacts/verify/device-addresses/`（命令输出和日志）；界面截图和结论在画板 `settings-redesign` 的 Verify 页：`v-device-page`（设备页）、`v-topology`（拓扑图）。

和方案不一样的地方：

- 回环网卡整个不收，而不只是 `127.0.0.0/8`（第 5 节第 11 项）。如果回环网卡上的地址也该列出来，这条就不对。
- 拓扑图上的地址是节点旁边一个独立的按钮，不和节点共用点击区域：读屏念“复制 某设备的地址 192.168.0.6”，键盘 Tab 能到、回车或空格复制。点完原地显示“已复制”约 1.2 秒再变回地址；界面稿里是在卡片下方另写一行。如果“已复制”要停留更久、或必须另起一行，这条就不对。
- 「连接方式」一行直连时带的对端地址是 `192.168.0.6:34599` 这种 `ip:port`，用等宽字体显示；它是文字，不能点（要复制到设备页的“IP 地址”一行点）。

方案没说、这次自己定的：

- 设备页的地址标签靠右排，多了从左边折到下一行。
- 设备还没有名字（还没从服务端拿到名字）时，本机地址按钮叫“本机”。
- 网页版没有拓扑图，拓扑图只在桌面端；设备页的地址行网页版和桌面端都有。

踩过的坑：

- 开发机的回环网卡 `lo0` 上有 VPN 客户端加的 `172.30.x.x` 地址，只按地址段排除会把它列成设备地址：改成整个回环网卡不收，补了测试。
- e2e 的 CI 机器上两台测试用的 riftd 跑在同一台机器、上报了同一个地址，按“复制 地址”找按钮会匹配到两个：把设备名放进地址按钮的可读名称，读屏用户也能分清是哪个设备的地址。
- macOS e2e 第一轮里一个和这次无关的旧用例（分叉到 git worktree）跑超时了一次，重跑通过。
- 真实 tailnet 环境里的显示（本机和 Astra 之间的 tailnet 地址、直连的对端地址）没有在真机上验证：本机预览环境没有 tailnet 和直连，界面里的这两种是用给定数据看的。
