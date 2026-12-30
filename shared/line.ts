import {
  ALL,
  type Boards,
  counted,
  type Place,
  placeOf,
  taskPlaces,
  type Thing,
} from './board';
import type { DeviceCategories } from './bosses';
import { clockTime } from './format';
import type { IconName } from './icons';
import type { Note } from './notify';
import type { DeviceTask } from './state';
import { Told } from './told';
import type { BossHands, Category, HandTask, QueueStop, Todo } from './types';

// What waits in line until there is room for more at a time, and why nothing begins (decision 0270). Only the device a
// boss lives on counts that; one from before does not, and then nothing here shows.

// isLined is whether t begins by itself once it is its turn; what is major waits for a yes instead.
export const isLined = (t: Todo): boolean =>
  t.state === 'next' && !!t.queue && !t.queue.off && t.wait !== 'major';

// lineText is what riftd has something in the line say where nothing else is written about it.
export const lineText = '在排队，有空位自动开始';
const stuckText = '还没开始，过一会儿再试：';

// forOthers is whether text is only for clients that know of no line: the others say so themselves, reason and all.
export const forOthers = (text: string | undefined): boolean =>
  text === lineText || !!text?.startsWith(stuckText);

const lineOf = (t: Todo) => t.queue?.start.caller.category_id ?? '';

export const lineOrder = (a: Todo, b: Todo): number =>
  lineOf(a).localeCompare(lineOf(b)) ||
  (a.queue?.at ?? 0) - (b.queue?.at ?? 0) ||
  (a.id < b.id ? -1 : 1);

// lineNote is where it stands in the line, or why it could not begin when its turn came.
export function lineNote(t: Todo): string {
  if (t.queue?.stuck) return t.queue.stuck;
  const ahead = t.queue?.ahead ?? 0;
  return ahead ? `前面还有 ${ahead} 件` : '下一个开始';
}

// Hands is how much one boss has at work, and what it takes to say so.
export type Hands = BossHands & {
  device: string;
  name: string;
  category?: Category;
};

// handsIn are those of the bosses that are looked at, as far as the devices they live on are there and count it.
export const handsIn = (p: {
  boards: Boards;
  categories: DeviceCategories;
  online: (device: string) => boolean;
  tab: string;
}): Hands[] =>
  Object.entries(p.boards).flatMap(([device, list]) =>
    (p.online(device) ? (list?.hands ?? []) : []).flatMap((h) => {
      const category = p.categories[device]?.find(
        (c) => c.id === h.category_id,
      );
      const name = category?.ways.name ?? '';
      return category && !category.off && (p.tab === ALL || p.tab === name)
        ? [{ ...h, device, name, category }]
        : [];
    }),
  );

// handsOf is that of one boss.
export function handsOf(
  boards: Boards,
  device: string,
  category: Category | undefined,
  online: (device: string) => boolean,
): Hands | undefined {
  const h =
    online(device) && category
      ? boards[device]?.hands?.find((h) => h.category_id === category.id)
      : undefined;
  return h && category && { ...h, device, name: category.ways.name, category };
}

// What has nothing to do is left out where several are looked at together.
const inUse = (all: Hands[]): Hands[] => {
  const some = all.filter((h) => h.busy.length || h.waiting);
  return all.length > 1 && some.length ? some : all;
};

export const isFull = (h: BossHands): boolean => h.busy.length >= h.limit;
export const share = (h: BossHands): string => `${h.busy.length} / ${h.limit}`;

// holds is whether a stop keeps t from beginning: an account with nothing left is no matter to what goes elsewhere.
export function holds(s: QueueStop, t: Todo, category?: Category): boolean {
  if (s.why !== 'spent') return true;
  const { caller, request } = t.queue?.start ?? {};
  const agent = request?.agent || category?.ways.worker || caller?.agent;
  return agent === s.agent && !(agent === caller?.agent && caller?.provider_id);
}

const ofHands = (h: Hands) => (t: Thing) =>
  t.device === h.device && lineOf(t) === h.category_id;

const held = (h: Hands | undefined, t: Todo) =>
  h?.stops?.find((s) => holds(s, t, h.category));

// waitsAs is lineNote with what is known of why nothing begins.
export function waitsAs(t: Thing, all: Hands[]): string {
  const h = all.find((x) => ofHands(x)(t));
  return !t.queue?.stuck && !t.queue?.ahead && held(h, t)
    ? '等你点「接着开始」'
    : lineNote(t);
}

// columnHead is what stands beside the name of a column: how much is in it, and what that means.
export function columnHead(
  place: Place,
  cols: Record<Place, Thing[]>,
  all: Hands[],
  // What is next begins by itself in some other way.
  autos = false,
): { count: string; note?: string } {
  const n = counted(cols[place]).length;
  // Nobody knows how many there are on devices that are away.
  const count = n || !cols[place].length ? `${n}` : '';
  if (place === 'now' && all.length) {
    all = inUse(all);
    // Such as what a task the user made by themselves is at.
    const busy = new Set(all.flatMap((h) => h.busy.map((x) => x.task_id)));
    const free = counted(cols.now).filter(
      (t) => t.task_id && !busy.has(t.task_id),
    );
    const [one] = all;
    const note = [
      all.length > 1
        ? all.map((h) => `${h.name} ${share(h)}`).join('，')
        : isFull(one) && '满了',
      free.length > 0 && `另有 ${free.length} 件不占位置`,
    ]
      .filter(Boolean)
      .join('，');
    return {
      count:
        all.length > 1
          ? `${all.reduce((n, h) => n + h.busy.length, 0)}`
          : share(one),
      ...(note ? { note } : {}),
    };
  }
  if (place === 'lined') {
    const lined = counted(cols.lined);
    const lines = all.filter((h) => lined.some(ofHands(h)));
    if (!lines.length) return { count };
    if (
      lined.every((t) =>
        held(
          lines.find((h) => ofHands(h)(t)),
          t,
        ),
      )
    )
      return { count, note: '先停着' };
    const waits = lines.find((h) => (h.asking ?? 0) >= h.limit && !isFull(h));
    return {
      count,
      note: waits
        ? `有 ${waits.asking} 件等你处理，先不开新的`
        : '有空位自动开始',
    };
  }
  if (place === 'next' && all.length)
    return { count, note: autos ? '还没排' : '还没排，不会自己开始' };
  return { count };
}

// lineSum is what the line over the board says of it; nothing where no device counts it.
export function lineSum(
  all: Hands[],
): { going: string; stopped: boolean } | undefined {
  if (!all.length) return undefined;
  const stopped = all.some((h) => stopsOf(h).length > 0);
  all = inUse(all);
  const n = all.reduce((n, h) => n + h.busy.length, 0);
  return {
    going:
      all.length === 1 && isFull(all[0])
        ? `同时 ${share(all[0])} 件在做`
        : n
          ? `${n} 件在做`
          : '',
    stopped,
  };
}

export type Extra = HandTask & {
  device: string;
  note: string;
  // What of that says on which device it is, or ''.
  where: string;
};

// offBoard is what is at work and takes a place though the board has nothing about it among what goes on, such as merging.
export function offBoard(
  all: Hands[],
  boards: Boards,
  deviceName: (device: string) => string,
): Extra[] {
  const places = taskPlaces(boards);
  return all.flatMap((h) =>
    h.busy
      .filter((x) => {
        const t = places.get(x.task_id);
        return !t || !['you', 'now', 'finished'].includes(placeOf(t));
      })
      .map((x) => {
        const where = x.device_id ? `在「${deviceName(x.device_id)}」上` : '';
        return {
          ...x,
          device: x.device_id || h.device,
          where,
          note: [where, '不用你管', '也占一个位置'].filter(Boolean).join('，'),
        };
      }),
  );
}

// stopsOf are the stops there is a card for. What the user stopped is no news while nothing waits.
export const stopsOf = (h: Hands): QueueStop[] =>
  (h.stops ?? []).filter((s) => s.why !== 'user' || !!h.waiting);

const agentsName = { 'claude-code': 'Claude', agy: 'Antigravity' } as const;

export type StopText = { title: string; text: string };

const stopWhy = (s: QueueStop): string =>
  s.why === 'spent'
    ? `${s.agent ? agentsName[s.agent] : '账号'} 的额度用完`
    : `连着 ${s.tasks?.length ?? 2} 件一开始就出错`;

function whenBack(s: QueueStop, now: Date): string {
  if (s.until && Date.parse(s.until) <= now.getTime())
    return '应该已经恢复了。';
  const day = (d: Date) => d.toDateString();
  const at = new Date(s.until ?? '');
  const next = new Date(now);
  next.setDate(now.getDate() + 1);
  const clock = clockTime(s.until ?? '', at);
  if (clock)
    return `大约 ${day(at) === day(now) ? clock : day(at) === day(next) ? `明天 ${clock}` : `${at.getMonth() + 1}月${at.getDate()}日 ${clock}`} 恢复。`;
  return s.resets ? `它说的恢复时间是 ${s.resets}。` : '';
}

// stopText is what the card says that stands above all else while a line is stopped.
export function stopText(
  s: QueueStop,
  h: Hands,
  lined: Thing[],
  now: Date,
): StopText {
  const mine = lined.filter(ofHands(h));
  const n = mine.filter((t) => holds(s, t, h.category)).length;
  const rest =
    n === mine.length
      ? '在做的不受影响。'
      : '在做的和用别的 Agent 的不受影响。';
  const keeps = n ? `${n} 件还排着，要求都在。` : '现在没有在排队的。';
  if (s.why === 'user')
    return { title: '你让排队先停着', text: `${keeps}${rest}` };
  const title = `排队先停下了：${stopWhy(s)}`;
  if (s.why === 'spent')
    return { title, text: `${whenBack(s, now)}${keeps}${rest}` };
  const names = (s.tasks ?? []).map((t) => `「${t.title}」`).join('和');
  return {
    title,
    text: `${names}${(s.tasks?.length ?? 0) > 1 ? '都' : ''}没能开始。先看原因，再接着排。`,
  };
}

export type LineAct = 'start' | 'first' | 'down' | 'off' | 'later';
export type LineChoice = {
  act: LineAct;
  label: string;
  icon: IconName;
  // What comes of it, and the same in a few words.
  note?: string;
  hint?: string;
  // It is of another kind than the one before.
  apart?: boolean;
};

// lineActs is what the user can do with something in the line; all is what is shown there, in order.
export function lineActs(t: Thing, lined: Thing[], all: Hands[]): LineChoice[] {
  const line = lined.filter(
    (x) => x.device === t.device && lineOf(x) === lineOf(t),
  );
  const at = line.findIndex((x) => x.id === t.id);
  const n = all.find((h) => ofHands(h)(t))?.busy.length;
  const more = n === undefined ? undefined : n + 1;
  return [
    {
      act: 'start',
      label: '现在就做',
      icon: 'play',
      ...(more
        ? {
            note: `不等空位，会变成同时 ${more} 件`,
            hint: `会变成 ${more} 件`,
          }
        : { note: '不等空位' }),
    },
    ...(at > 0
      ? [
          {
            act: 'first' as const,
            label: '排到最前',
            icon: 'up' as const,
            apart: true,
          },
        ]
      : []),
    ...(at < line.length - 1
      ? [
          {
            act: 'down' as const,
            label: '往后挪一个',
            icon: 'down' as const,
            apart: at <= 0,
          },
        ]
      : []),
    {
      act: 'off',
      label: '取消排队',
      icon: 'close',
      note: '回到「接下来」，要求还留着',
      apart: true,
    },
    { act: 'later', label: '暂时不做', icon: 'square' },
  ];
}

// askedBy is who wrote what is to be done.
export const askedBy = (t: Thing): string =>
  t.queue?.start.caller.title || t.added_by?.title || '总管';

// lineSteps is where something in the line stands, for its own page.
export function lineSteps(
  t: Thing,
  lined: Thing[],
  all: Hands[],
  now: Date,
): { who: string; sent: string; at: string; bad: boolean; next: string } {
  const h = all.find((x) => ofHands(x)(t));
  const who = h?.name || askedBy(t);
  const line = lined.filter(
    (x) =>
      x.device === t.device &&
      lineOf(x) === lineOf(t) &&
      !x.queue?.stuck &&
      lineOrder(x, t) < 0,
  );
  const names = line.map((x) => `「${x.title}」`);
  const { stuck, unsure } = t.queue ?? {};
  return {
    who,
    sent: `${who} ${clockTime(t.queue?.queued_at ?? '', now)} 派出，要求已经留好`,
    at: stuck
      ? stuck
      : names.length
        ? `排在第 ${names.length + 1} 个，前面还有${names.length > 2 ? `${names[0]}等 ${names.length} 件` : names.join('')}`
        : '下一个就是它',
    bad: !!stuck,
    next: unsure
      ? ''
      : stuck
        ? '过一会儿会再试，后面的照常开始'
        : held(h, t)
          ? '先停着，等你点「接着开始」'
          : '有空位就自动开始，不用你点',
  };
}

export const lineAway = (device: string): string =>
  `「${device}」离线，连上后再排`;

// StopNews tells of each time a line stopped by itself once, also over a restart of this client. riftd leaves that out
// while the user is not to be disturbed.
export class StopNews {
  private told: Told;

  constructor(store: ConstructorParameters<typeof Told>[0]) {
    this.told = new Told(store, 'rift.notify.stops');
  }

  // see returns the notification for the boss t, or null when it is not news.
  see(t: DeviceTask): Note | null {
    const s = t.line_stop;
    if (!s || !this.told.first(`${t.device} ${t.id} ${s.at ?? ''}`))
      return null;
    return {
      key: t.key,
      tag: `${t.key}#line`,
      title: '排队先停下了',
      body: `${stopWhy(s)}。打开 Rift ${s.why === 'spent' ? '可以接着开始' : '看看原因'}`,
    };
  }
}
