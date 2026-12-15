import type { IconName } from '../Icon';
import type { PanelKind } from './state';

// What the add-panel page lists; entries without a kind are not built yet and shown greyed out.
export type CatalogItem = {
  kind?: PanelKind;
  name: string;
  desc: string;
  icon: IconName;
  shortcut?: string;
};

export const catalog: CatalogItem[] = [
  {
    kind: 'files',
    name: '文件浏览器',
    desc: '浏览项目中的文件',
    icon: 'folder',
  },
  {
    kind: 'review',
    name: '审查',
    desc: '查看代码改动与审查结果',
    icon: 'diff',
    shortcut: '⌘D',
  },
  {
    kind: 'agents',
    name: '子 agent',
    desc: '查看子任务的进度与结果',
    icon: 'bot',
  },
  {
    kind: 'background',
    name: '后台任务',
    desc: '跟踪后台运行的进度与输出',
    icon: 'activity',
  },
  {
    kind: 'side',
    name: '侧边追问',
    desc: '基于主任务上下文独立提问',
    icon: 'message',
  },
  { kind: 'browser', name: '浏览器', desc: '在面板中浏览网页', icon: 'globe' },
  {
    name: '终端',
    desc: '运行命令，查看输出',
    icon: 'terminal',
    kind: 'terminal',
  },
];

export const panelName = (kind: PanelKind) =>
  catalog.find((c) => c.kind === kind)?.name ?? kind;
