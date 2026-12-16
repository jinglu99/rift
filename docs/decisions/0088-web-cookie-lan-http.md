# 0088 网页版会话 Cookie 在局域网和 tailnet 的明文 HTTP 下不设 Secure

> 日期：2026-12-16 ｜ 状态：生效 ｜ 级别：重要（放宽安全边界，负责人 2026-12-16 确认） ｜ 来源：真机试用网页版

## 背景

决策 0077 规定网页版会话 Cookie `rift_web` 只在“明文 HTTP 访问回环地址”时不设 `Secure`。负责人用 `http://192.168.0.8:8090/` 登录网页版：服务端校验密码成功、建了会话（测试服务器 `web_sessions` 表里有记录），但 Cookie 带 `Secure`，浏览器在非安全来源（局域网 IP 的明文 http）上直接丢弃，于是登录后仍是未登录，`/web/api/v1/devices` 返回 401。

可选做法有三种：SSH 端口转发到 localhost、给服务端配 HTTPS、改代码放宽。负责人在知道代价（会话 Cookie 会在局域网里明文传输，同一网络里能抓包的人可以冒用这个会话）的情况下选了改代码。

## 决定

- 明文 HTTP（没有 TLS、也没有 `X-Forwarded-Proto` 头）且请求的 `Host` 是下面这些地址时，`rift_web` 不设 `Secure`：
  - 回环：`127.0.0.0/8`、`::1`、`localhost`（原有）；
  - 私有网段：`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`、IPv6 `fc00::/7`；
  - tailnet：`100.64.0.0/10`（Tailscale 地址，流量本身经 WireGuard 加密）。
- 其余情况一律 `Secure`：公网 IP、任何域名（包括 `.lan`、`.local` 这类内网名字，不做解析）、HTTPS、经反向代理（带 `X-Forwarded-Proto`）。
- 不加配置开关：判断只看访问地址，公网明文访问仍然存不下会话，不会因为配置错误把会话暴露到公网。
- `HttpOnly`、`SameSite=Strict`、非 GET 的 `X-Rift-Web` 头和同源 `Origin` 检查不变。

## 明文 HTTP 下网页不是安全上下文

浏览器只在 HTTPS 和回环地址上把页面当作安全上下文。局域网明文访问时，`crypto.randomUUID`、`navigator.clipboard` 这类只给安全上下文的接口不存在。网页版因为直接调 `crypto.randomUUID()` 生成消息编号，点“开始”后抛错，没发出请求，按钮一直灰着。e2e 走 `localhost` 测不到这一点。因此：

- 桌面端渲染进程（网页版共用）生成随机编号一律用 `desktop/src/uuid.ts` 的 `newId()`：没有 `randomUUID` 时改用 `crypto.getRandomValues`（明文 HTTP 下也有）。`uuid.test.ts` 会检查源码里没有直接调用 `crypto.randomUUID`。
- 以后用新的浏览器接口前，先确认它在非安全上下文里也有；没有时要有退路，不能让按钮静默失效。

## 代价

- 局域网里明文访问时，会话 Cookie 和登录密码都以明文经过局域网（密码本来在明文 http 下就是明文，这次只是让会话也能存下来）。需要防局域网抓包时，应给服务端配 HTTPS 或经 SSH 转发访问。
- `Host` 头由客户端决定：如果有人把服务端放到公网、又在前面放了不加 `X-Forwarded-Proto` 的明文反向代理并把 `Host` 改写成私有 IP，Cookie 会不带 `Secure`。这种部署本身就是明文公网访问，不在支持范围内。

## 取代

部分取代 0077 中“会话 Cookie 只对回环地址放宽 `Secure`”这一条，0077 其余内容不变。
