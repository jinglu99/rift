# 0028 Android versionCode 由 VERSION 推出

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般 ｜ 来源：M4-13

## 背景

Android 只有在新安装包的 `versionCode` 不小于已安装的才允许覆盖安装。Expo 默认一直是 1，版本号只靠 `versionName`，以后发版容易忘记递增。

## 决定

`mobile/app.config.js` 从 `VERSION`（经 `app.json` 的 `version`，决策 0012 保证一致）算出 `versionCode = 主版本 × 10000 + 次版本 × 100 + 修订号`，例如 0.1.1 → 101。次版本或修订号超过 99 时打包直接报错。

## 原因与取舍

版本号仍然只有一个来源，不需要另外维护一个整数；代价是次版本和修订号各限 99 以内，够用，到时再改规则。
