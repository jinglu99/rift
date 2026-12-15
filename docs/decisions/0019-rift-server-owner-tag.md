# 0019 OAuth 凭证只挂管理标签 tag:rift-server

> 日期：2026-12-15 ｜ 状态：生效（补充见 [0047](0047-server-relay-optional-tailnet.md)） ｜ 级别：重要（负责人确认）｜ 来源：M3 真实 Tailscale 联调

> 补充（2026-12-15，决策 0047）：tsnet 已变成可选，本条只在服务端配了 Tailscale OAuth 凭证时适用；不配凭证的部署不写访问规则、不签加入密钥，设备之间经服务端中转。

## 背景

真实 Tailscale 上，OAuth 凭证挂着 `tag:rift-device` 和 `tag:rift-client` 时，只请求 `tag:rift-device` 的加入密钥被拒（HTTP 400 “requested tags are invalid or not permitted”），两个标签都带才能签发。凭证签发的密钥必须带上凭证的全部标签，或只带被这些标签管理（tagOwners）的标签。

## 决定

- 新增标签 `tag:rift-server`，只挂在 rift-server 的 OAuth 凭证上，不挂在任何设备上。
- rift-server 写入的 tagOwners：`tag:rift-server` 由 `autogroup:admin` 管理；`tag:rift-device`、`tag:rift-client` 由 `autogroup:admin` 和 `tag:rift-server` 管理。已有条目只补上缺少的管理者，管理员加的保留。
- rift-server serve 启动时先同步写一次访问规则，再开始监听，避免设备在规则写入前来加入而签发失败。
- 假 Tailscale API 按同样规则检查签发请求，测试能发现同类问题。

## 原因与取舍

另一种做法是设备密钥两个标签都带，不用改凭证，但设备和手机就无法区分。负责人选择加管理标签（2026-12-15）。

## 影响

部署说明里，创建 OAuth 凭证时 Auth Keys 的标签只选 `tag:rift-server`；该标签要先由 rift-server 写入访问规则（或管理员手动加上）才能在凭证里选到。
