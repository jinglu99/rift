# 测试与验收

> 更新：2026-12-25

## 1. 三层测试

| 层 | 命令 | 何时跑 | 依赖 |
|---|---|---|---|
| 单测 | `make check` | CI；本机只跑相关的几个（决策 0166） | 无网络、无登录、无真实 Agent |
| 集成测试 | `make check`（`go test -count=1 ./test/integration/...`） | CI；本机只跑相关的几个（决策 0166） | 编译出的真实 riftd + `test/fake-agents/` |
| e2e | `make e2e`（只在 CI 的 Linux 和 macOS runner 上跑；提交前用 `make e2e-ci`） | 每次推送、PR | 打包后的桌面端 + 真实 riftd + 假 Agent |
| 人工检查清单 | 人工 | 按需，发版不要求（决策 0195） | 真实 Agent、真机 |

前三层都不能依赖网络、Agent 登录状态或本机已安装的 CLI，保证任何机器上结果一致。真实环境只在第 5 节的清单里覆盖。

## 2. 单测

| 端 | 框架 | 位置 | 测什么 |
|---|---|---|---|
| Go | `testing` | 和代码同包，`*_test.go` | 协议、鉴权、分享规则、Agent 输出解析、状态机 |
| 桌面端 | vitest | `desktop/src/**/*.test.ts` | 主进程逻辑（riftd 客户端等）、纯函数 |
| 手机端 | jest-expo | `mobile/src/**/*.test.ts(x)` | 主题、状态归约、协议解析等纯逻辑，和各页面 |

规则：

- 每个功能都要有测试覆盖，不设覆盖率数字，按以下要求判断够不够：
  - 正常流程至少一个用例；
  - 每种出错情况（依赖不可用、输入不合法、超时）各有用例；
  - 涉及权限的，拒绝和越权流程必须有用例；
  - 纯界面靠 e2e 或人工验收；只做参数解析和组装的入口（`cmd/`、Electron `main.ts`）由集成测试覆盖，业务逻辑不要写在入口里。
- 测试必须亲眼看到失败过：修 bug 先写在旧代码上失败的测试；补测试时把被测代码临时改坏，确认测试会失败。
- `internal/auth` 的拒绝路径必须有测试守住：远程请求默认 403，不能到达业务处理函数。新增接口时把路径加进 `TestRemoteDeniesWithoutTrust`。
- `internal/protocol` 和 `shared/types.ts` 的同步由 `TestDesktopTypesMirrorProtocol`、`TestDesktopEnumsMirrorProtocol` 对照：Go 侧每个带 JSON 字段的结构体都要登记在 `protocolTypes` 里并在 TS 侧有同名类型、字段名一致，漏登记测试会报出名字；TS 侧不能多出 Go 没有的类型，字符串类型的取值要和 TS 侧的同名联合一致。新增类型或枚举值时两边一起改。
- 要等一段真实时间的测试，时长取刚好够用的值（假 Agent 的 `[[slow 3000]]`、几十毫秒的 `IdleTimeout`），不写死十秒；等某个状态或事件用轮询加最后期限。
- 新写或新编译出的可执行文件，第一次运行不要落在带时限的等待里：macOS 会先扫描它，负载高时要好几秒（[决策 0132](../decisions/0132-first-run-of-new-executables.md)）。只运行一次的脚本显式给 30 秒的期限；`TestMain` 里编译出来的程序先空跑一次。测试里很短的真实时限（比如一百多毫秒的超时）要先放大到进程启动时间的几倍。
- 多个用例用表驱动（Go）或 `it.each`（TS）。
- 不测界面细节（像素、样式）；界面看 e2e 和画板。

## 3. 集成测试

`test/integration/` 编译真实的 `cmd/riftd`，在临时目录的 unix socket 上启动，经 HTTP 调用。因为 riftd 是测试运行时才编译的，`go test` 的缓存察觉不到 `cmd/` 的改动，所以集成测试总是加 `-count=1` 跑。

- **假 Agent**：假 Claude Code 是 Go 程序 `test/fake-agents/fakeclaude`（决策 0010），测试时编译成名为 `claude` 的可执行文件放在 `PATH` 最前；按消息里的标记模拟审批、流式输出、中断、撤销审批、异常退出、未登录、`--resume`、连续步骤、子 agent 和嵌套的子 agent，带 `task_started` / `task_notification` 的长时间步骤和它们的终止、转到后台（含 Claude 回“不支持”），任务进出后台时发 `background_tasks_changed`，`[[longtask bash ... autobg]]` 像超时那样自己转到后台（决策 0140）；`get_task_output` 按命令已跑的时间每 100 毫秒多一行“第 N 行”、只回最后 8 KiB，子 agent 和不认识的 id 回 Claude 的原话，`[[longtask ... nocontrol]]` 回“连接不支持”；`side_question` 先推 `control_request_progress`，再回“侧边回答：<问题>（带着 N 条历史）”，问题里带 `[[refuse]]` 回“不支持”、`[[noanswer]]` 回 `response: null`、`[[slowanswer]]` 先等 5 秒（决策 0043）；`[[slow]]` 每隔 20 毫秒输出一个数字、默认持续 10 秒，`[[slow 3000]]` 指定毫秒；`[[retry <状态码> <次数> [毫秒] [deaf]]]` 像 Claude Code 那样输出若干条 `system/api_retry`（状态码 0 表示没有响应），次数不到 10 次就成功回答、满 10 次就以 API 错误结束，`deaf` 让它不理会中断（决策 0085）；`initialize` 返回一组固定的斜杠命令，`FAKE_CLAUDE_INIT=error|hang` 让它出错或不回答，`FAKE_CLAUDE_LOGGED_OUT=1` 让每一轮像未登录那样失败，`FAKE_CLAUDE_LINGER=1` 让它在输入关闭后继续活着、直到被结束进程。它先存盘、再报告一轮结束，存盘是写临时文件后改名，所以一轮一结束就可以关掉它或从这一轮分叉。标记约定见它的包注释。`agy` 暂时仍是只回答版本号的 shell 脚本 `test/fake-agents/agy`。启动 riftd 时 `PATH` 只包含假 Agent 目录和系统目录，`HOME` 指向临时目录，避免读到本机真实配置。
- **假供应商接口**：`test/fake-anthropic` 是零依赖的 Go 程序，只监听回环地址（`--addr`，默认随机端口，启动后在标准输出打印地址），`--key` 指定唯一认可的密钥，`--models` 指定模型；`GET /v1/models` 分两页返回（测翻页），`POST /v1/messages` 在密钥不对时回 401、模型不在列表里时回 400。`TestProviderProbeThroughRiftd` 经真实 riftd 覆盖获取列表、测试、错误密钥、未知模型、用已保存的供应商测试、地址改了被拒，并检查日志和 home 目录里没有密钥（决策 0084）。
- **socket 路径**：macOS 上 unix socket 路径不能超过 104 字节，`t.TempDir()` 太深，用 `os.MkdirTemp("", "rift")`。
- **Agent 会话**：假 Agent 输出的消息格式以 `test/fake-agents/fixtures/` 里的录制和手写素材为准（录制来源是真实 CLI 的输出，录制时去掉其中的令牌和个人路径）；适配器的解析单测直接回放这些素材。
- **tailnet**：鉴权逻辑的单测注入 WhoIs 结果。多设备集成测试用 `-tags rifttest` 编译 riftd，经 `--fake-tailnet <目录>` 接入假 tailnet（决策 0014，正式构建不含它，由 `TestReleaseBuildHasNoFakeTailnet` 检查）。
- **rift-server**：集成测试启动真实的 `rift-server` 二进制（要用假 Tailscale API 的用 `-tags rifttest` 编译，正式编译不读 Tailscale 配置，决策 0157；`init` 从标准输入读两次管理员密码），Tailscale API 用 `internal/server/tsapi/tsapitest` 假冒，加入密钥里带着标签，假 tailnet 据此给设备打标签。`RIFT_TEST_PASSWORD_ITERATIONS` 降低密码哈希次数；riftd 的 `--trust-refresh`（只在 `rifttest` 构建里）缩短拉信任快照和设备列表的间隔（决策 0061）。Go 单测用 `internal/server/servertest` 在进程内起服务端。
- **网页版**：`TestWebGateway` 起真实 rift-server 和 riftd，像浏览器一样带 Cookie、`Origin` 和 `X-Rift-Web` 调 `/web/api/`：登录、设备在线、事件流、建任务和审批、终端 WebSocket（没有 `Origin` 被拒）、分享用户只能用分享目录、撤销分享后断开、退出后 401。服务端单测（`internal/server/web_test.go`）覆盖会话、防跨站、转发白名单、网关令牌和网页托管。
- **多设备**：`TestTwoDevicesOverFakeTailnet` 覆盖同一账号两台设备登录、互相发现、经 A 转发在 B 上建任务和审批、事件流、tailnet 端口的令牌和来源检查、重复登录、B 下线与重新上线。`TestLoginCLI` / `TestLoginWhileRunning` 覆盖命令行和本地接口登录（登录码、错误密码、http 地址、并发登录、重启后保持、退出保留任务）；`TestSharedDevice` 覆盖邀请注册、分享设备、分享目录限制、主人看不到别人任务的事件、撤销后中断任务并拒绝访问。不在测试里连真实 tailnet。
- **CI 脚本**：`scripts/e2e-ci.sh`、`scripts/land.sh` 在临时仓库里用桩 `gh` 和桩 `ci-watch.sh` 跑（`TestE2ECIScript…` 覆盖基线检查和只在推送没触发 CI 时才手动触发；`TestLand…` 覆盖变基后推送、推送时被抢先重来，以及没通过 CI、有冲突、`dev` 上 CI 失败等停下的情况）；`scripts/ci-watch.sh` 用假的 GitHub CLI `test/fake-gh`（零依赖的 Go 程序，按提交和分支找 CI 运行、看一轮里各任务的状态；运行记录是测试写的一份 JSON，脚本运行中也能改，一轮可以停在“正在取消”：各任务已结束为取消，整轮还没有结论。脚本没有用到的调用和 jq 表达式一律报错，改脚本时要一起改它）。`TestCiWatchFindsTheRunThatAnswersForTheTip` 覆盖 CI 无论落在哪个提交上都能找到：最新提交改了代码、一次推送改了代码但最新提交只改文档、纯文档推送、只改 `design/` 的推送、文档压着文档、同一个提交在别的分支上跑过、最新提交自己那一轮优先；`TestCiWatchGivesUpWhenNoRunAnswers` 覆盖等不到时的报错，包括下面提交的那一轮被取消过时不再当成分支有新提交而绕圈；`TestCiWatchFollowsANewerPush` 覆盖等的那一轮被新推送取消后改等新的，包括 GitHub 已把各任务结束为取消、整轮还没标出取消的那一刻（脚本按同一份任务列表判断是否被取消和是否跑完，不会把这一刻当成失败）；`TestCiWatchExactWaitsForTheTipItself` 覆盖 `make e2e-ci` 只等快照自己的运行。

## 4. e2e

`make e2e`：编译带 `rifttest` 标签的 riftd、rift-server、假 Tailscale API、假供应商接口 fake-anthropic（都在 `bin/e2e/`）和假 Claude Code（`bin/fakes/claude`）→ 打包桌面端 → Playwright 跑 `desktop/e2e/`。

- 应用以打包后的可执行文件启动，带 `--remote-debugging-port`，Playwright 用 `connectOverCDP` 连接。打包配置关闭了 `--inspect`（Electron fuses），所以不能用 Playwright 自带的 `_electron.launch`。
- 打包的应用经 `RIFTD_SOCKET` 连到用例自己的 riftd，跳过后台服务注册（决策 0029），不碰跑测试那台电脑的 launchd / systemd。
- 每个用例独立的 riftd socket、`HOME` 和 `--user-data-dir`，互不影响；启动时预先登记一个项目（允许的工作目录）。
- 现有用例：不登录在本机使用（`local-use.spec.ts`：重启后仍直接进主界面，加供应商并跑任务，登录后先不加、再加入账号，退出后回到登录页）；没登录的设备打开就进登录页，密码错了有提示，登录后进新建任务页、引擎是 Claude Code；安装包里的 riftd 版本和 `VERSION` 一致；新建任务 → 等审批 → 刷新后点开任务才加载对话（决策 0095）→ ⌘↵ 批准 → 完成；拒绝并说明、本任务内总是允许某个命令前缀；riftd 被杀掉再启动后自动重连、补齐且不重复；riftd 未运行时启动屏显示“后台服务没能启动”、出错的“连接本机”一步、打开日志和重试，不提示终端命令；打包后的渲染页带内容安全策略；设置页的设备一节显示本机负载；“模型供应商”页安装 Agent 并在终端里登录、装不上时给出手动命令，设备页不显示这些（`install.spec.ts`）；给 Agent 账号和新供应商设代理、测试连不上的代理、密码不再显示（`providers.spec.ts`）；未加入时“添加设备”提示先加入；设置页粘贴整条安装命令加入服务端（`launch({ fake: true })` 用 `e2e/fake-riftd.ts` 代替 riftd，校验链接提取、错误提示、加入后显示“<地址> · 已连接”，重新打开后进新建任务）；多设备：经 `launch({ network: true })` 启动 rift-server、假 Tailscale API 和假 tailnet，第二台设备加入后在设备页显示在线、复制加入命令、停掉后显示离线；在新建任务里选另一台设备为执行设备，任务在那台设备上运行，经本机批准并完成，侧栏标出设备名，它的终端在那台设备的项目目录里打开。终端面板：`pwd` 显示项目目录，切到别的任务再回来 shell 和输出都还在，关标签后再开是新的 shell；项目目录移出白名单时显示原因，加回后「重试」能打开。设置页（决策 0044）：没加入时进“账号”，加入后重开进“通用”；⌘, 打开、Esc 返回（输入框里不返回）、本次运行内回到上次的位置；搜索设置项和项目、回车跳转、Esc 清空；新建任务“管理项目…”打开“项目”且草稿保留；单台设备子页跳到项目子页；有任务等待时“返回任务”显示数量；窗口变窄后导航收成图标、放大镜展开搜索。此后各次迭代补上的：新建任务默认「自动」（读文件直接通过，命令仍然询问），输入 `/` 列出 Claude 的命令、选中后原样发出；回答折叠步骤、把子 agent 显示成卡片并渲染 Markdown，嵌套的子 agent 在抽屉里打开、失败的标出来，后台子 agent 的抽屉在它运行时没有结果、结束后是它的结论而不是启动回执；向上滚动后停止跟随输出，「回到最新」恢复；从标题或侧栏菜单改任务名。侧面板：拖宽、重开后保留、双击还原；「添加面板」页列出全部面板并打开代码评审，子 agent 面板列出嵌套的子 agent、点卡片直接打开；每个任务保留自己的面板。后台命令：一轮里自行停止运行中的命令并把子 agent 转到后台；转到后台的命令在一轮结束后继续运行、可以停止；说明为什么不能停止或转后台；后台面板跟随输出并停止命令，读不出输出时说明原因并打开后台的子 agent。侧边追问只在面板里回答，重开后还在，任务空闲时提示。归档（单个任务、全部归档前确认数量并写明哪些不归档、等审批时不能归档）；提问（单选、多选、自己写、跳过）、批准计划和“继续完善”（假 Claude 的 `ExitPlanMode` 请求和真实程序一样不带 `input`，计划正文取自前面那次调用）；计划（先出计划的任务、中途开关计划、Claude 要求进入计划时显示卡片、拒绝计划时带上输入的文字）；附件（拖放、粘贴、灯箱、文本预览，Agent 返回的图片，`send_image` 交付的图片）；文件浏览器（展开文件夹，预览代码、图片和 Markdown）；回答里的路径和本机网址打开侧栏，中文句子里的裸网址在标点处结束；内置浏览器面板（地址栏、前进后退、刷新，按任务保留；另一台设备上的任务提示只能打开本机任务的页面）；对话（自己的文件夹、归档前确认并删除文件夹、之后只读，各设备的对话归在顶部一组）；设备（本机负载、登录的设备在线与离线、把另一台设备选为执行设备并打开那边的终端）；项目（改名、初始化脚本失败后修好重跑、关掉开关、悬浮按钮、隐藏与恢复、另一台设备上的项目不能在 Finder 里打开）；会话列表（`sessions.spec.ts`：换分组和排序、重启后保持；置顶，再从任务页取消；删除任务前确认、直接回车不会删，正开着的任务在别处被删掉时提示；删除对话连同文件夹，后台还有命令时再问一次；两台设备上的同名项目合成一组，只看一台设备（新建页打好的字留着；`devices.spec.ts`：放不下的设备收进“…”，选中后留在外面），整组隐藏和恢复，再在项目设置里改成“单独一组”；离线设备的任务灰着显示，重启后还在，搜索写明哪台搜不到，设置里不给改它的项目；本机断开期间在别处删掉的任务，连上后消失；设置页“任务和对话”：点标题看记录再关掉、勾选和焦点还在，重新加载后记录从设备读，换筛选后看不见的不再选中，确认框开着时离开筛选的不删，全选删除时写明哪些不会删，批量归档、撤销和取消归档，不勾就不删 worktree，执行中离开设置也做完并提示，从记录打开任务页）；⌘K 搜索任务（从项目菜单搜索时只搜这个项目，去掉限制后搜全部）；通知（静音项目、总开关）；登录页（报错、切换账号、退出）、邀请链接登录、重置密码后必须先改密码、服务端不可达时提示设备还能用多久、我的设备（添加服务端、分享、移除）和管理员邀请、管理用户；模型供应商（在添加子页面里填 fake-anthropic 的地址和密钥后自动获取并全选模型，取消勾选、手动添加，测试显示可用、改错密钥显示密钥被拒绝；列表卡片测试；编辑页地址改了不能用已保存的密钥；新建任务选它运行；在编辑页删除；添加时没有本地模型，以前添加的不填密钥也能获取、测试和修改；两台设备之间依次改成转发、自定义、共享、私有，每次看另一台能不能用、有没有收到密钥）；排队的消息（编辑、撤回、插话、立即插话，中断后暂停和“继续”）；长对话（决策 0160）：用假 Agent 的 `[[many]]` 跑很多步，刷新后点开只加载最近一页，点“加载更早的消息”才看到最初的消息。
- 标题自动更新（`sessions.spec.ts`）：标题按内容变化、看过的任务不出现蓝点、改名后不再变。假 Claude 只在消息带 `[[title X]]` 时给标题，假 agy 用 `[[push X]]` 推送；其他用例的标题仍是第一条消息，可以照旧按它找任务。
- e2e 点不到的界面：系统文件对话框（选附件后的校验和上传由 `attachments.ts` 的单测覆盖）、系统通知点开后跳到任务（`notifier.ts` 的单测覆盖）、深浅色跟随系统；后两项靠人工验收。
- 网页版（`e2e/web.spec.ts`）：`make e2e` 先 `make web` 把网页打进 rift-server；`launchWeb()` 起 rift-server、一台登录了的设备 box，再用 `desktop/node_modules` 里的 Electron 开一个不带 preload 的普通窗口（`e2e/webshell.cjs`）当浏览器，同样经 `connectOverCDP` 连接，不需要另装 Chromium。覆盖登录页没有服务端地址、密码错误、在 box 上建任务并批准、刷新后点开旧任务看到完整对话、终端在 box 的项目目录里打开、设置里没有本机后台服务、退出后刷新仍是登录页；没有在线设备时新建任务给出提示。
- 打开新建任务就马上开始的用例，先等页面选好默认项目（「项目」按钮的 `title` 是用例的项目目录）再按回车或点「开始」：`launch()` 在窗口出现时就返回，执行设备和项目列表还在路上时，回车只会让页面显示“现在没有在线的设备”并停住。
- 任务页的全局快捷键要经得起“任务页一提交就按键”。在 macOS 上，任务的各项事件常和任务本身一起到达，任务页第一次出现时就带着整轮对话或权限卡片；React 19 把 `useEffect` 排在提交之后、下一次绘制以后才执行，紧接着按下的 ⌘D、⌘↵ 就落在任务页的按键监听挂上之前，丢了。所以这两处监听用 `useLayoutEffect` 随提交挂上；`app.spec.ts` 和 `web.spec.ts` 用 `pressAtCommit`（选择器第一次出现的那个任务里、输入框还没有焦点时就派发按键）固定覆盖这个时刻。关面板的 Escape 仍留在 `useEffect`：它每次提交后重新注册，排在后来打开的附件预览等之后，由它们先响应。
- 只在 GitHub Actions 上跑（决策 0068、0074）：`.github/workflows/ci.yml` 的 `e2e-linux`（ubuntu，用 xvfb 虚拟屏幕）和 `e2e-macos`（`macos-latest`）都执行 `make e2e`，和 `go`、`desktop`、`mobile` 三个检查任务并行；每次推送和 PR 都跑，只改文档时跳过。`e2e-macos` 在 `dev`、`main` 以外的分支上跳过（决策 0164）。
- 同一分支连续推送时只保留最新的一轮 CI，旧的被取消；`dev` 上只取消开始不到 2 分钟的旧一轮，更早开始的继续跑完（决策 0173）。等的那轮被取消时，`make ci-watch` 会改等包含它的新提交那一轮（决策 0074）。
- GitHub 按整次推送判断要不要跑 CI：一次推送里改了代码，CI 就跑在最后一个提交上，哪怕它只改文档。`make ci-watch` 先等最新提交自己那一轮；没有（这次推送只改了文档）才沿用代码相同的提交的结果，沿只改文档的提交往下找到最近一个改了代码的提交为止，其中被取消过的运行不算（决策 0113、0127）。
- 不在本机跑 e2e（窗口会弹出、抢焦点）。提交前要看结果时用 `make e2e-ci`：把当前工作区（含未提交改动）做成快照推到临时分支 `ci-e2e/…`，等 CI 结束打印结果和失败日志，然后删掉临时分支；当前分支、index、stash 都不动。需要已登录的 `gh`。推送前会先取最新的 `origin/dev`，当前提交没包含它时列出 dev 上的新提交并停下，不推也不跑，先变基再跑；排查旧提交等确需在旧基线上跑时用 `make e2e-ci STALE=1`（决策 0091）。通过后用 `make land` 推到 `dev`（决策 0164）。失败时运行页的 `e2e-linux-results` / `e2e-macos-results` 附件里有 `desktop/test-results`。用例失败时 `launch.ts` 会给该用例的 riftd 发 SIGQUIT，把所有 goroutine 的栈打进 CI 日志；页面崩溃和未捕获的错误也会记进日志，方便查偶发的卡住。
- GitHub 的 macOS arm64 机器常排不上队（决策 0074）：开发分支上不跑，`dev` 上 `make ci-watch` 只要求 Linux e2e 通过；`e2e-macos` 分到了机器就等它、失败算失败，其他任务结束时还在排队就不等，报告“未跑”。进 `main` 前跑 `make ci-watch BRANCH=dev FULL=1`，macOS e2e 必须通过：排队超过 15 分钟（`RIFT_E2E_QUEUE_MINUTES` 可改）或没开始就被结束时，用 `scripts/e2e-lan.sh` 把同一个提交 `git archive` 交给局域网测试 Mac（默认 `jinglu@192.168.2.6`，`RIFT_E2E_HOST`、`RIFT_E2E_KEY` 可改）上的 e2e 队列跑 `make e2e`，结果代替 GitHub 上的 macOS e2e，报告里注明代跑。队列由 `make lan-ci-install` 装在测试 Mac 上（LaunchAgent `dev.rift.lan-ci`，目录 `~/rift-e2e/ci`），多个任务按先后排队、一次跑一个，每个限时 40 分钟。测试 Mac 需要 `~/rift-e2e/tools/go` 和 `~/rift-e2e/tools/node`（版本和 `go.mod`、`.nvmrc` 一致）；`desktop/node_modules` 留在那边，锁文件变了才重装。也可以手动 `make e2e-lan COMMIT=<提交>`。
- 手机端没有 e2e。页面在 jest 里测：`src/test-utils/open-app.tsx` 打开真实的首页、已归档页、新建页和任务页，由测试控制每台设备发来的内容；真机上靠第 5 节清单。

## 5. 人工检查清单

版本号只改根目录 `VERSION`，再同步桌面端、手机端的 `package.json` 和 `app.json`（`make check` 会校验，决策 0012）。发版流程见 `AGENTS.md`「发版」。下面的清单供平时验收时按需使用，发版不要求过一遍（决策 0195）：

- [ ] 本机 riftd 检测到真实的 Claude Code、agy，版本和登录状态正确
- [ ] 桌面端用真实 Claude Code 跑一个任务：发消息、审批一次、中断一次
- [ ] 两台真实设备经服务端中转互相发现；在 A 上让 B 执行任务
- [ ] 借用另一台设备的额度跑一个任务（MVP 只要求 Claude Code）
- [ ] 分享给另一个用户后，对方能看到并使用；取消分享后立即不可用
- [ ] Windows：双击安装包安装、riftd 作为服务启动、重启电脑后自动运行
- [ ] iOS 真机（免费账号自签安装）：登录、看到设备、退到后台再回来后自动重连
- [ ] 在另一台电脑、安卓真机上打开任务起的真实 Vite 和 Next.js 项目，改代码后自动刷新；安卓切到浏览器 10 分钟后仍能刷新，通知栏点“停止”后断开；网页版和 iPad 的 Safari 经服务端打开同样的项目（决策 0167、0168）
- [ ] Android：`make mobile-apk` 打包，核对打印的证书指纹和上一版一致
- [ ] Android 真机：同上，并确认自动下载新版本后提示安装
- [ ] Android 真机：拍照和选图发给 Agent；换模型、换权限；打开终端敲一条命令，切到别的应用再回来还在
- [ ] Android 真机通知：打开“后台保持连接”并允许后台不受限制，锁屏后让任务做完，30 秒内收到，点开直达任务；划掉 App 后再试一次
- [ ] 折叠屏：合上、展开各看一遍首页、对话、设置；没发出去的文字和附件还在
- [ ] 平板：横竖屏各看一遍；接键盘时回车发送、⇧回车换行，鼠标右键出菜单
- [ ] 同一台 Mac 上装着正式版和测试版，各登录一个服务端：任务、设备列表互不出现，升级或退出其中一个不影响另一个（决策 0156）
- [ ] 用安装脚本装的 Linux 设备从上一个版本更新：空闲时自动更新、任务在跑时等它做完、设成手动后点“立即更新”各一次；更新后任务和项目都在
- [ ] Mac 桌面端从上一个版本更新：点“重启更新”、退出应用时各一次；应用和后台服务都换成新版本，不弹钥匙串密码；至少一次用从浏览器下载、手动放行的安装包开始
- [ ] 任务在跑时点“重启更新”会先确认，退出应用则不更新
- [ ] macOS：清空 `~/Library/LaunchAgents/dev.rift.riftd.plist` 后首次打开桌面端，自动注册后台服务；换成新版本安装包再打开，服务换成新版本；关掉窗口、退出桌面端后任务继续跑

## 6. 完成标准对应关系

`AGENTS.md` 的完成标准要求：

1. `make e2e-ci` 在 GitHub 上通过（含单测、集成测试和 Linux e2e），不在本机跑完整的 `make check`（决策 0166）；
2. 改了行为有测试，并看到它失败过；
3. 改了界面或桌面端与 riftd 的链路，CI 上的 e2e 通过（提交前用 `make e2e-ci`）；e2e 覆盖不到的界面，实际启动看过。

几个分支一起进 `dev` 时用 `make batch`，整批只跑一次 CI（决策 0205）。

集成流程（决策 0069）：开发分支 CI 全绿 → `make land` 快进推送到 `dev` → `dev` 上 CI 再跑一遍 → `make ci-watch BRANCH=dev FULL=1` 补齐 macOS e2e → 负责人确认后快进推送到 `main`。详见 `AGENTS.md`「分支与集成」。
