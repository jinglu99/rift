# 0083 供应商密钥经 apiKeyHelper 交给 Claude Code，不再放在 ANTHROPIC_API_KEY

> 日期：2026-12-16 ｜ 状态：生效（第 1 条里 `RIFT_PROVIDER_API_KEY` 的值从 [0137](0137-unified-model-entry.md) 起是本机入口的令牌，不再是真实密钥；被 0189 修改：发给供应商时带哪个头可以选，默认仍是两个都带） ｜ 级别：一般（自定）｜ 来源：修复“第三方供应商密钥正确却一直 401”

## 背景

决策 0073 第 8、12 条让供应商任务把密钥放进进程环境的 `ANTHROPIC_API_KEY`，`--settings` 里只覆盖 `ANTHROPIC_BASE_URL` 并清空 `ANTHROPIC_AUTH_TOKEN`、`CLAUDE_CODE_OAUTH_TOKEN`。但 Claude Code 会把用户、项目和本地 settings.json 里的 `env` 写进自己的进程环境，覆盖父进程传入的同名变量。用户的 `~/.claude/settings.json` 里配了另一个网关的 `ANTHROPIC_API_KEY` 时，发给供应商的就是那把密钥，供应商每次返回 401。

用本机真实配置和 riftd 相同的参数实测（本地监听记录请求头，只比较 sha256 前 8 位）：请求带的是 settings.json 里那把 47 位的密钥，而不是供应商的 49 位密钥。

## 决定

1. 供应商任务的密钥放在 riftd 自己的环境变量 `RIFT_PROVIDER_API_KEY` 里，进程环境不再带 `ANTHROPIC_API_KEY`（父进程环境里已有的一并剔除）。
2. `--settings` 的 `env` 再把 `ANTHROPIC_API_KEY` 设为空，并设 `"apiKeyHelper": "printenv RIFT_PROVIDER_API_KEY"`。`--settings` 的优先级高于用户、项目和本地 settings.json，所以凭证一定来自这个 helper；helper 从进程环境读密钥，命令行上只有变量名。
3. 订阅任务不设 `apiKeyHelper`，也不在 `--settings` 里写 `env`，规则不变（决策 0071 第 1 条）。

## 原因与取舍

- Claude Code 的凭证顺序是 `ANTHROPIC_AUTH_TOKEN` → `ANTHROPIC_API_KEY` → `apiKeyHelper` → `CLAUDE_CODE_OAUTH_TOKEN` → 订阅登录。前两项在 `--settings` 里清空后，helper 就是实际使用的凭证；settings.json 只能写字面值，没有办法让 `--settings` 的 `env` 引用进程环境，而把密钥直接写进 `--settings` 会出现在命令行上，所有本机用户都能看到。
- 没有选用 `--setting-sources` 排除用户配置：那样会丢掉用户的插件、钩子、权限等设置，而且项目级 settings.json 仍可能带密钥。
- 也没有把密钥写进临时 settings 文件：多一处落盘的密钥，还要管清理。
- 代价：helper 的输出会同时作为 `X-Api-Key` 和 `Authorization: Bearer` 发出（原来只有 `X-Api-Key`）。智谱的 Anthropic 兼容端点实测可用；兼容 Anthropic 的端点一般两种头都认。

## 影响

- 取代决策 0073 第 8 条中“注入 `ANTHROPIC_API_KEY`”和第 12 条中“密钥仍只放在进程环境里”的具体做法；“密钥不进命令行、不发给服务端”的边界不变。
- `test/fake-agents/fakeclaude` 的 `[[env]]` 改为按 Claude Code 的方式叠加 settings.json 和 `--settings` 的 `env`，并在没有 `ANTHROPIC_API_KEY` 时取 `apiKeyHelper` 的输出。
