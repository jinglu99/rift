# 开发决策记录

> 更新：2026-12-25

开发过程中做出的技术和工程决策，一条一个文件，作为以后开发的规范。和代码冲突时以这里为准；要推翻某条决策，新写一条并在旧的那条里把状态改为“已被 NNNN 取代”，不删除旧记录。

产品范围和需求层面的决策记在 [requirements.md 第 7 节](../product/requirements.md)；这里只记开发中的技术和流程决策。

## 什么时候写

- 选了技术、库、协议格式、目录结构、命名规则，且以后的代码要照着做
- 在两个以上可行方案里做了取舍
- 绕开了某个限制（工具、平台、上游 CLI 的问题），以后的人不知道原因就会“修”回去
- 迭代技术方案里的确认项，不论重要还是一般，结论都要落到这里或方案本身

只影响一处代码、读代码就能看懂的选择不用写。

## 确认分级

| 级别 | 什么算 | 怎么处理 |
|---|---|---|
| 重要 | 推翻或修改 requirements.md 第 7 节的决定；增删里程碑范围里的功能；安全红线相关；新增外部服务、账号或费用；不兼容的协议改动；不可逆的数据迁移；新增重量级依赖或更换技术栈 | 先问项目负责人，确认后再做，决策记录里写明“负责人确认” |
| 一般 | 其他技术选择：接口细节、数据结构、库的选用、测试手段、目录和命名 | 自己判断后直接做，写一条决策记录（写明“自定”），不用等确认 |

拿不准属于哪一级时按重要处理。

## 格式

文件名 `NNNN-英文小写连字符.md`，编号递增。内容：

```markdown
# NNNN 标题

> 日期：YYYY-MM-DD ｜ 状态：生效 / 已被 NNNN 取代 ｜ 级别：重要（负责人确认）/ 一般（自定）｜ 来源：M? 方案 / 某次开发

## 背景
为什么要做这个决定，当时的限制是什么。

## 决定
以后照着做的规则，写成可以直接执行的句子。

## 原因与取舍
考虑过哪些方案，为什么不选。

## 影响
哪些代码、文档要遵守或已经同步修改。
```

## 索引

| 编号 | 标题 | 状态 |
|---|---|---|
| [0001](0001-iteration-plan-and-confirmation.md) | 迭代先写技术方案，确认分级 | 生效 |
| [0002](0002-test-layers-and-fake-agents.md) | 测试分层，用假 Agent，不设覆盖率数字 | 部分被 0068、0195 取代 |
| [0003](0003-desktop-e2e-over-cdp.md) | 桌面端 e2e 通过 CDP 连接打包后的应用 | 生效 |
| [0004](0004-no-local-git-hooks.md) | 不使用本地 git 钩子，靠 CI 和规范保证提交质量 | 生效 |
| [0005](0005-ci-on-linux.md) | CI 跑在 Linux 上 | 部分被 0068 取代 |
| [0006](0006-public-npm-registry.md) | 依赖一律从公网 npm 安装 | 生效 |
| [0007](0007-prototypes-directory.md) | 原型代码放在 prototypes/ | 生效 |
| [0008](0008-sqlite-modernc.md) | SQLite 驱动用 modernc.org/sqlite | 生效 |
| [0009](0009-sse-event-stream.md) | 事件流用 SSE，操作用 REST | 生效 |
| [0010](0010-fake-claude-in-go.md) | 假 Claude Code 用 Go 编写 | 生效 |
| [0011](0011-protocol-type-sync-check.md) | Go 与 TS 协议类型用测试比较字段名 | 生效 |
| [0012](0012-version-file.md) | 版本号统一来源：根目录 VERSION | 生效 |
| [0013](0013-identity-token-format.md) | 身份令牌用 Ed25519 紧凑格式 | 部分被 0049 取代 |
| [0014](0014-fake-tailnet-build-tag.md) | 假 tailnet 只在 rifttest 构建标签下编译 | 生效 |
| [0015](0015-join-command-bootstrap.md) | 设备用加入命令加入，第一台由 rift-server init 生成 | 已被取代（0061） |
| [0016](0016-device-load-metrics.md) | 设备负载的取值口径 | 生效 |
| [0017](0017-tsnet-no-log-upload.md) | tsnet 不上传日志，实现放在 internal/tailnet/ts | 生效 |
| [0018](0018-policy-hujson-patch.md) | 访问规则以 HuJSON 补丁方式写入 | 生效 |
| [0019](0019-rift-server-owner-tag.md) | OAuth 凭证只挂管理标签 tag:rift-server（只在配了 Tailscale 时适用，0047） | 生效 |
| [0020](0020-install-from-github-releases.md) | 一行安装脚本从 GitHub Releases 下载 | 部分被 0094 取代 |
| [0021](0021-workdir-cli.md) | 没有桌面端的设备用 riftd workdir 管理工作目录 | 生效 |
| [0022](0022-join-code-kind.md) | 加入码分设备和手机两种 | 已被取代（0061） |
| [0023](0023-desktop-qr-library.md) | 桌面端二维码用 qrcode-generator 画成 SVG | 已被取代（0061） |
| [0024](0024-shared-ts.md) | 桌面和手机共用的纯 TS 放在 shared/ | 生效 |
| [0025](0025-mobile-embedded-node.md) | 手机内嵌 Go 节点，界面经带密钥的回环接口访问（节点可只走中转，0047） | 生效 |
| [0026](0026-android-signing.md) | Android 签名密钥只放在负责人电脑上，本地打包 | 部分被 0075、0117 取代 |
| [0027](0027-gomobile-outside-gomod.md) | gomobile 依赖不进 go.mod，只在打包手机节点时临时加入 | 生效 |
| [0028](0028-android-version-code.md) | Android versionCode 由 VERSION 推出 | 生效 |
| [0029](0029-desktop-bundles-riftd.md) | 桌面端自带 riftd 并管理它的后台服务（取代需求 F26） | 生效 |
| [0030](0030-join-while-running.md) | riftd 运行中经本地接口加入服务端 | 已被取代（0061） |
| [0031](0031-conversation-folding-and-markdown.md) | 对话页折叠步骤、子 agent 收进卡片、回答按 Markdown 渲染 | 图片一条被 0070 取代 |
| [0032](0032-subagent-drawer.md) | 点子 agent 卡片在侧边抽屉里看它的完整对话 | 部分被 0039 取代 |
| [0033](0033-rename-task.md) | 任务可以重命名：`PUT /v1/tasks/{id}/title` 和 `title` 事件 | 生效 |
| [0034](0034-side-panel-resize.md) | 右侧栏宽度可以拖拽调整，保存在 localStorage | 生效 |
| [0035](0035-follow-at-bottom.md) | 对话区只在底部时跟随新输出，往上翻后浮出“回到最新” | 生效 |
| [0036](0036-slash-commands.md) | 输入框斜杠命令：riftd 向 Claude Code 要命令列表（`GET /v1/commands`），桌面端输入 `/` 弹出补全 | 生效 |
| [0037](0037-queue-and-steer.md) | 一轮进行中可以排队或插话；排队消息存在 riftd，可改、撤回、转插话 | 生效（发出即删除一条被 0078 取代） |
| [0038](0038-step-run-state-stop-background.md) | 命令和子 agent 显示运行状态，可以单独终止、转到后台 | 生效 |
| [0039](0039-side-panels.md) | 右侧栏改成面板容器：添加面板页、审查面板（前端生成差异，⌘D）、子 agent 面板；按任务记住打开的面板 | 生效 |
| [0040](0040-projects.md) | 工作目录改叫“项目”：名称、字母图标和初始化脚本（`GET/PUT /v1/projects`、重跑接口、`init_script_*` 事件） | 生效 |
| [0041](0041-ask-and-plan-cards.md) | AskUserQuestion 和 ExitPlanMode 永远交给用户：提问卡片带回答，计划卡片批准或退回修改 | 生效 |
| [0042](0042-app-icon.md) | 应用图标由 scripts/icons.cjs 一处生成 | 生效（图标设计由 0194 取代） |
| [0043](0043-background-and-side-question-panels.md) | 后台任务面板（经 Claude 读后台命令输出）和侧边追问面板（查询接口、问答存 SQLite） | 生效 |
| [0044](0044-settings-nav.md) | 设置页改成左侧导航 + 右侧设置项：通用 / 项目 / 设备 / 账号 / 关于，搜索设置，⌘, 打开，本次运行内记住位置 | 生效 |
| [0045](0045-sidebar-project-menu.md) | 左侧栏项目分组的悬停按钮和“更多操作”菜单；隐藏项目只存在桌面端 localStorage | 生效（项目菜单改为作用于整组，见 0130） |
| [0046](0046-plan-mode.md) | 先出计划：新建任务和输入框可以让 Claude 进入计划模式，计划中一律逐个确认；EnterPlanMode 有专门的确认卡片 | 生效（新建任务的勾选框一条被 0082 取代；“先出计划开关仅 Claude Code”被 0120 取代） |
| [0047](0047-server-relay-optional-tailnet.md) | 服务端中转，tsnet 变成可选 | tsnet 部分被 0157 暂停 |
| [0048](0048-device-key-mutual-tls.md) | 设备密钥与端到端双向 TLS 1.3（含加固项） | 生效 |
| [0049](0049-token-binds-device-key.md) | 身份令牌绑定设备公钥 | 生效 |
| [0050](0050-relay-wire-protocol.md) | 中转协议：控制连接 + 每条流一条 WebSocket | 生效 |
| [0051](0051-path-selection.md) | 选路、切换和设备目录以服务端为准 | tsnet 部分被 0157 暂停 |
| [0052](0052-relay-limits.md) | 中转默认开启、不限流量，防滥用上限和按天统计 | 生效 |
| [0053](0053-desktop-notifications.md) | 桌面端系统通知：渲染进程判断、主进程发送；项目免打扰和总开关只存在桌面端 localStorage | 生效 |
| [0054](0054-task-search.md) | 搜索任务：每台设备用 FTS5 trigram 查自己的标题和对话（`GET /v1/tasks/search`），桌面端 ⌘K 汇总 | 生效（可带多个目录、搜得到 worktree，见 0130） |
| [0055](0055-task-archive.md) | 任务归档：状态存在 riftd，只归档已结束的任务，项目可一次归档全部已结束任务 | 生效（可以删除，见 0129；归档所有任务改由客户端逐个归档，见 0130） |
| [0056](0056-file-browser-panel.md) | 文件浏览器面板：只读浏览任务所在项目（`GET /v1/tasks/{id}/files`、`/files/content`），只给设备主人 | 生效 |
| [0057](0057-browser-panel.md) | 右侧栏的浏览器面板：带隔离的 webview（主进程强制去掉 preload、独立分区），第一版只开本机任务的网页 | 生效 |
| [0058](0058-terminal-panel.md) | 右侧栏终端面板：伪终端 + WebSocket，只给设备主人 | 生效 |
| [0059](0059-mobile-parity.md) | 手机端追平桌面端：对话页折叠和 Markdown、子 agent 页面、提问和计划卡片、项目、长按改名、折叠状态持久化、终止和排队插话 | 生效 |
| [0061](0061-accounts-and-login.md) | 账号与登录的实现选择（取代 0015、0022、0030；移除踢出 tailnet 在无 Tailscale 时由关闭中转替代，0047） | 部分被 0047、0063 取代 |
| [0062](0062-trust-snapshot-and-forwarding.md) | 信任快照、分享规则与本地转发（令牌校验第一关改为绑定公钥，0049） | 部分被 0049 取代 |
| [0063](0063-private-network-http.md) | 服务端地址是内网 IP（10/8、172.16/12、192.168/16、fc00::/7）时也接受 http；域名和公网 IP 仍只接受 https | 生效 |
| [0064](0064-input-attachments.md) | 输入框支持图片和文件附件（第一期：后端与桌面端；双轨透传与任务级只读例外） | 生效 |
| [0065](0065-agent-images.md) | 对话页显示 Agent 返回的图片：工具结果图片落盘进任务附件、回答里的项目内图片经文件接口显示，网络图片仍不加载（部分取代 0031） | 生效 |
| [0066](0066-agent-send-image.md) | Agent 经 MCP 工具 `send_image` 把图片交付给用户：riftd 自带 MCP 服务、本地 socket + 任务令牌回调、存成附件返回 `rift-attachment://` 地址 | 格式限制被 0079 放宽 |
| [0067](0067-clickable-paths-and-urls.md) | 回答里的文件路径和网址可点击：确认存在的路径打开文件浏览器，本机网址打开内置浏览器 | 生效 |
| [0068](0068-e2e-in-github-actions.md) | e2e 只在 GitHub Actions（macOS）上跑，CI 拆成并行任务，`make e2e-ci` 用临时分支跑当前工作区（部分取代 0002、0005） | 部分被 0074 取代 |
| [0069](0069-dev-branch-integration.md) | 开发分支 CI 通过后快进推送到 `dev`，`dev` 上完整 CI 通过、负责人确认后再推 `main` | 生效（0091 补充，0205 修改） |
| [0070](0070-chat-tasks.md) | 对话：不选项目的任务，每个对话在 `~/Rift/对话/` 下一个自己的文件夹，只给设备主人，归档即删文件夹、之后只能查看 | 生效（“新对话”按钮一条被 0086 取代；文件夹位置和删除判断被 0087 取代） |
| [0071](0071-model-providers-and-cross-machine-agent.md) | 模型供应商与跨机本地 Agent 的安全边界和分阶段路线（M4.6 → M5-A → M5-B） | 生效（第 2 条里的 6 位确认码被 0108 取代） |
| [0072](0072-cross-user-agent-delegation.md) | 跨人组合的身份委托：发起人登记、服务端签发 5 分钟委托令牌（绑定发起人、执行设备公钥、Agent 设备），撤销随信任快照立即失效 | 生效 |
| [0073](0073-model-provider-implementation.md) | 模型供应商的实现选择：订阅不入库、home 设备推导默认路由、乐观锁与严格解码、只支持 Claude Code 且只给设备主人、启动时剔除 OAuth、via 只传 ID、改动只走本机 | 部分被 0078、0083、0104、0107、0108、0110 取代 |
| [0074](0074-e2e-lan-fallback.md) | e2e 同时在 Linux 和 macOS 上跑；macOS 分不到机器不阻塞开发分支和 dev，进 main 前必须通过，GitHub 分不到时用局域网测试 Mac 的队列；不用自托管 runner | 生效（0164、0173 修改） |
| [0075](0075-dev-test-builds.md) | 推送到 dev 后和 CI 同时打测试包（riftd/rift-server、Mac 桌面端、安卓测试版），发布到固定的 `dev-build` 预发布页；安卓测试版独立包名、用调试密钥签（部分取代 0026） | 部分被 0117 取代 |
| [0076](0076-web-gateway.md) | 网页版由 rift-server 托管，服务端以隐藏的网页网关替浏览器连设备（经网页版的内容服务端可见），网页登录不进“我的设备”，只和本机有关的功能不做 | 生效 |
| [0077](0077-web-implementation.md) | 网页版的实现选择：网关密钥只在内存、进程内中转拨号、会话 Cookie 防跨站、网页随二进制 embed、界面同一份代码靠 `platform` 区分 | 生效（“模型供应商：网页上只显示说明、不能查看或修改”已被 0103、0110 取代） |
| [0078](0078-message-not-taken.md) | 消息没被 Agent 收下就不算发出：释放 `client_msg_id` 让同一个 id 可以重发，排队消息 Agent 收下后才出队、没收下就留在队列并暂停 | 生效 |
| [0079](0079-mentioned-image-previews.md) | 回答里提到的项目图片直接显示在所在段落后面；`send_image` 接受 SVG | 生效 |
| [0080](0080-composer-one-line.md) | 任务页输入框工具栏保持一行：Agent 和模型合成一个菜单，权限只留图标，先出计划作为开关放进权限菜单；变窄时按顺序让位再用省略号（部分取代 0046 的输入框样式） | 生效（“新建任务页不受影响”一条被 0082 取代；“先出计划开关仅 Claude Code”被 0120 取代） |
| [0081](0081-startup-page.md) | 桌面端启动页改为整窗品牌启动屏：分步显示进度和已等待秒数，按原因写说明，失败时出错步骤变红并给原因、打开日志和重试 | 生效 |
| [0082](0082-new-task-composer.md) | 新建任务的输入框和任务页用同一套工具栏：弹出菜单、权限只留图标、先出计划放进权限菜单 | 生效（“额度”菜单和“Agent 和模型”按钮被 0090 取代；“Agent 设备”按钮被 0123 取代） |
| [0083](0083-provider-key-via-api-key-helper.md) | 供应商密钥放在 `RIFT_PROVIDER_API_KEY`，经 `--settings` 的 `apiKeyHelper` 交给 Claude Code，避免被用户 settings.json 里的 `ANTHROPIC_API_KEY` 覆盖（部分取代 0073） | 生效 |
| [0084](0084-provider-probe.md) | 供应商的模型列表和测试连接由本机 riftd 直接调供应商接口：只发到用户填的地址、不跟随重定向、已保存的密钥不发往新地址、只在本机直接连接时探测、接口只在本地 socket；测试只在点击时发 | 第 5 条被 0199 修改 |
| [0085](0085-agent-api-retry.md) | Claude Code 重试模型接口时发 `api_retry` 事件（只带次数、间隔和状态码，不带错误原文），界面显示重试进度；401/403 时立即报一条错误并结束这一轮和进程（供应商第一次、订阅第二次） | 生效 |
| [0086](0086-one-new-button.md) | 侧边栏顶部只留一个“新建”按钮，去掉“新对话”；项目默认值沿用上次，开对话在项目下拉里选（取代 0070 的“新对话”按钮） | 生效 |
| [0087](0087-chat-root.md) | 对话文件夹默认 `~/Rift/chats`，可在桌面端设置里换本机的位置（`config.json` 的 `chat_root`，接口只在本地 socket），旧对话不搬；归档按任务专属的文件夹名判断再删；被分享用户碰不到任何对话文件夹 | 生效（“接口只在本地 socket、只改本机”被 0111 取代） |
| [0088](0088-web-cookie-lan-http.md) | 网页版会话 Cookie 在明文 HTTP 访问回环、私有网段（10/8、172.16/12、192.168/16、fc00::/7）和 tailnet（100.64/10）地址时不设 `Secure`；公网 IP、域名、HTTPS、反向代理仍然 `Secure`（负责人确认） | 生效 |
| [0089](0089-thinking-display.md) | 对话页显示“思考中”和可折叠的思考原文（新增 `thinking_delta` / `thinking` 事件，官方模型无原文只有状态）；桌面端步骤可在右侧栏看详情，终止和转到后台改为图标按钮 | 生效 |
| [0090](0090-agent-profiles.md) | Agent 配置：设置里管理“Agent + 额度 + 模型 + 默认推理强度”，跟账号同步；输入框只有一个配置选择器，菜单里可改本次推理强度；Claude Code 传 `--effort`、运行中用 `apply_flag_settings`（部分取代 0082） | 已被 0123 取代 |
| [0091](0091-ci-on-latest-dev.md) | `make e2e-ci` 推送前检查当前提交是否包含最新 `origin/dev`，不包含就列出新提交并停下，不自动变基，`STALE=1` 绕过；快进推 dev 前 dev 又动了，变基无冲突就直接推、靠 dev 上的 CI 兜底，有冲突解完重跑完整 CI；dev 上 CI 失败由触发的推送者在开发分支上修（负责人 2026-12-16 确认） | 生效（0164 补充） |
| [0092](0092-token-refused-logs-out.md) | 服务端拒绝给设备签发身份令牌（401，例如没有设备公钥的旧记录）时，riftd 通知服务端移除这条记录、清掉本机凭证并显示登录页，不再显示“已登录”却谁都连不上；服务端出错或连不上不退出 | 生效 |
| [0093](0093-stream-skips-raw.md) | `/v1/events` 重放和实时推送都不发 `raw` 事件（仍保存，`GET /v1/tasks/{id}/events` 照常返回）；Claude Code 的 `system/thinking_tokens` 解析时直接丢弃，不再保存 | 生效 |
| [0094](0094-server-download-by-release-tag.md) | rift-server 生成的安装命令按构建时的发布标签（`RELEASE_TAG`，默认 `dev-build`，正式版流水线传 `v<版本>`）选下载地址，不再按版本号拼，dev 版服务端不会再指向旧正式版（部分取代 0020） | 生效 |
| [0095](0095-lazy-task-history.md) | `/v1/events` 先发全部任务快照，只补发 `since` 里任务的事件；点开任务时由持有游标的一方分页拉完整历史并推进游标，拉取中重连就重拉；游标清空后首次连上发 `reset`；手机端自动拉等待审批任务的历史；`protocol.Version` 改为 3，不兼容旧版（负责人 2026-12-16 确认） | 部分被 0163 取代 |
| [0096](0096-fork-conversation.md) | 分叉对话：只在一轮结束处分叉，复制历史和附件到新任务，第一条消息时用 `--resume --fork-session --resume-session-at` 恢复；只支持本机 Claude Code、不支持对话任务；被分享用户可分叉到同一目录（复制历史部分负责人确认） | 部分被 0122 取代（对话也能分叉） |
| [0097](0097-fork-worktree.md) | 分叉可新建 git worktree：放 `~/Rift/worktrees/<项目>-<哈希>/<分支>`，默认带上未提交的改动，只限设备主人；访问范围按对话文件夹，项目移出白名单后 worktree 任务也不能再用；git 不经 shell、失败回滚（位置和带改动负责人确认） | 部分被 0122 取代（新建任务也能开、归档可删、位置可换） |
| [0098](0098-context-usage-and-turn-time.md) | 上下文用量读 Claude 的 `get_context_usage`，每轮存一次、`/context` 实时读；运行时长包括等审批，只在客户端算 | 生效 |
| [0099](0099-agent-install.md) | 一键安装 Agent：设备主人在设置里安装 Claude Code / agy，riftd 下载写死的官方脚本交给 bash、装到 `~/.local/bin`，命令查找兜底 `~/.local/bin`；登录用只跑登录命令的终端 | 生效 |
| [0100](0100-provider-home-adoption.md) | 模型供应商的原始设备离开账号（被移除或重新加入换了 ID）后，读到列表时由手上有它密钥的设备把原始设备改成自己；还没读到账号设备时不接手，抢输了不影响读取 | 生效 |
| [0101](0101-agent-login-env-and-cpu-check.md) | Claude Code 登录终端带 `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`，否则有的网络下一直不出链接；Linux x86-64 上处理器缺 agy 需要的 PCLMUL 时拒绝安装和登录，并提示虚拟机改 CPU 类型 | 生效 |
| [0102](0102-revoked-delegation-interrupts.md) | 代用授权被收回时，不管执行设备和 Agent 设备谁先刷新信任，任务都记为“已中断”：Agent 设备掐掉代跑时标明中断；执行设备被拒绝时先向服务端确认授权确实收回 | 生效 |
| [0103](0103-web-picks-providers.md) | 网页版新建任务可以选用执行设备上已有的模型供应商（只读设备的供应商列表）；添加、修改供应商和填写密钥仍只在桌面端，密钥不经过服务端 | 生效（第 3 条和第 1 条里“写请求仍然不转发”已被 0110 取代） |
| [0104](0104-chat-remote-agent.md) | 对话可以用其他设备上的 Agent（显式选择或经供应商借用），读写和命令照旧回到执行设备的对话文件夹；取代 0073 第 13 条中对话的限制 | 生效 |
| [0105](0105-add-project-on-another-device.md) | 可以给自己的其他设备添加项目：`GET /v1/folders` 浏览文件夹、`POST /v1/workdirs` 远程提供，只给设备主人；移除仍只在本机；部分取代 0040 | 生效（第 2 条里“移除仍只在本机”被 0111 取代） |
| [0106](0106-design-overview-artboard.md) | 界面设计统一收进总览画板 `design-overview`，每个迭代收尾时更新；需求沟通阶段另起画板（总览改为 Open Artifacts 画布 `design/artboard/design-overview/`，0128） | 生效 |
| [0107](0107-provider-relay.md) | 模型供应商的 `via` 改为只转发模型请求：Claude Code 一律在执行设备运行，经本机回环入口（任务令牌当密钥、每个请求重新解析路由）和设备间的 `POST /v1/provider-relay/{id}/v1/messages` 发往转发设备，由它加上密钥发往供应商；路由变了就结束进程、下一轮按新路由启动；删除 `remoteagent` 的 `provider_id` 托管，旧的 `via` 任务提示新建；不考虑新旧版本兼容（取代 0073 第 9 条） | 生效 |
| [0108](0108-provider-key-sync.md) | 模型供应商的密钥自动同步到同账号的电脑和服务器，不要确认码、不要同步按钮：服务端只记密钥版本号；密钥和保存时的服务地址绑定，版本或地址不对的不使用；保存时本机先存，服务端冲突就重读再写一次，失败则恢复原来的密钥；清除是全账号一起清除；设备向还没确认的在线电脑和服务器推送 `PUT /v1/provider-key/{id}`，接收方只认同账号本人的电脑或服务器、不改路由；手机、网页网关、被分享用户的设备永远收不到（取代 0071 第 2 条的确认码和 0073 第 2 条的“填了密钥就改成本机直连”） | 同步范围被 0200 取代 |
| [0109](0109-device-rename.md) | 设备名可以修改：`PATCH /v1/devices/{id}`，只给设备主人，1–40 个字符、不能重名；改过后 `Register` 不再用主机名覆盖；riftd 一律以服务端列表里的名字为准（在线、离线设备和本机 `/v1/info`），发起改名的一端立即更新目录，其他设备下一次心跳跟着变；不考虑新旧版本兼容 | 生效 |
| [0111](0111-device-settings.md) | 设备主人可以从自己的其他设备和网页版修改那台设备的设置，对方只放行设备主人：移除项目（有运行中或等待中的任务时 409，本机和远程一样）、读写对话文件夹（要能写入）、读写开关 `GET/PUT /v1/device-settings`（允许替其他设备转发模型请求、允许从其他设备打开终端，默认开，存在设备本地、不同步服务端）；`/v1/info` 新增 `service`（是否注册为服务、随桌面端 / 安装脚本 / 手动启动）；设备列表新增 `path_since`、`rtt_ms`（取代 0105 第 2 条的“移除仍只在本机”和 0087 的“只挂在本地 socket、只改本机”） | 部分被 0116 取代（设备设置的存储和接口） |
| [0110](0110-web-edits-providers.md) | 网页版的模型供应商和桌面端一致：改名称、地址、模型，删除，改路由，获取模型和测试连接，在 riftd 的本地 socket 和远程监听上都提供，只给设备主人（网页网关也算）；从其他设备或网页版调用时请求里一出现 `api_key` 或 `clear_key` 就 400「密钥只能在设备上填写」，获取和测试必须带 `provider_id` 并用那台设备保存的密钥；添加供应商和填写密钥仍只在桌面端（取代 0077 的“网页上只显示说明”和 0103 第 3 条） | 第 2–4 条被 0199 修改 |
| [0113](0113-docs-only-commits.md) | 只改文档和设计稿的提交不跑 `make check` 和 CI，直接提交；混了代码的照旧（0107–0112 已被待开发方案预留；设计稿的路径改为 `design/`，0128） | 生效 |
| [0114](0114-agent-extensions.md) | 技能和 MCP 由 Rift 管理：每台设备一个库，宿主机上 Agent 自己装的默认不加载（按设备开关）；注入的技能目录只读放行；被分享用户只加载项目自带的；复制 MCP 连同密钥只走设备直连 | 部分被 0116 取代（第 11 条）；第 4 条“开关按设备”被 0123 改为按 Agent |
| [0115](0115-owner-reads-outside-allowlist.md) | 对话不检查工作目录白名单；项目任务读白名单外的路径时问设备主人，可记住为只读目录；agy 的技能复制进 Rift 的 agy 目录 | 生效 |
| [0116](0116-one-device-settings.md) | 设备设置合成一份：`host_extensions`、`relay_providers`、`remote_terminal` 同在一个 `protocol.DeviceSettings`、一个 `device-settings.json`（`internal/devicesettings`）和一个 `GET/PUT /v1/device-settings`；`PUT` 只改发来的字段，`relay_providers` 只改列出的供应商；只给设备主人，委托设备也拒绝（部分取代 0111 第 1、2 条和 0114 第 11 条的存储与接口） | 生效（`host_extensions` 被 0123 改为按 Agent） |
| [0117](0117-ci-android-signing.md) | GitHub Actions 用两套独立 Secrets 自动签名打包安卓测试版（`dev-build.yml` 用 `ANDROID_TEST_*`）和正式版（`release.yml` 用 `ANDROID_RELEASE_*`）；CI 禁止静默退回调试密钥，保留本地签名打包能力（部分取代 0026、0075，负责人 2026-12-17 确认） | 生效 |
| [0118](0118-agent-startup-env.md) | Agent 启动环境初始化：设备默认 + 项目按 Agent 独立配置（Shell 脚本 fd3 `env -0` 捕获、串联继承、脱敏测试、保留决策 0071、桌面端与网页版设置页） | 生效 |
| [0119](0119-tsnet-follows-system-routing.md) | riftd 里的 tsnet 不再把套接字绑定到默认路由的网卡（`netns.SetEnabled(false)`）：控制连接、DERP 连接和 UDP 套接字按系统路由走，开着透明代理（TUN 加虚构地址）的主机才连得上 Tailscale、加得进 tailnet；Rift 的 tsnet 是纯用户态成员，不存在 `netns` 要防的回环（负责人 2026-12-18 决定） | 生效 |
| [0120](0120-agy-plan-toggle.md) | 任务页的“先出计划”开关对 agy 也显示，agy 的 ACP `current_mode_update` 同步到任务的计划状态；计划中一律询问不变 | 生效 |
| [0121](0121-device-addresses.md) | 设备在 `/v1/info` 里上报自己的地址（`addresses`：tailnet 在前，然后是网卡和 VPN 的 IPv4 地址，带网卡名；新包 `internal/deviceaddr`），网卡地址只给设备主人，被分享的用户只得到 tailnet 地址；经 tailnet 直连时设备目录记下对端地址（`direct_addr`）；设备页和拓扑图显示地址、点一下复制；只新增字段，`protocol.Version` 不变（负责人 2026-12-18 确认） | 生效 |
| [0122](0122-worktree-on-new-task.md) | 新建任务可开 worktree 并选基于哪个分支（本地或远程跟踪分支，不联网）；归档 worktree 任务时可删 worktree，已合并的分支一起删、没合并的保留；worktree 位置可在设备页换；对话可像 `/branch` 一样直接分叉出共用文件夹的新对话，最后一个归档时才删文件夹（部分取代 0096、0097，负责人 2026-12-18 确认） | 生效；删分支的判断被 0138 修改 |
| [0123](0123-agent-settings-by-agent.md) | 去掉 Agent 配置组合：输入框一个“Agent · 模型”两栏菜单（模型按额度分组，Agent 设备并入），任务页跨额度灰掉并可“用它新开任务”；「Agent 配置」按 Agent 左右分栏，含模型（跟账号走，`account_agent_prefs`）、启动环境、技能、MCP；技能和 MCP 启用、宿主机开关按 Agent；组合表和接口这一版就删（取代 0090，部分取代 0082、0114 第 4 条、0116） | 生效 |
| [0124](0124-plan-request-input.md) | Claude Code 2.1.327 请求批准 `ExitPlanMode` 时不带 `input`：适配器按 `tool_use_id` 用前面那次工具调用的 `input` 补上审批请求（最近 32 次）；假 Agent 同样不带，和真实程序一致 | 生效 |
| [0125](0125-background-subagent-result.md) | 后台子 agent 的结果是它随 `task_finished` 交回的结论，不是 `Agent` 调用立刻返回的启动回执；结论前面 Claude Code 写给模型的 `[harness: …]` 在适配器里去掉；同步子 agent 不变 | 生效 |
| [0126](0126-credential-folders-not-remembered.md) | 「以后都允许读」不建议 `.ssh`、`.aws`、`.claude`、`.gemini`、`.rift`、`Library/Keychains` 等凭证目录；`Library` 和 `.config` 只建议文件所在的目录；其他照旧（修改 0115 第 2 条的取法，负责人确认） | 生效 |
| [0127](0127-ci-watch-run-of-a-docs-only-tip.md) | `make ci-watch` 先等最新提交自己那一轮 CI，没有才沿用代码相同的提交（沿只改文档的提交往下到最近一个改了代码的提交；下面提交被取消过的运行不算），判断分支有没有新提交时和最新提交比较；`RIFT_CI_WAIT`、`RIFT_CI_POLL` 设最长等待和查询间隔；新增 `test/fake-gh` 代替 GitHub CLI（修改 0113 第 5 条的找法） | 生效 |
| [0128](0128-designs-in-repo.md) | 本项目的画板和设计文档改用 Open Artifacts，不用 Artideck：项目的 `.claude/settings.json` 打开 Open Artifacts 插件、关掉 Artideck 插件；要留下的放在仓库 `design/<类型>/<id>/`（`.agents/open-artifacts/settings.json` 让新作品默认建在这里），直接改、`check` 通过后一起提交，每个 worktree 第一次改前先 `adopt` 登记；不用 Artideck Cloud（修改 0106 第 1、3 条和 0113 的路径，负责人确认） | 生效 |
| [0129](0129-delete-tasks.md) | 任务和对话可以删除：`DELETE /v1/tasks/{id}`，设备主人和创建者能删，运行中和等你处理的不能删、后台还有命令时再问一次；数据库行、附件、对话文件夹、勾选了的 worktree 和 Rift 文件夹里的 agy 记录一起删，项目文件和 Claude Code 自己的记录不碰；库打开 `secure_delete`；`kept_dirs` 记着留下的目录；事件流加 `removed`、`synced` 两种帧（负责人 2026-12-22 批准设计；0128 被设计稿放回仓库的任务占用） | 生效 |
| [0130](0130-session-list-and-same-project.md) | 任务列表最上面是“等你处理”和“置顶”，默认按项目分组，可换按设备、不分组和三种排序；几台设备上的项目按 git 仓库认成同一个，认不出按名称，也能手动指定（`Project.repo`、`repo_dir`、`group`）；置顶存在 riftd；搜索可带多个目录并搜到 worktree；归档所有任务由客户端逐个归档（负责人 2026-12-22 批准设计） | 生效（第 1 条由 0161 修改） |
| [0131](0131-fold-steps-when-a-turn-ends.md) | 一轮结束后自动收起这一轮里展开的步骤：只收进行中点开的，出错和中断也算结束，子 agent 的步骤随子 agent 结束才收；判断复用 `turnTimes`，思考过程不在此列（补充 0031） | 生效 |
| [0132](0132-first-run-of-new-executables.md) | 新可执行文件的第一次运行不落在用例的时限里：只跑一次的脚本显式给 30 秒期限，`TestMain` 编译出的程序先空跑预热；很短的真实时限先放大到进程启动时间的几倍 | 生效 |
| [0133](0133-steady-connection-state.md) | 网页版连续 4 秒没有任何回应才算断线，断线后每 3 秒探测直到恢复；设备离线再上线时桌面端和网页版从上次的 `seq` 续接事件流，不清空对话；登录页不看连接状态，网页版启动屏等到知道账号状态才消失；查询网页会话出错不当成未登录 | 生效 |
| [0134](0134-only-ask-when-waiting.md) | 审批、提问和计划卡片只在任务处于“等你处理”时显示；riftd 自己批准或拒绝的 `permission_request` 带 `auto: true`，客户端不显示它，不再闪一下卡片 | 生效 |
| [0135](0135-slim-task-history.md) | 任务历史不再重复发送流式碎片：后面有完整正文或思考时只留第一条增量，存储不变；历史接口支持 gzip；客户端每页 5000 条；加载超过半秒才显示提示（补充 0095） | 部分被 0163 取代 |
| [0136](0136-task-workplace-and-branch.md) | 对话标题栏显示设备、工作区和当前分支（`GET /v1/tasks/{id}/git`），点目录名在访达或右侧文件浏览器里打开；工作区位置在通用设置里也能改；`/v1/worktree-root`、`/v1/worktree-options` 补进设备转发白名单（补充 0122） | 生效 |
| [0137](0137-unified-model-entry.md) | 供应商任务一律连本机入口，Agent 只认模型、拿不到真实密钥；任务中可以直接换到另一个供应商的模型，不重启、不断后台任务（`PUT /v1/tasks/{id}/provider`）；直连不等服务端、沿用任务的代理；登录账号和供应商之间仍要新开任务（修改 0073 第 8 条、0107 第 4 条、0123 第 3 条，负责人确认） | 生效 |
| [0138](0138-project-groups.md) | 项目组：装着多个仓库的文件夹当成一个项目，可添加已有的或填 git 地址新建并自动下载；任务给每个仓库建 worktree，其余内容软链；可设默认分支；合并进 `origin` 主分支或创建时基于的分支后，分支随 worktree 一起删（修改 0122，负责人确认） | 生效 |
| [0139](0139-fold-thinking-with-steps.md) | 两段正文之间的思考和步骤合成一行，返回思考原文的模型不再一步占一行；正在做什么写在这一行里，提问、计划和子 agent 不折进去（补充 0031、0089、0131） | 生效 |
| [0140](0140-agent-moved-to-background.md) | Claude 自己转到后台的命令（如超过 2 分钟超时）按 `background_tasks_changed` 标成后台运行，能在后台任务里看到、单独终止（补充 0038） | 生效 |
| [0141](0141-keep-recent-steps-while-running.md) | 一轮结束前最近 5 步（命令和思考）一直显示，更早的收进上面的汇总行，汇总行从第一步起就在；做完的实心圆、正在做的转动空心圆，正在做的文字颜色流动；结束时全部收成一行（补充 0131、0139） | 生效 |
| [0142](0142-full-access-never-asks.md) | 设备主人的任务在“完全放行”下读写项目外的文件都直接通过；切换权限模式时，等着的审批按新模式重新判断；提问、确认计划和别人的任务不变（修改 0115，负责人确认） | 生效 |
| [0143](0143-appearance-and-layout.md) | 界面设置和可调布局：字体、字号、缩放、背景颜色、对话宽度、发送方式、默认权限模式，都只存在本机；左侧栏可收起、可拖宽；右侧栏可全屏、可放进独立窗口（补充 0034、0039、0141） | 生效 |
| [0144](0144-rewind.md) | 任务里可以回退到开启某一轮的消息：对话和代码、只对话、只代码；代码由 Claude Code 的 `rewind_files` 恢复（只含它用编辑、写文件工具改的），对话复用分叉的待续标记从上一轮结尾接着跑，不新建任务；回退掉的轮次不删、在界面上折叠（补充 0096） | 生效 |
| [0145](0145-mobile-parity.md) | 手机端恢复开发，追平桌面端，适配折叠屏、安卓平板和 iPad；通知先做安卓常驻后台试验；终端用 `react-native-webview` | 生效 |
| [0146](0146-thought-height.md) | 展开的思考过程最多 5 行，结束后也不撑开；全文只在右侧面板看，已结束的从开头看起；两端相同（修改 0089） | 生效 |
| [0147](0147-phone-keeps-three-steps.md) | 手机端运行中一直显示最近 3 步，桌面端和网页版仍是 5 步（修改 0141） | 生效 |
| [0148](0148-phone-home-by-project.md) | 手机端首页先列项目，点进去看它的全部任务；正在跑的和置顶的放在上面（修改 0130 在手机端的摆法） | 生效 |
| [0149](0149-recent-tasks-on-top.md) | 手机端首页上方留着最近的任务：结束后没看过的有蓝点、一直留着，看过且 2 小时没打开的自动移走；记录只在这部手机上（补充 0148） | 生效（置顶的排法由 0170、保留时间由 0190、只记在本机由 0191 修改） |
| [0150](0150-active-at.md) | 任务列表按最后活动时间排：用户发出输入、Agent 答完一轮算活动，运行中的输出不算；riftd 记 `active_at`，各端一致（细化 0130） | 生效 |
| [0151](0151-phone-notifications-from-node.md) | 手机通知由内置的手机节点判断和发出，只用本地通知；后台保持连接是开关，默认不开 | 生效 |
| [0152](0152-phone-parity-conventions.md) | 手机端追平桌面端的实现约定：规则共用、面板用地址参数、本机存储、终端页面、长对话分段画 | 生效 |
| [0153](0153-pasted-text.md) | 粘贴的长文本（超过 5 行或 1500 字）收成“复制的文本”卡片，全文随消息发送，不做成附件；各端一致（补充 0064） | 生效 |
| [0154](0154-place-for-current-step.md) | 运行中最多显示 5 行步骤（手机端 3 行），正在做的和“思考中”占其中一行，不再多一行又少一行（修改 0141、0147） | 生效 |
| [0155](0155-phone-model-in-composer.md) | 手机端任务页输入框下面一行直接显示当前模型和推理强度，点一下就换；列表里不能直接换的整组标“要新开任务” | 生效 |
| [0156](0156-test-edition-beside-release.md) | 电脑端也有独立的测试版，和正式版同时使用；dev-build 发布的全部是测试版（扩展 0075） | 生效 |
| [0157](0157-tailscale-off.md) | 先停用 Tailscale 直连，设备之间只经服务端中转；代码和测试保留（暂停 0047、0051 的 tailnet 部分） | 生效 |
| [0158](0158-phone-side-scroll-and-moving-svg.md) | 手机端表格、代码块斜着拖也能横向滚动（安卓原生视图判断方向）；会动的 SVG 用禁脚本、禁联网的网页组件播放 | 生效 |
| [0159](0159-login-again-same-device.md) | 同一台设备用同一账号重新登录，沿用原来的设备记录（ID、名字、分享、供应商规则）；被移除、账号停用过或换账号才算新设备 | 生效 |
| [0160](0160-phone-one-task-drawer.md) | 手机端任务页右上角只留一个“⋯”，工具、任务操作和任务信息放在同一个底部抽屉里 | 生效 |
| [0161](0161-desktop-recent-and-waiting-card.md) | 桌面端左侧栏：“等你处理”里直接批准或拒绝；最近和置顶合成一段按时间排；项目组里始终是全部任务（修改 0130，扩展 0149） | 生效 |
| [0162](0162-background-running-in-lists.md) | 一轮结束后后台还有命令或子 agent 在跑，列表转圈并写“后台运行中”；任务加 `background_running` 字段，状态仍是 `idle`（补充 0038、0130） | 生效 |
| [0163](0163-lazy-history-window.md) | 大对话分页懒加载：`/events` 支持 `before` 取最新/更早一页，打开只拉最近 100 条可见事件、向上滚动加载更早；搜索/审批/审查按需补页；分叉事件带 `forked_turns`；`protocol.Version` 4（负责人 2026-12-24 确认，部分取代 0095、0135） | 生效 |
| [0164](0164-make-land.md) | `make land` 自动变基并推送到 `dev`，只推通过了 `make e2e-ci` 的改动（按改动内容的哈希认，变基后仍有效）；`make e2e-ci` 不再重复触发 CI；开发分支不跑 macOS e2e（补充 0091，修改 0074；负责人 2026-12-24 确认） | 生效 |
| [0166](0166-full-check-in-ci.md) | 不在本机跑完整的 `make check`，提交前只跑 `make fmt` 和直接相关的几个测试，完整检查交给 `make e2e-ci`（修改 0004、0068；负责人 2026-12-24 确认） | 生效 |
| [0167](0167-remote-port-mapping.md) | 在其他设备上打开任务起的网页：点网址后在本机监听相同端口，按 TCP 连接转发到执行设备的回环地址；设备开关默认开；安卓用系统浏览器（取代 0057、0067 的相关部分） | 生效 |
| [0168](0168-preview-under-server-path.md) | iPad、iPhone、网页版经服务端转发预览：拼在服务端地址后面，网页必须关进沙箱，编号即凭证；服务端能看到内容 | 生效 |
| [0169](0169-port-grants.md) | 本机网页可以开放给被分享的人：主人指定端口和人，默认拒绝，24 小时失效 | 生效 |
| [0170](0170-phone-pinned-by-time.md) | 手机端首页上方只叫“最近”，置顶的一起按时间排、不会被折起来，规则和桌面端共用（修改 0149） | 生效 |
| [0171](0171-signed-releases.md) | 正式 Release 传齐并签名后才公开，客户端只认 Ed25519 签名的 `update.json` | 生效 |
| [0172](0172-how-devices-update.md) | 各端怎么自动更新：riftd 空闲时自动更新（可改成手动），Mac 应用自己替换、不买苹果账号，安卓点一下安装 | 生效 |
| [0173](0173-keep-dev-runs-under-way.md) | `dev` 有新推送时只取消开始不到 2 分钟的旧 CI，更早开始的和新的一轮同时跑完；其他分支照旧立即取消（修改 0074；负责人 2026-12-24 提出） | 生效 |
| [0174](0174-comments-need-no-ci.md) | 没改代码就不重跑 CI：`make land` 除了文档和设计稿，也不看整行的注释（补充 0164） | 生效 |
| [0175](0175-page-joins-deltas.md) | 分页时连续的流式碎片合成一条、只算一条，客户端用收到的一页取代同一序号范围内的事件（补充 0163） | 生效 |
| [0176](0176-latest-page-carries.md) | 最新一页附带更早但仍然有效的记录：不为空的排队、还在后台运行的步骤和子 Agent（补充 0163） | 生效 |
| [0180](0180-env-vars.md) | 环境变量：凭证单独保存，Agent 用 `rift-env 名字 --` 按需取值，首次使用要批准，输出打码；每个变量自己选设备，值只在设备之间直传；Agent 可以申请或把已有的凭证存进来 | 生效（部分由 0188 补充） |
| [0185](0185-memory.md) | 记忆：Rift 自建记忆库，Agent 用工具存取、不弹审批、可撤销；每个项目自己选设备，合并先问，移除先交接；不存凭证，服务端不存内容 | 生效 |
| [0186](0186-edit-and-retry.md) | 桌面端消息的时间、编辑、回退放在气泡下方一直显示；编辑后重试 = 先回退再发送，默认同时恢复 Claude 改过的文件（补充 0144） | 生效 |
| [0187](0187-use-without-login.md) | 桌面端不登录也能在本机使用；供应商和模型偏好先存本机，登录后由用户决定是否加入账号，已有任务不中断 | 生效（加入后的范围见 0200） |
| [0188](0188-plain-env-vars.md) | 环境变量分秘密和普通：普通的自动到自己的所有电脑和服务器，Agent 启动时就有、不用批准；秘密改普通要重新填值；服务端仍不存值（补充 0180） | 生效 |
| [0189](0189-provider-key-header.md) | 供应商可以选密钥发送方式：默认两个请求头都带，也可以只带 `x-api-key` 或 `Authorization`；供应商拒绝请求时显示原话（修改 0083、0084；负责人 2026-12-25 确认） | 生效 |
| [0190](0190-recent-hours.md) | 看过的任务多久后移出“最近”可以在设置里选：30 分钟到 7 天，默认 2 小时，每个客户端各记各的（修改 0149、0161） | 生效 |
| [0191](0191-seen-sync.md) | “看过”和最后打开时间在各端互通，由任务所在的设备记录并推给各端，服务端不知道；只往新的方向改（修改 0149、0161） | 生效 |
| [0192](0192-provider-direct-by-default.md) | 新增的供应商默认各设备本机直连（本机地址的除外），已有的不变；界面不再写“（默认）”（修改 0073 第 2 条；负责人 2026-12-25 决定） | 第 1、2 条被 0200 取代 |
| [0193](0193-auto-title.md) | 会话标题自动更新：Claude Code 用自带的标题接口，agy 用它推送的标题加临时会话；手动改过的永远不动；自动更新不写 `title` 事件（补充 0033） | 生效 |
| [0194](0194-icon-split-screen.md) | 应用图标改为“跨过裂缝”：米白底，一块屏幕裂成墨色和青色两半；测试版整块橙底（取代 0042 的设计，生成方式不变；负责人 2026-12-25 选定） | 生效 |
| [0195](0195-release-notes.md) | 发版不再要求过人工清单；发版说明写在 `docs/releases/`，必须有新增功能和修复的问题，缺了不发布（修改 0002，补充 0171；负责人 2026-12-25 决定） | 生效 |
| [0196](0196-release-mac-on-mac.md) | Mac 正式包必须在 Mac 机器上打；Linux 上打只用于测试包（限定 0075 的范围；负责人 2026-12-25 要求） | 生效 |
| [0197](0197-mac-dmg.md) | 正式版另发 dmg 给人下载安装，zip 留给自动更新；测试版只有 zip（负责人 2026-12-25 确认） | 生效 |
| [0198](0198-agent-detect-in-background.md) | Agent 探测有上次的结果就立即返回，过期在后台更新，`/v1/info` 不等 Agent 启动，设备页的延迟才接近真实网络；处理器运行不了 agy 时探测不运行它（补充 0101、0111） | 生效 |
| [0199](0199-provider-setup-from-another-device.md) | 自己的电脑和服务器可以给另一台添加模型供应商，密钥经设备间加密通道送过去；获取模型和测试由实际连接它的设备执行；网页版和手机仍不能带密钥（修改 0084 第 5 条、0110 第 2–4 条；负责人 2026-12-25 选定） | 生效 |
| [0200](0200-who-can-use-a-provider.md) | 模型供应商选择谁能用：私有（新建默认）、共享、转发、自定义，密钥只同步给直接连接它的设备；升级前的不变；没写 `sharing` 的修改保留原值（取代 0108 的同步范围、0192 的新增默认直连；负责人 2026-12-25 确认） | 生效 |
| [0201](0201-agent-sign-in-with-providers.md) | Agent 登录状态、安装和登录放在“模型供应商”页，按 Agent 列出各台设备；设备列表和设备页不再显示（修改 0099 的入口；负责人 2026-12-25 要求） | 生效 |
| [0202](0202-proxy-per-model-source.md) | 每个模型供应商和登录的 Agent 账号按设备单独设代理；登录的账号经本机代理入口，只有模型和登录的域名走它，代理失败不改直连（补充 0118、0137；负责人 2026-12-25 确认） | 生效 |
| [0203](0203-agents-need-leave-for-riftd.md) | Agent 的命令直接调用 riftd 的本地接口时，任何档位都先请用户批准；审批、权限档位和终端批准了也不行（负责人 2026-12-25 确认） | 生效 |
| [0204](0204-bosses-and-categories.md) | 总管按分类管项目：派活、做完自动报告、由本人回答、对话里改做法、分类记忆；分类之间互相看不到（负责人 2026-12-25 至 26 确认） | 生效 |
| [0205](0205-batches-land-together.md) | 几个分支凑成一批，整批通过一次完整检查就能进 `dev`：`make batch`；同一时刻只有一批（修改 0069、0091、0164；负责人 2026-12-25 确认） | 生效 |
