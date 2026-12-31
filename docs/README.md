# 文档索引

| 目录 | 放什么 | 维护规则 |
|---|---|---|
| `product/` | 需求、里程碑、决策记录 | 决策变了就更新，决策记录只增不删（推翻时写明原因） |
| `design/` | 各模块的技术设计 | 和代码保持一致；改了设计同步改这里 |
| `plans/` | 每个迭代的功能点细化和技术方案，按 `TEMPLATE.md` 写 | 迭代开始前写完；迭代结束后状态改为已完成，不再修改 |
| `decisions/` | 开发中的技术和流程决策，一条一个文件 | 是开发规范；只增不删，推翻时新写一条并标记旧的已被取代 |
| `releases/` | 每个正式版的发版说明 `v<版本>.md`，发布时用作 Release 正文（决策 0195） | 和升版本号一起提交；发布后不再修改 |
| `research/` | 调研结论、对外部项目的分析 | 写完即存档，按调研日期理解，不随设计更新 |
| `feedback/` | 负责人体验时发现的问题，一次体验一个文件 | 记录现象、原因、方案和处理结果；问题处理完后状态写明提交或不改的原因 |

## product

| 文档 | 内容 |
|---|---|
| [milestones.md](product/milestones.md) | 开发里程碑 M0–M7：范围、演示场景、完成标准 |
| [requirements.md](product/requirements.md) | 定位、架构、功能需求 F1–F33、非功能需求、风险、迭代计划、决策记录（第 7 节） |

## design

| 文档 | 内容 |
|---|---|
| [accounts-and-devices.md](design/accounts-and-devices.md) | 账号与多设备：登录、我的设备、分享、执行设备 + Agent 组合（2026-12-15 批准，取代下面两篇的登录和加入部分） |
| [sharing-and-server.md](design/sharing-and-server.md) | 用户、邀请、分享规则、身份令牌、rift-server 职责 |
| [device-discovery.md](design/device-discovery.md) | tailnet 加入、访问规则、发现、握手、鉴权 |
| [subnet-devices.md](design/subnet-devices.md) | 子网服务器作为设备（V1.1） |
| [relay-and-connectivity.md](design/relay-and-connectivity.md) | 设备连接：服务端中转、可选 tailnet、设备密钥和端到端加密、选路（2026-12-15 确认，反馈 #28，实现在 M4.6） |
| [testing.md](design/testing.md) | 测试分层、假 Agent、e2e、人工检查清单 |

## plans

| 文档 | 内容 |
|---|---|
| [TEMPLATE.md](plans/TEMPLATE.md) | 迭代技术方案模板 |
| [m1-prototypes.md](plans/m1-prototypes.md) | M1 原型验证计划 |
| [m2-local-tasks.md](plans/m2-local-tasks.md) | M2 本机任务技术方案 |
| [m3-multi-device.md](plans/m3-multi-device.md) | M3 多设备技术方案（已完成） |
| [settings-nav.md](plans/settings-nav.md) | 桌面端设置页改版：左侧导航 + 右侧设置项（反馈 #21，已确认，决策 0044） |
| [m4-mobile-app.md](plans/m4-mobile-app.md) | M4 手机 App 技术方案（开发中，M4.5 期间暂停） |
| [mobile-parity.md](plans/mobile-parity.md) | 手机端追平桌面端：附件、任务控制、对话、通知、面板、设置，并适配折叠屏和平板，分 8 批，另有 iPad（进行中，决策 0145） |
| [m4.5-accounts.md](plans/m4.5-accounts.md) | M4.5 账号与多设备技术方案（已完成，已合入 main） |
| [m4.6-relay.md](plans/m4.6-relay.md) | M4.6 服务端中转与可选 tailnet 技术方案（进行中） |
| [m5-remote-agent-and-providers.md](plans/m5-remote-agent-and-providers.md) | M5 跨机本地 Agent 与统一模型供应商技术方案（草稿，决策 0071） |
| [f19-terminal-panel.md](plans/f19-terminal-panel.md) | 反馈 #19 第 5 批：右侧栏终端面板技术方案（已完成） |
| [agent-images.md](plans/agent-images.md) | 对话页显示 Agent 返回的图片：工具结果图片和回答里的本地图片（决策 0065，已完成） |
| [agent-media-links.md](plans/agent-media-links.md) | Agent 主动交付图片（MCP）、回答里的路径和网址可点击（决策 0066、0067） |
| [chat.md](plans/chat.md) | 对话：不选项目也能让 Agent 干活（已确认，决策 0070） |
| [chat-root.md](plans/chat-root.md) | 对话文件夹改用英文名、可在设置里换位置（决策 0087） |
| [web.md](plans/web.md) | 网页版：rift-server 托管网页，浏览器登录后经网页网关使用，界面和功能与桌面端一致（进行中，决策 0076、0077） |
| [thinking-display.md](plans/thinking-display.md) | 对话页显示“思考中”动画、模型返回的思考过程，以及步骤在右侧栏看详情 |
| [agent-profiles.md](plans/agent-profiles.md) | Agent 配置：设置里管理 Agent + 额度 + 模型 + 推理强度的组合，输入框只选一条（进行中，决策 0090） |
| [agent-install.md](plans/agent-install.md) | 一键安装 Agent：设置里给本机或账号里的设备安装 Claude Code / agy，装完进入登录终端（进行中，决策 0099） |
| [remote-chat-and-projects.md](plans/remote-chat-and-projects.md) | 对话可以用其他设备上的 Agent（含借用供应商）；给自己的其他设备添加项目（文件夹浏览框）（已完成，决策 0104、0105） |
| [lazy-history.md](plans/lazy-history.md) | 任务历史按需加载：刷新只推任务列表，点开任务才拉历史（草稿，待确认） |
| [lazy-history-window.md](plans/lazy-history-window.md) | 大对话分页懒加载：打开只拉最近一页，向上滚动加载更早，搜索/审批/审查按需补页（已完成，决策 0163） |
| [fork-and-context.md](plans/fork-and-context.md) | 分叉对话（可选新建 worktree）、上下文用量、消息时间和运行时长（已确认，开发中） |
| [worktree-tasks.md](plans/worktree-tasks.md) | 新建任务开 worktree、归档删 worktree、worktree 位置可换、对话可分叉（已完成，决策 0122） |
| [rewind.md](plans/rewind.md) | 回退对话和代码：像 Claude Code `/rewind` 一样回到之前某条消息（已完成，决策 0144） |
| [env-vars.md](plans/env-vars.md) | 环境变量：凭证单独保存，Agent 用 `rift-env` 按需取值，每个变量自己选设备（已完成，决策 0180；步骤见 [env-vars-tasks.md](plans/env-vars-tasks.md)） |
| [env-vars-plain.md](plans/env-vars-plain.md) | 环境变量的“普通”类型：自动存到自己的所有电脑和服务器，Agent 直接使用（决策 0188） |
| [memory.md](plans/memory.md) | 跨设备共享的记忆：Rift 自建记忆库，Agent 用工具存取，每个项目自己选设备（开发完成，待合入，决策 0185；步骤见 [memory-tasks.md](plans/memory-tasks.md)） |
| [local-mode.md](plans/local-mode.md) | 不登录也能在本机使用：供应商和模型偏好先存本机，登录后可加入账号（决策 0187） |
| [test-edition.md](plans/test-edition.md) | 测试版和正式版装在同一台电脑上、数据互不影响；先停用 Tailscale 直连（进行中，决策 0156、0157） |
| [remote-web-preview.md](plans/remote-web-preview.md) | 在其他设备上打开任务起的本地网页：端口映射、服务端转发、开放给被分享的人（进行中，决策 0167–0169） |
| [acceptance-fixes.md](plans/acceptance-fixes.md) | 发版验收修复：计划卡片拿不到正文、后台子 agent 的结果、「以后都允许读」的建议范围（已完成，决策 0124–0126） |
| [devices-and-providers.md](plans/devices-and-providers.md) | 总体方案：设置页改版、设备设置、模型供应商转发与自动同步密钥、网页版一致（已完成，远程更新没做，决策 0106–0111） |
| [device-rename.md](plans/device-rename.md) | 修改设备名，服务端为准（已完成，决策 0109） |
| [device-settings.md](plans/device-settings.md) | 在设备页修改其他设备的设置、连接拓扑；远程更新为第二步（第一步已完成，远程更新没做，决策 0111） |
| [clean-finished-tasks.md](plans/clean-finished-tasks.md) | 清理总管做完的任务：自动清理的规则和开关、清理窗口、记录和找回（进行中，决策 0222） |
| [cleanup-options.md](plans/cleanup-options.md) | 清理规则可以自己改：没点“没问题”的过几天也清、比对内容认合并、没合并的分支当次一起删（进行中，决策 0241） |
| [keep-awake.md](plans/keep-awake.md) | 插着电源时保持唤醒：设备页的开关，让 Rift 实时在线（进行中，决策 0211） |
| [resume-after-cut-off.md](plans/resume-after-cut-off.md) | 电脑睡眠、Rift 重启或关机打断的任务：回来后提醒，点了才继续（已开发，未合入 `dev`，决策 0223） |
| [device-addresses.md](plans/device-addresses.md) | 设备信息和拓扑图展示 IP 地址：设备上报自己的地址，网卡地址只给设备主人看，直连时标出对端地址（已完成，决策 0121） |
| [provider-proxy-and-key-sync.md](plans/provider-proxy-and-key-sync.md) | 模型供应商：转发模型请求、自动同步密钥、网页版与桌面端一致（已完成，决策 0107、0108、0110） |
| [provider-remote-setup.md](plans/provider-remote-setup.md) | 在一台电脑上给其他设备添加模型供应商，获取模型和测试由目标设备执行；选择谁能用；Agent 配置页排版；OpenAI Responses 协议底层 |
| [provider-network-proxy.md](plans/provider-network-proxy.md) | 给每个模型供应商和登录的 Agent 账号按设备设置网络代理，测试和转发走同一个（已开发，未合入 `dev`，决策 0202） |
| [provider-key-storage.md](plans/provider-key-storage.md) | 不让 Agent 读到 Rift 存在本机的密钥：现状、四种做法的比较和实验、推荐先做的小改进（第 1 步已做，决策 0230） |
| [agent-extensions.md](plans/agent-extensions.md) | 技能和 MCP：Agent 默认只加载 Rift 为设备配置的，扫描本机各 Agent 全局装的一键导入，可从其他设备复制（已完成开发，待合入） |
| [session-management.md](plans/session-management.md) | 会话管理：删除、置顶、换分组和排序，同一个项目跨设备放在一起，设置里批量管理（已完成，决策 0129、0130） |
| [desktop-recent-and-waiting.md](plans/desktop-recent-and-waiting.md) | 桌面端左侧栏：最近会话（含置顶）和可以直接批准的操作卡片（进行中，决策 0161） |
| [seen-sync.md](plans/seen-sync.md) | “看过”在桌面端、网页版、手机端互通，由任务所在的设备记录（开发完成，待合入，决策 0191） |
| [auto-title.md](plans/auto-title.md) | 会话标题自动更新：Claude Code 和 agy 都支持，手动改过的不动（开发完成，待合入，agy 待真机验证，决策 0193；步骤见 [auto-title-tasks.md](plans/auto-title-tasks.md)） |
| [unified-model-entry.md](plans/unified-model-entry.md) | 模型供应商统一从本机入口走，Agent 只认模型，任务中直接换供应商（已实现，决策 0137） |
| [project-groups.md](plans/project-groups.md) | 项目组：一个文件夹里的多个仓库当成一个项目，新建任务时给每个仓库建 worktree（进行中，决策 0138） |
| [appearance-and-layout.md](plans/appearance-and-layout.md) | 界面设置（字体、字号、背景、对话宽度、发送方式、默认权限）和可调布局（左侧栏收起拖宽、右侧栏全屏和独立窗口）（进行中，决策 0142、0143） |
| [agent-hub.md](plans/agent-hub.md) | 神经中枢：Agent 跨设备互相感知、派活和沟通；工作的事只在工作设备上做，需要的工具在哪就去哪（第 1 至 6 步都已写完，决策 0203 至 0209；各步的开发步骤见 [agent-hub-step2.md](plans/agent-hub-step2.md)、[agent-hub-step3.md](plans/agent-hub-step3.md)、[agent-hub-step4.md](plans/agent-hub-step4.md)、[agent-hub-step5.md](plans/agent-hub-step5.md)、[agent-hub-step6.md](plans/agent-hub-step6.md)） |
| [one-boss-per-category.md](plans/one-boss-per-category.md) | 每类事一个总管，所有设备共用：设置同步、换设备、升级后选一个、设置页改版，单独聊也能派活（已写完，决策 0213） |
| [bosses-together.md](plans/bosses-together.md) | 界面上去掉分类、只留总管；总管能指定头像、能停用、能互相请求帮忙；几个总管一起负责一个项目（已写完，决策 0214、0215） |
| [boss-models.md](plans/boss-models.md) | 每位总管能用哪些模型：按内容发给哪家设名单，由程序拦，用户自己开的任务不限（第一步已写完，决策 0268） |
| [boss-quotes-request.md](plans/boss-quotes-request.md) | 总管汇报时引用用户的原话：怎么记下是哪句、各种情况怎么显示（负责人已定，决策 0257） |
| [boss-new-project.md](plans/boss-new-project.md) | 让总管新建项目：一句话、点一次确认，建好仓库并归它管（负责人已定，决策 0261） |
| [port-forward-list.md](plans/port-forward-list.md) | 查看端口转发的地方：入口放哪、点开看到什么、怎么关、手动新加、谁能看到自己的网页（已开发，决策 0264） |
| [one-board.md](plans/one-board.md) | 几台设备的任务板当一块用：每件事由谁保管、怎么整件搬走、离线设备的事灰着显示、和正在改任务板的几条分支怎么接、分四步（负责人已定；四步都写完，决策 0278 至 0281） |
| [quote-task.md](plans/quote-task.md) | 跟总管说话时带上某一件任务：列表里的引用按钮、输入框里打 @，格式、新旧混用、分两步（负责人已定，决策 0263） |
| [switch-agent.md](plans/switch-agent.md) | 会话中途更换 Agent：交接全在 Rift 这边，每个 Agent 只填一张清单（第一步已写完，决策 0267） |
| [work-queue.md](plans/work-queue.md) | 派活满员时先排队，有空位由 Rift 自动开始：什么算占位置、先后、不丢不重、什么时候停、分三步（负责人已定，决策 0270；第 1 步的后台和界面都写完） |
| [project-group-rules.md](plans/project-group-rules.md) | 在设置里写项目组的规范：两种 Agent 实际读不读得到、怎样不丢内容、谁能改（决策 0283） |
| [waiting-gives-way.md](plans/waiting-gives-way.md) | 任务等检查时也能收到消息、写明在等什么等了多久：真的 Claude Code 上核实的结果、哪些命令不转、界面怎么写（决策 0282） |
| [boss-panel-split.md](plans/boss-panel-split.md) | 总管右侧栏的任务和单独聊各自滚动，中间能拖动调整高度，手机同样分两块（负责人 2026-12-30 看图后同意，见决策 0269） |
| [end-button-out.md](plans/end-button-out.md) | 把“结束”按钮放出来：任务板、总管右侧栏、左侧栏右键和手机（负责人 2026-12-30 看图后同意，见决策 0273） |
| [less-to-confirm.md](plans/less-to-confirm.md) | “等你”里只留真的在等你的：哪种谁来收、怎么认出用户说过的话、看过怎么算（负责人已定，决策 0271，第 1、2 步写完，等合并） |
| [memory-places.md](plans/memory-places.md) | 记忆自动共用：总管的在它能用的设备上，项目的只在有这个项目的设备上（负责人已定，决策 0277） |
| [auto-update.md](plans/auto-update.md) | 自动更新：riftd 空闲时自己更新，Mac 桌面端和安卓下载好后点一下更新（已开发完成，待发版后验收） |
| [auto-update-step1.md](plans/auto-update-step1.md) | 自动更新第 1 步的实施计划：发布流程、检查和下载（已完成） |
| [auto-update-step2.md](plans/auto-update-step2.md) | 自动更新第 2 步的实施计划：服务器上的 riftd 空闲时自动更新，可改成手动（已完成） |
| [auto-update-step3.md](plans/auto-update-step3.md) | 自动更新第 3 步的实施计划：安卓更新（已完成） |
| [auto-update-step4.md](plans/auto-update-step4.md) | 自动更新第 4 步的实施计划：Mac 桌面端更新（已完成） |
| [fewer-boss-reports.md](plans/fewer-boss-reports.md) | 总管少汇报：不用用户管的合成一行“进展”，只有要决定、可以试、解决不了的才单独发（负责人已定，决策 0290，第 1 步写完，等合并；第 2、3 步没做） |

## feedback

| 文档 | 内容 |
|---|---|
| [2026-12-15-desktop-trial.md](feedback/2026-12-15-desktop-trial.md) | 清空本机数据后从头体验桌面端 |
| [2026-12-23-mobile-baseline.md](feedback/2026-12-23-mobile-baseline.md) | 手机端第 0 批：模拟器上检查现有版本、通知常驻后台试验 |

## decisions

见 [decisions/README.md](decisions/README.md)：确认分级、记录格式和索引。

## research

| 文档 | 内容 |
|---|---|
| [agent-integration.md](research/agent-integration.md) | Claude Code、agy、手机端 tsnet 接入可行性 |
| [cindy-remote-provider.md](research/cindy-remote-provider.md) | Cindy 远程 provider 分析，借用其他设备 Agent 额度的方案来源 |

调研文档里提到的 Flutter 客户端已改为 React Native（Expo）；`tag:riftd` 已改为 `tag:rift-device` / `tag:rift-client`。以 `product/` 和 `design/` 为准。

## 新增文档

- 文件名用英文小写加连字符，放进上面六个目录之一，并在本索引登记。
- 开头写一行 `> 更新：YYYY-MM-DD`。
- 文档之间用相对路径链接。
- 界面稿不放这里：最新界面汇总在 `design/artboard/design-overview/`，需求沟通时另起画板（决策 0106）。`design/` 里的画板和设计文档用 Open Artifacts 直接改，做法见 `AGENTS.md` 的「设计稿和作品」（决策 0128）。
