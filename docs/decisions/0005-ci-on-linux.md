# 0005 CI 跑在 Linux 上

> 日期：2026-12-14 ｜ 状态：部分被 0068 取代（仓库已公开，e2e 在 macOS runner 上跑） ｜ 级别：一般（自定）｜ 来源：首次推送

## 背景

仓库是私有的，GitHub Actions 对私有仓库的 macOS 机器按 10 倍分钟计费；首次推送时 macOS 任务因为 Actions 预算限制没能启动。

## 决定

- CI（`make check`）跑在 `ubuntu-latest` 上。
- `make check` 里的测试不能依赖 macOS 特有的行为；macOS 相关的验证放在 `make e2e` 和发版检查清单里，在本机跑。
- 以后需要 Windows / macOS 的 CI（例如 M6 的 Windows 服务）时，只为那部分单独加任务，并先确认额度。

## 原因与取舍

现有单测、集成测试和类型检查都与平台无关，Linux 足够且计费最低。

## 影响

`.github/workflows/ci.yml`。
