# 0059 手机端追平桌面端：对话页、提问和计划、项目、改名、排队插话

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：负责人反馈 #5、#7、#10、#16、#17、#18、#20、#23（方案 X）

## 背景

桌面端已经做了步骤折叠、子 agent、Markdown、改名、项目、提问 / 计划卡片、单步终止和排队插话，手机端还停在“一行一个事件、审批卡片、工作目录路径”。riftd 的接口都已存在，手机节点把 `/v1/devices/{id}/...` 原样转发，所以这次只改手机端，不改 riftd 和协议。

## 决定

- **共用逻辑放 `shared/`**：对话分组、状态文字、提问 / 计划的选择和提交条件、项目名和字母图标沿用已有的 `shared/state.ts`、`shared/ask.ts`、`shared/projects.ts`；桌面端的 `findAgent` / `currentStep` 移到 `shared/agents.ts`，任务名校验移到 `shared/title.ts`（空 / 超过 100 字），桌面端改为引用。
- **Markdown 自己解析**（`mobile/src/markdown/`），不新增依赖：标题、段落、代码块、分隔线、引用、列表、表格和常用行内格式；链接只认 http / https，原始 HTML 当文字显示。
- **折叠状态存 async-storage**（key `rift.tasklist.collapsed`，JSON 数组）：新增依赖 `@react-native-async-storage/async-storage`（`npx expo install`，有原生代码，需要重新打包）。读写出错或内容损坏时当作没有记录，照常可折叠；读回前用户已经点过的不被覆盖。
- **子 agent 用单独页面**（`/agent/[device]/[id]`，嵌套 agent 的路径用逗号拼在 `path` 参数里），不用弹层：手机上弹层放不下多层嵌套和返回。
- **改名**：长按任务行出菜单“重命名”，长按任务详情页标题直接改；先用 `checkTitle` 校验，失败时弹层不关并显示原因。
- **项目**：每台在线设备读 `GET /v1/projects`，读不到（旧版 riftd 或出错）时退回 `GET /v1/workdirs`、名称取目录名；新建任务后重读，让刚用过的排前面。字母图标颜色 0–4 依次为 `status.auto / done / awaiting / attention` 和 `textSecondary`，字色是新 token `onTone`。手机端不做初始化脚本开关和重跑按钮。
- **提问 / 计划卡片**：和桌面端规则相同（决策 0041）；任务列表里这两类请求不再给“批准 / 拒绝”，改成“去回答 / 去确认”打开任务。
- **运行状态、终止、转后台、排队、插话**：都做。插话只是多一个按钮和 `mode: 'steer'`，手机上一轮常常很长，只能等或中断体验差；第一条消息还在等初始化脚本时只能排队。

## 影响

- 手机端没有 e2e，界面靠 jest 和人工验收；async-storage 需要重新打包 App 才能在真机上生效。
- `shared/` 的改动只是搬家，桌面端行为不变。
