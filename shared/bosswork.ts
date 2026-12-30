import {
  type Boards,
  columns,
  placeOf,
  taskPlaces,
  things,
  type Thing,
  unchecked,
  waitOf,
  waitText,
} from './board';
import { type Boss, STAYS } from './bosses';
import { type Ended, isEnded } from './ended';
import { isCut } from './cutoff';
import { type Hands, handsOf, lineOrder, stopsOf } from './line';
import { type DeviceTask, onlyBackground } from './state';

// calledOn is what a task is called where the board goes first, also while its device is away.
export const calledOn = (t: DeviceTask, onBoard?: { title: string }): string =>
  onBoard?.title || t.called || t.title;

// How many rows a boss has below it before the rest is behind a line.
export const FIRST = 3;

export type BossRow = {
  task: DeviceTask;
  // What it is called: as on the board, or like its conversation when it is not there.
  name: string;
  // What the board has about it.
  about?: Thing;
  // It waits for the user.
  yours: boolean;
  // What to say of it where its own state does not tell.
  ask?: string;
  // What the board has about it, when it is there to be looked at.
  thing?: Thing;
  // Where the board has it, when its state does not say: the boss has yet to check it, the user put it aside, or it is
  // over.
  stage?: 'finished' | 'later' | 'over';
  // The user ended it unchecked since the app began, which can be taken back.
  ended?: boolean;
};

export type BossWork = {
  // How much waits for the user and how much goes on.
  waiting: number;
  running: number;
  // How much is finished and has yet to be checked, which is neither.
  finished: number;
  // All of it by when something last happened in it, the latest first: what always shows, and what is behind the line
  // until the user asks for it.
  first: BossRow[];
  rest: BossRow[];
  // How much of what is not here the board has among what is over.
  older: number;
  // Those of them whose conversation is still here, the latest first.
  past: BossRow[];
  // The same by whether it is over, for where there is room for all: what waits for the user, goes on, is stuck on a
  // device that is away or was stopped; then what is finished, and at last what is over.
  open: BossRow[];
  unchecked: BossRow[];
  done: BossRow[];
  // How much is at work out of how much may be, where the device of the boss counts it, what waits for room, and whether that
  // stands still (decision 0270).
  hands?: Hands;
  lined: Thing[];
  stopped: boolean;
  // The line, or '' when nothing is behind it, and what it says once all shows.
  more: string;
  less: string;
};

// bossWork is what a client shows below a boss (decisions 0227, 0255). What is on the board is where the board has it, so
// that the same waits for the user everywhere (decision 0229); what is not goes by its state.
export function bossWork(
  b: Boss,
  boards: Boards,
  online: (device: string) => boolean,
  ended: Ended = {},
  now = new Date(),
): BossWork {
  const places = taskPlaces(boards);
  const thingOf = (t: DeviceTask) => places.get(t.id);
  const at = (t: DeviceTask) => Date.parse(t.active_at || t.updated_at);
  const placed = (t: DeviceTask) => {
    const thing = thingOf(t);
    if (thing) return placeOf(thing);
    // Its board is not here: what was known when it was last seen.
    return t.unchecked && !online(t.device) ? 'finished' : undefined;
  };
  const asks = new Set(b.asking);
  const shown = new Set(b.under);
  const all = [...b.under, ...b.work.filter((t) => !shown.has(t))];
  const goes = (t: DeviceTask) =>
    t.status === 'running' ||
    onlyBackground(t) ||
    (isCut(t) && !!t.cut_off.going);
  const isLook = (t: DeviceTask) => {
    const thing = thingOf(t);
    return (
      t.status === 'idle' &&
      !!thing &&
      placeOf(thing) === 'you' &&
      waitOf(thing) === 'test'
    );
  };
  const isYours = (t: DeviceTask) => {
    if (t.status === 'waiting') return asks.has(t);
    if (!online(t.device) || goes(t) || thingOf(t)?.off) return false;
    const place = placed(t);
    return place
      ? place === 'you'
      : asks.has(t) || (t.status === 'error' && shown.has(t));
  };
  // What was finished when its device went away is still not over.
  const isFinished = (t: DeviceTask) =>
    (online(t.device) || t.status === 'idle') &&
    !goes(t) &&
    placed(t) === 'finished';
  // What its board said when its device was last there: how it is now nobody knows, so it is in no count (decision 0279).
  const known = (t: DeviceTask) => online(t.device) && !thingOf(t)?.off;
  const wasOpen = (t: DeviceTask) => {
    const thing = thingOf(t);
    return (
      !!thing?.off && !thing.off.long && ['you', 'now'].includes(placeOf(thing))
    );
  };
  const wasEnded = (t: DeviceTask) => {
    const thing = thingOf(t);
    return !!thing && isEnded(ended, thing);
  };
  // What was taken away for the user of late, which they are to see and may take back.
  const wasTaken = (t: DeviceTask) => {
    const thing = thingOf(t);
    return (
      !!thing?.settled &&
      now.getTime() - Date.parse(thing.done_at || thing.updated_at) < STAYS
    );
  };

  const later = (x: DeviceTask, y: DeviceTask) => at(y) - at(x);
  const yours = all
    .filter(isYours)
    .sort(
      (x, y) =>
        Number(x.status === 'error') - Number(y.status === 'error') ||
        later(x, y),
    );
  const finished = all.filter(isFinished).sort(later);
  // What the user has just ended is below its boss, however long ago its task was at it.
  const others = all.filter(
    (t) =>
      (shown.has(t) || wasEnded(t) || wasTaken(t) || wasOpen(t)) &&
      !isYours(t) &&
      !isFinished(t),
  );
  const going = others.filter((t) => online(t.device) && goes(t));
  const away = others.filter(
    (t) =>
      !going.includes(t) &&
      (wasOpen(t) || (!online(t.device) && t.status !== 'idle')),
  );
  const stopped = others.filter(
    (t) =>
      online(t.device) &&
      t.status === 'interrupted' &&
      !goes(t) &&
      !away.includes(t),
  );
  const open = [...going, ...away, ...stopped];
  const over = others.filter((t) => !open.includes(t));

  const row = (t: DeviceTask): BossRow => {
    const thing = thingOf(t);
    const place = placed(t);
    const yours = isYours(t);
    return {
      task: t,
      name: calledOn(t, thing),
      ...(thing ? { about: thing } : {}),
      yours,
      // Its own state says of the others what they ask.
      ...(yours && thing && ['idle', 'interrupted'].includes(t.status)
        ? { ask: waitText(thing) }
        : {}),
      ...(isLook(t) && yours ? { thing } : {}),
      ...(goes(t) || yours || !place
        ? {}
        : place === 'finished' || place === 'later'
          ? {
              stage: place,
              ask: place === 'finished' ? unchecked : columns.later,
            }
          : place === 'done'
            ? { stage: 'over', ...(wasEnded(t) ? { ended: true } : {}) }
            : {}),
    };
  };
  const hands = handsOf(boards, b.device, b.category, online);
  const lined = things(b.category ? { [b.device]: boards[b.device] } : {})
    .filter(
      (t) =>
        placeOf(t) === 'lined' &&
        t.queue?.start.caller.category_id === b.category?.id,
    )
    .sort(lineOrder);
  const listed = [...yours, ...open, ...finished, ...over].sort(later);
  const rest = listed.slice(FIRST);
  const past = b.work.filter((t) => !listed.includes(t)).sort(later);
  return {
    // The boss itself may ask as well, which is no row below it.
    waiting: b.waiting - asks.size + yours.length,
    running: going.length,
    finished: finished.filter(known).length,
    first: listed.slice(0, FIRST).map(row),
    rest: rest.map(row),
    // A board that is not here in full may have the rest.
    older: past.filter(
      (t) => placed(t) === 'done' || !!boards[t.device]?.more_done,
    ).length,
    past: past.map(row),
    open: [...yours, ...open].map(row),
    unchecked: finished.map(row),
    done: over.map(row),
    ...(hands ? { hands } : {}),
    lined,
    stopped: !!hands && stopsOf(hands).length > 0,
    more: rest.length ? moreText(rest.length, '件') : '',
    less: '收起',
  };
}

// moreText is the line that shows the rest of a long list, the same below a boss and in a project (decision 0237).
export const moreText = (n: number, unit: '件' | '个'): string =>
  `查看更多，还有 ${n} ${unit}`;

// What leads from the work of a boss to what was over before that, on the board.
export const olderText = '更早结束的';

// bossFold is where a client keeps that the user folded the work of a boss: by what it is in charge of, so that it stays
// when the boss moves to another device.
export const bossFold = (b: Boss): string =>
  `boss:${b.task.category_id ?? b.key}`;
