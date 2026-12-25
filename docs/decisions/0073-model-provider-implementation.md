# 0073 模型供应商的实现选择（M5-B）

> 日期：2026-12-15 ｜ 状态：部分被 0083 取代（第 8、12 条的密钥改放 `RIFT_PROVIDER_API_KEY`，经 `apiKeyHelper` 交给 Claude Code），第 13 条中对话的限制被 0104 取代，第 9 条被 0107 取代（`via` 改为只转发模型请求，Agent 在执行设备运行），第 2 条里“填了密钥就设为本机直连”被 0108 取代、“其他设备默认经主设备”对新增的供应商被 0192 取代，第 10 条被 0110 取代（供应商的修改对其他设备和网页版开放），第 11 条里的“借用某台”被 0107 取代 ｜ 级别：一般 ｜ 来源：M5-B 实现 ｜ 第 8 条的 `direct` 注入被 [0137](0137-unified-model-entry.md) 取代

## 背景

决策 0071 定了模型供应商的安全边界和路线：密钥只在设备本机，服务端只同步不含密钥的元数据和「供应商 × 设备」路由表，没有密钥的设备默认 `via` 借用别的设备。实现时还有几处细节方案没写，这里记下做法。

## 决定

1. **订阅不入库**：设备上登录的 Claude Code / agy 订阅照旧由各设备自动探测，不写进供应商表。任务的 `provider_id` 为空就表示用 Agent 设备上登录的账号；服务端只存 `api_anthropic`（兼容 Anthropic Messages 的第三方端点 + 密钥）和 `local_model`（只允许 loopback 地址）两类。
2. **每个供应商都有 `home_device_id`**：创建（并保存密钥）的那台设备。服务端不知道谁有密钥，路由推导只靠它：没有显式路由时，home 设备推导为 `direct`，其他设备推导为 `via home`。某台非 home 设备填了自己的密钥，就把它自己的显式路由设为 `direct`；删掉密钥时清掉这条。（最后这两句已被决策 [0108](0108-provider-key-sync.md) 取代：密钥是全账号共用的一份，会自动同步；在非 home 设备上填密钥不再改它的路由，清除密钥也不改路由。）
3. **乐观锁**：供应商带 `revision`，0 表示新建；更新、删除必须带读到的 revision，不一致返回 409。删除是软删除并清掉路由，已删除的 ID 不能复用。跨账号访问一律按“不存在”返回 404，不泄露 ID 是否存在。
4. **服务端严格解码**：供应商和路由接口用 `DisallowUnknownFields`，请求里出现 `api_key` 等任何未知字段直接拒绝。`base_url` 只允许 http/https，禁止 userinfo、查询参数和 fragment（密钥常被塞在 `?key=` 里）；非 loopback 地址必须 https。
5. **密钥文件**：`<数据目录>/provider-secrets.json`，权限 0600，原子写入；读取时权限过宽就拒绝使用。退出登录、切换账号时清空。
6. **只支持 Claude Code**：0071 第 3 条的“Anthropic Messages 兼容端点与 agy”理解为 agy 继续用它自己的登录，不走供应商。选了供应商的任务固定用 Claude Code。
7. **只给设备主人用**：被分享用户和委托请求带 `provider_id` 一律拒绝（0071 第 5 条的跨用户白名单与用量留到 V1.1）。
8. **启动时注入，OAuth 剔除**：`direct` 在本机启动 Claude Code 时注入 `ANTHROPIC_BASE_URL` 和 `ANTHROPIC_API_KEY`（`local_model` 没填密钥时用占位值），并从环境里剔除 `CLAUDE_CODE_OAUTH_TOKEN`、`ANTHROPIC_AUTH_TOKEN`，避免订阅凭证发到第三方端点；两项缺一就拒绝启动。每次启动（含恢复会话）都重新解析路由和密钥。
9. **`via` 只传 ID**：执行设备经 M5-A 的 `remoteagent` 只把 `provider_id` 发给被借用的设备，被借用的设备用自己的密钥解析；密钥不跨设备。被借用设备只接受同账号主人的请求。（这一条已被决策 [0107](0107-provider-relay.md) 取代：`via` 只转发模型请求，Claude Code 在执行设备上运行，经转发设备加上密钥发往供应商。）
10. **改动只走本机**：riftd 的 `GET /v1/providers` 对设备主人在本地和远程都开放（手机新建任务要读执行设备看到的供应商）；新建、修改、删除、改路由只挂在本地 socket 上，因为请求可能带密钥。（这一条已被决策 [0110](0110-web-edits-providers.md) 取代：修改、删除、改路由、获取模型和测试对自己的其他设备和网页版也开放，请求里不能带密钥；添加供应商和填写密钥仍只在桌面端本机。）
11. **界面**：桌面设置新增“模型供应商”分类（增删改、每台设备选自动 / 直接连接 / 借用某台 / 不使用）；桌面和手机新建任务多一个“额度”选项，选了供应商就不再选 Agent 设备和引擎，模型从供应商的模型里选。手机端不在设备卡片上另展示供应商状态。两端共用 `shared/providers.ts` 的校验和请求组装。（“借用某台”已被决策 [0107](0107-provider-relay.md) 取代：改为“经某台转发”，Agent 在执行设备上运行，只有模型请求经那台设备发往供应商。）
12. **在 Claude Code 自己的配置之上固定地址**：供应商任务在 `--settings` 里写入 `ANTHROPIC_BASE_URL`，并把 `ANTHROPIC_AUTH_TOKEN`、`CLAUDE_CODE_OAUTH_TOKEN` 设为空，因为用户和项目的 settings.json 里的 `env` 优先级高于进程环境。密钥仍只放在进程环境里，不进命令行。
13. **与 dev 上附件和 Agent 工具的合并（2026-12-15 rebase）**：Agent 在其他设备上运行时，不传本机的 Agent 工具配置（`send_image`），因为那是这台设备上的文件路径，对面设备读不到；附件以文件路径列在消息末尾交给远程 Agent 和 agy，它们用自己的读文件工具读取（远程 Agent 的读取会回到执行设备）。`--mcp-config` 一次带上 Agent 工具配置和远程执行通道两份配置。对话（决策 0070）暂时只能用这台设备上的 Agent：对话文件夹在这台设备上，Agent 在其他设备或经借用的供应商运行时会被拒绝，等远程 Agent 读写对话文件夹验证过再放开。（这一句已被决策 [0104](0104-chat-remote-agent.md) 取代：对话可以用其他设备上的 Agent。）

## 原因与取舍

- 订阅入库没有意义：它本来就跟着设备的登录状态走。
- 用 home 设备推导默认路由，是服务端不碰密钥前提下最少的信息；代价是另一台设备自己有密钥时要显式设成直接连接（填密钥时自动完成）。
- 禁查询参数会让个别必须把参数带在地址里的网关首版不能用，换来服务端绝不存到密钥。

## 影响

- 新增服务端表 `account_providers`、`provider_device_routes` 和接口 `GET /v1/providers`、`PUT/DELETE /v1/providers/{id}`、`PUT /v1/provider-routes`；riftd 新增 `/v1/providers` 系列本地接口；`remoteagent` 打开请求新增可选 `provider_id`；协议新增字段均为可选，`protocol.Version` 不变。
