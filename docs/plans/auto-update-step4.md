# 自动更新第 4 步：Mac 桌面端更新 实施计划

> 更新：2026-12-24
> 状态：已完成
>
> **执行者：** 用 superpowers:executing-plans 按任务逐个做，做完勾选。

**目标：** Mac 应用把 riftd 下载好的新版准备好并提示；点“重启更新”，或在空闲时退出，就把应用和后台服务一起换成新版。

**结构：** riftd 已经会检查、验签、下载 Mac 的 zip（第 1 步）。桌面端主进程新增 `src/updater.ts`：解压、核对、替换、重装后台服务。界面在左侧栏底部和“设置 → 关于”。

**方案：** [auto-update.md](auto-update.md)（功能点 AU-4，3.6、3.12 节），决策 0029、0171、0172

## 全局约束

- 只在打包后的 Mac 应用里生效；`RIFTD_SOCKET`（开发、e2e）、网页版、其他系统都是 `off`。
- 解压、核对都做完才显示“已准备好”；替换时只剩两次改名和重装后台服务。
- 不启动新应用来做检查，只运行新包里的 `riftd version`。
- 忙碌情况以 riftd 当时的回答为准：点按钮的先确认，退出的忙时不替换。
- 注销、关机时不替换。
- 第二次改名失败要把旧应用放回原处。
- 同一个版本准备失败后不反复重试，等用户点“重试”或有更新的版本。

## 任务

### 任务 0：试验

用独立的 Electron 小应用，模拟“浏览器下载并已放行”的标记，验证：能不能自己替换、钥匙串会不会弹窗、真实的 launchd 服务能不能当场换成新包里的程序。结果写进方案 3.6。替换不了或每次都要输密码，就退回到“提示有新版并打开下载页”。

### 任务 1：`desktop/src/updater.ts`

```ts
// manual：这台不能自己更新，只能去下载页
export type AppUpdate = UpdateStatus & { manual?: boolean };
export function cannotReplace(bundle: string, dir: string): string | null; // 不能自动替换的原因
export class Updater {
  constructor(d: UpdaterDeps);
  status(): AppUpdate;
  poll(): Promise<void>;                 // 读 riftd 的状态，需要时准备新包
  check(): Promise<AppUpdate>;
  install(force: boolean): Promise<{ busy?: UpdateBusy; error?: string }>;
  readyToQuit(): boolean;
  installOnQuit(): Promise<void>;        // 不空闲就什么都不做
  cleanup(): Promise<void>;              // 新版跑起来以后删掉旧应用
}
```

测试用真实的临时目录和假的系统命令：准备成功；应用标识、版本、签名、`riftd version` 任何一样不对都不算准备好，且不反复重试；四种不能替换的情况；忙时先返回忙碌情况；强制时替换并重启；第二次改名失败后旧应用还在原处；退出时空闲才替换；后台服务重装失败仍然重启；清理只删旧应用和用过的新包。

### 任务 2：接进主进程和界面

- `main.ts`：每分钟读一次，检查、下载过程中每 2 秒一次；`before-quit` 时替换；`powerMonitor` 的 `shutdown` 之后不再替换。
- `UpdateBanner`：左侧栏底部“新版本 0.1.5 已准备好”和“重启更新”。
- 关于页：版本一行显示状态和按钮；不能自己更新时按钮是“打开下载页”。
- 忙时的确认框和设备页一样。

### 任务 3：真实 Electron 验证

把真正的 `updater.ts` 打进测试小应用，配一个假的 riftd，走完：准备 → 点更新 → 替换 → 后台服务换新 → 重新打开 → 清理旧包；再走一次“退出时替换”。

### 任务 4：文档、审查、合入

和第 3 步一起：决策、设计文档、发版清单、总览画板、独立审查、`make e2e-ci`、`make land`。
