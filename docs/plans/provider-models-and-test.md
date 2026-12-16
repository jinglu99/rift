# 模型供应商：自动获取模型列表与测试连接 技术方案

> 更新：2026-12-16
> 状态：草稿
> 里程碑：[milestones.md](../product/milestones.md) 中 M5-B（模型供应商）的补充功能

## 1. 目标与演示场景

用户在桌面端「设置 → 模型供应商」添加或编辑供应商时：

1. 填好服务地址和密钥后，表单自动获取这个服务提供的模型，以勾选列表显示，勾上的就是这个供应商可用的模型；列表里没有的可以手动输入添加。不用再去翻供应商文档抄模型名。
2. 点「测试」，选一个模型，几秒内看到「可用 · 1.4 秒」或者一句看得懂的原因（密钥被拒绝、没有这个模型、地址不对、连不上……），不用先建任务再等 Claude Code 重试 3 分钟才知道配错了。

演示：添加「智谱 glm」（`https://open.bigmodel.cn/api/anthropic` + 密钥）→ 自动列出 13 个模型 → 只勾 `glm-5.4` → 测试显示可用 → 保存。把密钥改错一位再测试 → 显示「密钥被拒绝」。

起因：用户配置 glm 后建任务，页面 3 分钟无反应，最后只显示「Claude Code 未登录」（已另行修复，见决策 0083）。负责人要求在添加供应商时就能拉取模型和测试。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| PM-1 | riftd 获取模型列表 | 本地 socket `POST /v1/providers/models` 传类型、地址、密钥（或已保存供应商的 id），返回模型 id 和显示名；Anthropic 格式（`has_more`/`last_id`）、智谱格式（`hasMore`/`lastId`）、OpenAI 格式（`data[].id`）都能解析；本地模型在 `/v1/models` 不可用时退回 Ollama `/api/tags`；服务没有列表接口时返回「这个服务不提供模型列表，请手动填写」 |
| PM-2 | riftd 测试连接 | 本地 socket `POST /v1/providers/test` 传同样的参数加一个模型，向 `/v1/messages` 发一条最短消息，返回「可用 + 耗时」或分类后的失败原因（见 3.6） |
| PM-3 | 表单自动获取并勾选模型 | 添加和编辑改为单独的子页面（面包屑「模型供应商 / 添加供应商」），不再在列表里展开表单。地址和密钥都填好（或编辑时地址填好且已存有密钥）后自动获取一次；有「重新获取」按钮；模型只用勾选列表选择（去掉原来的多行文本框），列表可筛选、可全选，底部输入框按回车手动添加列表里没有的模型；获取失败只提示，不挡手动添加和保存 |
| PM-4 | 测试按钮 | 编辑页底部「测试连接」栏：模型选择（取自已勾选的模型，默认第一个）+「测试」按钮 +「会发一条很短的消息，消耗少量额度」；测试中按钮显示进行中且不能重复点；结果显示在栏下方，失败时附供应商原话；测试不是保存的前提。列表页每个供应商卡片也有「测试」按钮（用已保存的配置测第一个模型），结果只显示在当前界面、不保存；本机不直接连接的供应商按钮不可用 |
| PM-5 | 测试设施 | 新增假 Anthropic 接口程序 `test/fake-anthropic`，供集成测试和 e2e 使用 |

### 不做的事

- 不经 Claude Code 测试（负责人选了直接调接口）。所以「Claude Code 实际用的是不是这把密钥」这类问题测不出来，由决策 0083 的单测和集成测试兜底。
- 不在保存时强制测试，不定时自动检测供应商可用性。
- 手机端、网页版不改：它们本来就不能编辑供应商（网页版仍返回「请在电脑上设置」）。
- 不做 OpenAI 协议的供应商类型；OpenAI 格式只用于解析模型列表。
- 不记录、不展示每个模型的价格、上下文长度等元数据。

## 3. 技术方案

### 3.1 整体流程

```mermaid
sequenceDiagram
  participant UI as 桌面端表单
  participant Main as Electron 主进程
  participant D as riftd（本地 socket）
  participant P as 供应商接口
  UI->>Main: listProviderModels / testProvider（IPC）
  Main->>D: POST /v1/providers/models | /test
  D->>D: 校验地址；确定密钥（表单填的 > 已保存的 > 本地模型占位）
  D->>P: GET /v1/models 或 POST /v1/messages（x-api-key + Bearer）
  P-->>D: 响应
  D-->>Main: 模型列表 / 测试结果（不含密钥）
  Main-->>UI: 显示
```

请求由用户这台电脑上的 riftd 发出，密钥只在本机内存和本机的 `provider-secrets.json` 之间流动，不经过 rift-server。

### 3.2 协议和接口变更

只新增类型和接口，不改已有字段，`protocol.Version` 不变。`shared/types.ts` 同步镜像。

```go
// ProbeProviderRequest 描述要探测的供应商：表单里还没保存的值，或已保存供应商的 id。
type ProbeProviderRequest struct {
	ProviderID string       `json:"provider_id,omitempty"` // 编辑已有供应商时传，用于取已保存的密钥
	Kind       ProviderKind `json:"kind"`
	BaseURL    string       `json:"base_url"`
	APIKey     string       `json:"api_key,omitempty"` // 表单里填了就用它，优先于已保存的
	Model      string       `json:"model,omitempty"`   // 只有测试用
}

type ProviderModelsResponse struct {
	Models      []ModelInfo `json:"models"`                // 复用已有 ModelInfo{id, name}；name 取 display_name，没有就空
	Truncated   bool        `json:"truncated,omitempty"`   // 超过 5 页或 500 个，只返回了前面的
	Unsupported bool        `json:"unsupported,omitempty"` // 第三方 API 的列表接口 404/405：不算出错，界面提示手动填写
}

type ProviderTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Reason    string `json:"reason,omitempty"`  // key_rejected / model_not_found / not_found / rate_limited / server_error / unreachable / timeout / bad_response
	Message   string `json:"message,omitempty"` // 给用户看的中文一句话，可附供应商原话（已脱敏、截断）
}
```

riftd 新接口（只挂在本地 socket，`s.Remote` 时不注册；与编辑接口一样经 `ownerGuard`）：

| 方法 路径 | 请求 | 成功 | 失败 |
|---|---|---|---|
| `POST /v1/providers/models` | `ProbeProviderRequest` | 200 `ProviderModelsResponse`（服务不提供列表时 `unsupported:true`） | 400 参数不对（沿用保存时的地址校验文案）；409 本机不直接连接这个供应商；502 带中文原因（密钥被拒、连不上、超时、返回的不是模型列表） |
| `POST /v1/providers/test` | `ProbeProviderRequest`（`model` 必填） | 200 `ProviderTestResult`（测试失败也是 200，`ok:false`，因为“测出问题”是正常结果） | 400 参数不对 |

桌面端：`preload.ts` 新增 `listProviderModels(req)`、`testProvider(req)`，IPC 名 `riftd:provider-models`、`riftd:provider-test`；`main.ts`、`routes.ts` 照现有供应商接口接线；`web/webrift.ts` 两个都返回 `noLocal`。

### 3.3 数据存储

不新增存储。探测用的密钥（表单里填的）只在这次请求的内存里，不落盘、不写日志；已保存的密钥经 `(*Secrets).Get` 读取。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol/provider.go` | 新增 3.2 的三个类型 |
| `internal/providers/probe.go`（新文件） | `Prober`：构造时注入 `*http.Client` 和超时；`ListModels`、`Test`；解析三种列表格式、翻页、错误分类、脱敏 |
| `internal/providers/service.go` | `Service.ListModels` / `Service.TestProvider`：复用保存时的地址校验，确定密钥后调 `Prober` |
| `internal/api/providers.go` | `Providers` 接口加两个方法，注册两个路由；错误经现有 `providerReply` |
| `shared/types.ts` | 镜像新类型 |
| `shared/providers.ts` | 纯函数：把获取结果和已选模型合并成勾选列表（默认勾选规则、上限 50、保留手动添加的模型）、筛选、手动添加去重 |
| `desktop/src/preload.ts`、`main.ts`、`routes.ts`、`web/webrift.ts` | 接线 |
| `desktop/src/Providers.tsx` 及新的编辑子页面组件 | 列表页卡片（含测试按钮）；添加 / 编辑子页面：自动获取、勾选列表、手动添加、测试栏。界面以画板 `.artideck/artifacts/artboard/provider-settings/` 为准 |
| `test/fake-anthropic`（新程序） | 假接口，见 4 |
| `Makefile` | `e2e` 目标编译 `bin/e2e/fake-anthropic` |

### 3.5 安全

- **凭证不离开设备**：请求只从本机 riftd 发到用户自己填的供应商地址，和 Claude Code 跑任务时一样（决策 0071、0083）；不经过 rift-server。
- **不泄露到日志和返回里**：供应商返回的原话在放进 `message` 前把密钥原文替换成 `***`，并截断到 200 字；`log.Printf` 不打印请求体和请求头。单测把密钥塞进假接口的报错里，断言返回和日志里都没有它。
- **只对设备主人开放**：两个接口只在本地 socket 注册，远程（tailnet / 中转）请求拿到 404；与现有编辑接口相同。
- **地址限制**：复用保存时的地址规则：本地模型只允许回环地址；第三方 API 的非回环地址必须是 https。只复用 `providers.go` 里的 `validateURL`，不调用整套 `Validate`，因为后者还要求名称、`HomeDeviceID` 和至少一个模型。所以这两个接口不会被用来访问保存时本来就不允许的地址。
- **已保存的密钥不发往新地址**：编辑已有供应商时，只有表单里的地址和已保存的完全相同，才用已保存的密钥。地址改了而密钥留空时，返回 400「改了服务地址，请重新填写密钥再获取或测试」。（我定的：防止已存的密钥被发到打错或陌生的域名）
- **OAuth 订阅路径不受影响**：只探测用户配置的第三方 / 本地供应商，不读、不发 Claude 登录凭证。

### 3.6 失败和边界情况

请求头与 Claude Code 实际发出的一致（决策 0083）：`x-api-key` 和 `Authorization: Bearer` 都带上密钥，另加 `anthropic-version: 2023-06-01`。本地模型没填密钥时用已有的占位密钥。

**获取模型列表**（超时 15 秒）：

1. `GET {地址}/v1/models?limit=1000`。顶层有 `data` 数组就取 `data[].id`、`data[].display_name`。`has_more` 或 `hasMore` 为真时带 `after_id={last_id 或 lastId}` 翻页，最多 5 页、500 个，超出截断并提示。
2. 状态码 200 但没有 `data` 数组（智谱密钥错时就是这样，错误在 body 里）：按「服务拒绝了请求」报错，附上 body 里的 `msg` / `message` / `error.message`。
3. 401、403：「密钥被拒绝，请检查密钥」。
4. 404 或 405：本地模型改试 `GET {地址}/api/tags`（Ollama，`models[].name`）；第三方 API 直接报「这个服务不提供模型列表，请手动填写」。
5. 连不上或超时：「连不上这个地址」或「等了 15 秒没有响应」。
6. 去重，保持服务返回的顺序。

**测试**（超时 30 秒）：`POST {地址}/v1/messages`，body 为 `{"model":…,"max_tokens":1,"messages":[{"role":"user","content":"hi"}]}`。

| 结果 | `reason` | 给用户的话 |
|---|---|---|
| 2xx | — | 可用 · N.N 秒 |
| 401 / 403 | `key_rejected` | 密钥被拒绝，请检查密钥 |
| 400，且错误信息提到 model / 模型；或 404 且 `error.type=not_found_error` | `model_not_found` | 没有这个模型（附原话） |
| 其他 404 | `not_found` | 地址不对：这个地址下没有 Messages 接口 |
| 429 | `rate_limited` | 请求太频繁或额度用完（附原话） |
| 5xx | `server_error` | 供应商服务出错（附原话） |
| 连接失败 | `unreachable` | 连不上这个地址 |
| 超时 | `timeout` | 等了 30 秒没有响应 |
| 其他（如返回的不是 JSON） | `bad_response` | 供应商返回了看不懂的内容（附状态码） |

**其他边界情况**：

- **编辑时密钥留空**：地址没改就用已保存的密钥，地址改了就要求重新填（见 3.5）。新建时密钥留空：第三方 API 直接返回 400「请先填写密钥」，本地模型用已有的占位密钥 `rift-local`。桌面端判断“条件满足、可以自动获取”时也按类型区分：本地模型只要有地址即可。
- **不在执行设备上**：供应商有归属设备（`home_device_id`），其他设备默认借用它来跑任务。探测只在“本机直接连接这个供应商”时做：新建时，或者本机就是归属设备，或者本机的路由是直接连接。其他情况下，获取和测试按钮不可用，并提示「请在〈归属设备名〉上获取或测试」。不做跨设备探测。（我定的：跨设备转发要新增远程接口，而决策 0073 规定修改只在本机，不值得为此扩大范围）
- **显示名不保存**：获取到的 `display_name` 只显示在勾选列表里。保存的仍只有模型 id，现有的 `providerRequest` 不变。（我定的）
- **表单在请求中途被改了**：桌面端只采用最后一次请求的结果，旧请求的结果丢弃。
- **重复点击**：进行中时按钮不可点。
- **自动获取的时机**：地址或密钥输入框失去焦点、或切换类型时，若条件满足、且和上次获取用的参数不同，才自动获取。不在每次按键时请求。
- **勾选规则**：原本没有模型时默认全选（最多 50 个，超出的不勾，并提示最多 50 个）；原本有模型时，只勾已有的，不自动加别的。已保存或手动添加、但获取结果里没有的模型仍显示在列表里并保持勾选，标「手动添加」。服务不提供模型列表时，列表只显示已选模型和手动添加输入框。
- **页面结构**：负责人在画板上选了方案 A（勾选列表为主，不保留多行文本框）。编辑页底部是「保存 / 取消」，右侧提示「不测试也能保存」；编辑已有供应商时另有「删除供应商」。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| PM-1 | `probe_test.go`（httptest）：Anthropic 格式（含翻页）、智谱 camelCase 翻页、OpenAI 格式、200 但没有 data（拒绝）、401、404 → 第三方报不支持、404 → 本地模型退回 `/api/tags`、超时、翻页上限截断、去重；请求头里两种密钥头都有；`service_test`：用表单密钥、用已保存密钥、新建无密钥报错、本地模型地址非回环被拒；`api` 测试：两个路由只在本地 socket 存在、远程 404，错误文案不含密钥 | — | e2e：添加「第三方 API」类型的供应商，地址填 `http://127.0.0.1:<端口>`（回环地址允许用 http），指向 fake-anthropic，密钥填 fake 的 `--key` → 自动出现模型列表 → 取消勾选一个、手动添加一个 → 保存后列表页显示的模型正确。另用本地模型类型、不填密钥获取一次，此时 fake 要用 `--key rift-local` 启动 |
| PM-2 | `probe_test.go`：2xx 和耗时、401、400 提到 model、404 not_found_error、其他 404、429、500、连接被拒、超时（注入短超时）、非 JSON；假接口在报错里回显密钥时，返回的 `message` 已脱敏 | — | e2e：测试成功显示「可用」；把密钥改错后测试显示「密钥被拒绝」（fake-anthropic 校验固定密钥） |
| PM-3/4 | vitest：`shared/providers.ts` 的纯函数（原本为空时全选、上限 50、保留手动添加、取消勾选、筛选、手动添加去重） | — | 上面的 e2e（含从列表进入编辑子页面、手动添加一个模型、列表页卡片测试）；人工用智谱真实地址看一遍 |
| PM-5 | — | fake-anthropic 只服务本地回环，参数：`--addr`、`--key`、`--models` | — |

`test/fake-anthropic`：一个零依赖 Go 小程序，实现 `GET /v1/models`（分两页返回，测翻页）和 `POST /v1/messages`。密钥不对返回 401，模型不存在返回 400。供 e2e 和人工调试使用。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 测试走直接调接口还是起 Claude Code | 重要 | 负责人确认：直接调接口 | 0084 |
| 2 | 新增 riftd 访问用户供应商地址的出站请求 | 一般 | 自定：与跑任务时访问的地址、带的密钥相同，不扩大范围（决策 0071 已允许宿主机访问用户配置的端点） | 0084 |
| 3 | 测试会消耗一点供应商额度（max_tokens=1） | 一般 | 自定：只在用户点「测试」时发，不自动测；按钮旁提示「会消耗少量额度」 | 0084 |
| 4 | 列表接口返回 200 但内容是错误 | 一般 | 自定：没有 `data` 数组就按失败处理 | — |
| 5 | 勾选默认值 | 一般 | 自定：见 3.6 | — |
| 6 | 地址改了时能否用已保存的密钥 | 一般 | 自定：不能，要求重新填写（3.5） | 0084 |
| 7 | 在非归属设备上编辑时的探测 | 一般 | 自定：只在本机直接连接这个供应商时探测，不做跨设备探测（3.6） | 0084 |

## 6. 对长期文档的影响

- 新增 `docs/decisions/0084-provider-probe.md`（上表 1–3），并登记到 `docs/decisions/README.md`。
- `AGENTS.md` 目录表加上 `test/fake-anthropic`。
- `docs/design/testing.md` 的假程序清单加上 fake-anthropic。
- `docs/plans/m5-remote-agent-and-providers.md` 的变更记录里加一行，指向本方案。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-16 | 初稿 |
| 2026-12-16 | 按实施前审查补充：地址改了要重新填密钥、非归属设备不探测、显示名不保存、e2e 用回环 http 地址、只复用 `validateURL` |
| 2026-12-16 | 按画板定稿（负责人选方案 A）：添加 / 编辑改为子页面，模型只用勾选列表 + 手动添加，去掉多行文本框；列表页卡片加测试按钮 |
| 2026-12-16 | 实现时补充（决策 [0084](../decisions/0084-provider-probe.md)）：服务不提供列表改为 200 加 `unsupported`，超出翻页上限加 `truncated`；本机不直接连接返回 409；`message` 的第二行引用供应商原话；不跟随重定向；获取中或获取失败时「测试」按钮仍可点；列表获取失败的文案按画板写 |
