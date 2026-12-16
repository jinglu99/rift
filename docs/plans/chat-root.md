# 对话文件夹改用英文名、可在设置里换位置 技术方案

> 更新：2026-12-16
> 状态：进行中
> 里程碑：对话（[chat.md](chat.md)、决策 0070）的后续改动

## 1. 目标与演示场景

对话文件夹默认放到 `~/Rift/chats/`，不再用中文目录名 `~/Rift/对话/`；设备主人可以在桌面端设置里把本机的对话文件夹换到别的目录。

演示：升级后在桌面端新开一个对话 → 文件面板里路径是 `~/Rift/chats/2026-12-16-xxxxxxxx/` → 打开设置“通用”，“对话文件夹”一栏显示 `~/Rift/chats`（默认）→ 点“选择…”选 `~/work/chats` → 再开一个对话，它的文件夹在 `~/work/chats/` 下 → 之前开的对话（包括升级前在 `~/Rift/对话/` 下的）照常能续聊，归档时照常删掉各自的文件夹 → 点“恢复默认”，新对话回到 `~/Rift/chats/`。

## 2. 功能点

| 编号 | 功能点 | 验收标准 |
|---|---|---|
| CR-1 | 默认改英文名 | 没设置过时，新对话的文件夹建在 `~/Rift/chats/<日期>-<id8>/` |
| CR-2 | riftd 记住对话文件夹 | `~/.rift/config.json` 新字段 `chat_root`（绝对路径）；有值时新对话建在它下面，没有值用默认。设置后立即对新对话生效，不用重启 |
| CR-3 | 本地接口 | `GET /v1/chat-root` 返回 `{path, default}`；`PUT /v1/chat-root {path}` 设置，`path` 为空表示恢复默认。只挂在本地 socket（和增删项目一样），远程连接没有这两个接口 |
| CR-4 | 校验 | `path` 不是绝对路径、不存在或不是目录 → 400，提示原因；写配置失败 → 500，内存里的值不变 |
| CR-5 | 旧对话不搬 | 换位置只影响之后新建的对话；已有对话（含 `~/Rift/对话/` 下的）留在原处，续聊、文件面板、终端照常 |
| CR-6 | 归档删文件夹不再依赖当前根目录 | 归档对话时删它自己的文件夹，判断改为：文件夹名是 riftd 给这个任务起的名字（`<YYYY-MM-DD>-<任务 ID 前 8 位>`，可带 `-2`…`-100`），且这个路径本身是真目录（不是符号链接）；不满足就不删、记日志，归档照常成功。换过位置后，旧位置下的对话也能删掉 |
| CR-7 | 桌面端设置 | 设置“通用”里加一组“对话文件夹”：显示当前路径和“（默认）”标记，按钮“选择…”（系统选目录框，可新建目录）和“恢复默认”（已是默认时不显示）；下面一行说明“新对话的文件夹建在这里。换位置不会搬动已有的对话。”；出错在这一组下面提示。网页版不显示这一组 |

### 不做的事

- 手机端设置、远程设备的对话文件夹设置（和项目列表一样只改本机）。
- 搬动已有对话的文件夹（Claude Code 的会话记录按目录存，搬走就续不上）。
- 自定义对话文件夹的命名规则。

## 3. 技术方案

### 3.1 整体流程

桌面端设置 → IPC `riftd:chat-root` / `riftd:pick-chat-root`（主进程弹选目录框）→ 本地 socket `GET/PUT /v1/chat-root` → `workdirs.List` 存进 `config.json` → `tasks.Manager` 新建对话时读当前值。

### 3.2 协议和接口变更

- `protocol.ChatRoot{path string, default bool}`、`protocol.SetChatRootRequest{path string}`，只增不改，不升 `protocol.Version`；`shared/types.ts` 同步。
- `GET /v1/chat-root` → 200 `ChatRoot`；`PUT /v1/chat-root` → 200 `ChatRoot`（设置后的值）/ 400 / 500。只在本地 socket 挂载（`!s.Remote`），本地 socket 即设备主人。

### 3.3 数据存储

`config.json` 加 `chat_root`（`omitempty`），由 `workdirs.List` 读写，和 `workdirs`、`projects` 一起原子写入。不新建表，不迁移：对话文件夹路径仍存在 `tasks.workdir`。

### 3.4 模块改动

| 包 / 目录 | 改动 |
|---|---|
| `internal/protocol` | `ChatRoot`、`SetChatRootRequest` |
| `internal/workdirs` | `chat_root` 读写：`ChatRoot()`、`SetChatRoot(dir)`（校验绝对路径、存在、是目录；保存失败回滚） |
| `internal/tasks` | `Options.ChatRoot` 改作默认值；`chatRoot()` 先取 `Workdirs.ChatRoot()`，为空用默认；`makeChatDir` 用它；`removeChatDir(id, dir)` 按 CR-6 判断 |
| `internal/api` | `GET/PUT /v1/chat-root`（本地） |
| `cmd/riftd` | 默认值改为 `~/Rift/chats` |
| `shared/` | 类型镜像 |
| `desktop/src` | `routes.ts`、`main.ts`（IPC 和选目录框）、`preload.ts`、`rift.ts`、`web/webrift.ts`（返回空）、`SettingsView.tsx` 通用页一组、`settingsnav.ts` 搜索词、`fake-riftd`（e2e） |

### 3.5 安全

- 设置接口只在本地 socket，远程连接拿不到也改不了；被分享的用户开不了对话（0070 不变）。
- 删文件夹（CR-6）：名字必须是这个任务专属的 `<日期>-<id8>(-N)`，且 `Lstat` 是真目录；`RemoveAll` 不跟随链接。路径来自 riftd 自己写进数据库的 `tasks.workdir`，名字带任务 ID，不会误删用户的其他目录。
- 对话文件夹仍只对它自己的对话放行，不进白名单；根目录本身不放行给任何任务。
- 日志和错误里只有路径和系统错误。

### 3.6 失败和边界情况

- 设置的目录之后被删掉：新建对话时 `MkdirAll` 重建；建不出来照旧 500“没能创建对话文件夹：…”。
- 设置的目录在某个项目里面：允许；对话仍按 `chat` 标记归到“对话”组，不归项目（0070 C-3）。
- 设置成 `~/Rift/对话`（旧目录）：允许，等于继续用旧位置。
- 并发：`workdirs.List` 有锁；正在创建的对话用创建时读到的值。

## 4. 测试计划

| 功能点 | 单测 | 集成测试 | e2e / 人工 |
|---|---|---|---|
| CR-2/CR-4 | `workdirs`：设置、恢复默认、重开文件后还在、相对路径/不存在/是文件被拒、保存失败回滚、旧 config 不带字段照常读 | | |
| CR-2 | `tasks`：设置后新对话建在新根目录下；恢复默认后回到默认 | | |
| CR-6 | `tasks`：换根目录后归档旧对话仍删掉；名字不对、是链接、是嵌套目录都不删 | | |
| CR-3 | `api`：GET/PUT 正常、400、远程挂载时没有这两个接口 | 经本地 socket 设置后新建对话落在新目录 | |
| CR-1 | | | `desktop/e2e/chat.spec.ts` 路径改 `Rift/chats` |
| CR-7 | `settingsnav` 搜索词 | | 人工：设置页选择、恢复默认、出错提示 |

## 5. 风险与确认项

| # | 问题 | 级别 | 结论 | 决策记录 |
|---|---|---|---|---|
| 1 | 放开“自定义对话文件夹位置”（chat.md 原列为不做） | 重要 | 负责人确认：要做，只在桌面端设置里改本机 | 0087 |
| 2 | 默认目录名 | 一般 | 自定：`~/Rift/chats`。分享用户的目录是 `~/Rift/<用户 ID>`，用户 ID 一律 `u_` 开头，不会撞名 | 0087 |
| 3 | 旧对话是否搬走 | 重要 | 负责人确认：不搬 | 0087 |
| 4 | 归档删文件夹的判断改为按名字和真目录 | 重要（不可逆删除） | 负责人确认 | 0087 |

## 6. 对长期文档的影响

- 决策 0070 状态改为“文件夹位置和删除判断被 0087 取代”。
- `requirements.md` 第 7 节“对话”一条补上默认目录和可在设置里换位置。

## 7. 变更记录

| 日期 | 变更 |
|---|---|
