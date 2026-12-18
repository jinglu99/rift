# 0119 riftd 里的 tsnet 不再把套接字绑定到物理网卡

> 日期：2026-12-18 ｜ 状态：生效 ｜ 级别：重要（改动所有设备上 tsnet 出站连接的方式，负责人 2026-12-18 决定）｜ 来源：Astra 一直加不进 tailnet 的排查

## 背景

- Tailscale 的 `netns` 默认启用：Linux 上把“走主机网络”的连接（控制服务器、DERP 中继）和 WireGuard 的 UDP 套接字绑定到默认路由的网卡，为的是防止 Tailscale 自己的流量绕回自己的虚拟网卡。
- 主机上开着 Clash 类透明代理（mihomo 的 TUN 加虚构地址 DNS）时，`controlplane.tailscale.com` 被解析成只在这个代理里有意义的地址。绑定在物理网卡上的连接发到局域网后没人认识这个地址，Astra 上 riftd 的连接因此一直停在 SYN-SENT，tsnet 永远是“需要登录”，设备没有任何提示地退回服务端中转。实测：同一个地址按系统路由连 2.6 秒可用，绑定物理网卡 8 秒超时。
- Rift 里的 tsnet 是纯用户态的成员：设备之间的连接走它的用户态网络栈，`Listen` 和 `Dial` 都只在 tailnet 地址上，它不往系统路由表写任何东西，不存在 `netns` 要防的那种回环。Tailscale 的注释写明这类客户端可以关掉它；`internal/tailnet/ts` 的测试也早就在连本地的测试控制服务器之前把它关掉。

## 决定

1. `internal/tailnet/ts` 创建节点时调用 `netns.SetEnabled(false)`：riftd 进程里 tsnet 的控制连接、DERP 连接和 UDP 套接字都按系统路由表走，和主机上的其他程序一样。
2. 其余不变：tailnet 内部的流量仍只经 tsnet 的用户态网络栈；`ALL_PROXY` 仍由 Tailscale 原样处理。
3. 用测试守住：拿 Tailscale 交给控制连接和 DERP 连接用的同一个拨号器工厂检查，创建节点之后它不再给套接字装“绑定网卡”的钩子。

## 原因与取舍

- 开着这类代理的主机很多，它们此前加不进 tailnet，界面上只看得到“经服务端中转”。按系统路由走之后，代理替它解析域名、转发流量。
- 代价：
  - 有多条默认路由的主机上，tsnet 的出站连接由系统选路，不再固定走 Tailscale 自己判定的那张默认网卡。
  - Rift 的 tsnet 成员不通告出口节点和子网路由，所以不会绕回自己；主机上另外跑着官方 Tailscale 客户端并用它的出口节点时，控制连接可能绕经出口节点，能通，只是多一跳。
- 考虑过但不采用：
  - 让用户在代理配置里把 `*.tailscale.com` 排除出虚构地址：每台设备都要配，而且这样 Tailscale 的流量会绕过代理直连，不一定通。
  - 只给控制连接换拨号器（`tsnet.Server.SystemDial`）：DERP 连接仍然绑着网卡，同样连不上。
  - 给设备服务设 `ALL_PROXY` 指向代理的 SOCKS 端口：Tailscale 的 SOCKS 只承载 TCP，点对点打洞用不了，Astra 上实测比经服务端中转还慢。

## 实测（2026-12-18）

- Astra（平时开着 mihomo 的 TUN 和虚构地址）：没有代理时 15 秒左右加入 tailnet，出站套接字不再带绑定网卡的标记。代理开着时的验证还没做成，当时 mihomo 被停掉了。
- 开发机（多条默认路由，开着 VPN）：旧版本把 Tailscale 的套接字绑在 `en0` 上，到不了 VPN 对端局域网里的地址（绑定 `en0` 时 ping 和 UDP 全部不通），和 Astra 只能走 Tailscale 的中继；换成新版本后按系统路由走 VPN，两边直连，轻量请求往返 13～40 毫秒。

## 影响

- `internal/tailnet/ts/ts.go`、`internal/tailnet/ts/ts_test.go`。
- `docs/design/accounts-and-devices.md` 第 6 节。
- 决策 0047（tsnet 可选、先试 tsnet 再退回中转）不变。
