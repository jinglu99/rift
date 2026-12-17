# 模型供应商：转发模型请求、自动同步密钥、网页版一致 技术方案

> 更新：2026-12-17
> 状态：已完成（2026-12-17）；当初和 [device-rename.md](device-rename.md)、[device-settings.md](device-settings.md) 一起开发；开发顺序见总体方案 [devices-and-providers.md](devices-and-providers.md) 第 6 节
> 里程碑：[milestones.md](../product/milestones.md) 中 M5-B（模型供应商）的改进
> 界面稿：画板 `settings-redesign` 方向 A 的「模型供应商」「Agent 配置」两页和第 2 轮「单台设备」的模型供应商区块

## 1. 目标与演示场景

现在一台没有密钥的设备用模型供应商时走 `via`：整个 Claude Code 搬到有密钥的设备上跑，文件和命令经 `remoteagent` 的 MCP 工具转回执行设备（M5-A 的 Cindy 式做法）。负责人实际用下来不符合预期：Agent 不像在本地一样工作。

- 找不到文件：Claude Code 的工作目录是对方设备上的影子目录，它拼出的绝对路径在执行设备上不存在。
- 环境变了：系统提示里的系统、目录、git 状态是对方设备的；`Bash` 每次都是新的 `sh -c`，没有登录 shell 的 PATH，`cd` 不保留。
- skills 有问题：只同步了 `CLAUDE.md`、`AGENTS.md`，`.claude/` 下的 skills、命令、子 Agent、hooks、本机 MCP 都没有。

负责人决定（2026-12-17）：API Key 和本地模型这类供应商，**Agent 一律在执行设备上用原版 Claude Code 运行**，模型请求有两种走法：

1. **转发**（默认）：执行设备上的 Claude Code 把模型请求发给本机 riftd，riftd 经设备之间的双向 TLS 连接转给供应商的“主设备”（设置这个供应商的那台），由它加上密钥发往供应商。
2. **本机直连**（手动切换）：密钥**默认自动同步**到账号里所有电脑和服务器（不需要点按钮）；用户在路由里把某台设备改成“本机直连”后，它用自己这份密钥直接连接供应商，主设备关机也不影响。

另外负责人要求（2026-12-17）：**网页版的「模型供应商」「Agent 配置」和桌面端一致**，现在网页版只看到一段说明，Agent 配置里也选不了供应商。

演示：

- 转发：Mac A 上添加「智谱 glm」并填密钥；在 Linux 服务器 B 的项目里新建任务、选带「智谱 glm」的 Agent 配置 → Claude Code 在 B 上运行，cwd 是 B 上的项目目录，能用项目里的 skills，`Bash` 用 B 的登录 shell 环境 → 模型请求经 A 发往智谱。
- 自动同步 + 本机直连：A 上填完密钥，几秒后 B（在线）的「设置 → 设备 → B → 模型供应商」里智谱 glm 显示“经 A 转发 · 这台已有密钥”；把路由改成「本机直连」→ A 关机后 B 上的任务照常可用。A 上改了密钥，B 自动拿到新密钥。
- 网页版：浏览器登录网页版 → 「设置 → 模型供应商」看到和桌面端一样的列表、各设备怎么连，能改路由、测试、改名称和模型、删除；「Agent 配置」里能选智谱 glm 和它的模型。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| PX-1 | 有密钥的设备提供转发接口 | 远程监听新增 `POST /v1/provider-relay/{id}/v1/messages` 和 `POST /v1/provider-relay/{id}/v1/messages/count_tokens`：只接受同账号本人的电脑或服务器（`Owner && !Delegated`，调用方不是 `web-gateway`）；本机必须有这个供应商的密钥（`local_model` 无密钥也可）；请求体原样发往该供应商 `base_url` 下对应路径，换上本机密钥，响应（含 SSE 流）边收边回；其他路径 404；被分享用户、代办请求、网页网关 403；本机没密钥 409「这台设备没有这个供应商的密钥」 |
| PX-2 | 执行设备本机转发入口 | riftd 在 `127.0.0.1` 随机端口开一个只给 Claude Code 用的入口；每次启动供应商任务分配一个随机令牌，令牌当作 Claude Code 的密钥（经现有 `apiKeyHelper`）；令牌只绑“任务 + 供应商”，**每个请求都重新解析本机路由**找到转发设备，再经 peerlink 发给它的 PX-1；令牌不认识 401；路由已不是 `via` 时返回错误“这台设备已改为本机直连，请重新发送”并结束进程，下一轮按直连启动；任务的 Claude Code 进程结束后令牌失效 |
| PX-3 | `via` 改为转发 | `via` 路由的任务不再在对方设备上开 Agent：`tasks` 在执行设备本机启动 Claude Code，`ANTHROPIC_BASE_URL` 指向 PX-2 的入口；新建任务选了供应商时不再出现“Agent 设备”；Claude Code 的 cwd、环境、`.claude/` 配置全部是执行设备本机的 |
| PX-4 | 自动同步密钥 | 见 3.3：服务端给每个供应商记一个密钥版本号 `key_revision`（只是数字）；任何设备保存新密钥时版本号加一；持有当前版本密钥的设备，发现本账号其他在线的电脑或服务器还没确认收到这个版本，就经 peerlink 调对方 `PUT /v1/provider-key/{id}` 推过去；对方只接受同账号本人的电脑或服务器发来的、版本不低于本机的密钥，存进 `provider-secrets.json`，**不改路由**；用户清除密钥时全账号一起清除；手机、网页网关、被分享用户的设备永远收不到；`local_model` 不同步 |
| PX-5 | 路由选择与界面 | 每台设备的路由选项改为「经 X 转发（默认）」「本机直连」「不使用」：主设备默认本机直连，其他设备默认经主设备转发（派生规则不变，**不看本机有没有同步来的密钥**）；选了本机直连但这台还没收到密钥时，状态写“还没收到密钥，它和有密钥的设备都在线时会自动同步”；去掉手动「同步密钥」按钮和确认框；说明文字“借用某台”改为“模型请求经 X 转发，Agent 在本机运行”；供应商编辑页的密钥说明改为“密钥会自动同步到你的电脑和服务器，不经过服务端” |
| PX-6 | 移除旧的 `via` 托管入口 | 删除 `remoteagent` 打开请求里 `provider_id` 的处理，不保留新旧版本过渡（我的判断：MVP 之前，桌面端自带 riftd 一起升级）；已经存在的 `via` 任务继续发消息时提示“这个任务用的是旧的借用方式，请新建一个任务”；对方是旧版本（PX-1 或 `PUT /v1/provider-key` 返回 404）时提示“X 上的 Rift 版本太旧，请先更新” |
| PX-7 | 网页版和桌面端一致 | 网页版「模型供应商」页显示和桌面端相同的列表和各设备路由：数据经一台**在线的自己的电脑或服务器**读取（优先主设备，`GET /v1/providers` 已在转发白名单）；可以改路由、测试、改名称 / 地址 / 模型、删除，这些请求转给那台设备执行，**请求里不能带密钥**；添加供应商和填写、查看、清除密钥只在桌面端（编辑页密钥一栏写“网页版不能填写密钥，请在桌面端填写；填好后会自动同步到你的电脑和服务器”，「添加供应商」按钮置灰并说明）；没有在线的自己的电脑或服务器时，列表显示服务端上的名称和模型，提示“你的设备都不在线，暂时看不到各设备能不能用，也不能修改”。网页版「Agent 配置」页和编辑页能选供应商、看到它的模型，可用性提示和桌面端一致 |

### 不做的事

- **本次只做 API Key 和本地模型；订阅（Claude Code 登录、agy 登录）这次不动**：借用别的设备的订阅暂时仍走现有 `remoteagent`，长期方向见下一小节。
- 不内嵌 magpie，不做 OpenAI ↔ Anthropic 协议转换。
- 不给被分享用户用供应商（沿用 0073 第 7 条），被分享用户的设备也收不到密钥。
- `local_model` 不同步密钥（地址是主设备的回环地址，在别的设备上没有意义），只能转发。
- 主设备离线时其他设备不自动改用本机直连（我的判断：默认方式由用户决定，任务提示原因，用户可以手动改成本机直连）。
- 不做多级转发：PX-1 只用本机密钥直接发往供应商，不再转给第三台设备。
- 手机端供应商页不改（手机端本来就不管理供应商）。

### 长期方向：订阅共享

负责人 2026-12-17 确认：短期只实现 API Key 的转发和同步；长期仍要支持订阅（Claude Code 登录等）跨设备共享，在两条路线中选一条，届时另写方案：

- **Cindy 路线**：Agent 跑在订阅所在的设备上，文件和命令转回执行设备。要做到“像本地一样”，需要补齐路径映射、执行设备环境说明、与内置工具对齐的替代工具、常驻 shell、同步 `.claude/` 配置；或改成把项目挂载到同一路径，Bash 经 `CLAUDE_CODE_SHELL_PREFIX` 转回执行设备（需先验证）。
- **magpie 路线**：订阅所在设备上运行 magpie（或自研同类桥接），由真正的 `claude` 回答，执行设备上的 Claude Code 的工具经 MCP 桥接回来。体验最接近本地，但要调整 OAuth 红线（执行设备会设置 `ANTHROPIC_BASE_URL`，凭证仍不离开订阅所在设备），并承担服务条款风险和对 magpie / Claude Code 版本的依赖。

本次的设计为长期方向留好位置：PX-2 的本机入口和 PX-1 的设备间转发与模型协议无关，将来走 magpie 路线时可以把转发目标换成订阅设备上的桥接。

## 3. 技术方案

### 3.1 整体流程

转发（执行设备 B 默认经主设备 A）：

```mermaid
sequenceDiagram
  participant CC as B 上的 Claude Code
  participant RB as B 的 riftd（本机入口）
  participant RA as A 的 riftd（PX-1）
  participant P as 供应商
  CC->>RB: POST 127.0.0.1:port/v1/messages（x-api-key=令牌）
  RB->>RB: 令牌 → 供应商 id + 转发设备 A
  RB->>RA: peerlink 双向 TLS：POST /v1/provider-relay/{id}/v1/messages
  RA->>RA: auth.Remote：同账号本人的电脑或服务器；读本机密钥
  RA->>P: POST {base_url}/v1/messages（x-api-key=A 的密钥）
  P-->>RA: SSE 流
  RA-->>RB: 原样流回
  RB-->>CC: 原样流回
```

自动同步密钥（A 上保存了新密钥，B 在线）：

```mermaid
sequenceDiagram
  participant D as A 的桌面端
  participant RA as A 的 riftd
  participant S as rift-server
  participant RB as B 的 riftd
  D->>RA: 本地 socket 保存密钥
  RA->>RA: Secrets.Set(id, key, rev+1)
  RA->>S: PUT /v1/providers/{id}（key_revision=rev+1，没有密钥）
  RA->>RA: 对账：B 在线、未确认 rev+1
  RA->>RB: peerlink 双向 TLS：PUT /v1/provider-key/{id} {api_key, key_revision}
  RB->>RB: 校验调用方、版本；Secrets.Set（路由不变）
  RB-->>RA: 200
  RA->>RA: 记下 B 已确认 rev+1
```

### 3.2 协议和接口变更

`internal/protocol/provider.go`（都是新增字段或类型，`protocol.Version` 不变；`shared/types.ts` 同步）：

```go
// ProviderConfig 新增：
	// KeyRevision counts key changes; the server stores only this number, never the key.
	KeyRevision int64 `json:"key_revision"`
	// KeyCleared means the key was cleared everywhere at KeyRevision.
	KeyCleared bool `json:"key_cleared,omitempty"`

// ProviderKeyPush is the body of PUT /v1/provider-key/{id} between two devices of one account.
type ProviderKeyPush struct {
	APIKey      string `json:"api_key"`
	KeyRevision int64  `json:"key_revision"`
	// BaseURL is the address the key was saved for; a device only ever sends the key there.
	BaseURL string `json:"base_url"`
}
```

riftd 接口：

| 接口 | 监听 | 鉴权 | 说明 |
|---|---|---|---|
| `POST /v1/provider-relay/{id}/v1/messages`、`.../v1/messages/count_tokens` | 远程 | `Owner && !Delegated`，调用方 `Device` 是本账号的电脑或服务器（不是 `web-gateway`） | PX-1；请求体上限 32 MiB（附图片）；响应头只回传 `Content-Type`、`request-id`、`anthropic-*`、`retry-after`、`x-ratelimit-*` |
| `PUT /v1/provider-key/{id}` | 远程 | 同上 | PX-4 接收；`DisallowUnknownFields`；密钥为空 400；供应商不在本账号列表里 404；类型不是 `api_anthropic` 409；成功返回 204；`key_revision` 不高于本机已存的返回 204 不改；高于服务端当前版本时先刷新一次供应商列表，仍然更高 409；`base_url` 为空 400 |
| `PUT /v1/providers/{id}`、`DELETE /v1/providers/{id}`、`POST /v1/providers/test`、`POST /v1/providers/models`、`PUT /v1/providers/{id}/route` | 本地 + 远程（新增远程） | 本地：设备主人；远程：`Owner && !Delegated`（含 `web-gateway`） | PX-7：远程调用时请求里出现 `api_key` 或 `clear_key` 一律 400「密钥只能在设备上填写」；`test` / `models` 远程调用必须带 `provider_id`，用本机已存的密钥，地址改了也不行（地址改了需要重新填密钥，只能在桌面端） |
| `POST /v1/providers` | 只本地 | 设备主人 | 添加供应商仍只在桌面端（要填密钥） |

转发白名单（`internal/devices` 的 `forwardable`，桌面端访问其他设备和网页网关共用）新增：`PUT /v1/providers/{id}`、`DELETE /v1/providers/{id}`、`POST /v1/providers/test`、`POST /v1/providers/models`、`PUT /v1/providers/{id}/route`。`/v1/provider-relay/` 和 `/v1/provider-key/` **不进白名单**：它们只在设备之间直接调用。

服务端：`PUT /v1/providers/{id}` 接受 `key_revision`、`key_cleared`；`key_revision` 不能比当前小（409），其余沿用 `revision` 乐观锁。

执行设备本机入口（PX-2）不是 riftd API 的一部分：单独的 `http.Server`，只绑 `127.0.0.1:0`，只认 `POST /v1/messages`、`POST /v1/messages/count_tokens`，按 `x-api-key`（或 `Authorization: Bearer`）里的令牌查表。

### 3.3 数据存储与同步规则

- 服务端 `account_providers` 表加两列 `key_revision INTEGER NOT NULL DEFAULT 0`、`key_cleared INTEGER NOT NULL DEFAULT 0`（可逆的加列迁移）；不存任何密钥。
- riftd `<数据目录>/provider-secrets.json`（0600）每条从“密钥”改为“密钥 + `key_revision`”；旧文件读成版本 0（和服务端默认值一致，升级后已有密钥的设备直接算最新）。
- riftd 新增 `<数据目录>/provider-key-sync.json`：本机已确认推送成功的 `{供应商: {设备: 版本}}`，只存 ID 和数字。
- 保存密钥（添加、编辑时填了新密钥）：本机存密钥和 `rev+1`，再把 `key_revision=rev+1` 写到服务端（和元数据同一次写，乐观锁冲突时重读重试一次）。密钥是全账号共用的一份：在非主设备上填密钥**不再**顺带把这台设为本机直连（去掉 `service.go` 里 `key != ""` 分支的 `setRoute`），清除密钥也不再改路由。
- 清除密钥：服务端写 `key_revision=rev+1, key_cleared=true`；各设备同步到这个版本时删除本机密钥。之后任何设备再填密钥，版本继续加一，`key_cleared` 回到 false。
- **对账**（推送方）：触发时机是本机保存或清除密钥之后、发现层每次刷新之后（心跳每分钟一次，连接变化时也刷新，所以推送失败后不用有人打开供应商页面也会重试）；每台设备只要本机密钥版本等于服务端当前版本，就对本账号（`Mine`）中**在线**的电脑和服务器（`Kind` 为 `computer` / `server`，不含本机）里尚未确认这个版本的逐台推送；成功记入 `provider-key-sync.json`；失败下次触发再试，同一目标、同一版本至少间隔 1 分钟。多台设备可能同时推，接收方按版本幂等处理。
- 接收方存密钥后不改路由；自己也是推送方，在下一次刷新时接着往外推。
- 没有当前版本密钥时，本机直连不可用的原因分两种：账号里还有密钥、只是这台还没收到时写“还没收到密钥，它和有密钥的设备都在线时会自动同步”；密钥已被清除时写“密钥已清除，请在桌面端重新填写”。
- **密钥和地址绑定**（开发时补充，和“地址改了需要重新填密钥”是同一条规则）：`provider-secrets.json` 每条密钥记下保存时的 `base_url`；供应商的服务地址和它不一样时，这台的密钥不算“已收到当前版本”，不用于本机直连、转发和获取模型 / 测试，界面显示“还没收到密钥”，直到在桌面端重新填写。推送时带上 `base_url`，接收方按它记。
- **版本落后时停用**（开发时补充）：设备发现服务端的 `key_revision` 高于本机这份密钥的版本，就立刻按上一条同样处理（不算已收到），等推送到了再用；这样别的设备改了密钥或地址之后，本机不会拿着旧密钥继续发。
- 删除供应商、退出登录：沿用现有逻辑删除本机密钥（`dropDeletedKeys`、`Forget`），同时清掉 `provider-key-sync.json` 里对应的条目。
- 转发令牌只在内存里，riftd 重启即失效。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `ProviderConfig.KeyRevision`、`KeyCleared`；`ProviderKeyPush` |
| `internal/server` | 迁移加两列；`PutProvider` 校验 `key_revision` 不回退 |
| `internal/providers` | 新增 `relay.go`：PX-1 的转发处理（复用 `probe.go` 的不跟随重定向、只发往 `base_url` 的规则）；PX-2 的本机入口和令牌表；`Service.Launch` 的 `via` 分支返回本机入口地址和令牌对应的 `Env`；新增 `keysync.go`：对账、推送、`ReceiveKey`；`Secrets` 存版本号；保存 / 清除密钥时写版本号；`ready()` 对本机直连缺密钥给出“还没收到密钥”原因 |
| `internal/api` | 远程挂载 PX-1、`PUT /v1/provider-key/{id}` 和 PX-7 的几条供应商接口；远程调用拒绝带密钥字段；新增“调用方是本账号电脑或服务器”的检查（`Device` 不是 `web-gateway` 且在设备目录里是 `Mine` 的 `computer` / `server`） |
| `internal/devices` | `forwardable` 加 PX-7 的五条 |
| `internal/discovery` | 设备从离线变在线时通知 `providers` 对账 |
| `internal/tasks` | `providerDevice` 不再返回转发设备；`spec` 对 `via` 也走本机启动（`CustomProvider=true`，`Env` 来自 `Launch`）；进程结束时释放令牌；旧的 `AgentDeviceID != "" && ProviderID != ""` 任务按 PX-6 提示新建 |
| `cmd/riftd` | 组装：把 peerlink 拨号器交给 `providers`；启动本机入口 |
| `internal/remoteagent` | 删除 `HostOptions.Provider` 和打开请求里 `provider_id` 的处理 |
| `desktop/src/Providers.tsx`、`shared/providers.ts` | PX-5 路由选项和文案；PX-7：网页版不再返回 `webNote`，改为经选中的在线设备读写，密钥栏和「添加供应商」按网页版规则禁用；选设备的规则放在 `shared/providers.ts`（优先主设备，其次第一台在线的自己的电脑或服务器） |
| `desktop/src/AgentProfiles.tsx`、`shared/profiles.ts` | `useLocalProviders` 在网页版改为经同一台设备读取；去掉“网页版看不到模型供应商”的文案和分支 |
| `desktop/src/web/webrift.ts` | 供应商的写接口改走 `/web/api/v1/devices/{id}/v1/providers...` |
| `mobile/` | 新建任务页去掉选供应商时的 Agent 设备逻辑 |
| `test/fake-anthropic` | 记录收到的 `x-api-key`，供集成测试断言 |

### 3.5 安全

- **OAuth 红线**：订阅任务不经过这里；`CustomProvider=false` 时禁止 `ANTHROPIC_BASE_URL` 的现有单测保留。转发只服务 `api_anthropic` / `local_model`。
- **服务端不存、不经手密钥**：服务端只存 `key_revision` 数字；密钥只在设备之间经 peerlink 双向 TLS 1.3 传（经服务端中转时也是端到端加密，服务端看不到内容，决策 0048）。
- **网页版碰不到密钥**：网页网关的请求在 riftd 里是 `Device = web-gateway`；接收密钥、转发两个接口都拒绝它，也不在转发白名单里；PX-7 放开的接口远程调用时一律拒绝密钥字段，`test` / `models` 只能用设备上已存的密钥。网页会话本来就能在设备上开终端、跑命令，改名称、地址、模型和删除不扩大它的能力。
- **自动同步的范围**：只发给同账号本人（`Mine`）的电脑和服务器；手机、被分享用户的设备、网页网关永远收不到。
- **已知风险（负责人已确认不要确认码）**：服务端被入侵、往账号里塞一台假设备时，自动同步会把密钥推给它，不需要用户操作。这和“服务端被入侵时攻击者已经能以本账号身份在设备上开终端”同级；记录在决策 0108 里。
- **转发不成为开放代理**：PX-1 只发往该供应商同步下来的 `base_url`，不跟随重定向，路径白名单只有两条；PX-2 只绑回环地址，必须带有效令牌。
- **日志**：转发和同步只记供应商 id、设备 id、版本号、状态码、耗时，不记请求体、令牌、密钥。

### 3.6 失败和边界情况

| 情况 | 行为 |
|---|---|
| 转发设备离线 | B 的入口返回 529 和 Anthropic 格式的错误体，消息“转发设备 X 不在线；可以在设置里把这台改成本机直连”；任务界面显示这句原因 |
| 转发设备上的密钥被清除、或改成了 `off` | PX-1 返回 409；B 的入口转成 Anthropic 格式错误，消息原样带出 |
| 任务进行中换了转发设备 | PX-2 每个请求重新解析，下一个模型请求就走新的转发设备 |
| 任务进行中路由从 `via` 改成本机直连 | PX-2 发现路由不再是 `via` 时返回错误并结束这个进程，下一次发消息按直连重新启动（`--resume` 续上会话），不需要新建任务 |
| 改成本机直连但还没收到密钥 | 新建任务时这条配置不可用，原因“还没收到密钥，它和有密钥的设备都在线时会自动同步” |
| 推送时目标离线或失败 | 不报错给用户，下次触发重试；设备页供应商行显示“还没收到密钥”直到成功 |
| 两台设备几乎同时保存新密钥 | 服务端乐观锁让后写的一方重读：它的版本号再加一，最终以后写成功的密钥为准并同步给所有设备 |
| 主设备离开账号 | 沿用 `adopt`：有密钥的设备接手成为主设备；现在多台都有密钥，按乐观锁只有一台成功 |
| 网页版没有在线的自己的电脑或服务器 | 只读显示服务端元数据，所有修改按钮置灰并说明 |
| 网页版选中的设备在操作中离线 | 本次操作返回错误“X 不在线”，页面改用下一台在线设备重新读取 |
| 对方设备 riftd 版本旧，没有新接口 | 转发收到 404 提示“X 上的 Rift 版本太旧，请先更新”；推送收到 404 不重试，等它升级后的下一次触发 |
| 执行设备没装 Claude Code | 与本机任务相同：提示安装（决策 0099） |

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| PX-1 | 正常：请求体和 SSE 原样转发、密钥替换为本机密钥、响应头过滤；出错：本机没密钥 409、上游 401/5xx 原样返回、上游重定向不跟随；拒绝：非 Owner、Delegated、`web-gateway`、未知路径 | — | — |
| PX-2 | 正常：令牌查表转发；出错：转发设备拨号失败转成 Anthropic 错误；拒绝：无令牌、未知令牌、令牌释放后再用 | — | — |
| PX-3 | `tasks`：`via` 路由在本机启动、`Env` 指向本机入口、`CustomProvider=true`、不调用 `RemoteAgent`；路由在两轮之间从 `via` 变本机直连时下一轮改用直连 | 两个 riftd（假 tailnet）+ `fake-anthropic` + 假 claude：B 上的任务完成一轮，`fake-anthropic` 收到的是 A 的密钥 | 人工：真机 Mac + Linux 服务器跑演示场景 |
| PX-4 | 正常：保存密钥版本加一、对账只推给未确认的在线电脑和服务器、接收后存密钥不改路由、清除密钥全账号删除；出错：目标离线下次再推、版本回退被拒；拒绝：接收方拒绝手机、被分享用户、`web-gateway`、Delegated、未知字段 | 三个 riftd：A 保存密钥后 B、C 收到；C 离线时不推，上线后收到；A 改密钥后 B、C 换成新密钥；B 改成本机直连后 A 关掉，B 直连 `fake-anthropic` 成功 | — |
| PX-5 | `shared/providers.ts`：路由选项和“还没收到密钥”的文案；派生规则不看本机密钥 | — | e2e：设备页把路由改成本机直连 |
| PX-6 | 旧 `via` 任务发消息返回提示 | — | — |
| PX-7 | 远程调用带 `api_key` / `clear_key` 400；远程 `test` 不带 `provider_id` 400；转发白名单放行五条、不放行 `provider-key` / `provider-relay`；`shared/providers.ts` 选读取设备的规则 | 网页网关 + riftd：网页会话改路由、删除供应商成功，读不到密钥 | e2e（网页版）：供应商页能看到列表并改路由；Agent 配置编辑页能选供应商和模型 |

安全红线测试：订阅任务的进程环境里没有 `ANTHROPIC_BASE_URL` 的现有单测保留；新增“转发任务的进程环境和 `--settings` 里只有令牌、没有真实密钥”“服务端数据库和 riftd 日志里找不到同步过的密钥”。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 供应商的 `via` 从“Agent 在对方设备跑”改成“只转发模型请求，Agent 在执行设备跑” | 重要 | 负责人确认（2026-12-17） | 0107 |
| 2 | 同步密钥是否需要 6 位确认码（0071 第 2 条原计划） | 重要 | 负责人确认（2026-12-17）：不要 | 0108 |
| 3 | 同步方式 | 重要 | 负责人确认（2026-12-17）：不显示同步按钮，默认自动同步到所有电脑和服务器、跟随更新；使用方式默认仍是转发，可手动改为本机直连 | 0108 |
| 4 | 网页版供应商和 Agent 配置与桌面端一致 | 重要（修改 0077、0103） | 负责人要求（2026-12-17）；我的判断：添加供应商和填写密钥仍只在桌面端，这是“服务端不经手密钥”红线决定的，其余都开放 | 0110 |
| 5 | 主设备离线时是否自动改用本机直连 | 一般 | 自定：不自动，提示用户手动改 | 0108 |
| 6 | 已存在的旧 `via` 任务 | 一般 | 自定：提示新建任务，不做迁移 | 0107 |
| 7 | 新旧版本混用 | 一般 | 自定：不兼容旧的 `via` 托管，直接删除，给出“版本太旧”提示 | 0107 |
| 8 | 本机入口用单独的回环端口，而不是复用调试端口 `127.0.0.1:17443` | 一般 | 自定：单独端口。调试端口只在开发时开，且挂的是完整 API | 0107 |
| 9 | 网页版经哪台设备读写供应商 | 一般 | 自定：优先主设备，其次第一台在线的自己的电脑或服务器；不在服务端复制一份派生逻辑 | 0110 |

## 6. 对长期文档的影响

- 新增决策 0107（`via` 改为转发模型请求，部分取代 0073 第 9 条）、0108（密钥自动同步到自己的电脑和服务器，取代 0071 第 2 条的确认码）、0110（网页版供应商和 Agent 配置与桌面端一致，部分取代 0077、0103 第 3 条）。
- `docs/design/accounts-and-devices.md` 4.6：供应商任务的 Agent 一律在执行设备运行；密钥自动同步。
- `docs/design/sharing-and-server.md`：服务端只存 `key_revision`。
- `docs/product/requirements.md` 第 7 节：记一条“模型供应商借用方式（2026-12-17）”。
- `docs/product/milestones.md` M5-B：补一句改为转发 + 自动同步密钥。
- 开发完成后按决策 0106 把界面更新到总览画板。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-17 | 初稿 |
| 2026-12-17 | 记录长期方向：订阅共享走 Cindy 或 magpie 路线，本次不做 |
| 2026-12-17 | 按审查补充：令牌每请求重新解析路由、判断对方有无密钥的近似办法、不兼容旧版 `via` 托管 |
| 2026-12-17 | 负责人确认方案；同步密钥不要确认码；与修改设备名、设备设置一起开发 |
| 2026-12-17 | 负责人要求：同步密钥改为默认自动同步、无按钮，使用方式默认转发、可手动改本机直连；网页版供应商和 Agent 配置与桌面端一致（PX-7） |
| 2026-12-17 | 开发中定下的细节：远程请求里“出现”密钥字段指字段名出现（不论大小写、值空不空），出现不认识的字段也 400；不带 `provider_id` 的获取和测试返回 400；添加供应商在远程监听上没有这条路径（方法不对时 405） |
| 2026-12-17 | 网页版界面（PX-7）开发中定下的细节：读写的设备选“多数供应商的主设备”，并列或没有主设备在线时取第一台在线的自己的电脑或服务器；这台设备不答应了就重新选一次；自己的电脑和服务器都不在线时，网页版直接向服务端读 `GET /v1/providers`（账号转发白名单新增这一条，只有读取），显示名称、地址和模型；网页版保存和获取、测试时一律不带密钥字段 |
| 2026-12-17 | 开工时补充：负责人决定本次不考虑新旧版本兼容；密钥和保存时的服务地址绑定、`ProviderKeyPush` 带 `base_url`；本机密钥版本落后于服务端时停用，等推送到达 |
| 2026-12-17 | 开发 PX-4 时明确：对账的触发是保存或清除密钥之后、发现层每次刷新之后（不只在设备上线时），接收方在下一次刷新时接着推；服务端因别的设备先写入而拒绝时重读再写一次，失败时本机恢复原来的密钥；没有当前密钥的原因多一种“密钥已清除”。决策见 0108 |
| 2026-12-17 | 开发完成：设备页的模型供应商区块和供应商页共用同一种路由行；e2e 覆盖设备页改成本机直连、网页版改路由和编辑 Agent 配置 |
| 2026-12-17 | 修复：升级前保存的密钥版本是 0，和确认记录里“从没确认过”的 0 混在一起，对账时其他设备被当成已经送达，密钥一次都不推（设备页一直显示“还没收到密钥”）。确认记录改为区分“从没确认过”和“确认了版本 0”；补上老密钥也会同步的测试，原来的测试都是用新代码新建的供应商（版本从 1 起），没覆盖到 |
