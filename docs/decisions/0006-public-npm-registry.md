# 0006 依赖一律从公网 npm 安装

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：仓库公开前检查

## 背景

开发机默认的 npm 源是公司内部镜像，桌面端的 `package-lock.json` 因此记录了 343 个内部镜像地址：仓库公开会泄露内部域名，外部 CI 也无法安装。

## 决定

- 桌面端和手机端的 `npm install` / `npm ci` / `npx expo install` 都加 `--registry https://registry.npmjs.org`；`make setup` 已固定使用公网源。
- 锁文件里不能出现公司内部地址，提交前检查。

## 原因与取舍

两个源的包内容一致（锁文件的完整性校验值不变），公网源对 CI 和其他开发者都可用。

## 影响

`Makefile`、`desktop/package-lock.json`、`AGENTS.md` 手机端一节。
