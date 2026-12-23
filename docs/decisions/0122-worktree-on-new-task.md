# 0122 新建任务可开 worktree、归档可删 worktree、worktree 位置可换、对话可分叉

> 日期：2026-12-18 ｜ 状态：生效（删分支的判断被 [0138](0138-project-groups.md) 修改）｜ 级别：重要（放开 0097 的“只在分叉时提供”“不提供删除”“位置不做设置项”，归档时删分支的规则，负责人 2026-12-18 确认）；其余各项一般（自定） ｜ 来源：方案 [worktree-tasks.md](../plans/worktree-tasks.md)

## 背景

0097 只在分叉时能建 worktree，没有删除入口，位置固定在 `~/Rift/worktrees`；0096 不让对话分叉。负责人要求新建任务时就能选开 worktree 和基于哪个分支、归档时能删 worktree、能换 worktree 的位置，并且分叉要像 Claude Code 的 `/branch`：基于当前会话新建一个对话。

## 决定

- **新建任务开 worktree**（负责人要求）：`CreateTaskRequest.worktree = {branch, base, carry_changes}`。`base` 是本地分支或远程跟踪分支（如 `origin/dev`），空值为当前 HEAD；只接受 `for-each-ref` 列得出的名字（先查 `refs/heads/`，再查 `refs/remotes/`），以 `-` 开头、含 `..` 的直接拒绝；新分支 `--no-track`，不 `fetch`、不联网。带上未提交的改动只在基于当前分支时允许（改动是相对 HEAD 的）。开关默认关、带改动默认不勾（自定：新建任务多数从干净代码开始）。条件、只限设备主人、建一半回滚、初始化脚本在 worktree 里跑，都和 0097 一样。`GET /v1/worktree-options?workdir=` 只给设备主人。
- **归档时删 worktree**（负责人确认）：`ArchiveTaskRequest.delete_worktree`。只删 `git worktree list` 里登记、并且就是这个任务目录的 worktree（`git worktree remove --force` + `prune`），目录被换成链接或别的东西时拒绝；还有别的未归档任务用这个目录时 409、不归档。删目录后若没有别的未归档任务在用这个分支，执行 `git branch -d`：**已合并进项目当前 HEAD 的分支一起删，没合并的保留**（负责人确认）。先删再写归档标记，git 失败时任务不归档。`GET /v1/tasks/{id}/worktree-status` 给确认框说明会丢什么。只限设备主人。一次归档整个项目时不删 worktree，但会归档项目下已结束的 worktree 任务；项目免打扰也覆盖它的 worktree 任务（负责人要求并进本次）。
- **worktree 位置可换**（负责人要求）：照对话文件夹（0087、0111）：`~/.rift/config.json` 的 `worktree_root`，`GET/PUT /v1/worktree-root` 只给设备主人，在设备页“worktree 位置”里改；已有的不搬。位置不能在白名单项目里、不能包含项目、不能在对话文件夹里。被分享用户的路径判断排除当前和默认的 worktree 根目录，以及每个 worktree 任务的目录（不论在哪），换过位置后旧 worktree 照样碰不到。
- **对话可分叉**（负责人要求，取代 0096 的“对话任务返回 409”）：对话的分叉直接出一个新对话，不弹选目录的对话框，带着到这一轮为止的聊天记录；新对话和原对话共用同一个文件夹（自定：`/branch` 不复制文件，Claude Code 按目录存会话，同一目录才接得上）。对话不能分叉到 worktree。归档对话时，只有没有别的未归档对话用这个文件夹才删除它，删除仍只删 riftd 为某个对话起的名字 `<日期>-<任务 ID 前 8 位>`（0087）。

## 代价

- 共用文件夹的对话互相能看到对方的文件；要互不影响得在项目里用 worktree。
- 删分支只按“是否已合并进项目当前 HEAD”判断：分支合进了别的分支但没合进当前分支时会保留。
- 方案原写的“目录残留时 `RemoveAll`”没做，只用 `git worktree remove --force`，少一条可能误删的路径。

## 影响

- 0097 的“只在分叉时提供”“不提供删除 worktree 的按钮”“位置不做设置项”被本条取代，其余照旧。
- 0096 的“对话任务返回 409”被本条取代。
