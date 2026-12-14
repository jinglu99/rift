# Rift

在任何地方使用你所有的设备和 Agent：手机、电脑和服务器经 tailnet 连成一片，任务可以跑在任意一台设备上，也可以借用别人分享给你的设备和 Agent 额度。

需求见 [docs/product/requirements.md](docs/product/requirements.md)，全部文档见 [docs/README.md](docs/README.md)。

## 目录

| 目录 | 内容 |
|---|---|
| `cmd/riftd` | 每台设备上的后台服务 |
| `cmd/rift-server` | 服务端：用户、邀请、tailnet 加入密钥、分享规则、身份令牌 |
| `internal/` | Go 代码，按职责分包（见 AGENTS.md） |
| `desktop/` | 桌面端（Electron Forge + Vite + React + Tailwind） |
| `mobile/` | 手机端（Expo + expo-router） |
| `test/` | 集成测试和假 Agent 脚本 |
| `docs/` | 需求（product）、设计（design）、调研（research） |

## 开发

```sh
make setup        # 安装桌面端和手机端依赖
make check        # 格式、静态检查、单测和集成测试、类型检查
make e2e          # 打包桌面端并跑 e2e（发版前、改了桌面端与 riftd 链路时）
make dev-riftd    # 本机启动 riftd（本地 socket + 127.0.0.1:17443 调试端口）
make dev-desktop  # 启动桌面端（需要先启动 riftd）
make dev-mobile   # 启动 Expo 开发服务器
```

## 把设备加入 Rift

```sh
riftd up --join <服务端地址>#<加入码>   # 第一次加入；第一条命令由 rift-server init 打印，之后在已加入的设备上“添加设备”获取
riftd service install                  # 加入后按 Ctrl-C 停掉前台的 riftd，再注册为登录后自动启动的后台服务
riftd service install --dry-run        # 只看会写哪些文件、运行哪些命令
riftd service uninstall                # 移除后台服务
```

macOS 用 launchd（`~/Library/LaunchAgents/dev.rift.riftd.plist`，日志在 `~/.rift/riftd.log`），Linux 用 systemd 用户服务（`~/.config/systemd/user/riftd.service`，日志用 `journalctl --user -u riftd` 看；服务器上没有登录时也要运行，再执行 `loginctl enable-linger $USER`）。后台服务只沿用安装时的 `PATH`（为了找到 `claude` 等 Agent 命令），不带其他环境变量；Agent 的登录状态用的是这台设备上该用户自己的配置。
