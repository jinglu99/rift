# 0026 Android 签名密钥只放在负责人电脑上，本地打包

> 日期：2026-12-15 ｜ 状态：部分被 0075、0117 取代（CI 改用两套独立 GitHub Secrets 自动签名打包测试版和正式版；本地打包方式与不进仓库/不进日志原则不变） ｜ 级别：重要（凭证），负责人确认 ｜ 来源：M4 方案风险 #3

## 背景

Android 正式安装包要用固定的签名密钥签名，以后的版本必须用同一把密钥才能覆盖升级；密钥丢了，用户只能卸载重装。

## 决定

- 签名密钥（keystore 和密码）只放在负责人自己的电脑上，不进仓库、不进 CI、不交给 EAS 等云端服务。
- 正式 APK 由负责人在这台电脑上用 `make mobile-apk` 本地打包和签名；CI 不打包手机端。
- `make mobile-apk` 从仓库外的路径或环境变量读取密钥位置和密码，不在命令行参数、日志里出现密码。
- 负责人自行备份密钥（例如加密后存一份离线副本）；Agent 不读取、不打印、不复制密钥。

## 原因与取舍

密钥只有一份、只在一台电脑上，泄露面最小，也不依赖外部服务。代价是只有这台电脑能发版，以及备份要靠负责人自己做。

## 影响

APK 怎么分发给用户（例如作为 GitHub Release 附件）到发版时再定；M4 验收用本地打出的 APK 装到测试手机。

## 用法

负责人在自己电脑上生成一次密钥（`keytool` 随 JDK 提供；密码由 keytool 交互输入，不写在命令行里），放在仓库外，例如 `~/.rift-release/`：

```sh
mkdir -p ~/.rift-release && chmod 700 ~/.rift-release
keytool -genkeypair -keystore ~/.rift-release/rift-android.jks -alias rift -keyalg RSA -keysize 4096 -validity 10000 -dname "CN=Rift"
```

再写一个只有自己可读（`chmod 600`）的配置文件 `~/.rift-release/android-signing.properties`：

```properties
storeFile=/Users/<你>/.rift-release/rift-android.jks
storePassword=<密钥库密码>
keyAlias=rift
keyPassword=<密钥密码>
```

打包：`RIFT_ANDROID_SIGNING=~/.rift-release/android-signing.properties make mobile-apk`，产物是 `bin/rift-<版本>-android-arm64.apk`，同时打印证书的 SHA-256 指纹（公开信息，可用来核对每次发版是不是同一把密钥）。

- `RIFT_ANDROID_SIGNING` 只在 Gradle 运行时读取（`mobile/plugins/with-release-signing.js`），生成的 `android/` 工程里不出现路径和密码；没设置时 release 构建仍用调试密钥，只供开发和模拟器使用。
- 脚本拒绝相对路径、仓库内路径和缺字段的配置，打完后检查签名，是调试密钥就报错。
