# 0156 电脑端也有独立的测试版，和正式版同时使用

> 日期：2026-12-24 ｜ 状态：生效 ｜ 级别：重要（负责人确认 2026-12-24）｜ 来源：方案 [test-edition.md](../plans/test-edition.md)；扩展 0075

## 背景

负责人要在一台设备上同时使用正式版和测试版，数据互不影响，各连各的服务端。安卓已经可以（0075）。电脑端的两个包应用同名、后台服务同名、数据都在 `~/.rift`：打开其中一个就会接管另一个的后台服务和数据。

## 决定

- 一个环境变量 `RIFT_APP_VARIANT=test` 管所有端：riftd、桌面端、安卓、`install.sh`。不设就是正式版，其他值一律报错。编译时写死，运行时不能切换。
- 两个版本的名称只在 `internal/variant`（Go）和 `shared/variant.ts`（桌面端、手机端）里定义；`install.sh` 里另有一份，由集成测试核对。新增任何写在用户电脑上的固定位置时，都要从这里取，不直接写 `.rift` 或 `Rift`。
- 正式版用的路径、服务名、应用标识一个都不改。
- `dev-build` 页面发布的 riftd、桌面端、安卓包全部是测试版；推 `v<版本>` 标签发布的全部是正式版，其中包含 Mac 桌面端包（以前正式 Release 里没有）。
- rift-server 不分版本：地址和数据目录由启动参数指定。`192.168.0.8:8090` 是测试服务端，正式服务端另行部署。
- 仍然共用的：Agent 自己的登录和会话记录、用户的项目文件夹。

## 原因与取舍

- 只靠 `--data-dir` 之类的启动参数：riftd 能分开，但应用标识、后台服务和安装脚本仍会撞，还要用户自己记参数。
- 在应用里切换“环境”：同一个程序同时只能是一个版本，做不到两个版本并排用。

## 影响

- 从这次起，`dev-build` 的 Mac 包和 `install.sh` 不再能升级已装的正式版，会另装一个测试版，数据从空的开始。
- `internal/variant`、`internal/service`、`cmd/riftd`、`internal/policy`、`desktop/`、`shared/variant.ts`、`deploy/install.sh`、`Makefile`、`scripts/`、`.github/workflows/dev-build.yml`、`AGENTS.md`。
