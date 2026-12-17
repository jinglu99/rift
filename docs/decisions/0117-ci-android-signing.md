# 0117 GitHub Actions 自动签名打包安卓测试版和正式版 APK，使用两套独立 Secrets

> 日期：2026-12-17 ｜ 状态：生效 ｜ 级别：重要（凭证，负责人 2026-12-17 确认；部分取代 0026、0075） ｜ 来源：安卓发版与测试包自动签名需求

## 背景

- 决策 0026 原规定正式签名密钥只留在负责人电脑、CI 不打包正式版 APK；但每次发版都需要负责人手工在本地编 AAR 和打正式 APK，流程容易漏且依赖单台机器。
- 决策 0075 原规定 `dev-build.yml` 用 Android 工程自带的调试密钥打测试版 APK，并在当时约定“负责人以后要给测试包配专用密钥时再改”；调试密钥谁都能仿签，且不同环境或重装后无法靠固定专用密钥稳定覆盖升级。

## 决定

1. **两套独立密钥，严格隔离**：测试版与正式版在 GitHub Repository Secrets 中使用各自独立的 4 个 Secret，名称固定为：
   - 测试版（仅 `dev-build.yml` 使用）：
     - `ANDROID_TEST_KEYSTORE_BASE64`
     - `ANDROID_TEST_STORE_PASSWORD`
     - `ANDROID_TEST_KEY_ALIAS`
     - `ANDROID_TEST_KEY_PASSWORD`
   - 正式版（仅 `release.yml` 使用）：
     - `ANDROID_RELEASE_KEYSTORE_BASE64`
     - `ANDROID_RELEASE_STORE_PASSWORD`
     - `ANDROID_RELEASE_KEY_ALIAS`
     - `ANDROID_RELEASE_KEY_PASSWORD`
   - `dev-build.yml` 绝不读取任何 `ANDROID_RELEASE_*` Secret；正式密钥仅在推送 `v*` 标签触发 `release.yml` 时使用。
2. **运行时落盘仓库外临时目录，事后强制清理**：
   - 两个 workflow 统一通过 `scripts/ci-android-signing.sh` 处理密钥：先在构建前以 `--check` 快速校验 4 个 Secret 齐全且 base64 有效，缺失或非法时立即失败，不浪费构建时间、也不静默退回调试密钥。
   - 打包阶段在 `$RUNNER_TEMP/rift-android-signing`（仓库外的绝对路径，目录权限 `0700`）解码生成 `keystore.jks` 和 `android-signing.properties`（权限 `0600`），通过 `RIFT_ANDROID_SIGNING` 传给 `make mobile-apk`；绝不把密码或 base64 内容写入仓库、命令行参数或日志。
   - 打包步骤内通过 `trap EXIT` 立即删除临时目录，并在 job 末尾配 `if: always()` 清理步骤兜底。
3. **`scripts/mobile-apk.sh` 签名规则**：
   - 允许 `RIFT_APP_VARIANT=test` 时传入 `RIFT_ANDROID_SIGNING` 使用专用测试密钥签名；传入 `RIFT_ANDROID_SIGNING` 时（无论正式版还是测试版），校验配置文件与 `storeFile` 均为仓库外绝对路径且包含 `storeFile`、`storePassword`、`keyAlias`、`keyPassword`，构建后校验 `apksigner` 证书不含 `CN=Android Debug`。
   - CI 环境（`CI=true`、`GITHUB_ACTIONS=true` 或 `RIFT_REQUIRE_SIGNING=1`）下，`RIFT_APP_VARIANT=test` 也必须设置 `RIFT_ANDROID_SIGNING`，禁止静默降级为调试密钥；仅本机开发调试不传 `RIFT_ANDROID_SIGNING` 时允许退回调试密钥。
   - 保留本机 `RIFT_ANDROID_SIGNING=<路径> make mobile-apk` 打正式包的能力不变；Agent 绝不替负责人生成、读取或打印正式密钥和密码。
4. **`release.yml` 增加安卓发布任务**：
   - 新增 `android` job，通过 `needs: release` 等 `release` job 完成标签校验并建好 GitHub Release 页面后，再通过 `gh release upload "$GITHUB_REF_NAME" bin/rift-*-android-arm64.apk --clobber` 上传正式 APK，避免并发创建冲突。

## 原因与取舍

把正式和测试签名密钥拆成两套 GitHub Secrets，既让推送 `dev` 和推送 `v*` 标签都能全自动产出固定签名、可稳定覆盖升级的 APK，又防止日常合入 `dev` 的工作流接触到正式密钥。代价是正式密钥增加了一个受 GitHub 仓库权限保护的托管副本，负责人仍应本地加密保留离线备份，并管好仓库写权限与标签保护规则。

## 影响

`.github/workflows/dev-build.yml`、`.github/workflows/release.yml`、`scripts/mobile-apk.sh`、`scripts/ci-android-signing.sh`、`mobile/plugins/with-release-signing.js`、`mobile/plugins/mobile-apk.test.js`、`Makefile`、`AGENTS.md`、决策 0026、决策 0075。
