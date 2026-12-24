# 0075 推送到 dev 后自动打测试包，发布到固定的 dev-build 预发布页

> 日期：2026-12-15 ｜ 状态：部分被 0117 取代（安卓测试版改用独立测试密钥签名，不再用调试密钥）；0156 扩展（riftd 和桌面端的测试包也是独立的测试版） ｜ 级别：重要（负责人 2026-12-15 规定；部分取代 0026）

## 背景

开发分支进 `dev` 之后（决策 0069），需要能直接装到电脑和手机上试用的包。以前只有推 `v<版本>` 标签才发 Release，安卓包只能在负责人电脑上用正式密钥打（决策 0026）。

## 决定

- `.github/workflows/dev-build.yml`：每次推送到 `dev`（只改文档时跳过）就打测试包，和 CI 同时进行，不等 CI 结果；更新的推送会取消还没打完的旧一轮。
- 测试包发布在 GitHub Releases 里固定的预发布页 `dev-build`：每轮先删掉旧页面和标签，在这次提交上重建，下载地址不变。预发布不算“最新版本”，不影响 `install.sh` 默认装的正式版。
- 包含三类，各自打好就传：
  - riftd 和 rift-server（Linux amd64/arm64、macOS arm64）、`SHA256SUMS`，以及固定到 `dev-build` 的 `install.sh`（`make release RELEASE_TAG=dev-build`）；
  - Mac 桌面端 zip（`make desktop-mac-zip`，Apple 芯片）：在 Linux 机器上打，不用排 macOS 机器。Apple 芯片要求所有可执行文件都有签名，Mac 上打包时 Electron 会自动补临时签名（ad-hoc），Linux 上没有 `codesign`，所以打包时跳过这一步，打完用 [rcodesign](https://github.com/indygreg/apple-platform-rs)（固定 0.29.0，校验 SHA-256）补上。没有开发者证书，Gatekeeper 不放行，第一次打开要右键选“打开”；这一点和 Mac 上打的无证书包一样。2026-12-15 验证过：签名经 `codesign --verify --deep --strict` 检查有效，测试 Mac 上用这个包跑完整 e2e 通过；
  - 安卓测试版 APK（`RIFT_APP_VARIANT=test make mobile-apk`）。
- 安卓测试版：包名 `wang.jinglu.rift.test`、名称“Rift 测试版”、链接前缀 `rift-test`（`mobile/plugins/variant.js`），可以和正式版同时安装；用 Android 工程自带的调试密钥签名，不在 GitHub 上存任何签名密钥。正式密钥仍按决策 0026 只放在负责人电脑上，正式 APK 仍在那里打。

## 原因与取舍

和 CI 同时打，`dev` 一推就能拿到包；代价是包可能来自没通过测试的提交，页面说明里写明了。调试密钥人人都有，测试版谁都能仿签，所以测试版只给自己试用，不对外分发；换包名是为了不和正式版的签名冲突、不覆盖正式版的数据。负责人以后要给测试包配专用密钥时再改。

## 影响

`.github/workflows/dev-build.yml`、`scripts/desktop-mac-zip.sh`、`desktop/forge.config.mts`、`scripts/mobile-apk.sh`、`scripts/release-assets.sh`、`Makefile`（`release` 的 `RELEASE_TAG`、`desktop-mac-zip`）、`mobile/app.config.js`、`mobile/plugins/variant.js`、`AGENTS.md`、决策 0026。
