# 0196 Mac 正式包必须在 Mac 机器上打

> 日期：2026-12-25 ｜ 状态：生效 ｜ 级别：重要（负责人要求）｜ 来源：负责人问安装包为什么不是 dmg；限定 0075 的适用范围

## 背景

GitHub 的 Mac 机器常排不上队，负责人 2026-12-15 同意把 Mac **测试包**改到 Linux 上打，用 rcodesign 补临时签名（决策 0075）。2026-12-24 给 `release.yml` 加正式版 Mac 包时照搬了这个做法，没有单独确认。负责人指出正式包必须用 Mac 机器打。

## 决定

- `release.yml` 的 `desktop-mac` 在 `macos-latest` 上跑，用系统的 `codesign` 签名。
- 分不到 Mac 机器就一直等，不退回 Linux。包没打好，Release 就不公开（决策 0171）。
- 测试包（`dev-build.yml`）不变，仍在 Linux 上打。

## 原因与取舍

正式包给所有人用，用苹果自己的工具打最稳妥。代价是发版可能要等 Mac 机器。

## 影响

`.github/workflows/release.yml`、`AGENTS.md`。0.1.3 和 0.1.4 的 Mac 包是在 Linux 上打的。
