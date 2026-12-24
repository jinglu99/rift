# 0157 先停用 Tailscale 直连，代码保留

> 日期：2026-12-24 ｜ 状态：生效 ｜ 级别：重要（负责人要求 2026-12-24）｜ 来源：方案 [test-edition.md](../plans/test-edition.md)；暂停 0047、0051 里和 tailnet 有关的部分

## 背景

负责人要求先去掉 Tailscale 能力，代码不删，以后单独重新设计。

## 决定

- 正式编译的 riftd、rift-server 和手机节点都不接入 Tailscale，设备之间只经服务端中转。
- 停用只发生在三个入口，其他代码原样保留：
  - `cmd/riftd/network.go`：不提供网络实现；
  - `mobile/native/riftbind/riftbind.go`：同上；
  - `cmd/rift-server/tailscale.go`：不读 `TS_OAUTH_CLIENT_ID` 等环境变量，配着也只打一行日志。
- `account.Options.NewNetwork` 为空就表示没有直连能力：不申请加入密钥，状态里 `server_tailnet` 和 `try_direct` 都为假，界面因此不显示“尝试直连”。
- `rifttest` 编译仍然支持假 tailnet 和假 Tailscale API，原有的单测、集成测试和 e2e 继续覆盖这些代码。
- 设备上已有的 `tailnet` 目录和 `direct.json`、服务端数据库里的节点编号都不清理。

## 原因与取舍

- 用设置项或启动参数关：负责人要的是去掉这个能力，留着开关还要维护两种状态。
- 改成 `rifttest` 之外的新编译标签：要多维护一种没人用的组合；恢复时改回这三个入口即可。
- 手机节点保留 `tailscale.com/feature/androidbin`：它给安卓应用补上网络接口、DNS 和根证书，和是否接入 Tailscale 无关。

## 影响

- 不在同一网络的设备，要两边都能访问服务端才能互通。
- Tailscale 控制台里会留下离线的旧节点，需要时手动删除。
- 恢复或重新设计时新写一条决策取代本条。
