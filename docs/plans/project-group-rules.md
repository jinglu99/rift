# 在设置里写项目组的规范

> 更新：2026-12-31
> 状态：后台、电脑和手机的界面都已写（决策 [0283](../decisions/0283-rules-of-a-project-group.md)），随 0.1.9 发布
> 界面稿：`design/artboard/project-rules/`

## 1. 核实：任务里读不读得到最外层的规范

用真的 Agent 配只监听本机的假模型接口、假密钥试的，看规范有没有进到发给模型的内容里。工作目录按项目组任务的样子搭，最外层的文件都是软链。

| 最外层放了什么 | Claude Code 2.1.336 | Antigravity 1.6.6 |
|---|---|---|
| 只有 `AGENTS.md` | 读得到 | 读得到 |
| `CLAUDE.md` 只写 `@AGENTS.md`，两份都链过去（0.1.8 及以前） | **读不到** | 读得到 |
| 同上，不链 `CLAUDE.md`（现在） | 读得到 | 读得到 |
| `CLAUDE.md` 有自己的内容，又引用 `AGENTS.md` | 只读到 `CLAUDE.md` 自己的 | 读得到 |
| `CLAUDE.md` 是空的 | 读得到 `AGENTS.md` | 读得到 |
| `CLAUDE.md` 是指向 `AGENTS.md` 的链接 | 读得到 | 读得到 |

- 前五种 Claude Code 的结果，除了空文件那种，都用真实的 riftd 建任务对过一遍，0.1.8 和现在各一次。
- Antigravity 不读 `CLAUDE.md`：只有它时什么也读不到。它每一轮都重新读 `AGENTS.md`，只读前 24,000 字节，超过的按整行截掉。
- 不单独开工作目录的任务直接在项目组文件夹里跑，`@AGENTS.md` 读得到。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| R-1 | 读和写两份规范 | 只认两个文件名；不是项目组、路径不对、文件名不对都拒绝 |
| R-2 | 不丢内容 | 被改过、被删、刚被建出来时都不覆盖；权限和换行符不变；清空要确认 |
| R-3 | 不碰的文件 | 链接、管道、文件夹、不是文字、太长：不读不写，说明原因 |
| R-4 | 谁能用 | 主人的电脑、其他设备、网页可以；Agent 的命令和令牌、被分享的用户、代理设备都 403 |
| R-5 | 任务的工作目录 | 只写引用的 `CLAUDE.md` 不链；其余照旧；清理时不误判；单个仓库不受影响 |
| R-6 | 界面 | 见界面稿；离线、旧版写明原因；手机只看 |

## 3. 接口

- `GET /v1/project-rules?path=`：两份文件各自的状态（没有、能改、不碰）、内容、校验值、改动时间，以及 `CLAUDE.md` 和 `AGENTS.md` 的关系（只引用、也引用、同一份）。
- `PUT /v1/project-rules`：`path`、`file`、`text`、`version`，清空时带 `clear`。文件变过返回 409 和 `rules_changed`，没确认的清空返回 409 和 `rules_empty`。内容和文件里的一样时算保存成功，答复丢了再点一次不会变成冲突。

## 4. 测试

单测：`internal/tasks/projectrules_test.go`、`internal/api/projectrules_test.go`、`desktop/src/projectrules.test.ts`、手机 `settings-pages.test.tsx`；集成：`test/integration/projectrules_test.go` 和多设备那条；e2e：`projects.spec.ts` 里两条。每条规则都临时去掉过一次，确认测试会失败。
