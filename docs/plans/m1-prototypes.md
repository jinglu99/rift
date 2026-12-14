# M1 原型验证 技术方案（验证计划）

> 更新：2026-12-14
> 状态：已完成（A1–A4 只完成了不依赖登录的部分，见第 8 节）
> 里程碑：[milestones.md](../product/milestones.md) 中的 M1

## 1. 目标与演示场景

在写正式代码前，把会推翻设计的未知项变成“可行 / 不可行 / 有条件可行”的结论，每条带复现步骤，并录下真实 CLI 的输出作为 M2 起假 Agent 的回放素材。

演示：`go run ./prototypes/claude` 用真实 Claude Code 完成一次流式输出、一次权限审批往返、一次中断、一次 `--resume`；`go run ./prototypes/agy` 用真实 agy 完成 ACP 初始化、一次权限请求往返、`session/load`。

## 2. 功能点（待验证项）

| 编号 | 待验证项 | 对应 | 怎么试 | 什么算可行 |
|---|---|---|---|---|
| M1-A1 | Claude Code 流式输出 | R4、F7 | Go 启动 `claude -p --input-format stream-json --output-format stream-json --verbose --permission-prompt-tool stdio --include-partial-messages --session-id <uuid>`，经 stdin 发一条消息 | 收到 `system/init`、`stream_event` 增量、`assistant`、`result`，`result.session_id` 等于传入的 uuid |
| M1-A2 | 权限审批往返 | F7、F9 | 让 Agent 执行一条需要审批的 Bash 命令，宿主分别回 allow / deny | 收到 `control_request/can_use_tool`；allow 后命令执行，deny 后 Agent 收到拒绝信息且进程不退出 |
| M1-A3 | 中断 | F7、F18 | 长回答进行中发 `control_request/interrupt` | 当前轮结束（有 `result`），进程存活，可继续发下一条消息 |
| M1-A4 | 恢复会话 | F5、F7 | 关闭进程后用 `--resume <uuid>` 重启并询问上一轮内容 | Agent 记得上一轮内容，`session_id` 不变 |
| M1-A5 | tsnet 加入 tailnet、与官方客户端共存 | F1、D1 | 本机同时运行官方 Tailscale 与 tsnet 原型，互相 ping、各自访问对方 | 两个成员都在线、互不影响路由 |
| M1-A6 | OAuth 标签密钥 + `AdvertiseTags` | D2 | 用 OAuth client 签发 `tag:rift-device` 密钥加入 | 节点直接带标签上线，无需后台批准 |
| M1-A7 | grants 访问规则在个人免费版可用 | D4 | 写入第 3.2 节的 grants 规则后测端口通断 | 7443 通、其他端口不通 |
| M1-B1 | agy ACP 权限审批回调 | R3 | ACP 客户端发 `session/prompt` 让其执行命令 | 收到 `session/request_permission`，回复后继续 |
| M1-B2 | agy ACP 恢复会话 | R3 | `initialize` 能力里是否有 `loadSession`；新进程 `session/load` 原会话 | 能恢复并记得上文 |
| M1-B3 | agy 能否关闭内置文件和 shell 工具 | R2 | 查找 ACP / CLI / 配置里禁用工具的方式；声明 `clientCapabilities.fs/terminal` 后观察工具是否改走客户端 | 有可靠办法让文件和命令只走我们提供的工具 |
| M1-C | React Native + tsnet（iOS 真机） | R1、R6、D3 | Expo 原生模块包装 gomobile xcframework，登录、发现、前后台切换 | 回到前台 5 秒内重连并补拉 |
| M1-W | Windows 上的 Claude Code、agy、riftd 雏形 | R8 | 在 Windows 机器上运行 | 三者都能运行，记录差异 |

### 不做的事

- M1-A5～A7（tsnet）挪到 M3 开工前，M1-C 挪到 M4 开工前，M1-W 挪到 M6 开工前（负责人 2026-12-14 确认）。本迭代只完成 M1-A1～A4、M1-B1～B3。

- 原型不进 `make check`、不写正式测试；原型代码放 `prototypes/`，M2 起正式实现在 `internal/agent/*`。
- 不做界面。

## 3. 技术方案

### 3.1 原型代码位置

`prototypes/claude`、`prototypes/agy`：独立的 `main` 包，只用标准库，可以随时删除。录制结果去掉令牌和个人路径后放到 `test/fake-agents/fixtures/`。

### 3.2 协议和接口变更

无。原型结论会影响 M2 的 `internal/agent` 接口，在 M2 方案里落地。

### 3.3 数据存储

无。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `prototypes/` | 新建，原型代码（见决策 0007） |
| `test/fake-agents/fixtures/` | 录制的真实输出 |
| `docs/research/agent-integration.md` | 写入结论 |

### 3.5 安全

- 原型使用当前用户环境里已有的 CLI 登录，不读取、不打印、不保存任何令牌。
- 录制素材入库前用脚本扫描 `sk-ant-`、`oat01`、`Bearer`、用户主目录路径，发现即替换。

### 3.6 失败和边界情况

记录 CLI 异常退出、未登录、协议字段缺失时的真实表现，作为 M2 的错误处理依据。

## 4. 测试计划

原型不写自动化测试；每个结论附复现命令。录制素材在 M2 由假 Agent 回放，覆盖审批、中断、恢复、异常退出。

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 原型代码放在哪里 | 一般 | 自定：放仓库 `prototypes/`，标准库实现，M2 后可删 | 0007 |
| 2 | M1-A5～A7 需要 Tailscale 账号、OAuth client 和 tailnet 管理权限 | 重要（外部账号） | 负责人确认：本迭代跳过，挪到 M3 开工前验证 | — |
| 3 | M1-C 需要 iPhone 真机和 Xcode 签名；M1-W 需要 Windows 机器 | 重要（外部设备） | 负责人确认：本迭代跳过；M1-C 挪到 M4 开工前，M1-W 挪到 M6 开工前 | — |
| 4 | 原型会消耗真实 Agent 额度 | 一般 | 自定：每个原型只发少量短消息 | — |

## 6. 对长期文档的影响

- `docs/research/agent-integration.md`：每项结论和复现步骤
- `docs/design/device-discovery.md`：D1、D2、D4 结论
- `docs/product/requirements.md`：R2、R3 结论，F14a 是否支持 agy；不可行项的替代方案写进第 7 节

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-14 | 初稿 |
| 2026-12-14 | 负责人确认 tsnet、iOS、Windows 三项跳过，分别挪到 M3、M4、M6 开工前 |
| 2026-12-14 | 本机 Claude Code 未登录，负责人决定暂不登录：A1–A4 改为“确认参数和错误表现 + 按文档手写素材”，登录后补录 |

## 8. 结论

详细结论和复现步骤见 [agent-integration.md 第 7 节](../research/agent-integration.md)。

| 编号 | 结论 |
|---|---|
| M1-A1～A4 | 部分验证：参数组合、会话 ID、未登录时的输出和 `initialize` 响应已用真实 CLI 确认；审批往返、中断、`--resume` 未能实测，M2 先用手写素材 `claude-protocol-synthetic.jsonl`，登录后用 `prototypes/claude` 补录 |
| M1-A5～A7 | M3 中在真实 tailnet 上验证（2026-12-15）：A6 可行，前提是 OAuth 凭证只挂 `tag:rift-server`（决策 0019）；A7 grants 可用，tsnet 成员只提供 7443；A5 与官方客户端共存未验证（测试机都没装）。详见 agent-integration.md 7.4 |
| M1-B1 | 可行；ACP 没有“总是允许”选项，riftd 自己实现 |
| M1-B2 | 可行；`session/load` 回放历史后继续 |
| M1-B3 | 有条件可行；`disableBuiltInTools` 不生效，改用 `.agents/agents/*.md` 的 `excludeDefaultComponents: true` + `--agent` |
| M1-C | 推迟到 M4 开工前 |
| M1-W | 推迟到 M6 开工前 |
