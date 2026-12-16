# 0079 回答里提到的项目图片直接显示，send_image 接受 SVG

> 日期：2026-12-16 ｜ 状态：生效 ｜ 级别：一般（负责人 2026-12-16 同意） ｜ 补充 [0065](0065-agent-images.md)、[0067](0067-clickable-paths-and-urls.md)，部分取代 [0066](0066-agent-send-image.md) 的格式限制

## 背景

Agent 画好一张图后，常常只在回答里写文件名或链接，例如 `[pelican.svg](pelican.svg)`，既不用 `![]()` 图片语法，也不调用 `send_image`。这样对话里只有一个能点的路径（0067），看不到图。而且 `send_image` 只收光栅图，Agent 生成的 SVG 发不出来。

## 决定

- **提到就显示**（`desktop/src/pathlinks.ts` 的 remark 插件）：回答的段落、标题或表格里有指向项目内图片的路径时，在这一块后面单独显示这张图。路径可以出现在 Markdown 链接、行内代码或纯文本里，图片指 png、jpg、jpeg、gif、webp、svg。
  - 每张图在一条回答里只显示一次。回答已经用 `![]()` 显示过的不重复。带行号的路径、目录、非图片都不显示。
  - 图片照旧经文件接口读取（0065），只显示项目内的文件，从不加载网络图片。这个接口只给设备主人用（0056），分享用户看到的仍是文字。
  - 读不到时（文件不存在、太大、没有权限）什么都不显示，空段落用 CSS 隐藏，不出现替代文字。
- **send_image 接受 SVG**：文件扩展名是 `.svg`，内容是不含 NUL 的 UTF-8 文本，并且有 `<svg` 元素，才接受；其余限制（范围、5 MiB、防替换）不变。存成 `image/svg+xml` 附件。

## 原因与取舍

- 图放在整块后面，不插在句子中间：句子不会被截断；同一张图提到多次也只显示一次。
- SVG 只会以 data URL 放进 `<img>`，浏览器在 `<img>` 里不执行 SVG 的脚本，也不加载外部资源。riftd 下载附件时本来就带 `nosniff` 和 `sandbox` CSP（0064），直接打开也不会执行。
- 不把 SVG 转成光栅图：要引入渲染依赖，而 `<img>` 已经足够安全。

## 影响

`desktop/src/pathlinks.ts`、`desktop/src/Markdown.tsx`、`desktop/src/app.css`、`internal/tasks/agenttools.go`、`internal/agenttools/agenttools.go`（工具说明加上 SVG）。
