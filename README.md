# Rift

**在任何地方，使用你所有的设备和 Agent。**

Rift 把你的 Mac、Linux 服务器和手机连在一起。Claude Code、Antigravity（agy）装在哪台设备上都可以：在手机上给家里的 Mac 派任务，在公司电脑上接着做服务器上的任务，需要你批准时在手边的设备上点一下就行。

[下载最新版](https://github.com/jinglu99/rift/releases/latest) · [更新说明](https://github.com/jinglu99/rift/releases) · [全部文档](docs/README.md)

![桌面端：左边是各台设备上的任务和等你批准的命令，中间是对话，右边是改动](assets/readme/desktop.webp)

## 能做什么

- **在任意设备上发起和操作任务**：看实时输出、追加消息、批准命令、中断。关掉客户端，任务照常继续。
- **设备和 Agent 分开选**：代码和命令在一台设备上，Agent 可以用另一台设备上已经登录的。
- **接入自己的模型**：给 Claude Code 添加兼容 Anthropic 接口的模型供应商，或本机运行的模型。
- **分享给信任的人**：邀请家人、朋友加入，把设备和 Agent 额度分享给他们，随时可以收回。
- **围绕任务的工具**：终端、文件浏览、代码评审、内置浏览器，还能打开其他设备上正在开发的网页。
- **跨设备的记忆和环境变量**：Agent 记住你的偏好和项目背景；密钥由你批准后才能使用。

新建任务时，先选在哪台设备上执行，再选用哪台设备上登录的 Agent：

<img src="assets/readme/pick-agent.webp" width="720" alt="新建任务：在 mbp 上执行，Agent 可以选 mbp、gpu-box 或 home-nas 上登录的账号">

在手机上看进度、批准命令、接着对话：

<img src="assets/readme/phone.webp" width="720" alt="安卓 App：任务列表、批准命令、任务对话">

## 支持的平台

| 用途 | 平台 |
|---|---|
| 运行任务 | macOS（Apple 芯片）、Linux（x86_64、arm64） |
| 查看和操作 | Mac 桌面端、安卓 App、网页版 |
| 服务端 | Linux（x86_64、arm64）、macOS（Apple 芯片） |

## 开始使用

### 只在一台 Mac 上用

1. 从[最新版](https://github.com/jinglu99/rift/releases/latest)下载 `rift-<版本>-macos-arm64.dmg`，打开后把 Rift 拖进“应用程序”。
2. 从“应用程序”里打开 Rift。它没有苹果开发者签名，第一次会被系统拦下：到“系统设置 → 隐私与安全性”里点“仍要打开”。
3. 在登录页选“先在这台电脑上使用”。后台服务由应用自动安装和启动。
4. 还没有 Claude Code 或 agy 的话，在“设置 → 模型供应商”里就能给这台 Mac 安装并登录。

### 连接多台设备

多台设备要经过你自己部署的服务端互相发现和通信。

**1. 部署服务端**

从最新版下载对应平台的 `rift-server`，以 Linux x86_64 为例：

```sh
curl -fLO https://github.com/jinglu99/rift/releases/latest/download/rift-server-linux-amd64
chmod +x rift-server-linux-amd64

# 创建管理员，按提示设置密码
./rift-server-linux-amd64 init --admin <登录名> --data-dir ./rift-data --public-url https://rift.example.com

# 启动
./rift-server-linux-amd64 serve --addr 127.0.0.1:8080 --data-dir ./rift-data --public-url https://rift.example.com
```

`--public-url` 是设备访问服务端用的地址。`rift-server` 自己不处理 HTTPS，对外提供服务时，请在前面放一个支持 WebSocket 的反向代理（如 Caddy）。`--data-dir` 里有账号数据库和签名密钥，请做好备份。

**2. 登录 Mac 和手机**

- Mac：打开桌面端，输入服务端地址、登录名和密码。
- 安卓：下载并安装 `rift-<版本>-android-arm64.apk`，用同样的方式登录。
- 浏览器：直接打开服务端地址，登录后使用网页版。

**3. 添加 Linux 服务器**

在桌面端“设置 → 设备”里点“添加服务器”，把生成的命令粘贴到服务器上运行。它会下载 `riftd`、登录并注册为后台服务。

建议用普通用户安装，Agent 会以这个用户的权限运行。如果退出 SSH 后还要继续运行，再执行一次 `loginctl enable-linger $USER`。

## 更新

- **电脑和服务器上的 riftd**：用安装脚本装的会在空闲时自动更新，可以在设备设置里改成手动。
- **Mac 桌面端、安卓**：自动下载，准备好后点一下更新。
- **服务端**：需要手动替换 `rift-server` 并重启。升级前先看更新说明里的“升级前必读”。

从 0.1.4 或更早的版本升级时，要先手动安装一次新版，之后才会自动更新。

## 工作方式

```mermaid
flowchart LR
  phone[安卓 App] <--> server[rift-server<br/>发现设备、中转]
  web[网页版] <--> server
  server <--> mac[riftd · Mac<br/>Claude Code / agy]
  server <--> linux[riftd · Linux 服务器<br/>Claude Code / agy]
  desktop[桌面端] <--> mac
```

每台设备上的 `riftd` 负责运行 Agent、保存任务记录；桌面端和手机只是客户端。`rift-server` 管理账号、设备和分享规则，并在设备之间转发流量。

### 安全

- 设备之间、手机和设备之间的流量端到端加密（双向 TLS 1.3），服务端只转发，看不到内容。
- **网页版例外**：浏览器由服务端代为连接设备，内容会以明文经过服务端。经服务端打开其他设备上的网页时也一样。
- 账号里有哪些设备由服务端告诉各台设备，所以请只使用你信任的服务端。
- Claude Code、agy 的订阅登录信息和模型请求不离开所在的设备。
- 模型供应商的密钥和环境变量的值存在你的设备上，服务端不保存。
- 分享给别人的设备，对方只能访问你允许的目录和 Agent。

## 开发

需要 Go（版本见 `go.mod`）和 Node.js（版本见 `.nvmrc`）。

```sh
make setup        # 安装桌面端和手机端依赖
make dev-riftd    # 启动本机 riftd
make dev-desktop  # 启动桌面端（先启动 riftd）
make dev-mobile   # 启动 Expo 开发服务器
make fmt          # 格式化
make e2e-ci       # 把当前改动推到临时分支，在 GitHub Actions 上跑完整检查和 e2e
```

| 目录 | 内容 |
|---|---|
| `cmd/` | `riftd`、`rift-server` 和发布工具的入口 |
| `internal/` | Go 代码，按职责分包 |
| `desktop/` | 桌面端和网页版（Electron、React） |
| `mobile/` | 手机端（Expo、React Native） |
| `shared/` | 桌面端和手机端共用的 TypeScript |
| `test/` | 集成测试和假 Agent |
| `docs/` | 需求、设计、方案和决策记录 |

提交代码前先读 [AGENTS.md](AGENTS.md)，里面有完整的命令、开发规范、分支流程和发版步骤。

## 许可证

[Apache-2.0](LICENSE)。第三方声明见 [NOTICE](NOTICE)。
