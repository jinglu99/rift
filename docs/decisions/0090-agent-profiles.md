# 0090 Agent 配置：设置里管理组合，输入框只选一条

> 日期：2026-12-16 ｜ 状态：已被 [0123](0123-agent-settings-by-agent.md) 取代 ｜ 级别：重要（负责人确认 2026-12-16：功能本身和单独插队排期）｜ 来源：负责人需求，设计 `.artideck/artifacts/document/agent-profiles/doc.xml`（取代 0082 里的“额度”菜单和“Agent 和模型”按钮）

## 背景

新建任务和任务页要逐项选额度、Agent、模型，常用的组合只有几个；推理强度没有入口。

## 决定

- 一条“Agent 配置” = Agent + 额度（Agent 自己的登录或某个模型供应商）+ 模型 + 默认推理强度；不含 Agent 设备。
- 配置跟账号走，存在 rift-server（`account_agent_profiles`，乐观锁同供应商，ID 由服务端生成）。桌面端经 riftd 已有的账号转发（只在本地 socket）、网页版经网页会话的账号转发读写，共用 `AccountForwardAllowed` 白名单，riftd 不新增配置接口；服务端连不上时界面用本地保存的最后一份。（设计稿原写“riftd 在内存留一份”，实现时改为复用转发通道：少一层、网页和桌面一致，且重启后仍有副本。）
- 输入框里“额度”菜单和“Agent 和模型”按钮合成一个配置选择器；菜单底部是本次会话的推理强度和“管理 Agent 配置…”。没有配置时不能开始任务（不自动生成）。
- 任务创建时由界面把配置展开成 `agent`、`provider_id`、`model`、`effort`，另记 `profile_id` 只作显示；改删配置不影响已有任务。
- 推理强度档位 `low|medium|high|xhigh|max`，空为默认不传。Claude Code 启动传 `--effort`，运行中经控制请求 `apply_flag_settings {effortLevel}` 修改（已用真实 CLI 验证生效；它对非法值静默接受，所以 riftd 和服务端都校验）。agy 的 ACP 模式没有这个参数，agy 任务带推理强度时拒绝。
- 任务进行中只能切到 Agent 和额度都相同的配置；跨 Agent / 额度且不丢上下文的切换后续单独设计。
- 新建页记住上次用的配置；选中的配置在当前设备用不了时不自动换成别的，开始时说明原因（设计稿原写“不可用时选第一条可用的”，实现时改掉：自动换会悄悄改用别的额度，旧的额度菜单也是这样拒绝的）。
- 需要新版 rift-server：旧服务端没有配置接口，桌面端提示升级服务端；发版先升服务端。
- 本期只做桌面端和网页版。

## 原因与取舍

- 模型列表由额度决定，额度和模型放在同一条配置里才不会出现“选了的模型在这个额度下不存在”；Agent 设备随每次执行设备变化，放进配置会让配置经常用不了。
- 配置没有密钥，按账号同步不触碰“服务端不存密钥”的红线。

## 影响

`internal/protocol`、`internal/server`、`internal/api`、`internal/tasks`、`internal/agent`、`internal/remoteagent`、`shared/`、`desktop/src`；方案 [plans/agent-profiles.md](../plans/agent-profiles.md)。
