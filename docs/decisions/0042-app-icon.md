# 0042 应用图标由 scripts/icons.cjs 一处生成

> 日期：2026-12-15 ｜ 状态：生效（图标设计已被 [0194](0194-icon-split-screen.md) 取代，生成方式不变） ｜ 级别：一般（自定）｜ 来源：负责人选定图标设计（黑曜石裂开、锯齿闪电、青到紫的极光色）

## 背景

手机端一直用 Expo 模板自带的图标（iOS 还是 Icon Composer 格式的 `expo.icon`），桌面端打包没有配置图标。负责人选定了 Rift 自己的图标：一块有切面的黑曜石被一道锯齿闪电劈开，裂口里是由青（`#19d2c1`）渐变到紫（`#8b5cf6`）的晶体。各平台要的尺寸和形状不同，需要一处源头生成全部文件。

## 决定

- 图标设计只写在 `scripts/icons.cjs`（SVG 字符串），改图标就改这里，然后跑 `make icons`；不要直接改生成出来的 PNG / ICNS / ICO。
- `make icons` 用桌面端已有的 Electron 把 SVG 画到 canvas 上导出 PNG，再用 macOS 自带的 `iconutil` 生成 `.icns`，不引入新依赖；因此只能在 macOS 上运行，不进 `make check` 和 CI。生成结果提交进仓库。
- 生成的文件：
  - `assets/icon/*.svg`：各版本的 SVG 源稿，供查看和其他用途。
  - 手机端 `mobile/assets/images/`：`icon.png`（1024，全出血方形，iOS 和安卓旧版图标由系统切圆角）、安卓自适应图标的前景（闪电缩到 0.6 落在安全区内）/ 背景（石面）/ 单色（白色闪电），`splash-icon.png`（带圆角的整块图标），`favicon.png`。
  - 桌面端 `desktop/assets/`：`icon.icns`（macOS，按 Apple 824/1024 网格留边并带阴影）、`icon.ico`（Windows，PNG 条目）、`icon.png`（Linux 安装包）。
  - 网页版 `desktop/assets/web/`（2026-12-29 补充）：正式版 `icon-*.png`、测试版 `icon-test-*.png`，各有标签页用的 16 和 32、安卓主屏幕用的 192、苹果主屏幕用的 180（全出血，系统切圆角）。标签页那两张的图形放大到 1.2 倍，16 像素下缝隙才看得清。`desktop/web.html` 引用正式版，`RIFT_APP_VARIANT=test` 构建时换成测试版；文件名带内容哈希，换图标后浏览器会取新的。图标嵌在 rift-server 里，升级服务端才生效。
  - 安卓通知的小图标 `mobile/modules/rift-node/android/src/main/res/drawable/rift_notify.xml`（2026-12-29 补充）：单色矢量图。以前是手写的，0194 换图标时漏了，所以也改由脚本生成。
- iOS 不再用 `expo.icon`，改用 `icon.png`；安卓自适应图标底色改为石面的 `#07080B`；启动图宽度 100。
- 桌面端 `forge.config.mts` 的 `packagerConfig.icon` 指向 `desktop/assets/icon`（打包器按平台补扩展名），Squirrel 安装器用 `.ico`，deb / rpm 用 `.png`（测试版用 `icon-test.png`）。

## 原因与取舍

- 用 Electron 渲染而不是 ImageMagick：本机 ImageMagick 没有 librsvg，内置渲染器画不出高斯模糊（光晕），效果差太多；Electron 已经是桌面端的开发依赖。
- 不用 Electron 的离屏窗口截图：`capturePage` 在离屏模式下等不到画面，在隐藏窗口下报 `UnknownVizError`；canvas 导出能保留透明背景，还能按每个尺寸直接绘制，比先截大图再缩小清楚。
- 放弃 iOS 的 `expo.icon`（Icon Composer 分层格式）：它需要按图层拆分设计，现在的拟物图标是整张画，用普通 PNG 更简单；以后要做 iOS 液态玻璃分层效果再改。

## 影响

- `AGENTS.md` 的目录表加了 `assets/icon/`，命令表加了 `make icons`。
- `mobile/app.json`、`desktop/forge.config.mts` 已按上面修改；删除了 `mobile/assets/expo.icon/`。
