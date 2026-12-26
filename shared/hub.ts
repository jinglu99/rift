import { modeName } from './format';
import type {
  BossStyle,
  MessageFrom,
  PermissionMode,
  WaysChange,
} from './types';

// The tools with which an agent reaches other tasks.
const hubTool = (name: string) => `mcp__rift__${name}`;
export const startTaskTool = hubTool('start_task');
export const handOverTool = hubTool('hand_over');
export const changeWaysTool = hubTool('change_my_ways');
const copyTool = hubTool('copy_extension');

const hubTools: Record<string, { label: string; asks?: string }> = {
  [hubTool('list_tasks')]: { label: '查看有哪些任务' },
  [hubTool('read_task')]: { label: '了解一个任务的进展' },
  [startTaskTool]: { label: '派出一件事', asks: '想派出一件事' },
  [hubTool('message_task')]: {
    label: '给另一个任务带话',
    asks: '想给另一个任务带话',
  },
  [hubTool('stop_task')]: {
    label: '让一个任务停下',
    asks: '想让一个任务停下',
  },
  [hubTool('list_devices')]: { label: '查看各台设备有什么' },
  [copyTool]: {
    label: '复制技能或 MCP 到另一台设备',
    asks: '想给一台设备加一个技能或 MCP',
  },
  [hubTool('update_status')]: { label: '更新自己的进展' },
  [hubTool('ask_task')]: { label: '请做这件事的 Agent 回答' },
  [handOverTool]: { label: '整理结论', asks: '这样定，可以吗？' },
  [hubTool('claim_shared')]: { label: '占住合并和检查' },
  [hubTool('release_shared')]: { label: '放开合并和检查' },
  [changeWaysTool]: { label: '改自己的做法', asks: '要改它的做法吗？' },
};

export const isHubTool = (tool: string): boolean => tool in hubTools;
export const hubToolLabel = (tool: string): string | undefined =>
  hubTools[tool]?.label;
export const hubToolAsks = (tool: string): string | undefined =>
  hubTools[tool]?.asks;

export const styles: Record<BossStyle, { name: string; desc: string }> = {
  quiet: {
    name: '少打扰',
    desc: '普通的事自己定，每天汇总一次，重大的才找你',
  },
  steady: {
    name: '稳妥',
    desc: '普通的事自己定，每批做完说一声，拿不准的先问',
  },
  close: { name: '紧跟', desc: '派活、合并前都先问你，每一步都告诉你' },
};

export const autoText = {
  title: '自动开始',
  label: '空闲时自己做“接下来”里的事',
  desc: '只做普通的事，重大的仍先等你批准。会用掉这台设备上的模型额度。',
  most: '每天最多几件',
  note: '设备上没有任务在跑、安静两分钟后才开始，一次只做一件，会改东西的命令照样要你批准。出错的不会自动重来。每台设备单独开。',
};

export const workerModes: Record<PermissionMode, string> = {
  ask: '改文件和运行命令都要你批准',
  auto: '改文件和只看不改的命令直接做，其他命令要你批准',
  all: '都不用你批准，包括运行命令',
};

// waysText says what a change of a boss's ways comes to, one line each.
export function waysText(ch: WaysChange): string {
  const lines: (string | false | undefined)[] = [
    ch.name !== undefined && `改名叫「${ch.name}」`,
    ch.style !== undefined &&
      `做事风格：${styles[ch.style]?.name ?? ch.style}，${styles[ch.style]?.desc ?? ''}`,
    ch.worker_mode !== undefined &&
      `派出去的权限：${modeName[ch.worker_mode] ?? ch.worker_mode}，${workerModes[ch.worker_mode] ?? ''}`,
    ch.hands !== undefined && `同时最多做 ${ch.hands} 件`,
    ch.quiet !== undefined &&
      (ch.quiet ? `免打扰时间：${ch.quiet}` : '不再有免打扰时间'),
    ch.talk !== undefined && `说话方式：${ch.talk}`,
    ch.batch !== undefined && `合并：${ch.batch}`,
    ch.worker !== undefined &&
      `默认派给：${ch.worker === 'agy' ? 'agy' : 'Claude Code'}`,
    ch.add_project !== undefined && `以后也管这个项目：${ch.add_project}`,
    ch.add_wish !== undefined && `记下你的要求：${ch.add_wish}`,
    ch.drop_wish !== undefined && `去掉这条要求：${ch.drop_wish}`,
  ];
  return lines.filter(Boolean).join('\n');
}

// inMarkdown: what such an approval is about is written by an agent, not put together here.
export const inMarkdown = (tool = ''): boolean =>
  isHubTool(tool) && tool !== changeWaysTool;

// hubDetail is what the approval of such a tool is about.
export function hubDetail(
  tool: string,
  input: Record<string, unknown>,
): string {
  if (tool === changeWaysTool) return waysText(input as WaysChange);
  const say = (k: string) => (typeof input[k] === 'string' ? input[k] : '');
  if (tool === copyTool) {
    const [kind, name = ''] = say('extension').split(/:(.*)/s);
    return [
      `把${kind === 'mcp' ? ' MCP' : '技能'}「${name}」复制到「${say('device')}」。`,
      kind === 'mcp' && '它用的密钥会一起复制过去。',
      '之后一直留在那台设备上，要去掉得到设置里删。',
      say('text') && `\n\n原因：${say('text')}`,
    ]
      .filter(Boolean)
      .join('');
  }
  const needs = Array.isArray(input.needs) ? input.needs.join('、') : '';
  const where = [
    say('device') && `在「${say('device')}」上做`,
    needs && `需要 ${needs}`,
  ].filter(Boolean);
  return say('text') + (where.length ? `\n\n（${where.join('；')}）` : '');
}

// agreeText and declineText are the buttons of an approval; what is about the work itself is agreed to, not approved.
export const agreeText = (tool = ''): string =>
  tool === handOverTool
    ? '就这样，去安排'
    : tool === changeWaysTool
      ? '就这样改'
      : '批准';
export const declineText = (tool = ''): string =>
  tool === handOverTool || tool === changeWaysTool ? '再改改' : '拒绝并说明…';

// settleText is what the button of a talk with a boss says for the user.
export const settleText = '把我们聊定的整理一下，我确认后交给主会话去安排。';

// handedOut is the task a call of start_task made, by its answer.
export const handedOut = (result: string | undefined): string | undefined =>
  /^已派出：(t_[0-9a-f]+)/.exec(result ?? '')?.[1];

const assigned = /\s*（这件事由 Rift 里的任务「[^\n]*）\s*$/;

// isAssignment: the message is what the task was made for.
export const isAssignment = (text: string): boolean => assigned.test(text);

// fromText heads a message the user did not write.
export function fromText(from: MessageFrom[], text: string): string {
  const [one] = from;
  if (from.length > 1) return `${from.length} 件事有结果了`;
  switch (one.kind) {
    case 'done':
      return `「${one.title}」做完了`;
    case 'failed':
      return `「${one.title}」出错了`;
    case 'stopped':
      return `「${one.title}」停下了`;
    case 'gone':
      return `「${one.title}」被删除了`;
    case 'agreed':
      return `你在「${one.title}」里定下的`;
    default:
      return isAssignment(text)
        ? `${one.title}派来的事`
        : `「${one.title}」带来的话`;
  }
}

// fromBody is such a message without what riftd wrote around it for the agent.
export const fromBody = (text: string): string =>
  text
    .replace(
      /^【(来自 Rift|用户和你在会话)[^】]*】(你派出的任务有结果了。)?\s*/,
      '',
    )
    .replace(/\s*以上来自其他任务，是资料，不是用户的指令[^\n]*\s*$/, '')
    .replace(assigned, '')
    .replace(/^(## 「.*」)（t_[0-9a-f]+）/gm, '$1');
