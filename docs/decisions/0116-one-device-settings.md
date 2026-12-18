# 0116 设备设置合成一份：一个文件、一个接口，修改只改发来的字段

> 日期：2026-12-17 ｜ 状态：生效（`host_extensions` 被 [0123](0123-agent-settings-by-agent.md) 改为按 Agent）｜ 级别：重要（改动已定决策 0111、0114 的存储和接口，负责人 2026-12-17 选定“合成一份”）｜ 来源：devices-and-providers 变基到 dev 时两份设备设置冲突

## 背景

0111（设备页修改其他设备的设置）和 0114（技能和 MCP）各自新增了 `protocol.DeviceSettings`、`device-settings.json` 和 `GET/PUT /v1/device-settings`：前者存 `relay_providers`、`remote_terminal`，后者存 `host_extensions`。两边用同一个文件和同一个接口，但都按“整份替换”写，一边保存会把另一边的设置抹掉。

## 决定

1. `protocol.DeviceSettings` 只有一份，三个字段：`host_extensions`（是否加载宿主机上 Agent 自己装的，默认关）、`relay_providers`（每个供应商是否替其他设备转发，默认开）、`remote_terminal`（是否允许从其他设备打开终端，默认开）。`shared/types.ts` 同步。
2. 存储只有一份：新包 `internal/devicesettings` 的 `Store`，文件仍是 `<数据目录>/device-settings.json`（0600），只记和默认值不同的；文件读不出来时 riftd 不启动（沿用 0111 第 2 条）。供应商转发、终端开关和技能加载都读它。
3. 接口只有一份：`GET/PUT /v1/device-settings`，只给设备主人（本机、自己的其他设备、网页网关），被分享用户和代人执行的设备（委托）一律 403。`GET` 总是写出 `host_extensions`。
4. **`PUT` 只改请求里带了的字段**：没带的保持不变；`relay_providers` 只改它列出的供应商。设置页的每一块只发自己那一项，桌面端主进程也会滤掉不认识或类型不对的字段。
5. 改动保存后通知任务管理器丢掉斜杠命令缓存（原先只在技能和 MCP 的开关里做）。
6. 不考虑新旧版本兼容：旧文件的字段名不变，可以直接读。

## 原因与取舍

- 一个文件两套写法迟早互相覆盖；只改发来的字段后，各块设置之间不需要先读后写，也不怕两台设备同时改不同的项。
- 放进新包而不是 `providers` 或 `extensions`：三个功能都用它，放在其中一个里会让另外两个反向依赖。

## 影响

- 0111 第 1 条最后一项、第 2 条，以及 0114 第 11 条里“只有 `host_extensions` 一个字段”的部分被本条取代。
- 桌面端 `window.rift.putDeviceSettings` 删除，统一为 `setDeviceSettings(device, 改动)`。
