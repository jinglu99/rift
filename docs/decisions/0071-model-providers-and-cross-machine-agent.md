# 0071 模型供应商与跨机本地 Agent 的安全边界和分阶段路线

> 日期：2026-12-15 ｜ 状态：生效（第 2 条里“6 位确认码”的传密钥方式被 0108 取代：密钥自动同步到同账号的电脑和服务器；服务端不存密钥、订阅凭证不离开设备这两条不变） ｜ 级别：重要（安全红线、里程碑排期、多机凭据边界，负责人确认 2026-12-15）｜ 来源：Cindy 调研与 M5 方案设计

## 背景

负责人希望在 Rift 中补齐类似 Cindy 的两项能力：统一配置/共享模型供应商，以及跨机器使用本地 Agent（A 机器的本地项目使用 B 机器上的本地 Agent / 模型能力）。原 `AGENTS.md` 安全红线一刀切要求“不设 `ANTHROPIC_BASE_URL`”，未区分 OAuth 订阅与第三方 API Key / 本地模型，同时需要明确 API Key 多机同步策略、首版协议范围、跨人分享边界与 M4.6 / M5 的排期顺序。

## 决定

1. **安全红线收窄**：
   - **OAuth 订阅路径**（Claude Code 订阅、agy 登录等）的凭证和模型请求严禁离开所在设备，**严格禁止设置 `ANTHROPIC_BASE_URL` 和转发 OAuth token**，必须由单元测试硬校验。
   - **第三方 API Key / 本地模型供应商**允许在运行 Agent 的宿主机本机指向用户配置的端点或本机 `127.0.0.1` 代理。
2. **API Key 多机共享策略**：
   - `rift-server` **绝不存任何 API Key 或令牌**，只同步非敏感供应商元数据与「供应商 × 设备」路由表（`direct` / `via` / `off`）。
   - 同账号下未配密钥的设备默认通过 `via` 借用已配置源设备（零密钥复制）；后续阶段（M5.5 / V1.1）再补同账号设备间端到端加密点对点传 Key（复用 `peerlink` + 6 位确认码，且仅限 API Key，绝不传 OAuth 订阅 token）。（这一句已被决策 [0108](0108-provider-key-sync.md) 取代：密钥默认自动同步到同账号本人的电脑和服务器，不需要确认码；仍然只传 API Key，绝不传 OAuth 订阅 token。）
3. **第三方供应商首版协议范围**：
   - 首版（M5-B）仅支持 **Anthropic Messages 兼容端点**（覆盖 Claude 官方 API、多数中转网关、Ollama Anthropic 端点及提供 Anthropic 兼容接口的第三方厂商）与 `agy`；暂不在 Go 中实现 OpenAI Chat / Responses ↔ Anthropic 协议翻译代理。
4. **分阶段排期顺序**：
   - 先 **M4.6（服务端中转与可选 tailnet / `peerlink`）** → 再 **M5-A（跨机本地 Agent）** → 再 **M5-B（统一模型供应商与跨机自动 `via` 借用）**。
5. **跨人分享设备首版边界**：
   - 沿用 `accounts-and-devices.md` §4.6 与决策 0062：分享设备即分享该设备可用 Agent；被分享端执行任务沿用 `policy.Confined` 严格禁止 Bash 等命令类工具；按成员的模型白名单与每日用量上限留到后续版本（V1.1）。

## 原因与取舍

- 按凭证类型区分红线（与 Cindy `docs/dev-rules/credentials-and-local-storage.md` 一致），既守住订阅合规边界，又支持用户统一配置第三方 API / 本地模型。
- 服务端不存密钥，守住 Rift“服务端被入侵不泄露业务密钥”的定位，同时通过 `via` 跨机本地 Agent 达到“一次配置、多机立即可用”。
- 首版不做 OpenAI ↔ Anthropic 翻译代理，避免在 Go 中维护数万行协议转换与边界兼容逻辑，把复杂度集中在跨机 Agent 与核心体验上。

## 影响

- `AGENTS.md` 安全红线已同步更新。
- 迭代方案落盘至 [docs/plans/m5-remote-agent-and-providers.md](../plans/m5-remote-agent-and-providers.md)，里程碑进度同步至 [docs/product/milestones.md](../product/milestones.md)。
