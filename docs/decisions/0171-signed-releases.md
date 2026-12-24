# 0171 正式 Release 传齐并签名后才公开，客户端只认签名清单

> 日期：2026-12-24 ｜ 状态：生效 ｜ 级别：重要（签名密钥由负责人 2026-12-24 确认）｜ 来源：方案 [auto-update.md](../plans/auto-update.md)；补充 0020、0094

## 背景

自动更新会不经人看就换掉设备上的程序。`SHA256SUMS` 和安装包放在同一个 Release 里，只能防下载损坏，防不了附件被替换，也不含 Mac 包和 APK。`release.yml` 还是先公开 Release 再补传 Mac 包和 APK，这段时间客户端会看到新版却下载不到。

## 决定

- `release.yml` 先建草稿，安装包全部传齐后由 `publish` 任务签名并公开。任何一个包打包失败，或缺了 `install.sh`、`SHA256SUMS`、rift-server，都不公开。
- 附件一律经 `scripts/release-draft.sh` 上传：重跑时从新草稿开始，已经公开的 Release 不再改动，要发新内容就升版本号。
- `update.json` 列出版本，以及 riftd（三个平台）、Mac 桌面端、安卓 APK 的大小和 SHA-256；`update.json.sig` 是对它原始字节的 Ed25519 签名。两个文件由 `cmd/rift-release manifest` 生成，写之前用客户端内置的公钥验一遍。
- 客户端（`internal/update`）先验签再解析，只接受版本号比自己新的，下载后核对大小和 SHA-256。安装包从 `releases/download/v<版本>/` 下载，不用 `latest`，避免中途发新版拿到两个版本的文件。
- 更新地址（`UPDATE_URL`）和公钥在编译时写入，运行时不能改。只有 `release.yml` 传入地址，所以测试版和本地编译的程序不检查更新。
- 私钥放 GitHub Secret `UPDATE_SIGNING_KEY`，负责人离线另存一份；公钥在 `internal/update/release.pub`。密钥用 `go run ./cmd/rift-release keygen <文件>` 生成。
- 发布工具不随 Release 发布。`SHA256SUMS` 保留，给 `install.sh` 用。

## 原因与取舍

- 签名防的是 Release 附件被替换。能改仓库工作流的人仍可以用 Secret 签名，防不了 GitHub 账号被盗。
- 私钥丢失或更换后，已安装的版本不再接受更新，所有设备要手动装一次。
- 签名和验签用同一份 Go 代码；用 shell 加 openssl 会各有一份实现。

## 影响

`internal/update`、`cmd/rift-release`、`cmd/riftd`、`Makefile`、`.github/workflows/release.yml`。草稿上传、下载和公开的过程只能在第一次正式发版时验证。
