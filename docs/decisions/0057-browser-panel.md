# 0057 右侧栏的浏览器面板：带隔离的 webview，第一版只开本机任务的网页

> 日期：2026-12-15 ｜ 状态：生效（其他设备上任务的本机网址已被 [0167](0167-remote-port-mapping.md) 取代） ｜ 级别：一般（自定）｜ 来源：桌面端体验反馈 #19 第 4 批（方案 O、方案 V，负责人派发）

## 背景

决策 0039 的添加面板页里“浏览器”一直置灰。用户想在任务旁边直接看本地预览（比如 `http://localhost:3000`），不用切到外部浏览器。网页是不可信内容，嵌进 Rift 窗口后不能碰到 Rift 的 preload 和 IPC（它们能操作 riftd 上的任务）。

## 决定

- **嵌入方式：`<webview>`，不用 `WebContentsView`**。`<webview>` 是 DOM 里的元素，跟着右侧栏拖宽、标签切换、任务切换自然显示和隐藏；`WebContentsView` 盖在整个窗口最上层，要在两个进程间同步位置和显隐，切到设置页或弹出菜单时还会挡住界面。
- **隔离由主进程强制**（`desktop/src/webview.ts`）：主窗口打开 `webviewTag`；`will-attach-webview` 里删掉 `preload`，固定 `nodeIntegration`、`nodeIntegrationInSubFrames`、`nodeIntegrationInWorker` 为 false，`contextIsolation`、`sandbox`、`webSecurity` 为 true，`allowRunningInsecureContent` 为 false，分区固定为 `persist:rift-browser`；初始地址不是 http / https 就不挂载。渲染进程传什么属性都不算数。
- **网页内的行为**：顶层跳转和重定向到 http / https 以外的地址一律拦下；`window.open`、`target=_blank` 不开新窗口，在同一个面板里打开；`persist:rift-browser` 分区的权限请求和权限检查全部拒绝。“在外部浏览器打开”走已有的 `rift:open-external`（只放行 http / https）。
- **地址栏**（`panels/browser.ts`）：`localhost`、`*.localhost`、`127.x.x.x`、`0.0.0.0`、`[::1]` 没写协议时补 `http://`，其他补 `https://`；只接受 http / https，其他提示“只能打开 http 或 https 网页”。
- **按任务记住地址**：`localStorage` 的 `rift.browser.<设备>/<任务 id>`，存顶层页面每次跳转后的地址和地址栏提交的地址；读到的不是 http / https 就当作没有。前进后退历史不保存，切走再回来按记住的地址重新打开。
- **只支持本机任务**：任务的执行设备不是本机时，面板只说明“暂时只能打开本机任务的网页”，不挂载网页，不经 tailnet 转发。
- 只改桌面端，不加 riftd 接口、不改协议、不加依赖。

## 原因与取舍

- 打开 `webviewTag` 等于允许渲染进程创建网页容器；这里不信任渲染进程（它显示 Agent 输出），所以每个容器的设置都在主进程重写，渲染进程即使被注入脚本，也只能得到一个没有 preload、没有 Node、在独立分区里的网页。
- 独立分区让网页的 cookie、缓存和 Rift 界面分开，也方便统一拒绝权限。
- 远程任务的本地地址需要经设备之间的网络转发 HTTP，涉及新的对外接口和鉴权，留到以后单独设计。

## 影响

- `PanelKind` 增加 `browser`，`catalog.ts` 的“浏览器”可以打开，标签不显示数字。
- 测试：`panels/browser.test.ts`（地址补全、记住地址、坏数据）、`webview.test.ts`（强制隔离、拒绝非 http(s) 地址、拦截跳转、新窗口在面板内打开）；e2e `browser.spec.ts` 用本地测试网页测地址栏、后退、前进、刷新、网页里 `window.rift` / `require` / `process` 都是 `undefined`、刷新应用后按任务恢复地址，以及远程任务的提示。
