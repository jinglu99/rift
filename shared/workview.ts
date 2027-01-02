import {
  type Boards,
  haltText,
  placeOf,
  type Thing,
  things,
  waitOf,
  waitsFor,
  waitText,
  whyNotBegun,
} from './board';
import type { DeviceCategories } from './bosses';
import { type BossWork, moreText } from './bosswork';
import { remindsOf } from './cutoff';
import { ownMachines } from './devices';
import type { SeenWorks } from './lastworks';
import { type DeviceTask, dirName, taskKey } from './state';
import type {
  Device,
  PlaceWait,
  TaskWait,
  TodoColumn,
  Work,
  WorkFate,
  WorkHow,
  WorkNote,
  WorkPlace,
  WorkRef,
  WorkTask,
} from './types';
import { waitNow } from './waits';
import {
  joined,
  partOfTask,
  partOfTodo,
  standOf,
  type WorkPart,
} from './works';

// What both clients say of works, and in which order (decision 0296).

type Online = (device: string) => boolean;

// One task of a work, or what is to become one, with what is known of it here.
export type WorkPiece = WorkTask & {
  key: string;
  task?: DeviceTask;
  thing?: Thing;
  // How it stands; missing when that is not known here.
  part?: WorkPart;
  // The board of its device has it no more: it was done or dropped a while ago, and only that device knows which.
  gone?: boolean;
};

// What the conversation of a work itself needs of the user.
export type TalkCall = { look: 'asks' | 'bad' | 'still'; text: string };

export type HereWork = Work & {
  // The device that keeps it ('' is this one), and its key across devices.
  device: string;
  key: string;
  // That device is away.
  away: boolean;
  pieces: WorkPiece[];
  // The conversation with the boss, as far as it is here.
  talkTask?: DeviceTask;
  calls?: TalkCall;
};

// placeCalled is the id of the place that is meant where only what the boss called it is known, as on a device that does not
// keep the work: its id, its name or the path of its project. internal/works/works.go has the same.
function placeCalled(w: Work, name: string): string {
  const said = name.trim().replace(/^「|」$/g, '');
  const low = said.toLowerCase();
  const p =
    w.places.find((p) => p.id === said || p.project === said) ??
    w.places.find((p) => p.name === said) ??
    w.places.find(
      (p) =>
        p.name.toLowerCase() === low ||
        dirName(p.project).toLowerCase() === low,
    );
  return p?.id ?? name;
}

// callOf is what a conversation needs of the user, while they can do something about it.
function callOf(
  t: DeviceTask | undefined,
  online: Online,
): TalkCall | undefined {
  if (!t || t.archived || !online(t.device)) return undefined;
  if (t.status === 'waiting')
    return { look: 'asks', text: '对话里有一步要你批准' };
  if (remindsOf(t)) return { look: 'still', text: '对话断开了，没做完' };
  return t.status === 'error'
    ? { look: 'bad', text: '对话出错停下了' }
    : undefined;
}

// partHere is how something of a work stands that the board does not have: by its task alone only where that leaves no
// doubt, as one that came to rest may be over, and else by what the device that keeps the work names.
function partHere(
  w: Work,
  t: WorkTask,
  task: DeviceTask | undefined,
  gone: boolean,
  live: boolean,
): WorkPart | undefined {
  const own = task && partOfTask(task);
  if (!t.todo_id) return own;
  const { column, wait, task_ids, todo_ids } = w.stand;
  if (
    live &&
    column === 'you' &&
    wait !== 'test' &&
    (todo_ids?.includes(t.todo_id) ||
      (!!t.task_id && task_ids?.includes(t.task_id)))
  )
    return {
      task_id: t.task_id,
      todo_id: t.todo_id,
      column,
      wait: own?.column === 'you' ? own.wait : wait,
    };
  return !gone && (task?.status === 'running' || task?.status === 'waiting')
    ? own
    : undefined;
}

// standHere is where a work stands by what its device said, the boards and the tasks. While all of it is here they know
// best, as they come by themselves with each change; of what is not, that device does. What it said before it could not
// be asked any more goes for nothing else.
function standHere(
  w: Work,
  p: { live: boolean; away: boolean; its: WorkPiece[]; more: WorkPiece[] },
): Work['stand'] {
  const { live, its, more } = p;
  const parts = (of: WorkPiece[]) => of.flatMap((x) => x.part ?? []);
  if (w.archived_at) return w.stand;
  const all = standOf(!!w.ended_at, parts([...its, ...more]));
  if (!p.away) {
    if (live && its.every((x) => x.part && !x.thing?.off)) return all;
    if (!live && its.every((x) => (x.part || x.gone) && !x.thing?.off))
      return standOf(!!w.ended_at, [
        ...parts([...its, ...more]),
        ...its.flatMap((x) =>
          x.gone ? { todo_id: x.todo_id, column: 'done' as const } : [],
        ),
      ]);
    if (!live && all.column === 'you' && all.wait !== 'test') return all;
  }
  return more.length
    ? joined(w.stand, standOf(!!w.ended_at, parts(more)))
    : w.stand;
}

// worksHere are the works of all devices, the one something happened in last at the top. What waits for room is only on the
// board of the boss's device, and what began since a device was asked is among the tasks, so both are added here.
export function worksHere(p: {
  seen: SeenWorks;
  boards: Boards;
  tasks: DeviceTask[];
  online: Online;
}): HereWork[] {
  if (Object.values(p.seen).every((x) => x.list.works.length === 0)) return [];
  const byId = new Map(p.tasks.map((t) => [t.id, t]));
  const all = things(p.boards);
  const onBoard = new Map<string, Thing>();
  for (const t of all) if (!onBoard.has(t.id) || !t.off) onBoard.set(t.id, t);
  const tasksOf = new Map<string, DeviceTask[]>();
  for (const t of p.tasks)
    if (t.work && !t.work.talk && !t.archived)
      tasksOf.set(t.work.id, [...(tasksOf.get(t.work.id) ?? []), t]);
  const newest = (a: Work, b: Work) =>
    Date.parse(b.active_at) - Date.parse(a.active_at) || (a.id < b.id ? -1 : 1);
  return Object.entries(p.seen)
    .flatMap(([device, { list, live }]) =>
      list.works.map((w): HereWork => {
        const away = !p.online(device);
        const board = p.boards[device];
        const has = new Set(w.tasks.flatMap((t) => t.todo_id ?? []));
        const lined = all.filter(
          (t) =>
            t.work?.id === w.id &&
            !t.work.talk &&
            !has.has(t.id) &&
            !w.tasks.some((x) => x.task_id && x.task_id === t.task_id),
        );
        const known = new Set(
          [...w.tasks, ...lined].flatMap((t) => t.task_id ?? []),
        );
        const piece = (t: WorkTask): WorkPiece => {
          const thing = t.todo_id ? onBoard.get(t.todo_id) : undefined;
          const gone = !!t.todo_id && !thing && !!board && !board.off;
          const id = t.task_id ?? thing?.task_id;
          const task = id ? byId.get(id) : undefined;
          return {
            ...t,
            title: thing?.title || t.title || task?.title || '',
            key: task?.key ?? thing?.key ?? t.task_id ?? t.todo_id ?? '',
            task,
            thing,
            part: thing
              ? partOfTodo(thing)
              : partHere(w, t, task, gone, live && !away),
            ...(gone ? { gone } : {}),
          };
        };
        const its = w.tasks.map(piece);
        const more = [
          ...lined.map((t) => ({
            task_id: t.task_id,
            todo_id: t.id,
            title: t.title,
            changes: t.work?.changes ?? [],
          })),
          ...(w.archived_at ? [] : (tasksOf.get(w.id) ?? []))
            .filter((t) => !known.has(t.id))
            .map((t) => ({
              task_id: t.id,
              title: t.title,
              changes: t.work?.changes ?? [],
            })),
        ].map((t) =>
          piece({ ...t, changes: t.changes.map((c) => placeCalled(w, c)) }),
        );
        const talkTask = byId.get(w.talk.task_id);
        const calls = w.archived_at ? undefined : callOf(talkTask, p.online);
        return {
          ...w,
          device,
          key: taskKey(device, w.id),
          away,
          pieces: [...its, ...more].filter((x) => !x.part?.dropped),
          talkTask,
          ...(calls ? { calls } : {}),
          stand: standHere(w, { live, away, its, more }),
        };
      }),
    )
    .sort(newest);
}

// inWorks is whether a task is one of these works', or the conversation of one: it is listed there and nowhere else.
export function inWorks(
  works: HereWork[],
): (t: { id: string; work?: WorkRef }) => boolean {
  const ids = new Set(works.map((w) => w.id));
  const tasks = new Set(
    works.flatMap((w) => [
      w.talk.task_id,
      ...w.pieces.flatMap((p) => p.task_id ?? []),
    ]),
  );
  return (t) => tasks.has(t.id) || (!!t.work && ids.has(t.work.id));
}

// A task, or what is on the board by the id of its task, as far as it takes to tell where it is listed.
type Listed = { id: string; device: string; work?: WorkRef };

// standsApart is whether a task is in no list of its boss: also one of a work that is not here yet, or was put away by now,
// which is in its project. One whose work cannot be known of (lost, in lastworks.ts) is listed there, so that it is
// somewhere.
export function standsApart(
  works: HereWork[],
  lost: (t: Listed) => boolean = () => false,
): (t: Listed) => boolean {
  const has = inWorks(works);
  return (t) => has(t) || (!!t.work && !lost(t));
}

// busyInWorks is how much of what a boss has at work is done in works.
export const busyInWorks = (w: BossWork, works: HereWork[]): number => {
  const has = inWorks(works);
  return (w.hands?.busy ?? []).filter((x) => has({ id: x.task_id })).length;
};

// boardsApart are the boards without what stands with its work.
export const boardsApart = (
  boards: Boards,
  apart: (t: Listed) => boolean = (t) => !!t.work,
): Boards =>
  things(boards).some((t) => t.work)
    ? Object.fromEntries(
        Object.entries(boards).map(([d, list]) => [
          d,
          list && {
            ...list,
            todos: (list.todos ?? []).filter(
              (t) =>
                !t.work ||
                !apart({ id: t.task_id ?? '', device: d, work: t.work }),
            ),
          },
        ]),
      )
    : boards;

// workOf is the work a task belongs to or is the conversation of.
export const workOf = (
  works: HereWork[],
  t: { id: string; work?: WorkRef } | undefined,
): HereWork | undefined =>
  t && works.find((w) => w.id === t.work?.id || w.talk.task_id === t.id);

// talkOf is the work whose conversation that is.
export const talkOf = (
  works: HereWork[],
  t: { id: string } | undefined,
): HereWork | undefined => t && works.find((w) => w.talk.task_id === t.id);

// worksOn are those something of which is on that device.
export const worksOn = (
  works: HereWork[],
  device: string | undefined,
): HereWork[] =>
  device === undefined
    ? works
    : works.filter(
        (w) =>
          w.device === device ||
          w.talkTask?.device === device ||
          w.pieces.some((p) => p.task?.device === device),
      );

export type WorkBoss = {
  name: string;
  // The user has given it up: the work stays to be looked at.
  off: boolean;
};

export function bossOfWork(
  w: Pick<Work, 'category_id'>,
  categories: DeviceCategories,
): WorkBoss {
  const lists = Object.values(categories).filter((l) => !!l?.length);
  const c = lists.flatMap((l) => l ?? []).find((c) => c.id === w.category_id);
  return {
    name: c?.ways.name || '总管',
    off: c ? !!c.off : lists.length > 0,
  };
}

// What a row of a work looks like: it asks, failed, was stopped, goes on, only waits for a command, has yet to begin, is
// through, or is on a device that is away.
export type PieceLook =
  | 'asks'
  | 'bad'
  | 'still'
  | 'goes'
  | 'waits'
  | 'lined'
  | 'done'
  | 'away';

export type PieceRow = {
  key: string;
  piece: WorkPiece;
  name: string;
  look: PieceLook;
  // What there is to say of it, in a line of its own.
  note?: string;
  // In a word at the end of its line, and that in full.
  aside?: string;
  hint?: string;
  wait?: TaskWait;
  // It does not get on by itself: it waits for one that stands still half way, its agent says it is stuck, or it could not
  // begin.
  stuck?: 'held' | 'blocked' | 'failed';
  // Where the user sees to it: in its conversation, or on the board, where that has the answer or there is no task yet.
  opens?: 'task' | 'thing';
  // Where they can also say that it is not to be done: on the board, or by putting away a task that is not there.
  settles?: 'board' | 'archive';
  place?: WorkPlace;
};

// waitsText says what something waits for that is to change a folder another task is changing.
export const waitsText = (w: PlaceWait): string =>
  w.halfway
    ? `「${w.title}」停在半路，处理好它才轮到`
    : `在等「${w.title}」改完 ${w.place}，它一停就开始`;

// heldText is the same for what the user said to a task.
export const heldText = (w: PlaceWait): string =>
  w.halfway
    ? `「${w.title}」停在半路，还占着 ${w.place}，处理好它就发`
    : `在等「${w.title}」改完 ${w.place}，它一停就发`;

// keepsOthers is whether others wait for a folder that a task has and stands still with.
export const keepsOthers = (t: DeviceTask | undefined): number =>
  (t?.holds?.halfway && t.holds.waiting) || 0;

// What is said of ways to be through with a task that holds up its work.
export const settleText = {
  board: { label: '去任务板处理', hint: '可以接着做、暂时不做，或者不做了' },
  archive: {
    label: '不要它了',
    hint: '归档它，工作就不再等它。对话还在，随时能取消归档',
  },
};

export const LET_OTHERS = '让别的先做';

// keepsText says so of a task, and what comes of letting them go first.
export const keepsText = (t: DeviceTask): string =>
  `${
    t.status === 'waiting'
      ? '在等你批准'
      : t.status === 'error'
        ? '出错停下了'
        : '停在半路'
  }，后面有 ${keepsOthers(t)} 个任务等它。${LET_OTHERS}会先停下它`;

const atWork = (l: PieceLook) => l === 'goes' || l === 'waits' || l === 'away';
const yours = (l: PieceLook) => l === 'asks' || l === 'bad' || l === 'still';

// warns is whether the user should know of it although it does not wait for them.
const warns = (r: PieceRow) => r.stuck === 'blocked' || r.stuck === 'failed';

// What the board asks about a thing, and the conversation of its task knows nothing of.
const onBoardOnly = (t: Thing | undefined): boolean =>
  !!t && ['replaced', 'remind', 'major'].includes(waitOf(t));

export const pieceRows = (w: HereWork, online: Online): PieceRow[] =>
  rowsOf(w, online).map((r) => {
    const { task, thing } = r.piece;
    return {
      ...r,
      ...(task && !(r.look === 'asks' && onBoardOnly(thing))
        ? { opens: 'task' as const }
        : thing
          ? { opens: 'thing' as const }
          : {}),
      ...(thing && !thing.off && (yours(r.look) || warns(r))
        ? { settles: 'board' as const }
        : task && !r.piece.todo_id && (r.look === 'bad' || r.look === 'still')
          ? { settles: 'archive' as const }
          : {}),
    };
  });

function rowsOf(w: HereWork, online: Online): PieceRow[] {
  return w.pieces.map((p): PieceRow => {
    const { task: t, thing, part } = p;
    const base = {
      key: p.key,
      piece: p,
      name: p.title,
      place: w.places.find((x) => x.id === p.changes[0]),
    };
    const over =
      !part ||
      part.column === 'done' ||
      part.column === 'finished' ||
      (part.column === 'you' &&
        part.wait === 'test' &&
        !thing?.decide &&
        !thing?.replace_ask);
    if (w.away || (t ? !online(t.device) : thing?.off))
      return over
        ? { ...base, look: 'done' }
        : { ...base, look: 'away', aside: '离线' };
    if (part?.column === 'you' && !over) {
      if (part.wait !== 'stopped' || thing?.replace_ask)
        return {
          ...base,
          look: 'asks',
          note:
            (thing ? waitText(thing) : waitsFor[part.wait ?? 'ask']) ??
            '等你处理',
        };
      const bad = t?.status === 'error' || thing?.halt?.why === 'error';
      return bad
        ? { ...base, look: 'bad', note: t?.last_error || '出错停下了' }
        : { ...base, look: 'still', note: haltText(thing?.halt) };
    }
    const held = t?.waits_for ?? thing?.waits_for;
    if (held && part?.column !== 'now')
      return held.halfway
        ? { ...base, look: 'lined', note: waitsText(held), stuck: 'held' }
        : {
            ...base,
            look: 'lined',
            aside: '等上一个',
            hint: waitsText(held),
          };
    if (over)
      return { ...base, look: 'done', ...(p.gone ? { aside: '已结束' } : {}) };
    if (part.column === 'later')
      return { ...base, look: 'lined', aside: '暂时不做' };
    if (part.column === 'next') {
      const why = thing && whyNotBegun(thing);
      return why
        ? { ...base, look: 'lined', note: why, stuck: 'failed' }
        : { ...base, look: 'lined', aside: '在排队' };
    }
    const wait = waitNow(t, online);
    return {
      ...base,
      look: wait ? 'waits' : 'goes',
      ...(wait ? { wait } : {}),
      ...(thing?.card?.blocked
        ? { note: `卡住了：${thing.card.blocked}`, stuck: 'blocked' as const }
        : {}),
    };
  });
}

// How many of something show before the rest is behind a line.
export const WORK_FIRST = 3;
export const WORKS_FIRST = 5;

// Fold is a line for some of them. Of a single one nothing is folded: it shows as it is, in that place.
export type Fold<R> = { look?: PieceLook; text: string; rows: R[] };

// foldPieces is what shows of the tasks of a work: what the user has to see to always, then what goes on; what is through
// or has yet to begin takes a line for all of it. Up to three show as they are.
export function foldPieces(rows: PieceRow[]): {
  shown: PieceRow[];
  folds: Fold<PieceRow>[];
} {
  const see = rows.filter((r) => yours(r.look) || r.stuck);
  const rest = rows.filter((r) => !see.includes(r));
  const over = rows.length > 1 && rows.every((r) => r.look === 'done');
  if (rows.length <= WORK_FIRST && !over)
    return { shown: [...see, ...rest], folds: [] };
  const goes = rest.filter((r) => atWork(r.look));
  const first = goes.slice(0, Math.max(0, WORK_FIRST - see.length));
  const shown = [...see, ...first];
  const folds: Fold<PieceRow>[] = [];
  const fold = (
    look: PieceLook,
    rows: PieceRow[],
    text: (n: number) => string,
  ) => {
    if (rows.length) folds.push({ look, text: text(rows.length), rows });
  };
  fold('goes', goes.slice(first.length), (n) =>
    first.length ? `还有 ${n} 个在做` : `${n} 个在做`,
  );
  const lined = rest.filter((r) => r.look === 'lined');
  fold('lined', lined, (n) =>
    lined.every((r) => r.hint)
      ? `${n} 个在排队，前一个做完自动开始`
      : `${n} 个还没开始`,
  );
  fold(
    'done',
    rest.filter((r) => r.look === 'done'),
    (n) => (over ? `${n} 个都做好了` : `${n} 个做好了`),
  );
  return { shown, folds };
}

const howText: Partial<Record<WorkHow, { name: string; tag: string }>> = {
  copy: { name: '单独改', tag: 'worktree' },
  look: { name: '只看', tag: '软链' },
  direct: { name: '直接改原文件夹', tag: '软链' },
};
// howOf is how a work has a project; a later version may have ways this one does not know.
export const howOf = (p: Pick<WorkPlace, 'how'>) =>
  howText[p.how] ?? { name: '更新 Rift 才看得懂的用法', tag: p.how };

// howNote is what a change in such a folder comes to.
export const howNote = (p: Pick<WorkPlace, 'how'>): string =>
  p.how === 'copy'
    ? '几个任务共用这一份，一次只有一个在改。'
    : p.how === 'direct'
      ? '改了马上生效。'
      : '';

export type PlaceRow = {
  place: WorkPlace;
  note: string;
  bad?: boolean;
  // What is the matter with the folder, in full.
  why?: string;
  // Its tasks, and the one to look at what was changed there.
  rows: PieceRow[];
  last?: DeviceTask;
};

const stateText = {
  away: '磁盘没接上',
  gone: '文件夹不在了',
  lost: '找不到原来的项目',
} as const;

// placeRows is how each folder of a work stands.
export function placeRows(w: HereWork, rows: PieceRow[]): PlaceRow[] {
  return w.places.map((place): PlaceRow => {
    const its = rows.filter((r) => r.piece.changes.includes(place.id));
    const count = (is: (r: PieceRow) => boolean) => its.filter(is).length;
    const base = {
      place,
      rows: its,
      last: (
        its.findLast((r) => r.piece.task?.id === place.task_id) ??
        its.findLast((r) => r.piece.task)
      )?.piece.task,
    };
    if (place.state)
      return {
        ...base,
        note: stateText[place.state] ?? place.why ?? '',
        bad: true,
        why: place.why,
      };
    if (place.how === 'look') return { ...base, note: howOf(place).name };
    if (count((r) => r.look === 'bad'))
      return { ...base, note: '出错停下了', bad: true };
    if (count((r) => r.look === 'asks')) return { ...base, note: '等你处理' };
    if (count((r) => r.look === 'still')) return { ...base, note: '停下了' };
    const warn = its.find(warns)?.stuck;
    if (warn)
      return {
        ...base,
        note: warn === 'blocked' ? '有任务卡住了' : '有任务没能开始',
      };
    const goes = count((r) => atWork(r.look));
    const lined = count((r) => r.look === 'lined');
    if (goes)
      return {
        ...base,
        note: `${goes} 个任务在改${lined ? `，${lined} 个在等` : ''}`,
      };
    if (lined) return { ...base, note: `${lined} 个任务在排队` };
    return {
      ...base,
      note: place.merged_at ? '合进项目了' : its.length ? '改好了' : '还没开始',
    };
  });
}

// foldPlaces shows those that are wrong, then those at work, first many of them; the others take one line.
export function foldPlaces(
  rows: PlaceRow[],
  first = WORK_FIRST,
): { shown: PlaceRow[]; folds: Fold<PlaceRow>[] } {
  const sees = (r: PlaceRow) => !!r.bad || r.rows.some((x) => yours(x.look));
  const looks = (r: PlaceRow) => r.place.how === 'look' && !r.bad;
  if (rows.length <= first) return { shown: rows, folds: [] };
  const see = rows.filter(sees);
  const goes = rows.filter(
    (r) => !sees(r) && r.rows.some((x) => atWork(x.look)),
  );
  const idle = rows.filter(
    (r) => !see.includes(r) && !goes.includes(r) && !looks(r),
  );
  const shown = [
    ...see,
    ...[...goes, ...idle].slice(0, Math.max(0, first - see.length)),
  ];
  const left = rows.filter((r) => !shown.includes(r));
  if (left.length === 1) return { shown: [...shown, ...left], folds: [] };
  const n = left.filter((r) => !looks(r)).length;
  const m = left.length - n;
  const text = [n && `${n} 个项目`, m && `${m} 个只看的`]
    .filter(Boolean)
    .join('，');
  return {
    shown,
    folds: [{ text: n ? `还有 ${text}` : text, rows: left }],
  };
}

// What the user can do about a work as a whole: say that it is right or what is still wrong, or put it away.
export type WorkAct = 'fine' | 'back' | 'archive';
export const workActs: Record<WorkAct, string> = {
  fine: '没问题',
  back: '还有问题',
  archive: '归档',
};

export type WorkSum = {
  title: string;
  sub?: string;
  // How to try it, all of it.
  ready?: string;
  acts: WorkAct[];
};

// workSum is how a work stands, in a few words and a line below them.
export function workSum(
  w: HereWork,
  rows: PieceRow[],
  p: { boss: WorkBoss; deviceName: (device: string) => string },
): WorkSum {
  const { boss } = p;
  const said = saysOf(w, rows, boss);
  if (w.archived_at)
    return {
      title: '已归档',
      sub: w.left?.length
        ? `有 ${w.left.length} 份没清掉，都还在`
        : '文件夹都清掉了，对话和记录留着',
      acts: [],
    };
  if (w.away)
    return {
      title: said.title,
      sub: `「${p.deviceName(w.device)}」离线了，这是它离线前的样子`,
      acts: [],
    };
  if (boss.off)
    return {
      title: said.title,
      sub: `${boss.name}停用了，这个工作只能看，也可以归档`,
      acts: ['archive'],
    };
  return said;
}

function saysOf(w: HereWork, rows: PieceRow[], boss: WorkBoss): WorkSum {
  const count = (is: (l: PieceLook) => boolean) =>
    rows.filter((r) => is(r.look)).length;
  // Of what is not here its device has said how much of it there is.
  const call = w.calls?.text;
  const stuck = stuckText(rows);
  const goes = count(atWork) || w.stand.doing || 0;
  const lined = count((l) => l === 'lined') || w.stand.waiting || 0;
  const done = count((l) => l === 'done');
  const { column } = w.stand;
  if (call && column !== 'you' && column !== 'ended')
    return {
      title: call,
      sub:
        [
          goes && `${goes} 个任务照常在做`,
          ...stuck,
          !goes && lined && `${lined} 个任务在排队`,
          column === 'checking' && '任务都做好了，处理好才接着检查',
        ]
          .filter(Boolean)
          .join('，') || undefined,
      acts: [],
    };
  switch (column) {
    case 'ended':
      return {
        title: '已结束',
        sub: [call, '都合进项目后自动归档，也可以现在归档']
          .filter(Boolean)
          .join('。'),
        acts: ['archive'],
      };
    case 'empty':
      return { title: '刚建好', sub: `${boss.name}正在安排任务`, acts: [] };
    case 'checking':
      return {
        title: '都做好了',
        sub: `${boss.name}检查完叫你试`,
        acts: [],
      };
    case 'you': {
      if (w.stand.wait === 'test')
        return {
          title: '可以试了',
          ...(call ? { sub: call } : {}),
          ready: w.stand.ready,
          // What is still wrong is said in the conversation.
          acts: w.talkTask ? ['fine', 'back'] : ['fine'],
        };
      const see = count(yours);
      if (see > WORK_FIRST) {
        const others = [
          ...stuck,
          goes && `${goes} 个在做`,
          done && `${done} 个做好了`,
        ].filter(Boolean);
        return {
          title: `${see} 件要你管`,
          ...(others.length || call
            ? {
                sub: [call, others.length && `另外 ${others.join('，')}`]
                  .filter(Boolean)
                  .join('。'),
              }
            : {}),
          acts: [],
        };
      }
      const title = [...seeText(rows), call, ...stuck, goes && `${goes} 个在做`]
        .filter(Boolean)
        .join('，');
      return {
        title: title || '等你处理',
        sub: goes
          ? '别的不受影响，照常在做'
          : lined
            ? '处理好了，后面的才轮到'
            : undefined,
        acts: [],
      };
    }
    default: {
      if (stuck.length)
        return {
          title: goes ? `${goes} 个任务在做` : `${lined} 个任务在排队`,
          sub: `其中 ${stuck.join('，')}`,
          acts: [],
        };
      if (goes === 1 && lined && done)
        return {
          title: `第 ${done + 1} 个任务在做`,
          sub: '前一个做完，后一个自动开始',
          acts: [],
        };
      if (!goes && lined)
        return {
          title: `${lined} 个任务在排队`,
          sub: '轮到了自动开始',
          acts: [],
        };
      return {
        title: `${goes} 个任务在做`,
        sub: '都做好了叫你试',
        acts: [],
      };
    }
  }
}

// seeText is what the user has to see to, by kind.
function seeText(rows: PieceRow[]): string[] {
  const n = (l: PieceLook) => rows.filter((r) => r.look === l).length;
  return [
    n('bad') && `${n('bad')} 个出错`,
    n('asks') && `${n('asks')} 个等你`,
    n('still') && `${n('still')} 个停下了`,
  ].filter((x): x is string => !!x);
}

// stuckText is what does not get on by itself although nobody waits for the user.
function stuckText(rows: PieceRow[]): string[] {
  const n = (s: PieceRow['stuck']) => rows.filter((r) => r.stuck === s).length;
  return [
    n('blocked') && `${n('blocked')} 个卡住了`,
    n('failed') && `${n('failed')} 个没能开始`,
  ].filter((x): x is string => !!x);
}

// stepsIn are the steps of how to try something, where it is written as some.
export function stepsIn(ready: string | undefined): string[] {
  const lines = (ready ?? '').split('\n').filter((l) => l.trim());
  const step = /^\s*\d+[.、)）]\s*/;
  return lines.length > 1 && lines.every((l) => step.test(l))
    ? lines.map((l) => l.replace(step, '').trim())
    : [];
}

// The places tasks may change, which is what "N projects" means of a work.
const changed = (w: Work) => w.places.filter((p) => p.how !== 'look');

// shortOf is how a work stands where there is room for a few words only.
export function shortOf(w: HereWork, rows: PieceRow[]): string {
  if (w.archived_at)
    return w.left?.length ? `${w.left.length} 份没清掉` : '文件夹都清掉了';
  const { column, wait, doing = 0, waiting = 0 } = w.stand;
  if (w.calls && (w.away || column !== 'you')) return w.calls.text;
  if (w.away) return '离线';
  switch (column) {
    case 'you':
      return wait === 'test' ? '可以试了' : seeText(rows)[0] || '等你处理';
    case 'checking':
      return '都做好了，等检查';
    case 'empty':
      return '刚建好';
    case 'ended':
      return '已结束';
    default:
      return [
        doing || !waiting ? `${doing} 个任务在做` : `${waiting} 个任务在排队`,
        ...stuckText(rows),
      ].join('，');
  }
}

// What stands at the icon of a work: it or its conversation waits for the user, or it goes on.
export const markOfWork = (w: HereWork): 'you' | 'goes' | undefined =>
  w.calls
    ? 'you'
    : w.away
      ? undefined
      : w.stand.column === 'you'
        ? 'you'
        : w.stand.column === 'now' && w.stand.doing
          ? 'goes'
          : undefined;

// callsIn is whether the page beside its conversation has something for the user; what the conversation itself needs is
// before them there.
export const callsIn = (w: HereWork): boolean =>
  !w.away && w.stand.column === 'you';

// talkAway says why there is no way to the conversation of a work, '' while there is one.
export const talkAway = (
  w: HereWork,
  p: { online: Online; deviceName: (device: string) => string },
): string => {
  if (w.talkTask) return '';
  const at = w.talk.device_id ?? w.device;
  return p.online(at)
    ? '没有找到和总管的对话'
    : `和总管的对话在「${p.deviceName(at)}」上，它现在离线`;
};

// workNote is the line below the name of a work in a list: whose it is where there are several bosses, and how it stands.
export const workNote = (
  w: HereWork,
  p: { several: boolean; boss: WorkBoss; online: Online },
): string =>
  [
    p.several || p.boss.off
      ? `${p.boss.name}${p.boss.off ? '（已停用）' : ''}`
      : changed(w).length > 1 && `${changed(w).length} 个项目`,
    shortOf(w, pieceRows(w, p.online)),
  ]
    .filter(Boolean)
    .join(' · ');

const onScreen = (w: HereWork, key: string | null | undefined) =>
  !!key &&
  (w.talkTask?.key === key || w.pieces.some((p) => p.task?.key === key));

// sideWorks are the works a list shows: the first few and the one on screen, and how many are behind the line.
export function sideWorks(
  works: HereWork[],
  p: { on?: string | null; all: boolean },
): {
  rows: { work: HereWork; open: boolean }[];
  more: number;
  yours: boolean;
} {
  const rows = works
    .filter((w, i) => p.all || i < WORKS_FIRST || onScreen(w, p.on))
    .map((work) => ({ work, open: onScreen(work, p.on) }));
  const left = works.filter((w) => !rows.some((r) => r.work === w));
  return {
    rows,
    more: left.length,
    yours: left.some((w) => markOfWork(w) === 'you'),
  };
}

// sidePieces are the tasks below the one that is open there, the last active first, and those that have not begun at last.
export function sidePieces(
  w: HereWork,
  p: { on?: string | null; all: boolean; online: Online },
): { rows: PieceRow[]; more: number; yours: boolean } {
  const at = (r: PieceRow) => {
    const t = r.piece.task;
    return t && r.look !== 'lined'
      ? Date.parse(t.active_at || t.updated_at)
      : 0;
  };
  const all = pieceRows(w, p.online).sort((a, b) => at(b) - at(a));
  const rows = all.filter(
    (r, i) => p.all || i < WORK_FIRST || warns(r) || r.piece.task?.key === p.on,
  );
  const left = all.filter((r) => !rows.includes(r));
  return {
    rows,
    more: left.length,
    yours: left.some((r) => yours(r.look)),
  };
}

export const moreWorks = (n: number) => moreText(n, '个');

// pieceNote is the line below such a task: which project it changes, and what is up with it.
export const pieceNote = (r: PieceRow): string =>
  [r.place?.name ?? '不改项目', r.note ?? r.aside].filter(Boolean).join(' · ');

// worksNotes is what is to be said where works are listed: why those of a device cannot be read, and, for whoever has some,
// which devices are too old to have any.
export function worksNotes(p: {
  seen: SeenWorks;
  works: HereWork[];
  devices: Device[];
  deviceName: (device: string) => string;
}): string[] {
  const { works, devices } = p;
  const broken = Object.entries(p.seen).flatMap(([d, { list, missed }]) =>
    missed
      ? list.works.length
        ? [`没读到「${p.deviceName(d)}」上的工作现在怎样，正在重试`]
        : []
      : list.broken
        ? [
            Object.keys(p.seen).length > 1
              ? `「${p.deviceName(d)}」：${list.broken}`
              : list.broken,
          ]
        : [],
  );
  const old = works.length
    ? ownMachines(devices).filter((d) => d.online && !d.info.keeps_works)
    : [];
  return [
    ...broken,
    ...(old.length
      ? [
          `${old.map((d) => `「${d.info.name}」`).join('、')}上的 Rift 要更新，才能在那里做工作`,
        ]
      : []),
  ];
}

// The board has the things of one work as one card, where the work as a whole stands.
const columnOf: Partial<Record<Work['stand']['column'], TodoColumn>> = {
  you: 'you',
  now: 'now',
  checking: 'finished',
};

const columnFor = (w: HereWork): TodoColumn | undefined =>
  w.calls && w.stand.column !== 'ended' ? 'you' : columnOf[w.stand.column];

// asWorks puts one thing in the place of those of each work that is not over; the user put aside what stays by itself.
export function asWorks(list: Thing[], works: HereWork[]): Thing[] {
  if (works.length === 0) return list;
  const byId = new Map(works.map((w) => [w.id, w]));
  const wholes = new Map<string, Thing[]>();
  const out = list.filter((t) => {
    const w = t.work && byId.get(t.work.id);
    if (!w || !columnFor(w)) return true;
    if (t.state === 'dropped' || placeOf(t) === 'later') return true;
    wholes.set(w.id, [...(wholes.get(w.id) ?? []), t]);
    return false;
  });
  for (const [id, its] of wholes) {
    const w = byId.get(id)!;
    // All that is over by itself says nothing of a work that goes on.
    const off = !w.calls && its.every((t) => t.off) ? its[0].off : undefined;
    const wait =
      w.stand.wait ??
      (w.calls && (w.calls.look === 'asks' ? 'ask' : 'stopped'));
    out.push({
      id,
      key: `work:${w.key}`,
      device: its[0].device,
      title: w.title,
      state: 'doing',
      created_at: w.created_at,
      updated_at: w.active_at,
      version: w.version,
      category_id: w.category_id,
      column: columnFor(w)!,
      ...(wait ? { wait } : {}),
      ...(off ? { off } : {}),
      ...(its[0].kind ? { kind: its[0].kind } : {}),
      whole: w,
    });
  }
  return out;
}

export type CardRow = {
  key: string;
  look: PieceLook;
  name: string;
  note: string;
  bad?: boolean;
  // Why something there does not get on by itself.
  stuck?: string;
};

// What a button on the card of a work does besides what goes for the work as a whole: has the one that stopped go on, leads
// to the one that asks, to what there is to say of it on the board, or to the work.
export type CardAct =
  | { act: 'fine' | 'back' | 'open'; label: string }
  | { act: 'goOn'; label: string; piece: WorkPiece }
  | { act: 'see' | 'thing'; label: string; piece: WorkPiece };

export type WorkCard = {
  text: string;
  rows: CardRow[];
  // What is not shown: how many, those of them that failed, and the others.
  more?: { text: string; bad: string; rest: string; yours: boolean };
  acts: CardAct[];
  foot: string;
};

const urgent: PieceLook[] = [
  'bad',
  'asks',
  'still',
  'goes',
  'waits',
  'away',
  'lined',
  'done',
];
type Needs = { look: PieceLook; stuck?: string };
const byNeed = (a: Needs, b: Needs) => {
  const rank = ({ look, stuck }: Needs) =>
    yours(look)
      ? 0
      : stuck && stuck !== 'held'
        ? 1
        : atWork(look)
          ? 2
          : urgent.indexOf(look);
  return rank(a) - rank(b);
};

// stuckNote is why something does not get on, where that it has yet to begin is not said beside it.
const stuckNote = (r: PieceRow): string =>
  r.stuck === 'failed' && !/^没[能有]开始/.test(r.note ?? '')
    ? `没能开始：${r.note}`
    : (r.note ?? '');

// workCard is a work on the board: a line for each project something is done in, those the user has to see to first.
export function workCard(w: HereWork, p: { online: Online }): WorkCard {
  const pieces = pieceRows(w, p.online);
  const rowFor = (key: string, name: string, its: PieceRow[]): CardRow => {
    const top = [...its].sort(byNeed)[0];
    const goes = its.filter((r) => atWork(r.look));
    // None of what the user should know of is behind another.
    const says = its
      .filter((r) => yours(r.look) || warns(r))
      .sort(byNeed)
      .map((r) => (warns(r) ? stuckNote(r) : (r.note ?? '')));
    const stuck = its.filter(warns).map(stuckNote);
    return {
      key,
      name,
      look: top.look,
      ...(its.some((r) => r.look === 'bad') ? { bad: true } : {}),
      ...(stuck.length ? { stuck: stuck.join('；') } : {}),
      note: says.length
        ? says.length > 1
          ? `${says.length} 件要看一下：${says.join('；')}`
          : says[0]
        : goes.length > 1
          ? `${goes.length} 个任务在做`
          : goes.length
            ? goes[0].piece.thing?.card?.doing || '1 个任务在做'
            : top.look === 'lined'
              ? '在排队'
              : '做好了',
    };
  };
  const all = [
    ...w.places.flatMap((x) => {
      const its = pieces.filter((r) => r.piece.changes.includes(x.id));
      return its.length ? [rowFor(x.id, x.name, its)] : [];
    }),
    // What changes no project has no line of its own, unless the user has to see to it.
    ...pieces
      .filter((r) => !r.piece.changes.length && (yours(r.look) || warns(r)))
      .map((r) => rowFor(r.key, r.name, [r])),
  ].sort(byNeed);
  const rows = all.slice(0, WORK_FIRST);
  const left = all.slice(WORK_FIRST);
  const count = (is: (l: PieceLook) => boolean) =>
    left.filter((r) => is(r.look)).length;
  const bad = count((l) => l === 'bad');
  const ask = count((l) => l === 'asks' || l === 'still');
  const stuck = left.filter((r) => r.stuck);
  const words = [
    ask && `${ask} 个等你`,
    stuck.length === 1
      ? `${stuck[0].name} ${stuck[0].stuck}`
      : stuck.length && `${stuck.length} 个有卡住或没能开始的`,
    count(atWork) && `${count(atWork)} 个在做`,
    count((l) => l === 'lined') && `${count((l) => l === 'lined')} 个在排队`,
    count((l) => l === 'done') && `${count((l) => l === 'done')} 个做好了`,
  ].filter(Boolean);
  const see = pieces.filter((r) => yours(r.look));
  const where = new Set(see.map((r) => r.place?.id ?? r.key)).size;
  const { column, wait, ready } = w.stand;
  const goes = pieces.some((r) => atWork(r.look));
  const look: CardAct = { act: 'open', label: '去看看' };
  const one = see.length === 1 ? see[0] : undefined;
  // What the conversation needs is not among the tasks.
  const calls = w.calls && (w.away || column !== 'you') ? w.calls : undefined;
  const settle = one?.settles === 'board' && {
    act: 'thing' as const,
    label: '其他处理',
    piece: one.piece,
  };
  const acts: CardAct[] = calls
    ? [look]
    : w.away || column !== 'you'
      ? []
      : wait === 'test'
        ? [
            { act: 'fine', label: workActs.fine },
            ...(w.talkTask
              ? [{ act: 'back' as const, label: workActs.back }]
              : []),
          ]
        : !one
          ? [look]
          : one.opens === 'thing' && settle
            ? [{ ...settle, label: '去处理' }]
            : [
                ...(one.look !== 'asks' && one.piece.thing
                  ? [
                      {
                        act: 'goOn' as const,
                        label: `让 ${one.place?.name ?? '它'} 接着做`,
                        piece: one.piece,
                      },
                    ]
                  : []),
                one.piece.task
                  ? { act: 'see', label: '去看看', piece: one.piece }
                  : look,
                ...(settle ? [settle] : []),
              ];
  const text = calls
    ? calls.text
    : column !== 'you'
      ? column === 'checking'
        ? '都做好了，检查完叫你试'
        : w.record.goal || ''
      : wait === 'test'
        ? stepsIn(ready).length
          ? `做好了，要你亲手试，一共 ${stepsIn(ready).length} 步`
          : ready
            ? `做好了，要你亲手试：${ready}`
            : '做好了，你看一下'
        : [
            where > 1
              ? `${where} 个项目要你看一下`
              : see.length > 1
                ? `有 ${see.length} 件要你看一下`
                : one?.look === 'bad'
                  ? '一个项目出错停下了'
                  : one?.look === 'still'
                    ? '一个项目停下了'
                    : '有一处等你',
            goes && '别的不受影响',
          ]
            .filter(Boolean)
            .join('，');
  return {
    text,
    rows,
    ...(left.length
      ? {
          more: {
            text: `还有 ${left.length} 个${(bad ? 1 : 0) + words.length > 1 ? '：' : ''}`,
            bad: bad ? (words.length ? `${bad} 个出错` : '出错') : '',
            // All of one kind: the number is said already.
            rest:
              !bad && words.length === 1
                ? `${words[0]}`.replace(/^\d+ 个/, '')
                : words.join('，'),
            yours: bad + ask > 0,
          },
        }
      : {}),
    acts,
    foot: [
      '工作',
      [left.length && `${all.length} 个项目`, `${w.pieces.length} 个任务`]
        .filter(Boolean)
        .join('，'),
    ].join(' · '),
  };
}

// What becomes of the folders of a work that is put away.
export type FateRow = {
  key: string;
  kind: WorkFate['kind'];
  name: string;
  note: string;
  dir?: string;
};

// knownFate is whether this version knows what such a fate means; a later one may have more.
const knownFate = (f: WorkFate): boolean =>
  f.kind === 'goes' || f.kind === 'stays' || f.kind === 'link';

export function fateRow(
  f: WorkFate,
  titleOf: (task: string) => string | undefined,
): FateRow {
  const by = (f.task_ids ?? []).flatMap((id) => titleOf(id) ?? []);
  const known = knownFate(f);
  return {
    key: f.place_id,
    // What would become of it is not known here, so it is not to be overlooked.
    kind: known ? f.kind : 'stays',
    name:
      f.kind === 'stays' && by.length
        ? `${f.name}，${by[by.length - 1]}${by.length > 1 ? ` 等 ${by.length} 个任务` : ''}`
        : f.name,
    note:
      f.kind === 'goes'
        ? '都合进项目了，会删掉'
        : f.kind === 'link'
          ? '用的是原来的那份，不会动'
          : known
            ? `${f.why || '查不清有没有合'}，留着不删`
            : [f.why, '要更新 Rift 才看得懂会怎么处理']
                .filter(Boolean)
                .join('，'),
    ...(f.dir ? { dir: f.dir } : {}),
  };
}

// foldFates never hides what stays: whether something would be lost is what is to be seen.
export function foldFates(rows: FateRow[]): {
  shown: FateRow[];
  folds: { kind: FateRow['kind']; text: string; rows: FateRow[] }[];
} {
  const of = (kind: FateRow['kind']) => rows.filter((r) => r.kind === kind);
  const stays = of('stays');
  const [goes, links] = [of('goes'), of('link')];
  if (rows.length <= WORK_FIRST)
    return { shown: [...goes, ...stays, ...links], folds: [] };
  const shown = [...stays];
  const folds: ReturnType<typeof foldFates>['folds'] = [];
  for (const [kind, list, text] of [
    ['goes', goes, `${goes.length} 份都合好了，会删掉`],
    ['link', links, `${links.length} 个用的是原来的那份，不会动`],
  ] as const)
    if (list.length === 1) shown.push(list[0]);
    else if (list.length) folds.push({ kind, text, rows: list });
  return { shown, folds };
}

// archiveText is what is asked before a work is put away.
export function archiveText(
  w: Pick<Work, 'title'>,
  fates: WorkFate[],
): { title: string; body: string; confirm: string; cancel: string } {
  const stays = fates.filter((f) => f.kind === 'stays').length;
  const goes = fates.some((f) => f.kind === 'goes');
  const odd = fates.filter((f) => !knownFate(f)).length;
  return {
    title: `归档“${w.title}”？`,
    body: odd
      ? `有 ${odd} 个文件夹，这个版本的 Rift 看不懂会怎么处理。建议更新后再归档。`
      : stays
        ? `有 ${stays} 份改动没合，会留着不删。对话和记录也留着。`
        : goes
          ? '会删掉工作区里已经合好的几份。对话和记录留着，随时能看。'
          : '对话和记录留着，随时能看。',
    confirm: odd ? '仍然归档' : stays ? '归档，留下没合的' : '归档',
    cancel: '先不归档',
  };
}

// orderText is in which order the projects are to be merged, or ''.
export function orderText(w: Work): string {
  const names = w.record.order.flatMap(
    (id) => w.places.find((p) => p.id === id)?.name ?? [],
  );
  return names.length > 1
    ? names.map((n, i) => `${i === 0 ? '先合' : '再合'} ${n}`).join('，')
    : '';
}

// decidedOf are the last things the user settled, and how many came before those.
export function decidedOf(w: Work): {
  last: Work['record']['decided'];
  before: Work['record']['decided'];
} {
  const { decided } = w.record;
  const at = Math.max(0, decided.length - WORK_FIRST);
  return { last: decided.slice(at), before: decided.slice(0, at) };
}

// noteLine is what the conversation of a boss says of a work where its card does not show.
export const noteLine = (n: WorkNote): string =>
  n.did === 'archived'
    ? `工作「${n.title}」归档了`
    : `建了一个工作「${n.title}」`;

export const workReadOnly = '这个工作已归档，只能查看';

// talkHint is what the message box of a work asks for.
export const talkHint = (w: HereWork, boss: WorkBoss): string =>
  w.stand.column === 'you' && w.stand.wait === 'test'
    ? `只聊这个工作：试过哪里不对，写在这里，${boss.name}安排接着改`
    : '只聊这个工作：要改什么、先做哪个';
