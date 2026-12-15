# Rift 需求文档

> 更新：2026-12-15
> 相关文档：[agent-integration.md](../research/agent-integration.md)（接入可行性调研）、[cindy-remote-provider.md](../research/cindy-remote-provider.md)（Cindy 借用额度方案）

## 1. 定位

**打破设备的次元壁：在任何地方，都能使用自己所有的设备和 Agent。**

它不是一个“远程遥控 Agent”的工具。你的 Mac、服务器和手机，以及每台机器上装好、登录好的 Agent，组成一个整体：
- 在任何一台设备上，都能看到并接着做任何一台设备上的任务
- 文件和命令在哪台机器上，任务就在哪台机器上执行；Agent 和额度可以借用另一台机器的
- 不管你人在哪里、手边是哪台设备，用起来都像在用同一台电脑

当前实现：在 Mac 和 Linux 服务器上常驻 riftd，统一管理 Claude Code 和 Antigravity（agy）的会话；手机端和桌面端负责查看、对话和审批。

- riftd 是独立的后台服务，不依赖任何图形界面，可以在没有桌面环境的服务器上单独运行；手机端和桌面端都只是客户端，关掉客户端不影响任务继续运行

- 设备分享：你部署一个服务端，邀请信任的人（家人、好友）加入；每个人都可以把自己的设备分享给其他人，也可以用别人分享的设备和 Agent 额度；做轻量账号（邀请制、无密码），不做计费，不做系统级隔离（设计见 [sharing-and-server.md](../design/sharing-and-server.md)）
- 手机只做客户端：负责查看、对话、审批、上传图片和文件，不作为设备向其他设备提供能力
- 暂不做：推送通知、IM 接入、多 Agent 团队、记忆、插件、定时任务

## 2. 架构

```
           手机 App（React Native，内置 tsnet）
                     │  tailnet（Tailscale 官方控制服务器）
     ┌───────────────┼────────────────┐
 riftd（Mac）   riftd（服务器 A）   riftd（服务器 B）
 CC + agy        CC (+ agy)          CC (+ agy)
     ▲
     │ 本机连接
 桌面端（Electron）
```

| 组件 | 技术选型 |
|---|---|
| riftd | Go 单二进制，内置 tsnet，SQLite 持久化 |
| 手机端 | React Native（iOS + Android），复用 Cindy 手机端的组件和样式；tsnet 用 gomobile 编译成原生库（iOS xcframework / Android aar），通过自写的原生模块接入，只在 App 内部走 tailnet，不占用系统 VPN |
| 桌面端 | 独立的客户端应用，只负责界面；Electron + React，复用 Cindy 桌面端的组件和样式；不内置 tsnet，只连接本机 riftd，由本机 riftd 转发到其他设备（因此装桌面端的电脑必须运行 riftd） |
| 网络 | Tailscale 官方控制服务器；服务器用带 `tag:riftd` 标签的 auth key 加入；手机用 Tailscale 账号在浏览器里登录，按标签发现设备 |
| 通信 | SSE（事件流）+ REST（操作）；事件带递增序号，断线后可以补拉（见决策 0009） |

## 3. 功能需求

### 3.1 riftd（每台设备）
- F1 首次配置：`riftd up --authkey <key> --name <设备名>`，加入 tailnet 后自动重连
- F2 部署：macOS 用 launchd；Windows 注册为 Windows 服务，提供双击安装包（其他用户的电脑需要）；Linux 提供一行安装脚本（下载单个二进制并注册 systemd 服务，直接使用服务器上已装的 Agent CLI）和 Docker 镜像两种方式；Docker 方式下 Agent 只能访问挂载进容器的目录，Agent 的登录状态也要单独挂载；建议用独立的非 root 用户运行
- F1a 零配置发现：设备加入 tailnet 后自动发现并连接其他所有设备，不需要手动配置任何地址或密钥（设计见 [device-discovery.md](../design/device-discovery.md)）
- F3 工作目录白名单：Agent 只能访问配置过的目录
- F4 设备状态：在线状态、CPU、内存、磁盘、正在运行的任务数
- F5 持久化：任务、消息、事件写入 SQLite；重启后能恢复会话；记录一直保留、不自动删除，归档的任务从列表隐藏，可以搜索和恢复

### 3.2 Agent 引擎
- F6 统一接口 `AgentAdapter`：启动、发消息、中断、事件流、权限请求、恢复会话
- F7 Claude Code：通过 CLI 的 `-p --input-format stream-json --output-format stream-json --permission-prompt-tool stdio` 接入，用 `--session-id` / `--resume` 恢复会话；服务器上用 `claude setup-token` 生成的 `CLAUDE_CODE_OAUTH_TOKEN` 认证（有效期 1 年，需要提醒续期）
- F8 agy：通过 `agy acp` 接入；服务器上用 `agy login --no-browser` 或 `GEMINI_API_KEY` 认证
- F9 权限模式：每次询问 / 自动 / 完全放行；每个任务可以单独设置
  - “自动”档：读文件、搜索，以及在工作目录白名单内修改文件自动通过；执行命令和访问网络仍然要你审批
  - 审批时的“总是允许”按命令前缀匹配（如 `go test`），只对当前任务有效，任务结束即失效
- F9a 鉴权：两层。tailnet 标签确认是 Rift 的设备；每个请求再带服务端签发的身份令牌，riftd 用服务端公钥校验是哪个用户并查分享规则；本机桌面端通过只有当前系统用户能访问的本地 socket（Windows 上用命名管道）连接

### 3.3 借用其他设备的 Agent 和额度（按 Cindy 的设计）
- F10 新建任务时分别选择**执行设备**（文件和命令在哪里）和 **额度设备**（用哪台机器的 Agent 和额度）；两者相同时就是普通的本地任务
- F11 Agent 进程运行在 额度设备上，使用该设备上未修改的官方 CLI 和它本机的登录；**凭证和模型请求都不离开 额度设备**；不设置 `ANTHROPIC_BASE_URL`，不转发 OAuth token
- F12 工具远程化：禁用 CLI 的内置文件和 shell 工具（Bash、Read、Write、Edit、Glob、Grep 等），换成 riftd 提供的同名 MCP 工具；工具调用经 tailnet 转到执行设备，在执行设备本地执行后返回结果
- F13 执行设备上的工作目录白名单和权限审批照常生效
- F14 设备分享：任何用户都可以把自己的设备分享给其他用户；设备主人决定分享给谁、可用哪些 Agent 和额度、每人可访问的目录、命令由谁审批；用量上限放到 V1.1
- F14a MVP 先只支持 Claude Code；agy 是否支持取决于原型 B 的验证结果（R2）

### 3.4 桌面端
- F22 三栏布局：左侧按状态分组的任务列表；中间对话；右侧改动面板（默认收起，点击标题栏的“改动”按钮展开）
  - 其中“按状态分组”**已被取代**（2026-12-15）：改为按设备 / 工作目录分组，见第 7 节“任务列表分组（2026-12-15）”
  - 其中“右侧改动面板”**已改为**（2026-12-15）：右侧栏是面板容器，默认收起，标题栏按钮切换；里面按标签打开「审查」（原改动面板，看文件和差异，⌘D）和「子 agent」等面板，见第 7 节“右侧栏面板（2026-12-15）”和决策 0039
- F23 权限确认贴在输入框正上方，和输入框连成一体；⌘↵ 批准；手机和桌面谁先处理都行，另一端同步更新
- F24 新建任务：输入框下方一排字段，依次是执行设备 / Agent 额度 / 引擎 / 工作目录 / 权限
- F25 设备管理：资源占用、Agent 版本和登录状态、token 过期时给出重新登录入口、添加服务器的步骤
- F26 riftd 未运行时，桌面端提示启动方式，不自动接管 riftd 的生命周期（已被[决策 0029](../decisions/0029-desktop-bundles-riftd.md)取代：桌面端自带 riftd，启动时注册、升级它的后台服务，关窗口不停）

### 3.5 手机 App
- F15 设备列表：在线状态、资源情况
- F16 任务列表：汇总所有设备的任务，按状态分组，顺序为 等你处理 / 运行中 / 出错 / 今天完成；“等你处理”的任务可以直接在列表里批准或拒绝；按设备查看放在“设备”页（UI 第 1 轮已定，见画板 artboard/mobile-ui）
  - 其中“按状态分组”**已被取代**（2026-12-15）：改为按设备 / 工作目录分组，见第 7 节“任务列表分组（2026-12-15）”；“等你处理”的任务仍可在列表里直接批准或拒绝
- F17 任务详情：实时流式输出；工具调用折叠显示；代码 diff 高亮
- F18 对话：追加消息、运行中插话、中断
- F19 权限审批卡片：显示要执行的命令或修改的文件，一键批准或拒绝
- F20 新建任务：选择执行设备、额度设备、引擎、模型、工作目录，输入指令
- F21 断线恢复：回到前台后自动重连 tailnet，并按事件序号补拉漏掉的内容

### 3.6 跨设备文件
- F27 给任务发附件：在手机或桌面上选图片、文件，发给任意设备上的任务；文件先传到该任务的执行设备，再交给 Agent
- F28 浏览任意设备的文件：在任何设备上浏览、预览另一台设备工作目录白名单内的文件（代码高亮、图片、Markdown）
- F29 设备之间互传文件：把一台设备上的文件复制到另一台（例如把服务器上的构建产物取到 Mac）；只能读写双方白名单内的目录，大文件支持断点续传
- 所有文件传输都走 tailnet，在 riftd 之间直连；桌面端经本机 riftd 转发

### 3.7 子网服务器（V1.1，详见 subnet-devices.md）

- F30 把 Tailscale 子网路由后面、没装 Tailscale 的服务器作为设备使用；利用内网已有的子网路由器
- F31 子网 riftd：服务器上只装 riftd（内网模式，不启动 tsnet），用配对码添加；只靠服务端身份令牌鉴权，TLS 固定证书指纹
- F32 SSH 托管：服务器上什么都不装，由一台 tailnet 里的托管设备通过 SSH 在上面运行 Agent；SSH 私钥只存在托管设备上
- F33 子网服务器登记在 Rift 服务端的设备目录里，其他用户的客户端自动同步，不用各自配置

## 4. 非功能需求
- 流式输出端到端延迟低于 500ms（同一 tailnet 内）
- 工具调用和消息投递要幂等：重连后不重复执行
- 凭证只保存在各设备本机；SQLite 和日志里不记录凭证
- 自动更新：riftd 和桌面端在后台静默更新；安卓 App 自动下载新版本，提示用户点一下安装（安卓系统要求）；服务端按协议版本拒绝过旧的客户端并提示更新
- iOS 只用免费 Apple 账号自签安装：每 7 天需要用 Xcode 重新签名安装一次；不使用 TestFlight，不上架 App Store；Android 直接安装 APK

## 5. 风险与待验证

| # | 风险 | 验证方式 |
|---|---|---|
| R1 | iOS 退到后台后 tailnet 连接一定会断，回到前台后的重连速度和体验未知 | 原型 C |
| R6 | 调研里 tsnet 嵌入手机的成功先例以 Flutter 和原生 Android 为主，React Native 原生模块接入 gomobile 产物没有找到直接先例 | 原型 C 改用 React Native 验证 |
| R7 | Cindy 的组件和业务代码耦合较紧，拆出来复用需要额外工作量 | 补 UI 前先评估要复用的组件清单 |
| R2 | agy 能否可靠地关闭内置的文件和 shell 工具，改用我们的 MCP 工具；如果不能，借用额度先只支持 Claude Code | 原型 B 结论：有条件可行，用自定义 Agent 的 `excludeDefaultComponents: true`（见 agent-integration.md 7.1）；MVP 范围不变 |
| R3 | agy 的 ACP 模式是否支持权限审批回调和恢复会话 | 原型 B 结论：可行；ACP 没有“总是允许”选项，由 riftd 自己实现 |
| R8 | Windows 上的 Agent 支持：Claude Code 在 Windows 上依赖 Git for Windows 提供 shell；agy 是否支持 Windows 未知；借用额度时远程执行的 Bash 命令在 Windows 执行设备上要换成 PowerShell 或 Git Bash | 原型阶段在一台 Windows 机器上实测 |
| R9 | 子网服务器：tsnet（含手机内置的 tsnet）能否接受子网路由；SSH 托管的长连接稳定性 | V1.1 开发前验证 S1–S3 |
| R4 | Claude Code CLI 的 stream-json 协议没有稳定性承诺，升级后可能变化 | 固定 CLI 版本，升级前跑回归测试；审批和中断尚未用真实 CLI 录制（本机未登录），登录后补录 |

## 6. 迭代计划

按里程碑拆分的开发顺序、演示场景和完成标准见 [milestones.md](milestones.md)。

| 阶段 | 内容 |
|---|---|
| 原型 | A：riftd 跑通 Claude Code 的流式输出和权限审批；B：实测 agy 的 ACP 接入和关闭内置工具；C：React Native + tsnet 的 iOS 前后台切换重连 |
| MVP | F1–F9a、F10–F14a（借用额度，先只支持 Claude Code）、F15–F26（手机和桌面在任意设备上运行和操作任务） |
| V1.1 | F27 给任务发附件、F28 浏览任意设备的文件、F29 设备之间互传文件；agy 的借用额度支持（视 R2 结果）；F30–F33 子网服务器；每人每天的用量上限 |
| V1.2 | 在手机上看 git diff、一键提交；任务模板 |
| 以后 | 推送通知、定时任务、记忆，按需添加 |

## 7. 决策记录（2026-12-14）

| 事项 | 决定 |
|---|---|
| 首页任务列表 | 按状态分组（等你处理 / 运行中 / 出错 / 今天完成）。**已被取代**，见“任务列表分组（2026-12-15）” |
| 任务列表分组（2026-12-15） | 桌面侧边栏和手机首页的任务列表都按 Cindy 的方式两层分组：先按设备（本机排第一，其余按设备列表顺序；任务所属设备不在列表里也照样显示），再按该设备上的工作目录（标题显示目录名，桌面悬停显示完整路径）。目录按组内最近更新的任务排，组内任务按更新时间倒序；任务状态用左侧图标表示。设备组和目录组都能折叠，折叠后标题上显示等你处理的数量；桌面端记住折叠状态（重启后保持），手机端暂时只在本次打开期间记住。取代 F22、F16 里的“按状态分组” |
| 桌面端改动面板 | 默认收起。**已改为**“右侧栏面板（2026-12-15）” |
| 右侧栏面板（2026-12-15） | 右侧栏按 Cindy 的方式做成面板容器：顶部是已打开面板的标签和 `+`，`+` 或空着时显示“添加面板”页，列出文件浏览器、审查、子 agent、后台任务、侧边追问、浏览器、终端；分 5 批做，第 1 批只开放审查（原改动面板）和子 agent（原子 agent 抽屉），其余置灰“即将推出”。每个任务记住自己开了哪些面板（决策 0039） |
| riftd 形态 | 独立后台服务，可在没有图形界面的服务器上运行；客户端关掉不影响任务 |
| 客户端技术 | 复用 Cindy 技术栈：桌面 Electron + React，手机 React Native |
| 桌面端 UI 框架 | Electron Forge + Vite + React 19 + TypeScript + Tailwind CSS + Radix UI（shadcn/ui 起步）+ lucide + TanStack Virtual + Tiptap + CodeMirror 6 + react-markdown |
| 手机端 UI 框架 | Expo + expo-router + Reanimated + Gesture Handler + expo-blur + lucide-react-native；不用 UI 套件，按 Cindy 设计规范自写组件；tsnet 用 Expo Modules 写原生模块；iOS 用本地 `expo run:ios` + Xcode 构建（免费账号不能用 EAS 真机构建） |
| 桌面端联网 | 只连本机 riftd，由它转发到其他设备 |
| iOS 签名 | 免费 Apple 账号，每 7 天用 Xcode 重签一次 |
| 借用额度 | 放进 MVP，先只支持 Claude Code |
| 叫法 | “设备”统一改叫“设备” |
| 手机角色 | 只做客户端 |
| 跨设备文件 | 发附件、浏览文件、互传文件都不进 MVP，放到 V1.1 |
| tailnet 访问规则 | 由 Rift 服务端通过 Tailscale API 自动写入，用户不用手动配置 |
| 邀请新用户 | 只有你（管理员）能邀请 |
| 用量上限 | V1.1 |
| 自动更新 | riftd、桌面端静默自动更新；安卓 App 自动下载、点一下安装 |
| 服务端域名 | 已有域名，部署时配置，用于邀请链接和 HTTPS |
| 子网服务器 | V1.1；能装 riftd 的走内网模式，不能装的走 SSH 托管；使用已有的子网路由器 |
| 使用范围 | 多人互相分享设备：任何用户都能分享自己的设备，也能用别人分享的设备和额度；只分享给完全信任的人，不做系统级隔离 |
| 服务端 | 做，部署在自己的云服务器；只管用户、邀请、tailnet 加入密钥、设备分享规则和身份令牌，不经手任务内容和凭证 |
| 鉴权 | tailnet 标签 + 服务端签发的身份令牌；本机走本地 socket |
| 其他用户的平台 | 安卓和电脑（macOS / Windows）；iOS 只给你自己用 |
| 分享设备上的审批 | 别人在你的设备上跑任务时，命令由使用者自己审批 |
| 支持的电脑系统 | riftd：macOS / Linux / Windows；桌面端：macOS / Windows |
| 用户技术水平 | 按不懂技术设计：邀请链接加入、电脑端双击安装 |
| “总是允许” | 按命令前缀，只对当前任务有效 |
| “自动”权限档 | 只读操作 + 工作目录白名单内改文件 |
| 服务器安装 | 一行脚本（systemd）和 Docker 镜像都支持 |
| 记录保留 | 一直保留，手动归档 |
| 项目名称 | Rift；命令行 `rift`，后台服务 `riftd`。tailnet 权限标识 `rift.jinglu.wang/cap/riftd`；应用 ID（iOS bundle ID、Android 包名、macOS 应用 ID）`wang.jinglu.rift`，Android 包名发布后不能再改 |
| 事件流 | SSE + REST，不用 WebSocket（2026-12-14 确认，决策 0009） |
| riftd 的 SQLite 驱动 | modernc.org/sqlite，纯 Go、不用 cgo（2026-12-14 确认，决策 0008） |
| 桌面端和 riftd | 一起装、一起升级，关窗口不停：安装包自带同版本 riftd，桌面端启动时注册成开机自动启动的后台服务，版本不同就重装；首次打开没加入服务端时直接进设置页加入；设备列表放进设置页（2026-12-15 确认，决策 0029，取代 F26） |
| 开源 | GitHub 仓库公开（jinglu99/rift），但不授予开源许可：不放 LICENSE 文件，`package.json` 的 license 保持 `UNLICENSED` |

只能靠原型实测确定的事项：R1（iOS 后台重连体验）、R6（React Native 接入 tsnet）。R2、R3 已由原型 B 得出结论（agent-integration.md 7.1）。

