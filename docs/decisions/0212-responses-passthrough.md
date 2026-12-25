# 0212 为接入 Codex 准备：供应商标明支持的协议，OpenAI Responses 请求原样转发

> 日期：2026-12-25 ｜ 状态：生效 ｜ 级别：重要（方向由负责人 2026-12-25 确认；放行的路径和响应头按实测自定） ｜ 方案：[plans/provider-remote-setup.md](../plans/provider-remote-setup.md) 4.6；补充 [0071](0071-model-provider-and-remote-agent-boundary.md) 第 3 条和 [0107](0107-provider-relay.md) 第 2、3 条

## 背景

以后要接入 Codex，它只说 OpenAI Responses 协议。这次只做底层，界面上看不到。

动手前用 ChatGPT 应用自带的 Codex（`codex-cli 0.146.0-alpha.3.1`）连一个只监听本机的假网关，跑了一次对话、一次工具调用和自动压缩上下文：

- 只请求 `POST /v1/responses`，自动压缩也是；没有请求 `/v1/models` 和 `/v1/responses/compact`。
- 密钥放在 `Authorization: Bearer`，不带 `x-api-key`。
- 响应头 `x-codex-turn-state` 会在同一轮的下一个请求里带回去。

## 决定

1. 供应商有 `protocols`（`anthropic`、`openai_responses`，可以都有）；空值等于只有 `anthropic`。没写它的修改请求保留原值，和 `sharing` 一样（0200）。
2. 本机入口和设备间转发多放行 `POST /v1/responses`，两种协议都只给标了它的供应商，没标的返回 400，任务进程不结束。其他路径仍是 404。
3. **Responses 请求原样发一次**：0193 的换小模型、换供应商后关掉思考，都只用于 Messages 请求。不做协议翻译。
4. 多回传这几个响应头：`x-codex-turn-state`、`x-request-id`、`x-reasoning-included`、`openai-*`。
5. 测试接口的 `protocol` 指明测哪一种，不写就是 Messages；标了几种就分几次测。
6. Claude Code 的模型菜单和设置只列有 `anthropic` 的供应商；用其他供应商建任务时，riftd 拒绝。

## 原因与取舍

- 一个供应商仍然只有一个地址、一份密钥。两种协议地址不同的服务，分成两个供应商添加。
- 没有放行 `/v1/responses/compact`：程序里有这个地址，但用第三方供应商时没有请求它。接入 Codex 时如果发现要用，再加。

## 影响

- 服务端 `account_providers` 加一列 `protocols_json`；旧服务端会拒绝带 `protocols` 的写入，界面提示升级。没标协议的供应商不受影响。
- 实测用的是假网关，没有连真实的第三方服务，也还没有让 Codex 经 Rift 跑过。接入 Codex 时要补。
