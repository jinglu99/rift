# 修改设备名 技术方案

> 更新：2026-12-17
> 状态：已完成（2026-12-17）；当初和 [device-settings.md](device-settings.md)、[provider-proxy-and-key-sync.md](provider-proxy-and-key-sync.md) 一起开发
> 里程碑：[milestones.md](../product/milestones.md) 中 M4.5（账号与多设备）的补充功能
> 界面稿：画板 `settings-redesign` 第 2 轮「单台设备」的 `r2-other`（标题旁铅笔）、`r2-rename`（编辑和重名报错）；开发顺序见总体方案 [devices-and-providers.md](devices-and-providers.md) 第 6 节

## 1. 目标与演示场景

设备名现在是加入时的主机名（`riftd up --name` 默认 `os.Hostname()`），用户改不了；像 `Jinglus-MacBook-Pro.local`、`ip-10-0-3-17` 这样的名字在新建任务、设备列表里很难认。负责人要求支持修改设备名（2026-12-17）。

演示：桌面端「设置 → 设备 → gpu-box」，点标题旁的「改名」，输入「家里的 4090」回车 → 标题、设备列表马上变成新名字；手机和另一台电脑在一分钟内（下一次心跳）也显示新名字；重启 gpu-box 上的 riftd 后名字不变回主机名。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| DR-1 | 服务端改名接口 | `PATCH /v1/devices/{id}`，请求 `{"name": "..."}`：只有设备主人（同账号）能改；名字去掉首尾空白后 1–40 个字符、不含控制字符，否则 400；和本账号其他未移除设备重名（不区分大小写）409「已经有一台设备叫这个名字」；设备不存在或不是自己的 404；成功 200 返回更新后的 `AccountDevice` |
| DR-2 | 改过的名字不被主机名覆盖 | 改名后 `devices.name_custom = 1`；`Register` 只在 `name_custom = 0` 时用上报的主机名更新 `name`；平台照常更新 |
| DR-3 | riftd 以服务端的名字为准 | 发现其他设备时，设备的 `Info.Name` 用服务端列表里的名字，不用对方 `/v1/info` 自报的；设备离线期间被改名，下一次刷新同样跟着变；本机 `/v1/info` 的 `Name` 在已登录且服务端列表里有自己时用服务端的名字，否则用 `--name` |
| DR-4 | 转发白名单 | `protocol.AccountForwardAllowed` 放行 `PATCH devices/{id}`，桌面端（经 riftd）、手机（经 riftd）、网页版（经服务端 `/web/api/v1/account/server/`）都能调用 |
| DR-5 | 桌面端和网页版界面 | 「设置 → 设备 → 某台设备」页标题旁有「改名」按钮，点击后标题变成输入框（回车保存、Esc 取消，失焦保存），保存中不可再编辑；出错在标题下方显示原因；成功后刷新本页和设备列表；本机和其他自己的设备都能改，别人分享给我的设备不显示按钮 |

### 不做的事

- 手机端不加改名入口（手机设置页没有单台设备详情；需要时再加），但手机上显示的名字跟着变。
- 不提供“恢复成主机名”按钮：想改回去就再输入一次主机名。
- 不推送改名事件：其他设备在下一次心跳（约 1 分钟）刷新；做改名的这台桌面端立即刷新。
- 不改任务记录里保存过的设备名（任务界面本来就按设备 ID 实时取名字）。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant D as 桌面端
  participant R as 本机 riftd
  participant S as rift-server
  participant O as 其他设备的 riftd
  D->>R: PATCH /v1/account/server/devices/{id} {name}
  R->>S: PATCH /v1/devices/{id}（设备凭证）
  S->>S: 校验主人、长度、重名；UPDATE name, name_custom=1
  S-->>R: 200 AccountDevice
  R->>R: 立即刷新设备目录
  R-->>D: 200
  O->>S: 心跳 GET /v1/accessible-devices
  O->>O: Info.Name 用服务端的名字
```

### 3.2 协议和接口变更

- `internal/protocol/account.go` 新增 `RenameDeviceRequest{Name string \`json:"name"\`}`；`shared/types.ts` 同步。
- `internal/protocol/forward.go`：`devices/{id}` 增加 `PATCH`。
- rift-server 新增 `PATCH /v1/devices/{id}`（设备凭证或网页会话，经 `caller`），严格解码。
- 只新增，`protocol.Version` 不变。

### 3.3 数据存储

服务端迁移追加一条：`ALTER TABLE devices ADD COLUMN name_custom INTEGER NOT NULL DEFAULT 0;`。读名字的查询都不用改（改名直接写 `name`）。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/server` | 迁移；`RenameDevice`；`Register` 的 `UPDATE` 在 `name_custom = 1` 时不改 `name`；`http.go` 挂 `PATCH /v1/devices/{id}` |
| `internal/protocol` | `RenameDeviceRequest`、转发白名单 |
| `internal/discovery` | 在线设备的 `Info.Name` 用服务端名字；记下服务端列表里本机的名字供 `/v1/info` 使用 |
| `internal/account` | `Forward` 成功处理 `PATCH devices/...` 后触发一次设备目录刷新 |
| `cmd/riftd` | `/v1/info` 的 `Name` 先取服务端名字 |
| `desktop/src` | 设备详情页标题改名（复用任务标题的 `TitleEditor` 交互）；`shared/` 加名字校验函数供桌面和网页共用 |

### 3.5 安全

- 改名只能改自己账号的设备，服务端按 `user_id` 校验；被分享用户看得到名字但不能改。
- 名字不含令牌，按普通文本处理；界面上一律当文本渲染。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 服务端连不上 | 转发返回 502「服务端暂时连不上，请稍后再试」，输入框保留输入 |
| 两台桌面端同时改同一台 | 后写的生效；重名检查在同一个事务里做 |
| 旧版 riftd 的设备 | 名字仍按自报显示，直到它升级（它的 `/v1/info` 不读服务端名字）；对方升级后正常 |
| 设备重新加入（换了设备 ID） | 新设备没有 `name_custom`，回到主机名 |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 / e2e |
|---|---|---|
| DR-1 | 正常改名；空名、超长、控制字符 400；重名 409；别人的设备、已移除设备 404 | — |
| DR-2 | 改名后再 `Register` 不覆盖名字、平台照常更新；未改名的设备 `Register` 仍更新名字 | — |
| DR-3 | 发现时在线设备用服务端名字；本机 `/v1/info` 用服务端名字，未登录时用 `--name` | 两个 riftd + 服务端：A 改 B 的名字，A 刷新后看到新名字，B 重启后仍是新名字 |
| DR-4 | 白名单放行 `PATCH devices/{id}`，不放行 `PATCH devices`、`PATCH devices/{id}/shares` | — |
| DR-5 | 名字校验函数 | e2e（CI）：设备详情页改名后标题和列表更新 |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 |
|---|---|---|---|
| 1 | 是否允许重名 | 一般 | 自定：不允许（新建任务里按名字选设备，重名会选错） |
| 2 | 名字长度上限 | 一般 | 自定：40 个字符 |
| 3 | 手机端是否加改名入口 | 一般 | 自定：先不加 |
| 4 | 新增服务端列 `name_custom`（可逆的加列迁移） | 一般 | 自定 |

## 6. 对长期文档的影响

- `docs/design/accounts-and-devices.md`：“我的设备”一节加“设备名可以修改，改过后不再跟随主机名”。
- 新增决策 0109（设备名以服务端为准，改名后不被主机名覆盖）。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-17 | 初稿 |
| 2026-12-17 | 负责人确认，与设备设置、供应商转发一起开发 |
| 2026-12-17 | 负责人确认界面稿：画板 `settings-redesign` 第 2 轮「单台设备」 |
| 2026-12-17 | 开发中补充：离线设备的名字也以服务端为准（离线时被改名，下一次刷新就变，不等它上线）；新旧版本不兼容，见决策 0109 |
| 2026-12-17 | 开发完成：改名在设备页标题旁的铅笔里，回车或点别处保存、Esc 取消；名字校验在界面和服务端各做一次 |
