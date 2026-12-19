# 发版验收修复：2026-12-19 验收发现的三个问题 技术方案

> 更新：2026-12-19
> 状态：已完成（2026-12-19）
> 里程碑：M4.6 期间的修复，不增加功能

## 1. 目标与演示场景

用真实的 Claude Code（2.1.327）在装了测试包的 Mac 上：

1. 新建任务时打开「先出计划」，Claude 交出计划后，计划卡片里能看到计划正文，可以「批准并开始」或「继续完善」。
2. 让它开一个子 agent（现在的 Claude Code 默认把子 agent 放到后台）。右侧栏的子 agent 面板在它运行期间不显示「交回主 agent 的结果」，结束后显示子 agent 的结论，前面没有 Claude Code 加给模型看的 `[harness: …]` 说明。
3. 让它读 `~/.ssh/config`：卡片只有「批准」和「拒绝并说明」，没有「以后都允许读 .ssh」。读 `~/.hotspot_doc` 里的知识库仍然可以「以后都允许读」。

## 2. 功能点

| 编号 | 功能点 | 对应需求 | 验收标准 |
|---|---|---|---|
| A-1 | 计划审批请求带上计划正文 | 验收第 9 项；决策 0115 之前的先出计划功能 | 事件依次是 `tool_call ExitPlanMode`（`input.plan` 有正文）和不带 `input` 的 `permission_request` 时，发给客户端的 `permission_request.input` 等于那次 `tool_call` 的 `input`。请求自带 `input` 时原样保留 |
| A-2 | 子 agent 的结果是它的结论 | 验收第 5 项；回答折叠步骤和子 agent 卡片 | 后台子 agent 的启动回执不当作结果；收到它的 `task_finished` 后，结果是子 agent 的最后一条消息。同步子 agent 的结果不变。`task_finished` 的文字去掉开头的 `[harness: …]` |
| A-3 | 凭证目录不提供「以后都允许读」 | 验收第 18 项；决策 0115 第 2 条的调整 | `.ssh`、`.gnupg`、`.aws`、`.azure`、`.kube`、`.docker`、`.claude`、`.gemini`、`.rift` 和 `Library/Keychains` 里的文件，建议目录为空（卡片没有「以后都允许读」）。`Library` 和 `.config` 里的文件只建议文件所在的目录。其他情况不变 |

### 不做的事

- 不改审批卡片的样式和按钮，不改「以后都允许读」记住后的放行规则。
- 不拦命令读这些目录：命令本来就先问。
- 不处理项目目录里的软链接指向项目外的情况（验收时没有验证，另议）。

## 3. 技术方案

### 3.1 整体流程

A-1：Claude Code 先输出一条带 `tool_use` 的 assistant 消息（计划正文在 `input` 里），紧接着发 `control_request`（`can_use_tool`）。2.1.327 里 `ExitPlanMode` 的这个请求不带 `input`。`internal/agent/claude` 读输出的循环记住最近几次工具调用的 `input`，审批请求没有 `input` 时按 `tool_use_id` 补上，再交给 `internal/tasks`。客户端和手机端不用改：它们已经用 `req.input.plan` 画卡片。

A-2：`shared/state.ts` 归约事件。子 agent 的 `tool_result` 只有在它不是后台任务时才是结果；是后台任务（有同一个 `tool_use_id` 的 `task_started`）时，这条是启动回执，不存。`task_finished` 到了以后把它的文字存成结果。桌面端和手机端已经有「没有结果就不画这一块」的逻辑。`[harness: …]` 在 `internal/agent/claude/parse.go` 解析 `task_notification` 时去掉。

A-3：`policy.SuggestReadDir` 先判断第一层目录是不是凭证目录，是就返回空；`Library`、`.config` 改为取文件所在的目录，其中 `Library/Keychains` 返回空。

### 3.2 协议和接口变更

没有新类型和接口，`protocol.Version` 不变。两处事件内容变了：`permission_request` 多了 `input`（原来是没有），`task_finished.text` 少了开头的说明。旧客户端两处都兼容。

### 3.3 数据存储

不变。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/agent/claude/claude.go` | 读输出的循环里记住工具调用的 `input`（最多 32 条），补到没有 `input` 的审批请求上 |
| `internal/agent/claude/parse.go` | `task_notification` 的摘要去掉开头的 `[harness: …]` |
| `internal/policy/policy.go` | `SuggestReadDir` 跳过凭证目录，`Library`、`.config` 取文件所在目录 |
| `shared/state.ts` | 后台子 agent 的启动回执不当作结果；`task_finished` 的文字是结果 |
| `test/fake-agents/fakeclaude` | `ExitPlanMode` 的审批请求也不带 `input`；`[[longtask agent]]` 的工具结果和结束通知照真实程序写；都和真实程序一致 |
| `docs/decisions`、`docs/plans/agent-extensions.md`、`docs/design/testing.md` | 决策 0124、0125、0126；EX-13 和用例清单同步 |

### 3.5 安全

- 凭证和模型请求不离开设备，没有新增接口。A-3 只会让卡片少一个按钮，不会多放行任何读取。
- A-1 补上的 `input` 来自 Claude 自己刚输出的内容，只在设备内存里按 `tool_use_id` 暂存，不写日志和存储。
- 列表里的目录名不含令牌；日志里不打印 `input`。

### 3.6 失败和边界情况

- 审批请求的 `tool_use_id` 在缓存里找不到（比如恢复会话后第一件事就是审批）：`input` 保持为空，卡片和原来一样。
- 一次 assistant 消息里有多个并行工具调用：按各自的 `tool_use_id` 取，互不影响。
- 后台子 agent 没有发 `task_finished`（被中断、进程退出）：结果一直为空，卡片状态由 `runState` 按已有规则决定。
- `task_finished` 没带文字：保留原来的空结果，不用空字符串盖掉。
- 同步子 agent（没有 `task_started`）：`tool_result` 就是结果，行为不变。
- 读的就是 `~/Library` 或 `~/.config` 这两个目录本身：不建议。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| A-1 | `internal/agent/claude`：假程序发不带 `input` 的 `ExitPlanMode` 请求，断言事件的 `input.plan`；带 `input` 的请求原样保留 | `internal/tasks/plan_test.go` 现有用例经假 Agent 走一遍计划审批，假 Agent 改成不带 `input` 后靠这次修复才通过 | 现有计划 e2e 继续覆盖卡片；用真实 Claude Code 走接口复验（见第 8 节） |
| A-2 | `desktop/src/state.test.ts`：后台子 agent 的回执不是结果、`task_finished` 后结果是结论、两种事件顺序、同步子 agent 不变；`parse_test.go`：`[harness: …]` 被去掉，没有它时不变 | 无新增 | 桌面端 e2e「后台面板」用例加断言：运行时没有「交回主 agent 的结果」，结束后是它的结论；用真实 Claude Code 复看 |
| A-3 | `internal/policy/policy_test.go`：每个凭证目录返回空，`Library`、`.config` 取文件所在目录，`.hotspot_doc` 等不变 | `internal/tasks/readdirs_test.go` 加一条：读 `~/.ssh` 下的文件时请求的建议目录为空 | 桌面端现有「以后都允许读」e2e 不变；用真实 Claude Code 走接口复验（见第 8 节） |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | A-3 改了决策 0115 第 2 条里建议目录的取法（安全红线） | 重要 | 负责人确认：2026-12-19 看过验收报告后回复「全部修掉」，同意收紧建议范围；清单里有哪些目录属于自定 | 0126 |
| 2 | 假 Agent 的 `ExitPlanMode` 请求不再带 `input` | 一般 | 自定：和真实程序一致，现有的集成测试和 e2e 才能拦住这类问题 | 0124 |
| 3 | A-2 的结果改取结束通知的文字；假 Agent 照真实程序发启动回执 | 一般 | 自定：回执是写给模型看的内部信息，带着 agentId | 0125 |

## 6. 对长期文档的影响

- `docs/decisions/0115-owner-reads-outside-allowlist.md`：第 2 条里建议目录的取法标注被 0126 修改。
- `docs/decisions/0124-…`、`0125-…`、`0126-…`：新增并登记索引。
- `docs/plans/agent-extensions.md`：EX-13 里「建议目录的取法」指向 0126。
- `docs/design/testing.md`：现有用例加上计划审批和后台子 agent 两处。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-19 | 写方案；负责人看过验收报告后确认收紧「以后都允许读」的建议范围 |
| 2026-12-19 | 修完三个问题，决策编号定为 0124（计划请求）、0125（子 agent 结果）、0126（凭证目录）；假 Agent 的后台子 agent 也照真实程序写。结果见第 8 节 |

## 8. 结果（2026-12-19）

- 新写的测试都先看到过失败：`TestPlanRequestCarriesThePlan` 在旧代码上拿到的 `input` 是空的；桌面端后台子 agent 的 4 个新用例里 3 个在旧代码上失败（旧的归约把回执当成了结果）；`TestSuggestReadDir` 在旧代码上失败，`TestReadOutsideCredentialFolderNotOffered` 在把新规则关掉后失败；去掉说明的解析用例和补 `input` 的用例在把实现改坏后失败。
- 本机：`make go-check`（gofmt、vet、单测、集成测试）和 `make desktop-check`（68 个文件 1048 个用例）通过。手机端检查本机跑不了，由下面这次 CI 覆盖。
- GitHub Actions（`make e2e-ci`，[运行 50504964979](https://github.com/jinglu99/rift/actions/runs/50504964979)）：go、desktop、mobile、e2e-linux、e2e-macos 全部通过；e2e 在 Linux 和 macOS 上各 100 个用例通过，macOS e2e 这次分到了机器。
- 用真实的 Claude Code 2.1.327 复验：在这台 Mac 上用改好的 riftd 另起了一份私有的后台服务（临时目录里的 HOME、项目和 socket，不碰自己的数据和登录），模型仍是验收时照脚本回答的替身，只走接口不看界面。
  - 计划：两份计划各审批一次，请求里带着各自的计划正文；拒绝时写的说明送到了 Claude；第二份批准后 Claude 接着把事情做完，这一轮没有出错。
  - 子 agent：`Agent` 这一步的工具结果是启动回执；结束通知的文字前面没有那段说明，而 Claude 自己的记录里有。把录下来的事件交给 `conversation()`：运行时卡片没有结果，结束后结果是子 agent 的结论。
  - 读目录：`.ssh/config`、`.config/gh/hosts.yml` 和 home 下的单个文件没有建议目录，回答时点名记住 `.ssh` 被拒绝（400）；`.hotspot_doc`、`Library/Preferences`、`.config/probe` 各建议自己的目录；最后记住的只有 `.hotspot_doc`。
- 没有验到的：Mac 上装的还是旧的测试包，没有在真实程序的界面里再看一次计划卡片和子 agent 面板（这两处界面靠 e2e 和上面的接口复验）；手机端界面没有复看，它和桌面端共用同一段归约。
