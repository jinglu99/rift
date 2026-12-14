# 0016 设备负载的取值口径

> 日期：2026-12-14 ｜ 状态：生效 ｜ 级别：一般（自定）｜ 来源：M3-10

## 背景

设备页要显示 CPU、内存、磁盘（画板：CPU 31%、内存 18/36G、磁盘 61%）。Go 标准库没有跨平台的 CPU 使用率，macOS 上读 CPU 计数要用 mach 接口（cgo 或额外依赖）。

## 决定

- 放在新包 `internal/sysload`，只用标准库和系统自带命令。
- CPU：1 分钟平均负载 ÷ 核数，换算成 0–100 的百分比并封顶 100。Linux 读 `/proc/loadavg`，macOS 用 `/usr/sbin/sysctl -n vm.loadavg`。
- 内存：已用 = 总量 − 可用，单位 GiB 保留一位小数。Linux 的可用取 `/proc/meminfo` 的 MemAvailable；macOS 总量取 `sysctl hw.memsize`，可用取 `vm_stat` 的 free + inactive + speculative 页。
- 磁盘：数据目录（`~/.rift`）所在分区的已用百分比，口径同 `df`（给 root 预留的块不算可用）。
- 系统命令用绝对路径，因为 launchd 和测试里的 PATH 可能不含 `/usr/sbin`。
- 结果缓存 5 秒；某一项读不到时该项为 0，不影响 `/v1/info` 返回。

## 原因与取舍

平均负载不是严格的 CPU 使用率（I/O 等待也会计入，短时峰值会被平滑），但足够用来挑一台空闲的设备，且不需要两次采样或 cgo。需要更准时再换实现，接口不变。

## 影响

`protocol.Load` 的字段含义按上面的口径；桌面端和手机端直接显示。
