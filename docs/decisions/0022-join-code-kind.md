# 0022 加入码分设备和手机两种

> 日期：2026-12-15 ｜ 状态：已被取代（0061） ｜ 级别：一般（自定） ｜ 来源：M4-1

## 背景

手机 App 不跑 riftd、不对外提供接口，只发起请求。设计里手机以 `tag:rift-client` 加入 tailnet，但 M3 的加入码只签发 `tag:rift-device` 的密钥，手机注册后还会出现在其他设备的设备列表里，被当成执行设备去连。

## 决定

- `join_codes`、`credentials`、`devices` 三张表加 `kind` 列（`device` / `client`，旧数据默认 `device`）。
- `POST /v1/join-codes` 可带 `{"kind":"client"}`；不带或为空等于 `device`，其他值返回 400。手机码只返回 `link`（`rift://join?server=<地址>&code=<码>`），不返回安装命令。
- 用手机码加入时签发 `tag:rift-client` 的密钥；`GET /v1/devices` 只列 `kind = 'device'`。
- 注册时如果节点已经以另一种身份登记，返回冲突，防止手机凭证顶替已有设备。
- riftd 的 `POST /v1/devices/join-command` 同样接受可选的 `{"kind"}`，原样转给服务端。

## 原因与取舍

新增字段、旧请求行为不变，不升协议版本。也考虑过给手机单独一套接口，但加入、注册、令牌流程完全相同，只差标签和是否列出，分种类更简单。

## 影响

手机拿到的令牌和设备相同（`dev` 是手机的节点 ID），`auth.Remote` 已接受 `tag:rift-client`，不需要改。
