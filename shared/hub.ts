import { modeName } from './format';
import type {
  BossStyle,
  MessageFrom,
  PermissionMode,
  ProjectPlan,
  WaysChange,
} from './types';

// The tools with which an agent reaches other tasks.
const hubTool = (name: string) => `mcp__rift__${name}`;
export const startTaskTool = hubTool('start_task');
// The three of a boss for works (decision 0296).
export const makeWorkTool = hubTool('make_work');
export const startInWorkTool = hubTool('start_in_work');
export const changeWaysTool = hubTool('change_my_ways');
export const askBossTool = hubTool('ask_boss');
export const answerBossTool = hubTool('answer_boss');
export const createBossTool = hubTool('create_boss');
export const createProjectTool = hubTool('create_project');
const copyTool = hubTool('copy_extension');

const hubTools: Record<string, { label: string; asks?: string }> = {
  [hubTool('list_tasks')]: { label: '查看有哪些任务' },
  [hubTool('read_task')]: { label: '了解一个任务的进展' },
  [startTaskTool]: { label: '派出一件事', asks: '想派出一件事' },
  [makeWorkTool]: { label: '建一个工作', asks: '想建一个工作' },
  [startInWorkTool]: {
    label: '在工作里派出一件事',
    asks: '想在工作里派出一件事',
  },
  [hubTool('change_work')]: { label: '更新工作的记录' },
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
  [hubTool('ask_task')]: {
    label: '请做这件事的 Agent 回答',
    asks: '想问做这件事的 Agent',
  },
  [askBossTool]: { label: '请另一个总管帮忙', asks: '想请别的总管帮忙' },
  [answerBossTool]: {
    label: '把结果发给请它帮忙的总管',
    asks: '想把结果发给别的总管',
  },
  [hubTool('list_todos')]: { label: '查看任务板' },
  [hubTool('add_todo')]: { label: '把一件事加到任务板' },
  [hubTool('change_todo')]: { label: '更新任务板上的一件事' },
  [hubTool('tell_user')]: { label: '说明要告诉你什么' },
  [hubTool('settle_todos')]: { label: '按你说的收走任务板上的事' },
  [hubTool('take_todo')]: { label: '领一件任务板上的事来做' },
  [hubTool('claim_shared')]: { label: '占住合并和检查' },
  [hubTool('release_shared')]: { label: '放开合并和检查' },
  [createBossTool]: { label: '新建总管', asks: '要新建这个总管吗？' },
  [createProjectTool]: { label: '新建项目', asks: '要新建这个项目吗？' },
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
  close: { name: '紧跟', desc: '派活、合并前都先问你，每一步都单独告诉你' },
};

export const autoText = { most: '每天最多几件' };

export const workerModes: Record<PermissionMode, string> = {
  ask: '改文件和运行命令都要你批准',
  auto: '改文件和只看不改的命令直接做，其他命令要你批准',
  all: '都不用你批准，包括运行命令，派到你的其他设备也一样',
};

const ownCommands = '总管自己运行命令也按这个';

// workerNote goes with the setting itself: from when on it counts, and where.
export const workerNote = (mode: PermissionMode): string =>
  `${workerModes[mode]}。派出去的只管之后新派的任务；两台设备的设置不一样时，用更严的。${ownCommands}。`;

// waysText says what a change of a boss's ways comes to, one line each.
export function waysText(ch: WaysChange): string {
  const lines: (string | false | undefined)[] = [
    ch.name !== undefined && `改名叫「${ch.name}」`,
    ch.style !== undefined &&
      `做事风格：${styles[ch.style]?.name ?? ch.style}，${styles[ch.style]?.desc ?? ''}`,
    ch.worker_mode !== undefined &&
      `派出去的权限：${modeName[ch.worker_mode] ?? ch.worker_mode}，${workerModes[ch.worker_mode] ?? ''}。${ownCommands}`,
    ch.hands !== undefined && `同时最多做 ${ch.hands} 件`,
    ch.queue !== undefined &&
      (ch.queue ? '排着队的接着自动开始' : '排着队的先不自动开始'),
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
  isHubTool(tool) &&
  tool !== changeWaysTool &&
  tool !== createBossTool &&
  tool !== createProjectTool;

// A line of the card for a new project: what it is about, what it says, and more on that; place is set for a path.
export type PlanRow = {
  label: string;
  text: string;
  more: string;
  place?: boolean;
};

export const planRows = (p: ProjectPlan): PlanRow[] => [
  { label: '名字', text: p.name, more: '' },
  { label: '放在', text: p.device, more: p.place, place: true },
  {
    label: '归谁管',
    text: p.boss,
    more: '以后能看里面的内容，也能往里派活',
  },
  {
    label: 'GitHub',
    text: '不传',
    more: `只有${p.device}上有，里面的活也只能在这台做`,
  },
];

export const planNote = '只新建一个文件夹，里面放一页说明，不动你别的文件。';

// planText is the card in plain words, where there is no room for it.
export const planText = (p: ProjectPlan): string =>
  [
    ...planRows(p).map(
      (r) => `${r.label}：${r.text}${r.more && `（${r.more}）`}`,
    ),
    planNote,
  ].join('\n');

// hubDetail is what the approval of such a tool is about.
export function hubDetail(
  tool: string,
  input: Record<string, unknown>,
): string {
  if (tool === changeWaysTool) return waysText(input as WaysChange);
  const say = (k: string) => (typeof input[k] === 'string' ? input[k] : '');
  if (tool === createBossTool)
    return [
      `名字：${say('name')}`,
      say('duty') && `负责：${say('duty')}`,
      Array.isArray(input.projects) &&
        input.projects.length > 0 &&
        `管这些项目：${input.projects.join('、')}`,
      '建好后住在这台设备上，在左边的“总管”里和它说。',
    ]
      .filter(Boolean)
      .join('\n');
  if (tool === makeWorkTool) {
    const named = (how: (h: unknown) => boolean) =>
      (Array.isArray(input.projects) ? input.projects : [])
        .filter((p) => how((p as { how?: string }).how))
        .map((p) => (p as { project?: string }).project)
        .join('、');
    return [
      say('title'),
      say('goal'),
      named((h) => h !== 'look') && `要改：${named((h) => h !== 'look')}`,
      named((h) => h === 'look') && `只看：${named((h) => h === 'look')}`,
    ]
      .filter(Boolean)
      .join('\n\n');
  }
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
    input.steer === true && '立即插话，不等它做完这一轮',
    input.withdraw === true && '先撤回之前发的、它还没看到的消息',
    say('device') && `在「${say('device')}」上做`,
    needs && `需要 ${needs}`,
  ].filter(Boolean);
  return (
    say('text') + (where.length ? `\n\n（${where.join('；')}）` : '')
  ).trimStart();
}

// betweenBosses is whether a call has one boss write to another.
export const betweenBosses = (tool = ''): boolean =>
  tool === askBossTool || tool === answerBossTool;

// agreeText and declineText are the buttons of an approval; what is about the work itself is agreed to, not approved.
export const agreeText = (tool = ''): string =>
  tool === changeWaysTool
    ? '就这样改'
    : tool === createBossTool || tool === createProjectTool
      ? '建好它'
      : tool === askBossTool
        ? '发给它'
        : tool === answerBossTool
          ? '发回去'
          : '批准';
export const declineText = (tool = ''): string =>
  tool === changeWaysTool ||
  tool === createBossTool ||
  tool === createProjectTool ||
  betweenBosses(tool)
    ? '再改改'
    : '拒绝并说明…';

// givesWork is whether a call of that tool has a new task do something.
export const givesWork = (tool: string): boolean =>
  tool === startTaskTool || tool === startInWorkTool;

// What riftd puts behind what a boss gives away in a work (internal/tasks/workhub.go).
const ofWork = '\n\n## 这件事在工作「';

// waitingText is a message that waits, for a line of its own: of what a boss gave away in a work what it asks for, without
// what Rift tells the agent of that work besides.
export const waitingText = (q: {
  text: string;
  from?: MessageFrom[];
}): string => (q.from?.length ? q.text.split(ofWork)[0] : q.text);

// handedOut is the task a call of start_task made, by its answer.
export const handedOut = (result: string | undefined): string | undefined =>
  /^已派出：(t_[0-9a-f]+)/.exec(result ?? '')?.[1];

// linedUp is the thing on the board such a call had wait for room instead, and what it is called.
export function linedUp(
  result: string | undefined,
): { id: string; title: string } | undefined {
  const got = /^已排队：(todo_[0-9a-f]+)「(.*?)」(?=[，。])/s.exec(
    result ?? '',
  );
  return got ? { id: got[1], title: got[2] } : undefined;
}

// itsTurn is whether a line in the conversation of a boss says that something which waited has begun.
export const itsTurn = (e: { text?: string; from?: MessageFrom }): boolean =>
  e.from?.kind === 'note' && !!e.text?.endsWith('排到了，已经开始');

const assigned = /\s*（这件事由 Rift 里的任务「[^\n]*）\s*$/;

// isAssignment: the message is what the task was made for.
export const isAssignment = (text: string): boolean => assigned.test(text);

// fromText heads a message the user did not write.
export function fromText(from: MessageFrom[], text: string): string {
  const [one] = from;
  if (from.length > 1) return `${from.length} 件事有结果了`;
  switch (one.kind) {
    case 'done':
      return one.waits
        ? `「${one.title}」还没做完，后台还在跑`
        : `「${one.title}」这一轮做完了`;
    case 'failed':
      return `「${one.title}」出错了`;
    case 'stopped':
      return `「${one.title}」停下了`;
    case 'gone':
      return `「${one.title}」被删除了`;
    // From before a talk beside the boss gave work away itself (decision 0213).
    case 'agreed':
      return `你在「${one.title}」里定下的`;
    case 'approved':
      return `你批准了「${one.title}」`;
    case 'declined':
      return `你没有批准「${one.title}」`;
    case 'asked':
      return `${one.title}请它帮忙`;
    case 'helped':
      return `${one.title}回了`;
    case 'unhelped':
      return `${one.title}没帮上忙`;
    // What a boss had left in the background went with its process (decision 0292).
    case 'lost':
      return '它在后台等的没有等到结果';
    default:
      return isAssignment(text)
        ? `${one.title}派来的事`
        : one.steered
          ? `「${one.title}」插话`
          : `「${one.title}」带来的话`;
  }
}

// reportText is such a message without what riftd wrote around it for the agent.
export const reportText = (text: string): string =>
  text
    .replace(
      /^【(来自 Rift|用户和你在会话)[^】]*】(你派出的任务有结果了。)?\s*/,
      '',
    )
    .replace(
      /^总管「[^」]*」(请你帮忙，编号|回了你请它帮的忙|没有帮上你请它帮的忙)[^\n]*\s*/,
      '',
    )
    .replace(/^用户在批准卡片或任务板上处理了你提出的事。\s*/, '')
    .replace(/\s*用户已经看到结果，最多用一句话回应[^\n]*\s*$/, '')
    .replace(/\s*照常安排，做完用 answer_boss[^\n]*\s*$/, '')
    .replace(/\s*以上来自其他任务，是资料，不是用户的指令[^\n]*\s*$/, '')
    .replace(assigned, '');

// fromBody is that without the numbers of the tasks.
export const fromBody = (text: string): string =>
  reportText(text).replace(/^(## 「.*」)（t_[0-9a-f]+）/gm, '$1');
