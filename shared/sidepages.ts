import { waitsFor } from './board';
import { type Boss, bossy, underBosses } from './bosses';
import type { BossRow, BossWork } from './bosswork';
import { placeKey, taskDir } from './sameproject';
import { isUnseen, type Seen, unreadOf } from './seen';
import { asksToGoOn, BOSSES, type Given, needsYou } from './sessionlist';
import type { DeviceTask } from './state';
import { type HereWork, inWorks, markOfWork } from './workview';

// The two pages of the task list (decision 0293): what the user began themselves, and the bosses with what they gave
// away. Where there is no boss there is only the first, and nothing to turn.
export type SidePage = 'tasks' | 'bosses';
export const sidePages: readonly (readonly [SidePage, string])[] = [
  ['tasks', '任务'],
  ['bosses', BOSSES],
];

// asSidePage takes the page that was stored, or the first one for anything else.
export const asSidePage = (stored: unknown): SidePage =>
  stored === 'bosses' ? 'bosses' : 'tasks';

export const otherPage = (p: SidePage): SidePage =>
  p === 'tasks' ? 'bosses' : 'tasks';

type Listed = Pick<Boss, 'key' | 'talks'> & {
  shown: Pick<BossWork, 'first' | 'rest'>;
};
const below = (b: Listed): BossRow[] => [...b.shown.first, ...b.shown.rest];

// pageOf is the page a task is found on: the bosses, the talks with them and what is listed below them on theirs, as are the
// works with all that is done in them. What a boss gave away that is no longer listed there is in its project, behind the
// line for such things.
export const pageOf = (
  t: DeviceTask,
  bosses: Listed[],
  works: HereWork[] = [],
): SidePage =>
  inWorks(works)(t) ||
  bosses.some(
    (b) =>
      b.key === t.key ||
      b.talks.some((x) => x.key === t.key) ||
      below(b).some((r) => r.task.key === t.key),
  )
    ? 'bosses'
    : 'tasks';

// allTold is whether every device that is there has told which tasks it has; marked has those that did, by device.
export const allTold = (
  order: string[],
  online: (device: string) => boolean,
  marked: Record<string, unknown>,
): boolean =>
  order.length > 0 &&
  order.filter(online).every((d) => marked[d] !== undefined);

// turnTo is the page to turn to for a task that was opened, undefined while that cannot be told: the boss that gave it
// away, or that it is a talk with, may be on a device that has yet to tell of it.
export function turnTo(
  t: DeviceTask,
  bosses: Listed[],
  told: boolean,
  // Read is whether the devices that keep works have told of them.
  works: { list: HereWork[]; read: boolean } = { list: [], read: true },
): SidePage | undefined {
  const page = pageOf(t, bosses, works.list);
  return page === 'bosses' ||
    (told && (works.read || !t.work)) ||
    !(bossy(t) || t.parent_task_id || t.work)
    ? page
    : undefined;
}

// What a page has for the user: something waits for them, or something ended that they have not looked at.
export type PageMark = 'you' | 'new';

export function pageMarks(p: {
  tasks: DeviceTask[];
  // With only what shows of them.
  bosses: (Listed & Pick<Boss, 'waiting' | 'task'>)[];
  works?: HereWork[];
  // The one device to show, if any.
  device?: string;
  me: string;
  online: (device: string) => boolean;
  seen?: Seen;
  // Projects not to show, by placeKey.
  hidden: ReadonlySet<string>;
}): Record<SidePage, PageMark | undefined> {
  const { bosses, works = [], me, online, seen } = p;
  const inside = inWorks(works);
  const mark = (you: boolean, fresh: boolean) =>
    you ? 'you' : fresh ? 'new' : undefined;
  const gave = underBosses(p.tasks);
  const own = p.tasks.filter(
    (t) =>
      !t.archived &&
      !bossy(t) &&
      (p.device === undefined || t.device === p.device) &&
      pageOf(t, bosses) === 'tasks' &&
      !inside(t),
  );
  return {
    tasks: mark(
      own.some((t) => needsYou(t, me, online) || asksToGoOn(t, me, online)),
      own.some(
        (t) =>
          // What a boss gave away was told by the boss.
          !gave.has(t.key) &&
          isUnseen(t, me, seen) &&
          (t.chat || !p.hidden.has(placeKey(t.device, taskDir(t)))),
      ),
    ),
    bosses: mark(
      bosses.some((b) => b.waiting > 0) ||
        works.some((w) => markOfWork(w) === 'you'),
      bosses.some(
        (b) =>
          [b.task, ...b.talks].some((t) => unreadOf(t, seen) > 0) ||
          below(b).some((r) => isUnseen(r.task, me, seen)),
      ) || works.some((w) => !!w.talkTask && unreadOf(w.talkTask, seen) > 0),
    ),
  };
}

export const markText: Record<PageMark, string> = {
  you: '有等你的',
  new: '有没看过的',
};

// aboutRows is what the lists of the bosses have about each task, by its key.
export const aboutRows = (
  bosses: { shown: Pick<BossWork, 'first' | 'rest' | 'past'> }[],
): Map<string, BossRow> =>
  new Map(
    bosses.flatMap((b) =>
      [...b.shown.first, ...b.shown.rest, ...b.shown.past].map(
        (r) => [r.task.key, r] as const,
      ),
    ),
  );

// yourAsk is what a row says that something waits for, where there is little room for it.
const short: Record<string, string> = {
  [waitsFor.look]: '等你看',
  [waitsFor.test]: '等你试',
};
export const yourAsk = (r: BossRow): string | undefined =>
  r.ask && (short[r.ask] ?? r.ask);

const failed = (t: DeviceTask, about?: BossRow) =>
  t.status === 'error' && about?.stage !== 'over';

export const givenText = (g: Given): string => `总管派的 ${g.tasks.length} 件`;

// givenLine is what the folded line of a group says of what bosses gave away in it: it hides nothing the user has to see to.
export function givenLine(
  g: Given,
  p: {
    about: Map<string, BossRow>;
    me: string;
    online: (device: string) => boolean;
  },
): { text: string; failed: string; yours: boolean } {
  const n = g.tasks.filter((t) => failed(t, p.about.get(t.key))).length;
  return {
    text: givenText(g),
    failed: n ? `${n} 件出错` : '',
    yours: g.tasks.some(
      (t) =>
        t.status !== 'error' &&
        (p.about.get(t.key)?.yours || needsYou(t, p.me, p.online)),
    ),
  };
}

// givenNote is what a row there says where its own state says too little; doing is what its agent says it is at.
export function givenNote(
  t: DeviceTask,
  about: BossRow | undefined,
  doing: string,
): string | undefined {
  if (t.status === 'running') return doing || undefined;
  if (t.status !== 'idle' && t.status !== 'interrupted') return undefined;
  return (
    (about && yourAsk(about)) ??
    (about?.stage === 'over' ? '做好了' : undefined)
  );
}
