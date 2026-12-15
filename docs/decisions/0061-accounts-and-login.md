# 0061 账号与登录的实现选择

> 日期：2026-12-15 ｜ 状态：生效（“只接受 https”部分被 [0063](0063-private-network-http.md) 取代；“移除踢出 tailnet”在无 Tailscale 时由 [0047](0047-server-relay-optional-tailnet.md) 关闭中转连接替代） ｜ 级别：重要（负责人确认，设计 `docs/design/accounts-and-devices.md` 2026-12-15 批准）+ 一般（自定，见各条）｜ 取代：0015、0022、0030 中的加入码部分

## 背景

M4.5 把“邀请链接 / 加入码 / 两种加入码 / 带加入码的安装命令”统一成账号登录。设计已定的事项在这里落成实现约定，设计没写细的实现选择也记在这里。

## 决定

负责人已定（随设计批准）：

- 登录名 + 密码，PBKDF2-SHA256、600k 次、16 字节盐，只用标准库；连续 5 次失败锁 15 分钟，登录名存不存在提示一样。
- 第一个管理员由 `rift-server init --admin <登录名>` 创建（终端输两次密码，不回显）；新用户只能经邀请链接注册。
- 令牌 24 小时；移除设备时经 Tailscale API 把它踢出 tailnet。
- 不做数据迁移：`protocol.Version` 升到 2，服务端旧库、riftd 旧 `identity.json`、加入码一律不认（riftd 发现旧 `identity.json` 只打一行提示）。

自定：

- **设备类型由登录入口决定**：桌面端经本地接口登录 = 电脑；`riftd login` 命令行和登录码 = 服务器；手机节点 = 手机。本地接口只接受 `kind` 为空、`computer` 或 `server`，手机节点拒绝登录码。
- **命令行**：`riftd login <服务端地址>` 交互输入登录名和密码；`riftd login '<服务端地址>#<登录码>'` 用一次性登录码。登录码和地址合成一个参数（设计里写的是 `--code <码> <服务端>`），这样安装命令、桌面端复制出来的内容和命令行参数是同一串，不用拆。riftd 在运行时经本地 socket 登录，没运行时（安装脚本）自己登录后退出。换账号要加 `--switch`，不做交互确认。
- **安装命令**：`curl -fsSL <下载>/install.sh | sh -s -- --login '<服务端>#<登录码>'`，登录码 10 分钟、只能用一次。
- **只接受 https**，localhost 和回环 IP 例外（开发和测试用）（这一部分被 [0063](0063-private-network-http.md) 部分取代：字面量内网 IP 也接受 http）；地址里不许带用户名密码、查询串和 `#`。连不上服务端时的错误不带地址原文，免得把邀请码、登录码带进日志。
- **登录失败不留凭证**：拿到凭证后任何一步失败，都作废这份设备凭证、关掉 tailnet、删掉本地文件。
- **换账号**：`last_account.json` 记最近登录过的账号（退出后保留）。另一个账号登录且没确认时，作废刚拿到的凭证并返回 409 和原账号登录名；确认后先清空本机任务记录再继续。
- **邀请网页**：服务端内置一页无脚本的 HTML 表单，桌面端和手机登录页也能直接粘贴邀请链接。
- **在线状态**：服务端 `last_seen_at` 在换令牌和拉快照时更新；本机设备目录仍按 tailnet 握手显示在线。
- **测试**：rift-server 认环境变量 `RIFT_TEST_PASSWORD_ITERATIONS`（只给测试用，降低 PBKDF2 次数，避免集成测试每次登录 0.5 秒）；riftd 的 `--trust-refresh` 只在 `rifttest` 构建里存在。

## 影响

`internal/server`、`internal/serverclient`、`internal/account`、`cmd/riftd`、`cmd/rift-server`、`deploy/install.sh`、桌面端和手机端登录页。决策 0015、0022、0030 标为已被取代。
