import { pageText } from './bosspage';
import { keepAwakeText } from './devices';
import { envVarsLead } from './envvars';
import { memoryLead, type MemoryAt } from './memory';
import type { AgentKind } from './types';

// Which app settings is open in: some settings are only in some of them.
export type Client = 'desktop' | 'web' | 'phone';

export type SettingsCategory =
  | 'general'
  | 'appearance'
  | 'projects'
  | 'sessions'
  | 'devices'
  | 'agents'
  | 'bosses'
  | 'providers'
  | 'envvars'
  | 'memory'
  | 'account'
  | 'users'
  | 'about';

export type AgentSetupAt = {
  device: string;
  agent: AgentKind;
  need: 'install' | 'login';
};

// SettingsAt is where settings is open: a category and, for projects, devices and providers, an optional sub-page.
export type SettingsAt =
  | { cat: SettingsCategory }
  // rules opens the rules of a project group.
  | {
      cat: 'projects';
      project: { device: string; path: string };
      rules?: true;
    }
  | { cat: 'devices'; device: string }
  // 'new' adds a provider; otherwise the provider ID to edit.
  | { cat: 'providers'; provider: string }
  // setup opens the list with that agent's install started on the device, or its login terminal open.
  | { cat: 'providers'; setup: AgentSetupAt }
  // 'new' adds a variable; otherwise the variable ID to edit.
  | { cat: 'envvars'; envvar: string }
  // The boss to show, by its category.
  | { cat: 'bosses'; boss: string }
  | ({ cat: 'memory' } & MemoryAt)
  // One agent's settings; host is the device whose environment and library show ('' this one), absent for the default.
  | { cat: 'agents'; agent: AgentKind; host?: string };

export const categories: {
  id: SettingsCategory;
  label: string;
  group: number;
}[] = [
  { id: 'general', label: '通用', group: 0 },
  { id: 'appearance', label: '界面', group: 0 },
  { id: 'projects', label: '项目', group: 0 },
  { id: 'sessions', label: '任务和对话', group: 0 },
  { id: 'devices', label: '设备', group: 0 },
  { id: 'agents', label: 'Agent 配置', group: 0 },
  { id: 'bosses', label: '总管', group: 0 },
  { id: 'providers', label: '模型供应商', group: 0 },
  { id: 'envvars', label: '环境变量', group: 0 },
  { id: 'memory', label: '记忆', group: 0 },
  { id: 'account', label: '账号', group: 1 },
  // Only admins see it.
  { id: 'users', label: '用户', group: 1 },
  { id: 'about', label: '关于', group: 2 },
];

export const categoryLabel = (c: SettingsCategory) =>
  categories.find((x) => x.id === c)!.label;

// categoryDesc is the line under a settings page's title.
export function categoryDesc(c: SettingsCategory, client: Client): string {
  switch (c) {
    case 'general':
      if (client === 'phone')
        return '通知提醒、新任务的默认权限和任务列表。只影响这台设备。';
      return client === 'web'
        ? '通知提醒、怎么发送消息、新任务的默认权限和任务列表。只影响这个浏览器。'
        : '通知提醒、怎么发送消息、新任务的默认权限、任务列表、对话和单独的文件夹放在哪里，以及这台电脑上的后台服务。';
    case 'appearance':
      if (client === 'phone')
        return '对话字号和背景。改了马上生效，只影响这台设备。';
      return client === 'web'
        ? '字体、背景和对话区的宽度。改了马上生效，只影响这个浏览器。'
        : '字体、背景和对话区的宽度。改了马上生效，只影响这台电脑。';
    case 'projects':
      return '项目是允许 Agent 读写的目录，新建任务时从这里选。';
    case 'sessions':
      return '所有设备上的任务和对话，点标题看会话记录。删除后不能恢复，项目里的文件不受影响；设备离线时，要等它连上才能查看和管理它上面的。';
    case 'devices':
      return '登录了你账号的电脑、服务器和手机，以及别人分享给你的设备。';
    case 'agents':
      return '每个 Agent 的模型、启动环境、技能和 MCP。对话时在输入框里随时换 Agent 和模型。';
    case 'bosses':
      return pageText.lead;
    case 'providers':
      return 'Agent 用哪里的模型：各台设备上登录的 Agent 账号，或者你添加的第三方 API。添加的每个供应商可以选谁能用：只给设置它的设备，或者给你的所有电脑和服务器。密钥只在你的设备之间传送，不经过服务端。';
    case 'envvars':
      return envVarsLead;
    case 'memory':
      return memoryLead;
    case 'account':
      return '你登录的账号和连接的服务端。';
    case 'users':
      return '邀请家人和朋友使用 Rift，管理他们的账号。';
    case 'about':
      return '版本、使用说明和问题反馈。';
  }
}

// visibleCategories hides 用户 from everyone but admins, and 环境变量 on the phone, where values cannot be typed in.
export const visibleCategories = (admin: boolean, client: Client) =>
  categories.filter(
    (c) =>
      (admin || c.id !== 'users') && (client !== 'phone' || c.id !== 'envvars'),
  );

// firstSettings is where settings opens before the user has been anywhere in it this run.
export function firstSettings(): SettingsAt {
  return { cat: 'general' };
}

const keepAwakeWords = '唤醒 睡眠 休眠 睡着 电源 在线 不睡 省电';

// Each setting with the words people may type for it.
const entries: {
  cat: SettingsCategory;
  label: string;
  words: string;
  admin?: boolean;
  // The apps that have it, when not all do: the web app and the phone are no device to work on (decision 0077).
  on?: Client[];
}[] = [
  {
    cat: 'general',
    label: '本机后台服务',
    words: 'riftd 后台 服务 运行 状态 守护',
    on: ['desktop'],
  },
  {
    cat: 'general',
    label: '系统通知',
    words: '通知 提醒 消息 免打扰 弹窗 声音',
  },
  {
    cat: 'general',
    label: '发送消息',
    words: '发送 换行 回车 快捷键 输入 输入框 enter',
    on: ['desktop', 'web'],
  },
  {
    cat: 'general',
    label: '默认权限模式',
    words: '权限 审批 批准 完全放行 自动 每次询问 默认 新建任务',
  },
  {
    cat: 'general',
    label: '“最近”保留多久',
    words: '最近 任务列表 自动移除 移走 时间 多久 保留',
  },
  {
    cat: 'appearance',
    label: '界面字体',
    words: '字体 界面 外观 font',
    on: ['desktop', 'web'],
  },
  {
    cat: 'appearance',
    label: '代码字体',
    words: '字体 代码 等宽 终端 font mono',
    on: ['desktop', 'web'],
  },
  {
    cat: 'appearance',
    label: '对话字号',
    words: '字号 字体大小 大小 对话 外观',
  },
  {
    cat: 'appearance',
    label: '界面缩放',
    words: '缩放 放大 缩小 大小 外观 zoom',
    on: ['desktop'],
  },
  {
    cat: 'appearance',
    label: '背景颜色',
    words: '背景 颜色 主题 外观 深色 浅色 theme',
  },
  {
    cat: 'appearance',
    label: '对话宽度',
    words: '宽度 宽 窄 布局 对话 外观',
    on: ['desktop', 'web'],
  },
  {
    cat: 'general',
    label: '对话文件夹',
    words: '对话 文件夹 目录 位置 路径 根目录 chats',
    on: ['desktop'],
  },
  {
    cat: 'general',
    label: '单独的文件夹',
    words: '工作区 worktree 文件夹 目录 位置 路径 根目录 分支 git',
    on: ['desktop'],
  },
  {
    cat: 'general',
    label: '开机自动启动',
    words: '开机 启动 登录 自动',
    on: ['desktop'],
  },
  {
    cat: 'general',
    label: keepAwakeText.label,
    words: keepAwakeWords,
    on: ['desktop'],
  },
  {
    cat: 'projects',
    label: '添加项目',
    words: '项目 目录 文件夹 工作目录 添加 新增',
    on: ['desktop', 'phone'],
  },
  { cat: 'projects', label: '项目名称', words: '名称 改名 重命名 别名' },
  {
    cat: 'projects',
    label: '初始化脚本',
    words: '脚本 初始化 依赖 安装 npm',
  },
  {
    cat: 'projects',
    label: '项目 Agent 启动环境',
    words: 'agent 启动 环境 代理 proxy 环境变量 脚本 初始化 继承',
  },
  { cat: 'projects', label: '移除项目', words: '删除 移除 项目' },
  {
    cat: 'sessions',
    label: '管理任务和对话',
    words: '任务 对话 会话 批量 清理 删除 归档 取消归档 记录 历史',
  },
  {
    cat: 'devices',
    label: '我的设备',
    words: '设备 电脑 服务器 负载 cpu 内存 磁盘 在线 离线',
  },
  {
    cat: 'devices',
    label: '添加服务器',
    words: '添加 服务器 安装命令 登录码 新设备 加入',
  },
  {
    cat: 'devices',
    label: keepAwakeText.label,
    words: keepAwakeWords,
    on: ['web', 'phone'],
  },
  { cat: 'devices', label: '分享设备', words: '分享 共享 家人 目录 撤销' },
  { cat: 'devices', label: '移除设备', words: '移除 删除 踢出 设备' },
  {
    cat: 'agents',
    label: 'Agent 默认模型',
    words:
      'agent 配置 模型 默认模型 推理强度 思考 effort claude code agy 默认 隐藏 显示',
  },
  {
    cat: 'agents',
    label: 'Agent 启动环境（设备默认）',
    words: 'agent 启动 环境 启动环境 代理 proxy 环境变量 脚本 初始化 默认',
  },
  {
    cat: 'agents',
    label: 'Agent 技能和 MCP',
    words: 'agent 技能 skill mcp 插件 plugin 导入 扫描',
  },
  {
    cat: 'bosses',
    label: '总管管哪些项目',
    words: '总管 分类 工作 个人 小北 阿满 协调 派活 项目 名字 头像 负责',
  },
  {
    cat: 'bosses',
    label: '总管住在哪台、哪些设备能干活',
    words:
      '换设备 搬 空闲 自动开始 分类 范围 边界 限定 设备 仓库地址 公司 私人 专用 技能 MCP',
  },
  {
    cat: 'bosses',
    label: '总管的做事风格',
    words: '总管 风格 免打扰 合并 权限 要求 名字 说话',
  },
  {
    cat: 'providers',
    label: 'Agent 登录状态',
    words: 'agent claude code agy 安装 登录 token 过期 额度',
  },
  {
    cat: 'providers',
    label: '模型供应商',
    words: '模型 供应商 api key 密钥 第三方 网关 中转 额度',
  },
  {
    cat: 'providers',
    label: '设备怎么使用供应商',
    words: '谁能用 私有 共享 自定义 本机直连 转发 不使用 路由 其他设备',
  },
  {
    cat: 'envvars',
    label: '环境变量',
    words: '环境变量 变量 凭证 密钥 token 令牌 api key secret env',
    on: ['desktop', 'web'],
  },
  {
    cat: 'memory',
    label: 'Agent 的记忆',
    words: '记忆 记住 忘记 偏好 习惯 memory 同步',
  },
  {
    cat: 'memory',
    label: '导入 Claude Code 以前的记忆',
    words: '迁移 旧记忆 memory.md',
  },
  {
    cat: 'account',
    label: '服务端',
    words: '服务端 服务器地址 连接 账号',
  },
  { cat: 'account', label: '修改密码', words: '密码 改密码 账号 安全' },
  { cat: 'account', label: '退出登录', words: '退出 登出 换账号 切换账号' },
  {
    cat: 'users',
    label: '邀请用户',
    words: '用户 邀请 家人 注册 链接',
    admin: true,
  },
  {
    cat: 'users',
    label: '重置密码和停用',
    words: '用户 重置密码 停用 恢复 管理员',
    admin: true,
  },
  { cat: 'about', label: '版本', words: '版本 更新 关于 riftd' },
  { cat: 'about', label: '使用说明', words: '帮助 说明 文档' },
  { cat: 'about', label: '反馈问题', words: '反馈 问题 bug' },
];

export type SearchResult = { label: string; detail: string; at: SettingsAt };

// searchSettings finds settings, projects and devices whose name or words contain the query.
export function searchSettings(
  query: string,
  ctx: {
    projects: { device: string; path: string; name: string; where: string }[];
    devices: { id: string; name: string }[];
    admin?: boolean;
    client: Client;
  },
): SearchResult[] {
  const q = query.trim().toLowerCase();
  if (!q) return [];
  const has = (...s: string[]) => s.some((x) => x.toLowerCase().includes(q));
  const out: SearchResult[] = [];
  for (const e of entries)
    if (
      (!e.admin || ctx.admin) &&
      (!e.on || e.on.includes(ctx.client)) &&
      has(e.label, e.words)
    )
      out.push({
        label: e.label,
        detail: categoryLabel(e.cat),
        at: { cat: e.cat },
      });
  for (const p of ctx.projects)
    if (has(p.name, p.path))
      out.push({
        label: p.name,
        detail: `项目 · ${p.where}`,
        at: { cat: 'projects', project: { device: p.device, path: p.path } },
      });
  for (const d of ctx.devices)
    if (has(d.name))
      out.push({
        label: d.name,
        detail: '设备',
        at: { cat: 'devices', device: d.id },
      });
  return out;
}
