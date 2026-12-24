# 0067 回答里的文件路径和网址可点击

> 日期：2026-12-15 ｜ 状态：生效（其他设备上任务的本机网址已被 [0167](0167-remote-port-mapping.md) 取代） ｜ 级别：一般（负责人 2026-12-15 选定识别范围） ｜ 方案：[plans/agent-media-links.md](../plans/agent-media-links.md)

## 背景

Agent 的回答常提到文件（`internal/api/api.go:42`）和本地预览地址（`http://localhost:5173`）。以前只有 http/https 链接能点，而且一律用系统浏览器打开（0031）；路径只是文字。

## 决定

- **识别**（`desktop/src/pathlinks.ts`，参考 Cindy 的规则自己实现，不拷代码）：
  - 来源：Markdown 链接、行内代码、纯文本（自写的 remark 插件，不进链接和代码块，不引入新依赖）。
  - 路径要么含 `/`，要么以 1–10 位、至少含一个字母的扩展名结尾（`v1.2` 不算）；支持相对路径、项目内绝对路径、`file://`、`:行`、`:行:列`、`#L行`，末尾 `/` 表示目录；排除网址、`~/` 和换算后跳出项目的路径。
- **存在才可点**：经已有的 `GET /v1/tasks/{id}/files` 列出父目录，确认有这个文件或目录才显示成链接；同一目录每个任务只列一次；Agent 每完成一个步骤后，只为还没找到的路径重新列目录，新建的文件随之变成链接，已确认的链接不重查、不闪回普通文字。这个接口只给设备主人（0056），所以分享用户和读取失败时路径保持普通文字。
- **点击路径**：打开右侧栏文件浏览器；文件进入预览并滚到对应行，目录展开到这一层。
- **点击网址**：本机任务里的本机网址（`localhost`、`*.localhost`、`127.*`、`[::1]`、`0.0.0.0`）在右侧栏浏览器打开；其他网址、其他设备上的任务、按住 Cmd / Ctrl / Shift 点击或中键点击，仍经 `openExternal` 用系统浏览器。
- 只在任务对话（含子 agent 详情）里生效；文件预览里的 Markdown、侧边提问等其他地方不变。

## 原因与取舍

- 确认存在才可点：纯文本识别会有误判（版本号、例子里的路径），不存在的不做成链接，避免点了才发现打不开。
- 不在项目里按文件名搜索：Cindy 会按路径后缀在项目里找，Rift 的项目在执行设备上，要新增搜索接口，先不做。
- 本机网址进内置浏览器：本地预览是最常见的场景；外部网站仍用系统浏览器，登录状态和书签都在那里。

## 影响

`desktop/src/pathlinks.ts`（新）、`desktop/src/Markdown.tsx`、`desktop/src/TaskView.tsx`、`desktop/src/panels/FilesPanel.tsx`、`desktop/src/panels/BrowserPanel.tsx`、`desktop/src/panels/SidePanels.tsx`、`desktop/src/panels/files.ts`、`desktop/src/panels/browser.ts`。
