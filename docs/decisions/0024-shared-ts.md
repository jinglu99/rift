# 0024 桌面和手机共用的纯 TS 放在 shared/

> 日期：2026-12-15 ｜ 状态：生效 ｜ 级别：一般（自定） ｜ 来源：M4 方案风险 #5

## 背景

手机端要用和桌面端一样的协议类型、任务状态归约、任务分组和格式化。复制一份会和桌面端慢慢走样，协议类型的一致性检查（决策 0011）也只检查一份。

## 决定

- 仓库根目录新建 `shared/`，放 `types.ts`（`internal/protocol` 的 TS 镜像）、`notice.ts`、`state.ts`、`format.ts`、`devices.ts`。这些文件只能互相引用，不能引用 Node、Electron、React Native 或任何 npm 包。
- 桌面端用相对路径 `../../shared/...` 引用；渲染进程的 Vite 开发服务器把 `shared/` 加进 `server.fs.allow`。
- 手机端用 `@shared/*`（`tsconfig.json` 的 `paths`，jest-expo 和 Metro 都按它解析），`metro.config.js` 把 `shared/` 加进 `watchFolders`。
- 单测留在各端（桌面 vitest、手机 jest）；`shared/` 没有自己的 `node_modules`，测试放进去找不到测试框架。
- `make check` / `make fmt` 用桌面端的 oxlint、oxfmt 检查 `shared/`（两者不接受带 `..` 的路径，所以在 `shared/` 里单独跑）。
- 协议类型一致性检查改读 `shared/types.ts`。

## 原因与取舍

不用 npm workspaces：两个项目的依赖树差别大，Expo 和 Electron Forge 对提升后的 `node_modules` 都有坑，为了几个纯 TS 文件不值得。复制加一致性检查也可行，但要多维护一个检查。

## 影响

改协议时同步 `shared/types.ts`；以后放进 `shared/` 的代码同样不能引用外部包。
