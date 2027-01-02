import type { DeviceCategories } from './bosses';
import { cutWhy, notDone } from './cutoff';
import { relativeTime } from './format';
import { forOthers, isLined, lineNote, lineOrder } from './line';
import { ownNote, takenTag, takenWhy, TAKE_BACK } from './settled';
import { dirName } from './state';
import type {
  Category,
  CreateTaskRequest,
  Event,
  Info,
  Todo,
  TodoAnswer,
  TodoChange,
  TodoColumn,
  TodoHand,
  TodoHalt,
  TodoList,
  TodoPlace,
  TodoRef,
  TodoWait,
} from './types';
import type { HereWork } from './workview';

// A thing on the board of a device ('' is this one).
export type Thing = Todo & {
  device: string;
  key: string;
  // It is over, and shows as it was before for as long as the user stays (decision 0273).
  ended?: boolean;
  // Its device is away: this is how it was, and nothing can be done about it. kind is whose it was then (decision 0279).
  off?: Off;
  kind?: string;
  // It stands for all that is done in this work, which is one thing to the user (decision 0296).
  whole?: HereWork;
};

// When a board was last seen. back is that its device is there, or may be, and has yet to say how it is now, and long that
// it was not there for a week.
export type Off = { at: string; back?: boolean; long?: boolean };

export type Board = TodoList & { off?: Off; kinds?: Record<string, string> };

// By device; missing until it has answered, or when it is too old to have a board.
export type Boards = Record<string, Board | undefined>;

// Where a thing is on the board. What waits in line has a place of its own: a client from before has it among what is next
// (decision 0270).
export type Place = TodoColumn | 'lined';

export const thingKey = (device: string, id: string) =>
  device ? `${device}/${id}` : id;

// withTodo is the board of a device once it answered a change with how the thing is now, so that nobody acts on how it
// was before the board is read again.
export function withTodo(
  list: TodoList | undefined,
  t: Todo,
): TodoList | undefined {
  const was = list?.todos.find((x) => x.id === t.id);
  if (!list || (was && was.version > t.version)) return list;
  const todos = was
    ? list.todos.map((x) => (x === was ? t : x))
    : [...list.todos, t];
  return { ...list, todos };
}

// inTurn tells the answer to what was asked last of a device from one that comes late, which would undo it.
export function inTurn(): (device: string) => () => boolean {
  const last: Record<string, number> = {};
  return (device) => {
    const n = (last[device] = (last[device] ?? 0) + 1);
    return () => last[device] === n;
  };
}

// uncheckedTasks are the tasks that are through with something a boss has yet to check.
export const uncheckedTasks = (boards: Boards): Set<string> =>
  new Set(
    [...taskPlaces(boards)]
      .filter(([, t]) => placeOf(t) === 'finished')
      .map(([id]) => id),
  );

// doingNow is what the agent of a task says it is at, when the task does something on the board.
export const doingNow = (boards: Boards, task: string): string =>
  things(boards).find((t) => t.task_id === task)?.card?.doing ?? '';

// things is all that is on the boards. What goes from one device to another can be on both: for a moment, until the one it
// leaves knows that it has arrived, and for as long as one of them is away. The one that is there and has it knows, then
// the one that is there and gives it away, or else the one that was seen last.
export function things(boards: Boards): Thing[] {
  const all = Object.entries(boards).flatMap(([device, list]) =>
    (list?.todos ?? []).map((t): Thing => {
      const kind = list?.kinds?.[t.id];
      return {
        ...t,
        // Only for a client that knows of no line.
        ...(t.queue && forOthers(t.text) ? { text: '' } : {}),
        device,
        key: thingKey(device, t.id),
        ...(list?.off ? { off: list.off } : {}),
        ...(kind ? { kind } : {}),
      };
    }),
  );
  // One that was only seen there before it went is no proof that it has arrived.
  const there = new Set(
    all.filter((t) => !t.moving && !t.off).map((t) => t.id),
  );
  const last = new Map<string, Thing>();
  for (const t of all) {
    const was = last.get(t.id);
    if (!was || (was.off && (!t.off || was.off.at < t.off.at)))
      last.set(t.id, t);
  }
  return all.filter(
    (t) => !(t.moving && there.has(t.id)) && (!t.off || last.get(t.id) === t),
  );
}

// thingAt is the one with key, also once it has gone to another device: it keeps its id.
export const thingAt = (
  list: Thing[],
  key: string | null | undefined,
): Thing | undefined =>
  key
    ? (list.find((t) => t.key === key) ??
      list.find(
        (t) => !!t.came && t.id === key.slice(key.lastIndexOf('/') + 1),
      ))
    : undefined;

// placeText says where something is to be done whose project the device that keeps it does not have.
export const placeText = (p: TodoPlace): string =>
  [
    p.on?.length
      ? `在「${p.on.join('」或「')}」上做`
      : `「${p.name}」不在能看到的设备上`,
    p.on?.length && p.away && '它现在离线，上线后才能开始',
  ]
    .filter(Boolean)
    .join('，');

// refText names what is done instead of something, with the device when that is another one.
const refText = (r: TodoRef): string =>
  `「${r.title}」${r.device ? `（在「${r.device}」上）` : ''}`;

// movingText says of a thing that goes to another device how that stands, and why there is nothing to do about it.
export function movingText(t: Todo): { now: string; why: string } | undefined {
  if (!t.moving) return undefined;
  const to = `正在交给「${t.moving.device || '另一台设备'}」`;
  return t.moving.unsure
    ? {
        now: `${to}，断开了`,
        why: '还不知道它接到没有。连上后自动核对，先别另外开始。',
      }
    : { now: to, why: '接到以后就在那台设备上开始。' };
}

// placeOf is the column a thing is in. A riftd from before has what is finished among what is being done.
export function placeOf(t: Todo): Place {
  if (t.state === 'dropped') return 'done';
  const place =
    t.shows && order.includes(t.shows)
      ? t.shows
      : t.column === 'now' && t.result && !t.card?.blocked
        ? 'finished'
        : t.column;
  return place === 'next' && isLined(t) && !t.moving ? 'lined' : place;
}

// Of a device that is away nobody knows how much there is now, so its things are in no count (decision 0279).
export const counted = (list: Thing[]): Thing[] => list.filter((t) => !t.off);

// waitingIn is how much of it waits for the user, the same in every place that says so.
export const waitingIn = (list: Thing[]): number =>
  counted(list).filter((t) => placeOf(t) === 'you').length;

// waitOf is what a thing in the column 'you' waits for.
export const waitOf = (t: Todo): TodoWait | 'replaced' =>
  t.replace_ask && t.wait !== 'ask' ? 'replaced' : (t.wait ?? 'test');

// taskPlaces says of the tasks that do something on the board where that is; what is not over goes before what is.
export function taskPlaces(boards: Boards): Map<string, Thing> {
  const out = new Map<string, Thing>();
  for (const t of things(boards)) {
    const was = t.task_id && out.get(t.task_id);
    if (t.task_id && (!was || placeOf(was) === 'done')) out.set(t.task_id, t);
  }
  return out;
}

export const OTHERS = '没有总管的';
export const ALL = '';

// The board is sorted by what kind of business it is about. Each device has categories of its own; those that are called
// the same are one here.
export function kindOf(t: Thing, categories: DeviceCategories): string {
  const find = (list?: Category[]) => list?.find((c) => c.id === t.category_id);
  const c = find(categories[t.device]);
  if (c || !t.off) return c && !c.off ? c.ways.name : OTHERS;
  // Its device cannot say so now, and the others have the same categories.
  const same = Object.values(categories).map(find).find(Boolean);
  return same && !same.off ? same.ways.name : (t.kind ?? OTHERS);
}

export type Autos = {
  // The categories of the devices that are there that begin what is next by themselves.
  on: { device: string; category: Category }[];
  text: string;
  // Whether there is one that could.
  able: boolean;
};

// autosOf says of the kind that is looked at whether what is next begins by itself.
export function autosOf(
  categories: DeviceCategories,
  devices: string[],
  tab: string,
): Autos {
  const seen = devices.flatMap((device) =>
    (categories[device] ?? [])
      .filter((c) => c.auto && (tab === ALL || c.ways.name === tab))
      .map((category) => ({ device, category })),
  );
  const on = seen.filter((x) => x.category.auto?.on);
  const today = on.reduce((n, x) => n + (x.category.auto?.today ?? 0), 0);
  const most = on.reduce((n, x) => n + (x.category.auto?.per_day ?? 0), 0);
  return {
    on,
    able: seen.length > 0,
    text: on.length
      ? `空闲时会自己做“接下来”里普通的事，今天做了 ${today} 件，最多 ${most} 件`
      : '',
  };
}

export type Tab = { name: string; label: string; waiting: number };

// tabsOf lists the kinds there is something about, each with how much of it waits for the user, and all together last;
// with one kind there is nothing to choose.
export function tabsOf(list: Thing[], categories: DeviceCategories): Tab[] {
  const names: string[] = [];
  for (const cats of Object.values(categories))
    for (const { ways, off } of cats ?? [])
      if (!off && !names.includes(ways.name)) names.push(ways.name);
  names.push(OTHERS);
  const tabs = names
    .map((name) => ({
      name,
      of: list.filter((t) => kindOf(t, categories) === name),
    }))
    .filter((k) => k.of.length > 0)
    .map(({ name, of }) => ({ name, label: name, waiting: waitingIn(of) }));
  if (tabs.length < 2) return [];
  return [...tabs, { name: ALL, label: '全部', waiting: waitingIn(list) }];
}

export const columns: Record<Place, string> = {
  you: '等你',
  now: '正在做',
  finished: '已完成',
  lined: '排队中',
  next: '接下来',
  later: '暂时不做',
  done: '已结束',
};

// cardText is what a card says below the title: for what is to be agreed to or tried, that comes first.
export function cardText(t: Thing, now: Date): string {
  switch (placeOf(t) === 'you' ? waitOf(t) : undefined) {
    case 'major':
      return t.major ?? '';
    case 'test':
      return t.ready && t.ready !== lookAndSay && !t.decide
        ? `${waitText(t)}：${t.ready}`
        : waitText(t);
    default:
      return noteOf(t, now);
  }
}

// Next to the name of a column that is easily taken for another.
export const columnNote: Partial<Record<Place, string>> = {
  finished: '能试了会到「等你」',
};

const order: Place[] = [
  'you',
  'now',
  'finished',
  'lined',
  'next',
  'later',
  'done',
];

// What is not over, in the order it is shown.
export const openColumns = order.slice(0, -1);

// columnsOf puts them where they belong: what waits for the user with the longest wait first, what is done the other way.
export function columnsOf(list: Thing[]): Record<Place, Thing[]> {
  const out = Object.fromEntries(
    order.map((c) => [c, [] as Thing[]]),
  ) as Record<Place, Thing[]>;
  for (const t of list) {
    const place = placeOf(t);
    // What was over there is asked of the device, and one away for long has a line of its own.
    if (!t.off || (place !== 'done' && !t.off.long)) out[place].push(t);
  }
  const at = (s?: string) => (s ? Date.parse(s) : 0);
  out.you.sort((a, b) => at(a.updated_at) - at(b.updated_at));
  out.now.sort((a, b) => at(b.updated_at) - at(a.updated_at));
  out.finished.sort((a, b) => at(b.updated_at) - at(a.updated_at));
  out.lined.sort(lineOrder);
  out.done.sort((a, b) => at(b.done_at) - at(a.done_at));
  // Behind what something can be done about.
  for (const c of order)
    out[c].sort((a, b) => Number(!!a.off) - Number(!!b.off));
  return out;
}

const sameDay = (iso: string, now: Date) =>
  new Date(iso).toDateString() === now.toDateString();

// headline sums the board up in one line, and the rest of it in another.
export function headline(
  cols: Record<Place, Thing[]>,
  tab: string,
  now: Date,
  // Some devices cannot be seen: what is not here may be there.
  partly = false,
  // What is known of how much is at work (lineSum in line.ts).
  line?: { going: string; stopped: boolean },
): { title: string; sub: string } {
  const of = tab === ALL ? '' : tab;
  cols = Object.fromEntries(
    order.map((c) => [c, counted(cols[c])]),
  ) as typeof cols;
  const today = cols.done.filter((t) => sameDay(t.done_at ?? '', now)).length;
  const rest = [
    line ? line.going : cols.now.length && `${cols.now.length} 件正在做`,
    cols.lined.length
      ? `${cols.lined.length} 件在排队`
      : cols.finished.length
        ? `${cols.finished.length} 件已完成`
        : cols.next.length && `${cols.next.length} 件接下来`,
    today && `今天结束了 ${today} 件`,
  ].filter(Boolean);
  return {
    title: cols.you.length
      ? `${of}有 ${cols.you.length} 件事等你`
      : line?.stopped
        ? '排队停着，等你处理'
        : cols.now.length + cols.finished.length + cols.lined.length ||
            line?.going
          ? '没有要你处理的'
          : rest.length
            ? '现在没有在做的'
            : partly
              ? '看得到的设备上还没有事'
              : '还没有事',
    sub: rest.join('，'),
  };
}

// What is over can be looked through by whether it was done.
export type EndFilter = 'all' | 'done' | 'not';

export const ends: [EndFilter, string][] = [
  ['all', '全部'],
  ['done', '做好的'],
  ['not', '没做的'],
];

export const endsAs = (t: Thing, which: EndFilter): boolean =>
  which === 'all' || (endOf(t).how === 'done') === (which === 'done');

// How the note of a thing begins that the user began on another device, where nothing came of it (internal/tasks/takeover.go).
const notBegun = '没有开始：';
const hadNote = '\n原来的备注：';

// ownWords is the note without that.
const ownWords = (note = '') =>
  note.startsWith(notBegun) ? (note.split(hadNote)[1] ?? '') : note;

// whyNotBegun is why something did not begin when that was tried.
export const whyNotBegun = (t: Todo): string | undefined =>
  t.queue?.stuck ||
  (t.auto && t.note) ||
  (t.note?.startsWith(notBegun) ? t.note.split(hadNote)[0] : undefined);

// noteOf is the line under a thing's title.
export function noteOf(t: Thing, now: Date): string {
  switch (placeOf(t)) {
    case 'you':
      return [waitText(t), relativeTime(t.updated_at, now)].join('，');
    case 'now':
      if (t.card?.blocked) return `卡住了：${t.card.blocked}`;
      return t.card?.doing || '正在做';
    case 'finished':
      return t.ended ? endedText.row : unchecked;
    case 'lined':
      return lineNote(t);
    case 'next':
      if (t.moving) return movingText(t)?.now ?? '';
      if (whyNotBegun(t)) return whyNotBegun(t)!;
      if (t.place) return placeText(t.place);
      return t.approved
        ? '你同意了，可以开始'
        : t.why || t.text || (t.queue ? offLine : '还没人做');
    case 'later':
      return [t.note || t.text, t.remind_at && `${dayName(t.remind_at)}再问你`]
        .filter(Boolean)
        .join('，');
    case 'done':
      return endOf(t).text;
  }
}

// What stands on what the user took out of the line.
const offLine = '取消了排队，要求还留着';

// What stands on everything that is finished, so that nobody takes it for ready to use.
export const unchecked = '还不能用，检查完叫你';

// What the page of a finished thing says besides what was done, and over what its agent wrote for the boss, which is not in
// words for the user.
export const finishedText = {
  now: '活干完了，等总管检查，现在还不能用',
  next: '能试了会到「等你」，并写清怎么试',
  words: '交给总管的说明',
};

// What is said around ending something nobody has checked (decision 0273).
export const endedText = {
  // Before: on the page of the thing, and in a menu.
  before: '“结束”是不等检查了，不代表能用，也不会再叫你试',
  menu: '不等检查了，不代表能用',
  // Afterwards: in a list, and on the page of the thing.
  row: '已结束，没检查过，未必能用',
  title: '已结束',
  note: '没检查过，未必能用，也不会再叫你试',
};

// The acts that end what is finished and take that back.
export type EndAct = 'done' | 'next';

export const endActs: Record<EndAct, BoardChoice> = {
  done: { act: 'done', label: '结束' },
  next: { act: 'next', label: '撤回' },
};

// endActOf is the one of them there is for a thing that is finished, or was until the user ended it.
export const endActOf = (t: Thing): EndAct => (t.ended ? 'next' : 'done');

export const awayToEnd = (a: EndAct): string =>
  `离线了，连上后才能${endActs[a].label}`;

export const notEnded = (a: EndAct, why: string): string =>
  `没能${endActs[a].label}：${why}`;

// partsOf is all there is to read about a thing below its text, by what it is.
export function partsOf(t: Thing): [string, string][] {
  const place = placeOf(t);
  const wait = place === 'you' ? waitOf(t) : undefined;
  const end = place === 'done' ? endOf(t) : undefined;
  const note = t.state === 'later' ? ownNote(t) : t.note;
  const all: [string, string | undefined][] = [
    ['为什么要做', t.why],
    ['要你决定，是因为', wait === 'major' ? t.major : undefined],
    [
      '现在怎样',
      wait === 'stopped' || wait === 'replaced' ? waitText(t) : undefined,
    ],
    [movingText(t)?.now ?? '', movingText(t)?.why],
    ['在哪做', t.place && placeText(t.place)],
    ['为什么换', wait === 'replaced' ? t.replace_ask?.why : undefined],
    ['要你定', wait === 'test' ? t.decide : undefined],
    [
      '怎么看',
      t.read === 'goes' && !t.off
        ? '看一下它的结论就行。看过 10 分钟后自动收走，不用点。'
        : t.decide && t.ready === lookAndSay
          ? undefined
          : t.ready,
    ],
    ['结果', place === 'finished' ? undefined : t.result],
    end && end.how !== 'done' ? [end.tag, end.text] : ['备注', note],
  ];
  return all.filter((p): p is [string, string] => !!p[1]);
}

export type End = {
  // It was done, dropped, or something else is done instead.
  how: 'done' | 'dropped' | 'replaced';
  tag: string;
  text: string;
};

// endOf says how a thing came to its end.
export function endOf(t: Thing): End {
  if (t.replaced_by)
    return {
      how: 'replaced',
      tag: '被取代',
      text: [`改由${refText(t.replaced_by)}接着做`, t.replaced_by.why]
        .filter(Boolean)
        .join('：'),
    };
  if (t.state === 'dropped')
    return { how: 'dropped', tag: '不做了', text: t.note || t.text || '' };
  if (t.settled) return { how: 'done', tag: takenTag, text: takenWhy(t) };
  return { how: 'done', tag: '', text: t.result || t.text || '' };
}

// dayName is 2026-01-05 as people write it.
const dayName = (day: string) => {
  const [, m, d] = day.split('-').map(Number);
  return `${m} 月 ${d} 日`;
};

// waitsFor says what the user is to do about a thing.
export const waitsFor = {
  major: '要你同意才开始',
  ask: '有一步要你批准',
  // look is for what nobody has written how to try.
  look: '做好了，你看一下',
  test: '做好了，要你亲手试',
  // There is nothing in it but something to read (TodoRead).
  goes: '有结论了，看过就自动收走',
  long: '有结论了，你早看过',
  stopped: '停下了',
  remind: '到了你说的日子',
  replaced: '有别的事接着做，问你能不能结束',
};

// haltText says why something stands still.
export function haltText(h: TodoHalt | undefined): string {
  switch (h?.why) {
    case 'error':
      return '出错停下了';
    case 'user':
      return '你停下的';
    case 'task':
      return h.by ? `${h.by}停下的` : waitsFor.stopped;
    case 'cut':
      return `${notDone}，${cutWhy({ cause: h.cause })}`;
    default:
      return waitsFor.stopped;
  }
}

// What riftd writes for how to try something when nobody else did.
const lookAndSay = '看一下它的结论，没问题就点“没问题”';

// waitText is what a thing waits for, in a few words.
export function waitText(t: Todo): string {
  const wait = waitOf(t);
  if (wait === 'stopped') return haltText(t.halt);
  if (wait === 'replaced')
    return `${t.replace_ask ? refText(t.replace_ask) : '另一件事'}接着做了，这件可以结束吗？`;
  if (wait === 'test') {
    if (t.decide) return `要你定：${t.decide}`;
    if (t.read) return waitsFor[t.read];
    if ((t.ready ?? lookAndSay) === lookAndSay) return waitsFor.look;
  }
  return waitsFor[wait];
}

// What the user can do about a thing.
export type BoardAct =
  // Agrees to what is major.
  | 'approve'
  // Leads to what its task asks.
  | 'open'
  | 'done'
  // Agrees that something else is done instead, or not.
  | 'agree'
  | 'keep'
  // Asks what is still wrong.
  | 'back'
  // Has its task go on.
  | 'resume'
  // Has a new task do it at once.
  | 'start'
  // Puts it back in the line it was taken out of.
  | 'line'
  // Has one do it as the user picks: where, and with which model.
  | 'setup'
  // Takes it off its task, or up again.
  | 'next'
  | 'later'
  | 'drop'
  | 'delete';

export type BoardChoice = { act: BoardAct; label: string };

// actsOf is what there is to do about a thing: the first is what it waits for, more is seldom wanted.
export function actsOf(t: Thing): {
  main: BoardChoice[];
  more: BoardChoice[];
} {
  // Its device takes no change until it is known where the thing is.
  if (t.moving) return { main: [], more: [] };
  const later: BoardChoice = { act: 'later', label: '暂时不做' };
  const drop: BoardChoice = { act: 'drop', label: '不做了' };
  const remove: BoardChoice = { act: 'delete', label: '删除' };
  const setup: BoardChoice = { act: 'setup', label: '自己选设备和模型再开始' };
  const open: BoardChoice[] = t.task_id
    ? [{ act: 'open', label: '打开会话' }]
    : [];
  const end = endActs.done;
  const place = placeOf(t);
  switch (place === 'you' ? waitOf(t) : undefined) {
    case 'replaced':
      return {
        main: [
          { act: 'agree', label: '结束这件' },
          { act: 'keep', label: '留着' },
        ],
        more: [...open, later, drop],
      };
    case 'major':
      return {
        main: [
          { act: 'approve', label: '同意' },
          { act: 'later', label: '先不做' },
        ],
        more: [{ act: 'start', label: '现在就做' }, setup, drop, remove],
      };
    case 'ask':
      return {
        main: [{ act: 'open', label: '去看看' }],
        more: [later, drop],
      };
    case 'test': {
      const back: BoardChoice = { act: 'back', label: '还有问题' };
      const fine: BoardChoice = { act: 'done', label: '没问题' };
      return t.decide && t.task_id
        ? {
            main: [{ act: 'open', label: '去看看' }, fine],
            more: [back, later, drop],
          }
        : { main: [fine, back], more: [...open, later, drop] };
    }
    case 'stopped':
      return {
        main: [
          { act: 'resume', label: '接着做' },
          { act: 'next', label: '放回“接下来”' },
        ],
        more: [...open, end, later, drop],
      };
    case 'remind':
      return {
        main: [
          { act: 'start', label: '现在做' },
          { act: 'later', label: '再等等' },
        ],
        more: [{ act: 'next', label: '放进“接下来”' }, setup, drop, remove],
      };
  }
  switch (place) {
    case 'now':
      return {
        // Which task does it is not known yet when it has only just begun.
        main: open,
        more: [end, later, drop],
      };
    // How it is ended has a place of its own beside these, by endActOf.
    case 'finished':
      return {
        main: [{ act: 'open', label: '打开会话' }],
        more: [later, drop],
      };
    // Its turn and its place in the line are changed by lineActs.
    case 'lined':
      return { main: [], more: [setup, drop, remove] };
    case 'next':
      return {
        main: [{ act: 'start', label: '开始做' }, later],
        more: [
          ...(t.queue ? [{ act: 'line' as const, label: '放回排队' }] : []),
          setup,
          end,
          drop,
          remove,
        ],
      };
    case 'later':
      return {
        main: [
          { act: 'next', label: t.settled ? TAKE_BACK : '拿出来做' },
          { act: 'later', label: '改日期或原因' },
        ],
        more: [drop, remove],
      };
    default:
      if (t.state === 'dropped')
        return {
          main: [{ act: 'next', label: '拿回来' }],
          more: [...open, remove],
        };
      return {
        main: [
          ...(t.settled ? [{ act: 'next' as const, label: TAKE_BACK }] : []),
          { act: 'back', label: '还有问题' },
        ],
        more: [...open, remove],
      };
  }
}

// changeFor is the change an act makes by itself; the others need more from the user, or are no change.
export function changeFor(t: Thing, act: BoardAct): TodoChange | undefined {
  // What the user looks at may have changed since.
  if (t.off) return undefined;
  const version = t.version;
  switch (act) {
    case 'approve':
      return { version, approved: true };
    case 'done':
      return { version, state: 'done' };
    case 'agree':
      return { version, state: 'dropped', replaced_by: t.replace_ask?.id };
    case 'keep':
      return { version, replaced_by: '' };
    case 'next':
      return { version, state: 'next', remind_at: '' };
    default:
      return undefined;
  }
}

// The words that send a task on that was stopped.
export const GO_ON = '接着做。';

// needsSetup is whether the user has to say more before something can begin: nobody knows where it is to be done, or
// the device is too old to begin it, as its answer says.
export const needsSetup = (t: Thing, status = 0): boolean =>
  // What a boss wrote says where, also when that is on another device.
  (!t.project && !t.place && !t.queue) || status === 404;

type Host = { id: string; name: string; info?: Info | null; mine?: boolean };

// goesAlong says what becomes of a thing the device from keeps when the user begins it on the device to (decision 0281).
export function goesAlong(
  from: Host,
  to: Host,
): { how: 'here' | 'along' | 'stays'; note: string } {
  if (from.id === to.id) return { how: 'here', note: '' };
  const stays = '这件事不会跟着过去，还留在任务板上，做完要自己去结束。';
  if (to.mine === false)
    return { how: 'stays', note: `「${to.name}」是别人分享给你的，${stays}` };
  if (!from.info?.hands_todos)
    return { how: 'stays', note: `「${from.name}」上的 Rift 是旧版，${stays}` };
  return {
    how: 'along',
    note: `这件事会跟着交给「${to.name}」，任务板上还是同一件。`,
  };
}

// beginThere has a thing handed to the device to before make makes the task for it there. When none comes of that, the
// device from finds out where the thing is, so that it is free again.
export async function beginThere<T>(
  thing: { id: string; from: string; to: string },
  hand: (req: TodoHand) => Promise<Todo>,
  make: (
    link: Pick<
      CreateTaskRequest,
      'todo_id' | 'todo_device_id' | 'todo_task_id'
    >,
  ) => Promise<T>,
): Promise<T> {
  const held = await hand({ device_id: thing.to });
  try {
    return await make({
      todo_id: thing.id,
      todo_device_id: thing.from,
      todo_task_id: held.moving?.task_id,
    });
  } catch (e) {
    await hand({}).catch(() => {});
    throw e;
  }
}

// startPrompt is what a new task is told to do about a thing.
export function startPrompt(t: Thing): string {
  if (t.queue?.start.request.text) return t.queue.start.request.text;
  return [
    t.title,
    t.text,
    t.why && `为什么要做：${t.why}`,
    ownWords(t.note) && `备注：${ownWords(t.note)}`,
  ]
    .filter(Boolean)
    .join('\n\n');
}

// originOf says where a thing is from.
export function originOf(t: Thing): string {
  return [
    t.project ? dirName(t.project) : t.place?.name,
    t.added_by ? `由「${t.added_by.title}」提出` : '你加的',
    t.auto && t.task_id && '空闲时自动开始的',
  ]
    .filter(Boolean)
    .join(' · ');
}

// quickAsks are questions one tap away.
export function quickAsks(t: Thing): string[] {
  const place = placeOf(t);
  if (place === 'finished')
    return ['做成什么样了？', '还差什么？', '什么时候能试？'];
  switch (t.wait) {
    case 'major':
      return ['没看懂，换个说法', '不做会怎样？', '有别的办法吗？'];
    case 'test':
      return ['没看懂，换个说法', '改了什么？', '要怎么测？'];
    case 'stopped':
      return ['为什么停下了？', '现在是什么状态？'];
  }
  return place === 'now'
    ? ['做到哪了？', '还要多久？', '有没有拿不准的？']
    : ['没看懂，换个说法', '做完我会感觉到什么？'];
}

// How many days a done thing was finished ago, as a heading.
export function doneDay(iso: string, now: Date): string {
  const day = (d: Date) =>
    new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const at = new Date(iso);
  const ago = Math.round((day(now) - day(at)) / 86_400_000);
  if (ago <= 0) return '今天';
  if (ago === 1) return '昨天';
  return `${at.getMonth() + 1} 月 ${at.getDate()} 日`;
}

// asksIn lists what a boss asks the user's yes for in a conversation, what was asked first at the top; self is the id of
// the device that '' stands for, where there is one (decision 0221).
export function asksIn(
  boards: Boards,
  task: { device: string; id: string },
  self: string,
): Thing[] {
  const here = (d: string) => d || self;
  return things(boards)
    .filter(
      (t) =>
        t.ask?.task_id === task.id &&
        here(t.ask.device_id || t.device) === here(task.device) &&
        (t.wait === 'major' || t.ask.answered),
    )
    .sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at));
}

// passedOver is whether the user went on talking since something was asked, or last changed: its card then takes one
// line, so that it is not in the way.
export function passedOver(t: Thing, events: Event[]): boolean {
  const said = events.findLast(
    (e) => e.type === 'user_message' && !e.from?.length,
  );
  return !!said && Date.parse(said.ts) > Date.parse(t.updated_at);
}

// askedText is all that the user reads of what they are asked: another one means that they have to look again.
export const askedText = (t: Thing): string =>
  JSON.stringify([
    t.title,
    t.text ?? '',
    t.why ?? '',
    t.major ?? '',
    t.ask?.start?.request.text ?? '',
  ]);

// hasMoved is whether what was read of it is no longer what it says. Work written for what stands there already is more
// to read, and nothing else than before.
export function hasMoved(was: string, now: string): boolean {
  if (was === now) return false;
  const [a, b] = [was, now].map((s) => JSON.parse(s) as string[]);
  return a.some((s, i) => s !== b[i] && (s !== '' || i < 4));
}

export const askNote = (t: Thing): string =>
  t.ask?.start ? '你批准后马上开工' : '你批准后由它安排开工';

// settledText is what became of it, for a card there is nothing more to do about.
export function settledText(a: TodoAnswer): { text: string; bad?: boolean } {
  const why = a.note ? `：${a.note}` : '';
  switch (a.said) {
    case 'yes':
      if (a.failed) return { text: `你批准了，但没能开始${why}`, bad: true };
      return {
        text: a.task_id ? '你批准了，已经开始做' : '你批准了，等它安排开工',
      };
    case 'later':
      return { text: `你没有批准，先放着${why}` };
    case 'no':
      return { text: `你没有批准，不做了${why}` };
    case 'done':
      return { text: '你说不用再做，已结束' };
    default:
      return { text: '你把它删掉了' };
  }
}
