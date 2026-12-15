# 0030 riftd 运行中经本地接口加入服务端

> 日期：2026-12-15 ｜ 状态：已被取代（0061） ｜ 级别：一般（自定）｜ 来源：桌面端体验反馈 2（方案 B）

## 背景

riftd 原来只在启动时加入（`riftd up --join`、`riftd join`），没加入时设备目录、转发、加入命令和 tailnet 监听都不存在，要加入只能停掉 riftd 去终端敲命令。桌面端设置页要能粘贴邀请链接直接加入。

## 决定

- 新增 `POST /v1/join {"link":"<服务端地址>#<加入码>"}`，只挂在本地 socket 的 handler 上，tailnet 上没有（远程 404）。状态码和错误信息见 `docs/design/device-discovery.md` 3.7：格式错 400、已加入 409、加入码被拒 422、连不上服务端或服务端拒绝 502。
- 加入只在启动时存在的部分（设备目录、转发、加入命令）改为运行中可替换：`api.Services.Joined` 是每个请求都调用的函数，riftd 用一个原子指针保存加入后的状态，`/v1/info` 的 `device_id`、`server_url`、`owner` 也从它读取。
- 加入流程和 `riftd up --join` 共用 `connect()`；运行中加入用一把锁串行，锁内先看是否已加入，所以并发两次只有一次成功。
- 加入用 riftd 自己的上下文（2 分钟超时），不跟随请求取消：服务端一旦接受加入码就作废了，客户端断开不应让后面的步骤半途停下。
- 失败时关掉 tailnet，不留 `identity.json`；tailnet 监听启动失败时也删掉刚写的 `identity.json`。

## 原因与取舍

- 422 而不是 401/403：请求本身没问题、也不是本机鉴权失败，是服务端不认这个加入码，和格式错（400）分开，桌面端可以只提示重新生成加入码。
- 本地 socket 视为设备主人；放到 tailnet 上会让别人把这台设备拉进他的服务端，所以只在本地提供。
- 这次不做更换服务端、退出服务端；已加入时一律 409。

## 影响

`cmd/riftd`、`internal/api`、`internal/serverclient`（新增 `ErrUnreachable` 区分连不上服务端）、`docs/design/device-discovery.md`。
