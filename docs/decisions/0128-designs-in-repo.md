# 0128 设计稿放在仓库 design/，本项目用 Open Artifacts 编辑，不用 Artideck

> 日期：2026-12-22 ｜ 状态：生效 ｜ 级别：重要（负责人 2026-12-22 确认：设计稿放回仓库、不用 Artideck Cloud；同日决定本项目改用 Open Artifacts）｜ 来源：Artideck 2.0 把作品移出仓库；修改 [0106](0106-design-overview-artboard.md) 第 1、3 条，[0113](0113-docs-only-commits.md) 第 2、4 条的路径

## 背景

Artideck 2.0（2026-12-20）把每个项目的作品搬到 `~/.artideck/projects/<路径编码>/`，项目里只留一个 `.artideck` 链接，同一个仓库的所有 worktree 共用这一份；git 跟踪的 `.artideck` 文件被它暂存为删除；设计稿改由 Artideck Cloud 在电脑之间流转。2026-12-22 负责人电脑上的 Artideck 升到 2.3.8 后做了这次搬迁。

这个仓库原来把 7 个画板、8 篇设计文档放在 `.artideck/artifacts/` 下跟着 git 走：`design-overview` 是界面设计的唯一汇总（决策 0106），方案和决策引用这些设计文档。搬走以后它们只在一台电脑上，别的电脑、新 clone 和 CI 都拿不到。Artideck Cloud 没有自部署版本，免费版最多放 10 个作品（作品库里已有 21 个），多人共用要团队空间。

当天先做的方案是继续用 Artideck：把定稿复制回仓库，用 `make design-import` / `make design-export` 在仓库和作品库之间来回同步。随后负责人决定本项目改用 Open Artifacts：它把作品直接存在指定的文件夹里，没有另一份作品库，也就不用来回同步。

## 决定

1. 本项目做画板、设计文档和其他给人看的作品，默认用 Open Artifacts，不用 Artideck。仓库的 `.claude/settings.json` 在本项目打开 Open Artifacts 插件（`open-artifacts@open-artifacts`）、关掉 Artideck 插件（`adeck@ryugi-dev`），只影响这个仓库。
2. 要留下的作品放在仓库的 `design/<类型>/<id>/`，这里是它们的唯一来源：画板（Open Artifacts 的「设计」）放 `design/artboard/<id>/`，设计文档（「文档」）放 `design/document/<id>/`，其他类型放 `design/<类型>/<id>/`，`<id>` 用英文小写加连字符。要留下的包括总览画板、设计文档、需求沟通后保留的讨论画板（决策 0106 第 4 条）；验收报告这类只在本机看的不进仓库。
3. `.agents/open-artifacts/settings.json` 设 `artifactsLocation: workspace`、`artifactsDir: design`：没给文件夹时，新作品建在当前 worktree 的 `design/<名字>/`，不会建到主 checkout 或 `~/OpenArtifacts`，Open Artifacts 也不会把它加进 `.gitignore`。新建要留下的作品时用 `folder` 指定第 2 条的位置。
4. 用 Open Artifacts 直接改 `design/` 里的文件，`check` 通过后连同 `design/` 一起提交。每个 worktree 第一次改某份作品前，先用 `Artifact {action: "adopt", folder: "design/<类型>/<id>"}` 把它登记到本机的 Open Artifacts。登记信息 `.artifact.json` 和 `_agent/`、`history/` 等本机状态由每个作品自带的 `.gitignore` 排除，不进仓库。每登记一次就有一个新链接；worktree 删掉后，资料库里对应的登记就失效了，可以在资料库里删掉，删登记不删文件。
5. 0106 的总览画板改为 Open Artifacts 画布 `design/artboard/design-overview/`，页签不变。第 3 条的做法相应改为：按 Open Artifacts 设计类型的说明把界面加成总览里的画板（`project/<画板>.dc.html`，共用样式在 `project/pages/`），放进对应页签；摘要卡是「文档」页签里每篇一张的画板 `doc-<主题>`；改完跑它的 `check`。其余规则不变。
6. 0113 第 2、4 条里的 `.artideck/` 改为 `design/`：只改 `design/` 的提交照旧不跑 `make check` 和 CI；`ci.yml`、`dev-build.yml` 的 `paths-ignore`，和 `scripts/ci-watch.sh`、`scripts/e2e-ci.sh` 的排除路径保持一致。
7. `.artideck` 不再进 git，根 `.gitignore` 忽略 `/.artideck`：别的项目还在用 Artideck，它可能在主 checkout 里留下指向作品库的链接。

## 原因与取舍

- 用 Artideck Cloud：免费版放不下现有的作品，Pro 每月 5 美元；没有自部署版本；设计稿离开仓库后，没登录的电脑和 CI 都拿不到。
- 继续用 Artideck，在仓库和作品库之间导入导出（当天先做的方案，写过 `scripts/designsync`）：两份要靠命令保持一致；所有 worktree 共用一份作品库，在哪个 worktree 里改都改到同一份，分支之间互相串。Open Artifacts 直接改仓库里的文件，每个 worktree 改自己那份，跟着分支走。
- 用软链接让 Artideck 作品库指向 `design/`：Artideck 2.3.8 的同步代码会拒绝经软链接写入，而且仍是所有 worktree 共用一份。
- 自己同步 `~/.artideck/projects`（git、Syncthing）：目录名随 checkout 路径变，Artideck 自己会往里写状态和冲突副本，容易和同步工具互相覆盖。
- 只关 Artideck 的作品功能、保留它的其他技能：插件没有这样的开关，它的头脑风暴、验收等技能也都会建 Artideck 作品，所以本项目整个关掉；流程类技能用 superpowers 的。
- 转换的代价：Artideck 画板里几张画板共用的脚本组件（侧边栏等）展开成了每张画板里的静态 HTML，以后改共用部分要一张张改；「Agent 启动环境」画板里原来能点的 5 张画板现在只能看；文档里的问答和提交记录写进了正文，让人挑方案的分组改成了分区，标题前标【推荐】或【已选】。

## 影响

- `.artideck/artifacts/` 下的 7 个画板、8 篇文档转成 Open Artifacts 格式放进 `design/`：画板是 `project/` 下的画布和每张画板的 HTML，文档是 `doc/` 下的文档和标签页。转换前的原稿留在 git 历史里（这次提交之前的 `.artideck/artifacts/`）。旧的决策、方案、反馈里写的 `.artideck/artifacts/<类型>/<id>/` 就是现在的 `design/<类型>/<id>/`。负责人当天批准的会话管理设计（文档 session-management、画板 session-list）原来只在 Artideck 作品库里、没进过仓库，也一起转了过来，放在 `design/document/session-management/` 和 `design/artboard/session-list/`，原稿仍只在作品库里；作品库里的其他作品（画板 verify-chat、验收报告）没有迁。
- 新增 `.claude/settings.json`、`.agents/open-artifacts/settings.json`；`AGENTS.md` 加「设计稿和作品」一节，并改了文档表、目录表和完成标准第 1、6 条；`docs/README.md`、`docs/design/relay-and-connectivity.md`、`docs/artideck/specs/` 下的 5 个指针和 `docs/plans/session-management.md` 开头的设计位置改用新位置；`test/integration/ciwatch_test.go` 增加只改设计稿的推送。
- 还开着的分支如果改过 `.artideck/artifacts/` 下的文件，变基到包含这次改动的 `dev` 时会冲突：格式不同，不能直接搬文件，要在 Open Artifacts 里把改动重做到 `design/` 下对应的作品。
