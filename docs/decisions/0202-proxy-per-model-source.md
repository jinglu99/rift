# 0202 每个模型供应商和登录的 Agent 账号按设备单独设代理

> 日期：2026-12-25 ｜ 状态：生效 ｜ 级别：重要（负责人 2026-12-25 要求，并确认第 2、3 条；其余自定） ｜ 方案：[plans/provider-network-proxy.md](../plans/provider-network-proxy.md)；补充 [0118](0118-agent-startup-env.md)、[0137](0137-unified-model-entry.md) 第 7 条

## 背景

代理只能写在启动环境里，同一台设备上的所有供应商和登录的账号共用一个。获取模型、测试和替其他设备转发还不用它，任务能跑、测试却失败。

## 决定

1. 每个供应商、每个 Agent 的登录账号，在每台设备上选一种：跟随启动环境（默认）、不用代理、用填的代理（`http`、`https`、`socks5`，可带用户名和密码）。
2. **存在各台设备的 `device-settings.json`，不上传服务端**。保存时可以勾选其他在线设备一起设。
3. **登录的账号只有连接模型和登录的域名走设的代理**，Agent 运行的命令照启动环境联网。做法是在本机开一个只认 `CONNECT` 的代理入口（`internal/netproxy`），把 `HTTPS_PROXY` 指向它，由它按域名决定去向。TLS 仍在 Agent 和它的服务之间，riftd 只搬运密文；不设 `ANTHROPIC_BASE_URL`，0071 的红线不变。
4. 入口只绑回环地址，每个 Agent 进程一个口令，进程结束就失效。用户代理的地址和密码不交给 Agent。
5. Claude Code 的 `~/.claude/settings.json` 里有代理时会盖过环境变量，所以同时用 `--settings` 传入。口令不能出现在命令行里，因此传的是 0600 的临时文件。登录命令也一样。
6. 供应商的请求、获取模型、测试和转发用同一个设置；经别的设备转发时用转发设备的。没单独设时，测试和转发跟随设备默认的启动环境。
7. **代理失败就报错，不改成直接连接**。发往本机回环地址的请求不经过代理。
8. 密码只写不读：接口返回 `has_password`。地址不变又没写密码时保留原来的，地址变了就不保留。网页版不能填密码（0110）。

## 原因与取舍

- 域名表是写死的（2026-12-25 用 Claude Code 2.1.327、agy 1.6.4 实测登录，再加上程序里的地址）。`googleapis.com` 下只列 agy 用的几个，其余是 `gcloud` 之类在用。Agent 换了域名，新域名会照启动环境走，要更新 `internal/netproxy/entry.go`。
- 没有让 Agent 整个走用户的代理：它运行的 `git`、`npm` 会一起过去，公司内网就访问不了。
- 没有全账号共用一份：`127.0.0.1` 在别的设备上指的是别的机器，带密码的地址也不能存服务端。

## 影响

- 新增 `DeviceSettings.proxies`、`ProbeProviderRequest.proxy`、`POST /v1/proxy-test`；`protocol.Version` 不变。旧版 riftd 读不到 `proxies`，界面提示更新。
- 登录账号的代理连不上时，原因由 Agent 自己报（Claude Code 是一句英文的 “Couldn't connect through your proxy”），riftd 的日志里有中文原因。
- 从「跟随启动环境」改成别的，对已经在运行的 Agent 要到它下次启动才生效；之后再改，新的连接马上生效。
- Agent 进程结束后仍在运行的后台程序，手里的代理口令已经失效，走 `HTTPS_PROXY` 的请求会失败。
