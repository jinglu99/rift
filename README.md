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
make setup        # 安装桌面端和手机端依赖（setup-desktop / setup-mobile 只装一端）
make check        # 格式、静态检查、单测和集成测试、类型检查（平时由 make e2e-ci 在 GitHub 上跑）
make e2e-ci       # 把当前工作区推到临时分支，在 GitHub Actions 上跑 check 和 e2e（e2e 不在本机跑）
make land         # CI 通过后变基到最新的 dev 并推上去
make dev-riftd    # 本机启动 riftd（本地 socket + 127.0.0.1:17443 调试端口）
make dev-desktop  # 启动桌面端（需要先启动 riftd）
make dev-mobile   # 启动 Expo 开发服务器
```

## 把设备加入 Rift

先在服务器上运行 `rift-server init --admin <登录名>` 设好管理员密码。桌面端和手机打开后在登录页输入服务端地址、登录名和密码；新用户用管理员在“用户”页生成的邀请链接注册。没有屏幕的服务器：

```sh
riftd login <服务端地址>               # 终端里输入登录名和密码
riftd login '<服务端地址>#<登录码>'      # 或用已登录设备“我的设备 → 添加服务器”给的一次性登录码（10 分钟有效）
riftd service install                  # 注册为登录后自动启动的后台服务
riftd service install --dry-run        # 只看会写哪些文件、运行哪些命令
riftd service uninstall                # 移除后台服务
```

macOS 用 launchd（`~/Library/LaunchAgents/dev.rift.riftd.plist`，日志在 `~/.rift/riftd.log`），Linux 用 systemd 用户服务（`~/.config/systemd/user/riftd.service`，日志用 `journalctl --user -u riftd` 看；服务器上没有登录时也要运行，再执行 `loginctl enable-linger $USER`）。后台服务只沿用安装时的 `PATH`（为了找到 `claude` 等 Agent 命令），不带其他环境变量；Agent 的登录状态用的是这台设备上该用户自己的配置。
