# 0089 对话页显示“思考中”、思考原文和步骤详情

> 日期：2026-12-16 ｜ 状态：生效 ｜ 级别：一般（只加事件类型，界面按负责人确认的画板）｜ 来源：负责人要求，方案见 `docs/plans/thinking-display.md`

## 背景

Agent 回复前和思考时对话页没有任何变化，用户分不清是在推进还是卡住了。Claude Code 的 stream-json 带有思考块，riftd 原来直接丢掉。实测 Claude 官方模型（订阅）的思考块只有签名、没有文字；GLM 等经 Anthropic 兼容端点的第三方模型和 agy 会给出完整原文。

## 决定

- 协议只新增两种事件，复用 `text` 字段：`thinking_delta`（思考增量）和 `thinking`（一段思考的完整原文，替换增量）。不改 `protocol.Version`，旧客户端忽略未知事件。文字为空不发事件，所以官方模型不会有空的“思考过程”。
- agy 的 `agent_thought_chunk` 发 `thinking_delta`，遇到正文、工具调用或本轮结束时补发一条完整的 `thinking`。
- “思考中”是客户端判断（`shared/state.ts` 的 `awaitingReply`）：任务在运行，且最后一条不是正在输出的回答或思考、运行中的步骤或子 Agent、待审批请求。不新增事件，所有模型都适用。
- 思考原文默认折叠成一行，点开才看；正在思考时一行写“思考中”并带流光，展开后只露出最新的几行。（展开后的高度和看全文的位置已由 [0146](0146-thought-height.md) 修改）
- 桌面端（含网页版）输入框左上方另有跳动的点和“思考中”；手机端不加。
- 桌面端对话里的命令、思考、子 agent、文件编辑行末有悬停才出现的“在右侧栏看详情”按钮：命令和思考进右侧栏一个标签名随内容变的详情位（命令 / 思考过程），子 agent 打开已有的子 agent 面板，文件编辑跳到“审查”并展开该文件。详情位的内容不存，重开任务时不恢复这个标签。
- 命令和子 agent 行上的“终止”“转到后台”改成同尺寸图标按钮（`square`、`layers-arrow-down`），悬停显示文字。

## 原因与取舍

- 只加事件、思考进事件表，回放和实时一样，手机端和网页版都免费得到。
- “思考中”放在客户端判断，避免为每个模型补一个“开始思考”事件；代价是 Agent 在两步之间短暂停顿时也会闪出“思考中”。
- 前台命令的输出 Claude Code 不流式回传，命令详情在命令结束前只能写“命令结束后显示输出”。

## 影响

`internal/protocol`、`internal/agent/claude/parse.go`、`internal/agent/agy/agy.go`、`shared/types.ts`、`shared/state.ts`、`desktop/src/TaskView.tsx`、`desktop/src/panels/`（新 `detail.ts`，`PanelKind` 加 `detail`）、`mobile/src/components/feed-row.tsx`；假 claude 加 `[[think]]`、假 agy 加 `[[think]]` / `[[thinkonly]]`。
