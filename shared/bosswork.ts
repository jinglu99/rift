import {
  type Boards,
  columns,
  placeOf,
  taskPlaces,
  type Thing,
  unchecked,
  waitOf,
  waitText,
} from './board';
import type { Boss } from './bosses';
import { isCut } from './cutoff';
import { type DeviceTask, onlyBackground } from './state';

// How many rows a boss has below it before the rest is behind a line; what waits for the user is never behind it.
export const FIRST = 3;

export type BossRow = {
  task: DeviceTask;
  // It waits for the user.
  yours: boolean;
  // What to say of it where its own state does not tell.
  ask?: string;
  // What the board has about it, when it is there to be looked at.
  thing?: Thing;
  // Where the board has it, when its state does not say: the boss has yet to check it, the user put it aside, or it is
  // over.
  stage?: 'finished' | 'later' | 'over';
};

export type BossWork = {
  // How much waits for the user and how much goes on.
  waiting: number;
  running: number;
  // How much is finished and has yet to be checked, which is neither.
  finished: number;
  // What always shows, and what is behind the line until the user asks for it.
  first: BossRow[];
  rest: BossRow[];
  // How much of what is not here the board has among what is over.
  older: number;
  // The same by whether it is over, for where there is room for all.
  open: BossRow[];
  unchecked: BossRow[];
  done: BossRow[];
  // The line, or '' when nothing is behind it, and what it says once all shows.
  more: string;
  less: string;
};

// bossWork is what a client shows below a boss (decision 0227): what waits for the user, then what goes on, then what has
// news for them (decision 0250), then what is stuck on a device that is away or was stopped, then what is finished, and
// at last what is over. What is on the board
// is where the board has it, so that the same waits for the user everywhere (decision 0229); what is not goes by its
// state.
export function bossWork(
  b: Boss,
  boards: Boards,
  online: (device: string) => boolean,
  // It came to an end the user has not looked at yet.
  fresh: (t: DeviceTask) => boolean = () => false,
): BossWork {
  const places = taskPlaces(boards);
  const thingOf = (t: DeviceTask) => places.get(t.id);
  const at = (t: DeviceTask) => Date.parse(t.active_at || t.updated_at);
  const placed = (t: DeviceTask) => {
    const thing = thingOf(t);
    return thing && placeOf(thing);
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
    if (!online(t.device) || goes(t)) return false;
    const place = placed(t);
    return place
      ? place === 'you'
      : asks.has(t) || (t.status === 'error' && shown.has(t));
  };
  const isFinished = (t: DeviceTask) =>
    online(t.device) && !goes(t) && placed(t) === 'finished';

  const later = (x: DeviceTask, y: DeviceTask) => at(y) - at(x);
  const yours = all
    .filter(isYours)
    .sort(
      (x, y) =>
        Number(x.status === 'error') - Number(y.status === 'error') ||
        later(x, y),
    );
  const finished = all.filter(isFinished).sort(later);
  const others = b.under.filter((t) => !isYours(t) && !isFinished(t));
  const going = others.filter((t) => online(t.device) && goes(t));
  const away = others.filter((t) => !online(t.device) && t.status !== 'idle');
  const stopped = others.filter(
    (t) => online(t.device) && t.status === 'interrupted' && !goes(t),
  );
  const listed = new Set([...going, ...away, ...stopped]);
  const over = others.filter((t) => !listed.has(t));

  const row = (t: DeviceTask): BossRow => {
    const thing = thingOf(t);
    const place = placed(t);
    const yours = isYours(t);
    return {
      task: t,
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
            ? { stage: 'over' }
            : {}),
    };
  };
  const open = [...going, ...away, ...stopped];
  const calm = [...away, ...stopped, ...finished, ...over];
  const news = calm.filter(fresh).sort(later);
  const behind = [...going, ...news, ...calm.filter((t) => !news.includes(t))];
  const room = Math.max(0, FIRST - yours.length);
  const rest = behind.slice(room);
  const known = new Set([...yours, ...behind]);
  return {
    // The boss itself may ask as well, which is no row below it.
    waiting: b.waiting - asks.size + yours.length,
    running: going.length,
    finished: finished.length,
    first: [...yours, ...behind.slice(0, room)].map(row),
    rest: rest.map(row),
    // A board that is not here in full may have the rest.
    older: b.work.filter(
      (t) =>
        !known.has(t) &&
        (placed(t) === 'done' || !!boards[t.device]?.more_done),
    ).length,
    open: [...yours, ...open].map(row),
    unchecked: finished.map(row),
    done: over.map(row),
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
