import type { AgentHost } from './agentchoice';
import { menuGroups, type ModelPick, type PickPlace, taskPick } from './agentpick';
import { bossy } from './bosses';
import { barred } from './sources';
import type {
  AgentAct,
  AgentCard,
  AgentKind,
  AgentSwitch,
  AttachmentRef,
  Category,
  Event,
  PermissionMode,
  Task,
} from './types';

// Which agent goes on with a conversation, and what that means, by what each agent says of itself on its card
// (decision 0267). No agent is known by name here.

// Switched is where another agent goes on. handover is what it was told, once it was.
export type Switched = {
  key: string;
  from: AgentSwitch['from'];
  to: AgentSwitch['to'];
  handover?: AttachmentRef[];
};

// switchesIn lists the switches among events. One nothing was said after counts together with the next, and not at all
// when that leads back.
export function switchesIn(events: Event[]): Switched[] {
  const out: Switched[] = [];
  let said = true;
  for (const e of events) {
    if (e.type === 'notice' && e.switched) {
      const before: Switched | undefined = said ? undefined : out.pop();
      const from: AgentSwitch['from'] = before?.from ?? e.switched.from;
      const same: boolean =
        from.agent === e.switched.to.agent &&
        (from.provider_id ?? '') === (e.switched.to.provider_id ?? '');
      said = !!before && same;
      if (!said) out.push({ key: String(e.seq), from, to: e.switched.to });
    } else if (e.type === 'user_message') {
      said = true;
      const last = out[out.length - 1];
      if (e.handover?.length && last) last.handover = e.handover;
    }
  }
  return out;
}

// Speaker is what whoever answered at an event is called: always the same one, or the agent of that time.
export type Speaker = string | ((seq: number) => string);

export const speakerAt = (s: Speaker, seq: number): string =>
  typeof s === 'string' ? s : s(seq);

// speakers names the agent of each event of a conversation that is now with the one called now.
export function speakers(events: Event[], now: string): Speaker {
  const all = switchesIn(events);
  if (all.length === 0) return now;
  return (seq) => all.find((s) => seq < Number(s.key))?.from.name ?? now;
}

// Fact is one line of what the user is told before a switch; strong is the part that must not be missed.
export type Fact = { strong?: string; text: string };

// Way is what choosing a model in a task comes to.
export type Way =
  | { go: 'now' }
  // It takes the user's word first. agent is set when another agent goes on.
  | { go: 'ask'; title: string; facts: Fact[]; agent: boolean }
  // act is what the user can do about it here.
  | {
      go: 'no';
      title?: string;
      note: string;
      act?: 'stop' | 'answer' | 'background' | 'login';
      // The boss whose limit on models is in the way (decision 0268).
      category?: string;
    };

// outside is why nothing of a source can be had, where that is for the limit of a boss.
export const outside = (w: Way | undefined): string | undefined =>
  w?.go === 'no' && w.category ? w.title : undefined;

const cardOf = (host: AgentHost | undefined, agent: string) =>
  host?.info?.agents?.find((a) => a.kind === agent)?.card;

export const takesOver = (c: AgentCard | undefined): c is AgentCard =>
  !!c?.name && (!!c.talks_only || !!c.keeps_keys);

const asks = (c: AgentCard | undefined, mode: PermissionMode): AgentAct[] =>
  c?.asks?.[mode] ?? [];

const loopback = /^(localhost|127(\.\d+){3}|\[::1\])$/;

type Recipient = { id: string; says: string; here?: boolean };

const led = (name: string) => (/^[!-~]/.test(name) ? ` ${name}` : name);
// amid is a name within a Chinese sentence.
const amid = (name: string) => led(name) + (/[!-~]$/.test(name) ? ' ' : '');

// hostname leaves out the port: the same server is the same recipient.
const hostname = (at: string | undefined): string =>
  (at ?? '').replace(/:\d+$/, '').toLowerCase();

// recipient is who gets what is said with a pick: what matters is where its model is, not which agent it is.
export function recipient(p: ModelPick, place: PickPlace): Recipient {
  if (!p.provider_id) {
    const id = `login:${p.agent}`;
    // The user may have set a login to go elsewhere than to its maker (decision 0265).
    const set = place.hosts[0]?.info?.agents?.find(
      (a) => a.kind === p.agent,
    )?.sends_to;
    if (set) return { id: hostname(set.to) || id, says: set.to ?? '' };
    return { id, says: cardOf(place.hosts[0], p.agent)?.company ?? '' };
  }
  const v = place.providers?.providers.find(
    (x) => x.provider.id === p.provider_id,
  )?.provider;
  let host = '';
  try {
    host = new URL(v?.base_url ?? '').hostname;
  } catch {
    // Without an address its name says what is known.
  }
  const id = `provider:${p.provider_id}`;
  if (!v) return { id, says: '' };
  if (loopback.test(host)) return { id, says: '', here: true };
  return {
    id: host || id,
    says: host ? `「${v.name}」（${host}）` : `「${v.name}」`,
  };
}

function goesTo(p: ModelPick, from: ModelPick, place: PickPlace): Fact | null {
  const to = recipient(p, place);
  const was = recipient(from, place);
  if (to.id === was.id) return null;
  if (to.here) return { text: '前面的对话留在那台设备上，不发到外面' };
  if (!to.says)
    return {
      strong: '不知道内容会发给谁',
      text: '，前面的对话和你贴过的内容都会发过去',
    };
  return {
    strong: `前面的对话会发给${led(to.says)}`,
    text: '，包括你贴过的内容',
  };
}

const actNames: Record<AgentAct, string> = {
  command: '运行命令',
  write: '改文件',
  write_temp: '在临时文件夹里写文件',
  read_outside: '读项目外的文件',
  web: '联网搜索',
  mcp: '调用 MCP 工具',
};

// facts is what changes when the agent of card to goes on for the one of card from.
function facts(
  from: AgentCard | undefined,
  to: AgentCard,
  mode: PermissionMode,
): Fact[] {
  const out: Fact[] = [
    { text: '对话、改过的文件、权限档位都留着' },
    { text: '临时同意过的命令会重新问你' },
  ];
  if (to.talks_only) out.push({ text: '它只能聊，不能改文件和运行命令' });
  else if (mode !== 'all') {
    const less = asks(from, mode).filter((a) => !asks(to, mode).includes(a));
    if (less.length)
      out.push({
        text: `它${less.map((a) => actNames[a]).join('、')}前不会先问你`,
      });
  }
  if (!to.opens_files)
    out.push({ text: '对话太长时，只带得过去要点和最近几段' });
  const lost = [
    from?.rewinds && !to.rewinds ? '回退' : '',
    from?.forks && !to.forks ? '分叉' : '',
  ].filter(Boolean);
  if (lost.length)
    out.push({ text: `用${amid(to.name!)}时不能${lost.join('和')}` });
  return out;
}

const no = (
  title: string,
  note: string,
  act?: Extract<Way, { go: 'no' }>['act'],
): Way => ({ go: 'no', title, note, ...(act ? { act } : {}) });

const ANOTHER = '可以用它另开任务。';

function toAgent(task: Task, p: ModelPick, place: PickPlace): Way {
  const host = place.hosts[0];
  const info = host?.info?.agents?.find((a) => a.kind === p.agent);
  const from = cardOf(host, task.agent);
  const to = info?.card;
  const now = from?.name ?? '它';
  if (bossy(task)) return no('总管不能中途换 Agent', ANOTHER);
  if (task.created_by) return no('分享来的任务不能中途换', ANOTHER);
  if (p.host || task.agent_device_id)
    return no('换到别的设备上的账号，要新开任务', '');
  if (!host?.info?.switches_agent)
    return no(
      `「${place.execName}」上的 Rift 要先更新`,
      '更新后才能中途换。现在可以用它另开任务。',
    );
  if (!takesOver(to)) return no('不能中途换成它', ANOTHER);
  if (!p.provider_id && info && !info.logged_in)
    return no(
      `这台设备上还没登录${led(to.name!)}`,
      '登录以后就能换。',
      'login',
    );
  if (task.status === 'running')
    return no(
      `${amid(now)}正在回答`.trimStart(),
      '等它答完，或者先让它停下，再换。',
      'stop',
    );
  if (task.status === 'waiting')
    return no(
      '有一件事在等你批准',
      `这是${amid(now)}问的，先处理完再换。`,
      'answer',
    );
  if (task.background_running)
    return no(
      `后台还有 ${task.background_running} 个命令在跑`,
      '换了它会被停掉。先停掉它，再换。',
      'background',
    );
  if (
    !to.talks_only &&
    task.permission_mode !== 'all' &&
    !(['command', 'write'] as const).every((a) =>
      asks(to, task.permission_mode).includes(a),
    )
  )
    return no(
      `${amid(to.name!)}做事前不会先问你`.trimStart(),
      '只有“完全放行”的任务能换成它。',
    );
  const goes = goesTo(p, taskPick(task), place);
  return {
    go: 'ask',
    title: `换成${amid(to.name!)}接着做？`,
    facts: [...(goes ? [goes] : []), ...facts(from, to, task.permission_mode)],
    agent: true,
  };
}

// wayTo is what choosing p for a task comes to; limits are those of its bosses. They come first, and are only about p:
// a task whose own model is outside can still be moved to one that is not.
export function wayTo(task: Task, p: ModelPick, place: PickPlace, limits: Category[] = []): Way {
  const off = barred(p, task, limits, place);
  if (off)
    return { go: 'no', title: off.short, note: off.note, category: off.category };
  const t = taskPick(task);
  if (p.agent !== t.agent) return toAgent(task, p, place);
  if (!p.provider_id !== !t.provider_id)
    return { go: 'no', note: '登录的账号和模型供应商之间切换，要新开任务' };
  if (!p.provider_id && p.host !== t.host)
    return { go: 'no', note: '换到别的设备上的账号，要新开任务' };
  if (!p.model && task.model)
    return { go: 'no', note: '对话中不能换回默认模型' };
  const goes = goesTo(p, t, place);
  if (!goes || !goes.strong) return { go: 'now' };
  const name = place.providers?.providers.find(
    (v) => v.provider.id === p.provider_id,
  )?.provider.name;
  return {
    go: 'ask',
    title: `换成「${name ?? '另一个供应商'}」？`,
    facts: [goes],
    agent: false,
  };
}

// lastSwitch is the event the agent there is now came in with; turns before it cannot be forked or gone back to.
export const lastSwitch = (events: Event[]): number =>
  events.findLast((e) => e.switched)?.seq ?? 0;

// others are the agents that could go on with a task instead of its own, for where it broke down. One all of whose models
// are outside the limits is none of them.
export function others(
  task: Task,
  place: PickPlace,
  limits: Category[] = [],
): AgentKind[] {
  const info = place.hosts[0]?.info;
  if (bossy(task) || task.created_by || !info?.switches_agent) return [];
  return (info.agents ?? [])
    .filter((a) => a.kind !== task.agent && takesOver(a.card))
    .map((a) => a.kind)
    .filter((agent) =>
      menuGroups(agent, place, undefined, null).some(
        (g) =>
          !g.host &&
          !barred(
            { agent, host: '', provider_id: g.provider_id, model: '', effort: '' },
            task,
            limits,
            place,
          ),
      ),
    );
}
