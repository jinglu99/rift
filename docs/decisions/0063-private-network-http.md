# 0063 局域网地址的服务端可以用 http

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：重要（安全，负责人确认 2026-12-15）｜ 来源：反馈 #29（方案 Z，见 [桌面端体验反馈](../feedback/2026-12-15-desktop-trial.md)）｜ 部分取代 [0061](0061-accounts-and-login.md)“只接受 https”一条

## 背景

0061 规定客户端只接受 `https://` 的服务端地址，只有 localhost 和回环 IP 例外。负责人的测试服务器在局域网 `http://192.168.0.8:8090`，没有证书，登不上。

## 决定

- 服务端地址的主机是**字面量内网 IP** 时也接受 `http://`：IPv4 的 `10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`，IPv6 的 `fc00::/7`，和 localhost、回环 IP 同等对待。
- 公网 IP 和**所有域名**（包括解析到内网的域名、`*.local`）仍只接受 `https://`：按名字判断不了它最终连到哪里。
- 不加配置项或开关。其余规则（不许带用户名密码、查询串和 `#`，错误不带地址原文）不变。
- 判断只写两份：Go 的 `serverclient.CheckServerURL`（riftd 的登录、邀请链接、登录链接、`riftd up` 都经过它），TS 的 `shared/serverurl.ts`（桌面端和手机登录表单共用，只为少一次请求，以 riftd 为准）。
- 提示改为“服务端地址要以 https:// 开头（局域网地址可以用 http://）”。

## 代价

在局域网里用 http 时，登录密码和设备凭证明文经过局域网，同一网络里的人能截获。只建议在自己可控的局域网测试时使用。

## 影响

`internal/serverclient`、`shared/serverurl.ts`、`desktop/src/account.ts`、`mobile/src/rift/account.ts`；设计 `docs/design/accounts-and-devices.md` 5.2 节、方案 `docs/plans/m4.5-accounts.md`。
