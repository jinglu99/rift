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
