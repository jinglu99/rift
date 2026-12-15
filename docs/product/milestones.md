# 开发里程碑

> 更新：2026-12-15
> 功能编号见 [requirements.md](requirements.md)，测试要求见 [testing.md](../design/testing.md)。

## 迭代流程

每个里程碑按以下顺序推进：

1. **细化功能点、写技术方案**：复制 [plans/TEMPLATE.md](../plans/TEMPLATE.md) 为 `docs/plans/m<编号>-<英文名>.md`，把本页的范围拆成可单独验收的功能点，写完整的技术方案和测试计划。
2. **确认项**：方案里的待确认项按 [decisions/README.md](../decisions/README.md) 分级。重要的找项目负责人确认；一般的自己定，结论写进方案并记一条决策记录，不等确认。方案写完、重要项都有结论后即可开工。
3. **开发**：按功能点实现；开发中方案要改的，先改方案再改代码；新做的技术决策随时写进 `docs/decisions/`。
4. **验收**：每个功能点满足验收标准，演示场景跑通，方案状态改为“已完成”，同步更新方案第 6 节列出的长期文档。

M1 原型验证同样要先写方案，内容是验证计划：每个待验证项怎么试、什么结果算可行。

每个里程碑结束时都要有一个能演示的完整场景，并满足：`make check` 通过；新功能按 testing.md 的要求有测试覆盖；涉及桌面端和 riftd 链路的场景补进 `make e2e`；改动过的设计同步更新文档。不排日期，按顺序推进，上一个完成再开始下一个（原型之间可以并行）。

## 总览

| 里程碑 | 一句话目标 | 功能 | 前置 |
|---|---|---|---|
| M0 工程骨架 | 能编译、能检查、能测试 | — | — |
| M1 原型验证 | 把高风险的未知项变成结论 | 原型 A / B / C | M0 |
| M2 本机任务 | 在自己的 Mac 上用桌面端跑完一个 Claude Code 任务 | F3、F5–F7、F9、F22–F24、F26 | M1-A（Claude Code 部分） |
| M3 多设备 | 在桌面端让另一台自己的设备跑任务 | F1、F1a、F2（macOS/Linux）、F4、F9a、F25；服务端基础 | M2、M1-A（tsnet 部分，M3 开工前验证） |
| M4.6 服务端中转 | 设备之间不能直连时经服务端中转；tsnet 变成可选 | 反馈 #28；relay-and-connectivity.md | M4.5（等它合入 main 后开工） |
| M4 手机 App | 在手机上查看、审批、发起任意设备上的任务 | F15–F21 | M3、M1-C |
| M5 借用额度 | 在 A 设备的文件上用 B 设备的 Claude Code 额度；接入 agy | F8、F10–F13、F14a | M3 |
| M6 分享 | 把设备分享给家人，对方在 Windows 电脑上也能用 | F14、F2（Windows） | M5、M1-Windows（M6 开工前验证） |
| M7 MVP 发布 | 家人能自己装好、自动更新、日常使用 | 自动更新、安装包、发版清单 | M4、M6 |

M4 和 M5 都只依赖 M3，可以调换顺序；按“先让手机能用”的顺序排在前面。

## M0 工程骨架（已完成）

- Go 模块、riftd / rift-server 入口、`internal/` 分包、协议类型
- 桌面端（Electron + React + Tailwind）读到本机 riftd 的信息
- 手机端（Expo）空壳和主题
- `make check`（三端单测、集成测试）、`make e2e`、CI、项目规范、文档目录

## M1 原型验证（已完成，部分推迟）

结论见 [plans/m1-prototypes.md](../plans/m1-prototypes.md) 第 8 节。

目标：在写正式代码前，把会推翻设计的未知项验证掉。原型代码可以丢弃，结论必须写回文档。

| 原型 | 验证内容 | 对应待验证项 | 结论写到 |
|---|---|---|---|
| A | riftd 驱动 Claude Code：流式输出、一次权限审批往返、一次中断、`--resume` 恢复；tsnet 加入 tailnet，和官方 Tailscale 客户端共存 | R4、D1、D2、F1（OAuth 标签密钥）、D4（grants） | agent-integration.md、device-discovery.md |
| B | `agy acp`：权限审批回调、`session/load`、能否关闭内置文件和 shell 工具 | R2、R3 | agent-integration.md、requirements.md 的 F14a |
| C | React Native 原生模块嵌入 tsnet：iOS 真机登录、发现设备、前后台切换后重连 | R1、R6、D3 | agent-integration.md |
| Windows | 一台 Windows 电脑上跑 Claude Code、agy 和 riftd 雏形 | R8 | requirements.md 风险表 |

负责人 2026-12-14 确认：原型 A 的 tsnet 部分挪到 M3 开工前、原型 C 挪到 M4 开工前、Windows 挪到 M6 开工前验证；M1 只完成原型 A 的 Claude Code 部分和原型 B。

完成标准：

- 每项待验证都有明确的“可行 / 不可行 / 有条件可行”结论，带复现步骤
- 不可行的项已经在 requirements.md 决策记录里给出替代方案
- 录下 Claude Code 和 agy 的真实输出，作为后续假 Agent 的回放素材（去掉令牌和个人路径）

## M2 本机任务（已完成，真实 CLI 人工验收待登录后补）

目标：只在一台 Mac 上，不联网到其他设备，把任务的完整生命周期做扎实。

范围：

- riftd：`AgentAdapter` 的 Claude Code 实现（F6、F7）、权限模式（F9）、工作目录白名单（F3）、SQLite 持久化和重启恢复（F5）
- 本地 API：创建任务、发消息、事件流（带递增序号）、审批、中断
- 桌面端：三栏布局（F22）、权限确认（F23）、新建任务（F24，只能选本机）、riftd 未运行提示（F26）

M0 检查遗留、在本迭代修复的工程问题（写进 M2 方案的功能点）：

- `desktop/src/types.ts` 缺少协议里的 `Load`；增加能发现 Go 和 TS 协议类型不一致的检查
- Agent 版本检测测试在全量并行时偶尔超时失败
- `internal/agent/claude`、`agy`、`cmd/rift-server` 补测试
- 桌面端页面加内容安全策略（CSP）
- 手机端纳入 lint 和格式检查（和桌面端统一用 oxlint / oxfmt）
- 固定 Node 版本（`.nvmrc` 或 `engines`），和 CI 一致
- riftd、桌面端、手机端的版本号统一来源

演示场景：在桌面端新建任务 → 看到流式输出 → 批准一次命令 → 中断后追加消息 → 重启 riftd 后任务和记录还在。

测试：

- 假 Agent 回放 M1 录制的 stream-json，覆盖审批、中断、恢复、CLI 异常退出
- 白名单外的路径被拒绝
- e2e 补上“新建任务 → 审批 → 完成”主流程

## M3 多设备（已完成，Docker 镜像和服务端正式部署推迟到 M7）

目标：自己的多台设备互相发现，在桌面端选另一台设备执行任务。

范围：

- rift-server：管理员账号、tailnet 加入密钥签发、自动写入 tailnet 访问规则、身份令牌签发（sharing-and-server.md）
- riftd：`riftd up --join` 加入 tailnet（F1）、自动发现（F1a）、远程接口鉴权（F9a：tailnet 标签 + 身份令牌）、设备状态（F4）
- 部署：macOS launchd、Linux 安装脚本和 Docker 镜像（F2，Windows 留到 M6）
- 桌面端：设备管理（F25）、新建任务可选其他设备作为执行设备

演示场景：在 Linux 服务器上运行一条加入命令 → Mac 桌面端的设备列表自动出现这台服务器 → 选它跑一个任务并完成审批。

测试：

- 鉴权的拒绝路径：没有标签、令牌过期、令牌绑定的设备 ID 不符、伪造签名
- 服务端接口的单测和集成测试（真实 rift-server + riftd，tailnet 部分注入 WhoIs 结果）
- 发版清单里“两台真实设备经 tailnet 互相发现”这一项第一次人工通过

## M4 手机 App

目标：手机上能完成桌面端的核心操作。

范围：tsnet 原生模块（按 M1-C 的结论）、设备列表（F15）、任务列表和列表内审批（F16）、任务详情（F17）、对话（F18）、审批卡片（F19）、新建任务（F20）、断线补拉（F21）；界面以画板为准。

演示场景：手机锁屏一会儿后打开 → 自动重连并补齐漏掉的输出 → 在列表里直接批准一个命令 → 桌面端的同一张审批卡片同步消失。

测试：

- 手机端单测覆盖状态归约、事件补拉、重连逻辑
- 手机和桌面同时审批同一请求，只生效一次（幂等）
- Android APK 真机过一遍发版清单里的手机项（iOS 等有签名再做，负责人 2026-12-15 确认）

## M4.6 服务端中转（设计已确认，等 M4.5 合入后开工）

设计：[relay-and-connectivity.md](../design/relay-and-connectivity.md)（负责人 2026-12-15 确认，决策 0047–0052）。M4.5（账号与多设备，分支 `cindy/silent-kapitsa`）合入 main 后才开工，排在恢复 M4 之前；开工前按 TEMPLATE 写 `docs/plans/m4.6-relay.md`。M4.5 不单独发版，和本里程碑一起作为协议版本 2 发布。

目标：两台我能用的设备只要都能连上服务端，就一定能互相访问；有 tsnet 时优先走 tsnet，不通退回服务端中转；服务端不配 Tailscale 也能完整运行。

范围（按设计第 15 节分步）：

1. 设备密钥和 TLS 1.3 双向认证（含全部加固项）、令牌绑定公钥、`auth.Remote` 新规则（先只在 tsnet 路上）
2. rift-server 中转服务：控制连接、dial/accept 拼接、`server-info`、tailnet 可选、防滥用上限、按天流量统计、撤销和移除时立即断流
3. riftd 和手机节点接入中转：选路和切换、设备目录以服务端为准、连接方式字段
4. 桌面端和手机端界面：设备卡片“直连 / 中转”、服务端一节说明、“尝试直连”开关、服务端离线提示新文案（画板 `d-devices-path`、`d-settings-server`、`d-devices-offline`、`devices-path`）
5. 文档收尾（M4.5 决策合入后的标记）和真机验证

演示场景：服务端不配 Tailscale 凭证 → Mac 和 Linux 服务器登录同一账号 → 设备卡片显示“中转”，在服务器上跑一个任务并完成审批；再给服务端配上 Tailscale 凭证 → 两台设备自动加入 tsnet，卡片变成“直连”；断开 tsnet → 进行中的事件流自动切到中转、不丢输出。

测试：

- TLS 加固项逐条有拒绝用例；令牌 `key` 不符、被别的设备拿去用、已移除设备、已停用账号在两条路上都被拒
- 中转服务的越权：未登录、目标不是我能用的设备、目标是手机、撤销分享后的在途连接
- 选路和切换：假中转 + 假 tailnet 注入不通、中断、恢复，事件流不丢
- 发版清单：两台真实设备，一台只能中转、一台走 tsnet；服务端在 Caddy 后面

## M5 借用额度

目标：按 Cindy 的设计，Agent 在额度设备上运行，文件和命令在执行设备上执行。先只支持 Claude Code（F14a）。

范围：接入 agy（F8，负责人 2026-12-15 确认放进本迭代；借用额度仍先只支持 Claude Code）；额度设备运行 Claude Code 并禁用内置文件和 shell 工具（F11、F12）；riftd 提供同名 MCP 工具，经 tailnet 转到执行设备执行；执行设备的白名单和审批照常生效（F13）；新建任务时分别选择执行设备和额度设备（F10）。

演示场景：在 Mac 上的项目里新建任务，额度设备选 Linux 服务器 → Agent 在服务器上运行，读写的是 Mac 上的文件 → Mac 上弹出命令审批。

测试：

- 安全红线：额度设备的进程环境里没有 `ANTHROPIC_BASE_URL`，网络请求里没有转发令牌
- MCP 工具在执行设备上越过白名单时被拒绝
- 工具调用在断线重连后不重复执行

## M6 分享

目标：把设备分享给其他用户，对方不需要 Tailscale 账号。

范围：

- rift-server：邀请（只有管理员能发）、用户加入、分享规则（给谁、哪些 Agent 和额度、哪些目录、命令由谁审批）
- riftd：按分享规则鉴权，使用者自己审批命令
- 桌面端和手机端：分享设置、用户管理页（画板第 2 轮已定）
- Windows：riftd 作为 Windows 服务、双击安装包、本地连接用命名管道（F2）

演示场景：给家人发邀请 → 家人在 Windows 电脑上双击安装并加入 → 你把 Mac 分享给他 → 他用你的 Mac 和额度跑任务，审批在他自己的设备上弹出 → 你取消分享后他立即不能再用。

测试：

- 分享规则的越权路径：未被分享的设备、未授权的目录、未授权的 Agent、分享取消后的在途请求
- Windows 上的集成测试（命名管道、服务启停）进 CI

## M7 MVP 发布

目标：家人能自己安装、日常使用，不需要你远程帮忙。

范围：riftd 和 rift-server 的 Docker 镜像、rift-server 的正式部署位置和 HTTPS（均从 M3 推迟，负责人 2026-12-15 确认）；riftd 和桌面端静默自动更新；Android 自动下载新版本并提示安装；服务端按协议版本拒绝过旧客户端；macOS / Windows 安装包；iOS 自签安装说明；发版流程。

完成标准：

- testing.md 的发版检查清单全部通过
- 从上一个版本自动升级成功
- 至少一位家人独立完成安装并跑通一个任务

## MVP 之后

按 requirements.md 第 6 节：

- **V1.1**：跨设备文件（F27–F29）、agy 借用额度（视 R2）、子网服务器（F30–F33，开发前先验证 S1–S3）、每人每日用量上限
- **V1.2**：手机上看 git diff、一键提交；任务模板
