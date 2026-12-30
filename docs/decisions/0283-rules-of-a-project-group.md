# 0283 项目组的规范能在设置里直接写；只写了 @AGENTS.md 的 CLAUDE.md 不带进任务的工作目录

> 日期：2026-12-31 ｜ 状态：生效 ｜ 级别：重要（负责人 2026-12-30 要求做，并放进 0.1.9；规则由总管定，界面稿没有请负责人逐张看）｜ 来源：“项目组是否可以手动配置 agents.md”；方案 [project-group-rules.md](../plans/project-group-rules.md)，界面稿 `design/artboard/project-rules/`；修改 [0138](0138-project-groups.md) 第 5 条，沿用 [0203](0203-agents-need-leave-for-riftd.md)、[0230](0230-files-with-keys-stay-shut.md)、[0256](0256-three-releases-back.md)

## 背景

项目组最外层的 `AGENTS.md`、`CLAUDE.md` 会软链进每个任务的工作目录，但只能自己去文件夹里写。写法也有坑：很多人把内容写在 `AGENTS.md`，`CLAUDE.md` 只写一行 `@AGENTS.md`。真的 Claude Code 上核实，这样写的项目组任务读不到规范：引用经软链指到工作目录外面，要人同意，而 Rift 里没有人回答，它就悄悄跳过。

## 决定

1. **“设置 → 项目”点开项目组，就能看和写它的规范。** 只做项目组：单个仓库里的规范会进 git，改了就是一处没提交的改动。接口只认最外层的 `AGENTS.md` 和 `CLAUDE.md` 两个文件名，不接受路径。
2. **内容写在 `AGENTS.md`，不自动建 `CLAUDE.md`。** 没有 `CLAUDE.md` 时，Claude Code（2.1.277 起）和 Antigravity 都读 `AGENTS.md`；自动建一个只写引用的，反而让 Claude Code 读不到。那台设备上的 Claude Code 太旧时，界面写明要更新。
3. **整份只写了 `@AGENTS.md` 的 `CLAUDE.md`，建任务的工作目录时不链进去**，让 Claude Code 自己读 `AGENTS.md`。用户的文件不动；`AGENTS.md` 不在或打不开时照旧链。只对之后建的工作目录有效。不按 Claude Code 的版本区分：2.1.336、2.1.348 和 2.1.354 都不读这样的引用。
4. **两份内容不同就分开显示、分开保存，写明各给谁读**，不合并，保存一份不碰另一份。只有 `CLAUDE.md` 时就编辑它，写明 Antigravity 读不到。有自己的内容又引用了 `AGENTS.md` 的，写明单独开了工作目录的任务读不到引用的那份。
5. **不悄悄丢内容：**
   - 读的时候带上内容的校验值，保存时文件已经不是那份就拒绝。用户写的留在输入框里；重新读取后，写过的另外列出来，能复制。
   - 离开页面再回来，没保存的还在；退出应用就没了。
   - 先写临时文件再改名，保留原来的权限和换行符；新建时用不会覆盖的办法放上去。只读的文件不写。清空要再确认一次。
6. **不读也不写，只说明原因：** 符号链接、和别处是同一份的硬链接、不是普通文件、不是文字、超过 256 KB。
7. **只有设备主人能读写**，从自己的其他设备和登录后的网页上也行。Agent 的命令和任务的令牌一律拒绝，不弹批准卡片；被分享的用户、代别人运行 Agent 的设备也拒绝。Agent 仍能用自己的文件工具改这份文件，和以前一样。
8. 手机只看不改。

## 新旧版本

- 只加了接口 `GET/PUT /v1/project-rules` 和 `Info.edits_rules`，`protocol.Version`、数据库和设置文件都不变。对方是旧版时不显示编辑，写明要更新。
- 写出来的是普通的 `AGENTS.md`、`CLAUDE.md`，换回旧版照常用；旧版建的任务会重新把只写引用的 `CLAUDE.md` 链过去，Claude Code 又读不到。
- 写到一半断开时原文件不变，留下的 `.rift-rules-…` 临时文件不会链进任务，下次保存时清掉。

## 已知限制

- 核对和改名之间有极短的空隙，别的程序恰好在这时写，仍会被盖掉。
- Antigravity 只读 `AGENTS.md` 的前 24,000 字节（约 8,000 个汉字），按整行截断，界面写明。
- 借用别的设备上的 Agent 时，软链过来的规范送不过去（`collectProjectFiles` 只取普通文件），以前就这样，这次不修。这条是看代码得来的，没有实测。
- 几台设备上的同一个项目组，规范各写各的。
- 改名会换成一个新文件：文件的扩展属性不保留。

## 影响

`internal/tasks/projectrules.go`、`internal/tasks/groupworktree.go` 的 `linkGroup`、`internal/api/projectrules.go`、`internal/api/agentcalls.go`、`internal/devices` 的转发名单；`shared/projectrules.ts`；电脑 `ProjectRules.tsx`，手机 `rules-page.tsx`。
