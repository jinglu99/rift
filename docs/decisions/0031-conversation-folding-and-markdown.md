# 0031 对话页折叠步骤、子 agent 收进卡片、回答按 Markdown 渲染

> 日期：2026-12-15 ｜ 状态：生效（Markdown 图片一条被 [0065](0065-agent-images.md) 取代） ｜ 级别：一般（自定） ｜ 来源：桌面端体验反馈（对话页和 Cindy 不一致），方案 D 经负责人确认

## 背景

桌面端对话页每个工具调用单独一行（Bash 显示“运行 + 整条命令”），子 agent 只显示“Agent”且它内部的步骤平铺在主对话里，Skill 只显示“Skill”，回答是纯文本。原因是 claude 适配器解析了 `parent_tool_use_id` 但没有写进事件，界面也只会逐条列出工具调用。

## 决定

- **协议**：`protocol.Event` 加可选字段 `parent_tool_use_id`（`omitempty`，`shared/types.ts` 同步）。claude 适配器把 stream-json 消息上的 `parent_tool_use_id` 原样带到这条消息产生的所有事件上（工具调用、工具结果、回答、流式片段）。旧客户端忽略未知字段即可，所以不升 `protocol.Version`。
- **归并逻辑放 `shared/state.ts`**：新增 `conversation(events)`，在 `feed` 的基础上：
  - 同一层里连续的工具调用合成一个 `steps` 组；`stepsSummary` 按类别计数（命令/读取/搜索/编辑/写入/网页/其他），被拒绝的步骤另计“N 步被拒绝”。
  - 每步带 `done`：有结果、被拒绝或这一轮结束（`turn_done`、中断、出错）就算完成；最后一步未完成时界面在摘要行显示这一步的标签。
  - `Agent` / `Task` 调用变成 `agent` 卡片（说明取 `input.description`，状态为进行中/已完成/已停止，带步数）；`parent_tool_use_id` 指向它的事件（步骤和文字）都放进卡片里，卡片内同样折叠；卡片的工具结果就是子 agent 的结论。
  - `feed` 保持原样给手机端用；手机端以后改用 `conversation` 即可。
- **标签**：Bash 只取命令第一行（过长由样式省略，展开看完整命令）；Skill 显示“使用技能 <skill>”；其他未知工具显示工具名加第一个存在的主要参数（description、command、query、path、file_path、url、pattern、prompt），截断到 60 字。
- **桌面端渲染**：只有一步的组直接显示这一步，多步的组默认折叠成摘要。回答（含流式中的回答和子 agent 的文字、结论）用 `react-markdown` + `remark-gfm` 渲染；用户消息不渲染。
- **Markdown 安全**：不渲染原始 HTML（`skipHtml`），图片只显示替代文字、不从网络加载；链接只有 http/https 会变成链接，点击经 preload 的 `openExternal` 交给主进程 `shell.openExternal`，主进程再校验一次协议，其他协议一律当普通文字。

## 原因与取舍

- 子 agent 归属用事件字段而不是界面猜测：Claude Code 已经在每条消息上给出 `parent_tool_use_id`，并发的多个子 agent 只能靠它区分。
- 归并放 `shared/` 是为了手机端以后复用同一套规则；`shared/` 不能引用 npm 包，所以 Markdown 渲染留在 desktop。
- Markdown 库选 `react-markdown`：直接产出 React 元素，不需要 `innerHTML`，默认不执行原始 HTML，和渲染进程的 CSP 兼容；`remark-gfm` 提供表格。自己写解析器覆盖不了表格、嵌套列表等边界情况。
- 加 `remark-cjk-friendly`（2026-12-24）：标准 Markdown 里，加粗的结尾标记前面是标点、后面紧跟文字时不算结束，`**要不要修？**我会先查` 会原样露出星号，而中文句子之间没有空格，很常见。这个插件只放宽中日韩文字旁边的判断，英文不变。
- 单步组不折叠：折叠成“运行了 1 条命令”反而多点一次，信息也更少。

## 影响

- 桌面端子 agent 卡片不再原地展开，点击在侧边抽屉里看完整对话，见决策 0032。
- 一轮里展开的步骤在这一轮结束后自动收起，见决策 0131。
- 新工具类别要同时考虑 `toolLabel`、`stepsSummary` 的分类和桌面端图标。
- 渲染进程打开外部地址只能走 `openExternal`，不能让 `<a>` 默认跳转。
- 测试：Go 解析测试和集成测试覆盖 `parent_tool_use_id`；假 Claude 增加 `[[steps]]`、`[[subagent]]` 场景，供 e2e 使用。
