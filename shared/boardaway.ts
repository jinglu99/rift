import {
  actsOf,
  type Boards,
  endActs,
  haltText,
  movingText,
  type Off,
  openColumns,
  placeOf,
  type Thing,
  waitOf,
  waitsFor,
} from './board';
import { clockTime } from './format';

// What the board says of the things of a device that is away: they stay where they were, grey, and nothing can be done
// about them until it is back (decision 0279).

type Name = (device: string) => string;

const quoted = (devices: string[], name: Name) =>
  devices.map((d) => `「${name(d)}」`).join('、');

// reachable is whether something can be done about t now: its device is there and has said how t is since it came back.
export const reachable = (
  t: Thing,
  online: (device: string) => boolean,
): boolean => online(t.device) && !t.off;

export const seenAt = (off: Off, now: Date): string => clockTime(off.at, now);

function how(t: Thing): string {
  const moving = movingText(t);
  if (moving) return moving.now;
  switch (placeOf(t)) {
    case 'you':
      switch (waitOf(t)) {
        case 'test':
          return t.decide ? `要你定：${t.decide}` : '做好了，等你看';
        case 'stopped':
          return haltText(t.halt);
        case 'replaced':
          return `「${t.replace_ask?.title}」接着做了，问你能不能结束`;
        default:
          return waitsFor[waitOf(t)];
      }
    case 'now':
      return t.card?.blocked
        ? `卡住了：${t.card.blocked}`
        : t.card?.doing || '正在做';
    case 'finished':
      return '做完了，还没检查';
    case 'lined':
      return '在排队';
    case 'next':
      return t.approved ? '你同意了，还没开始' : '还没人做';
    case 'later':
      return '暂时不做';
    case 'done':
      return '已结束';
  }
}

export const wasText = (t: Thing): string => `离线前：${how(t)}`;

// A name in Latin letters stands apart from what follows.
const apart = (name: string, words: string) =>
  `${name}${/[\w)]$/.test(name) ? ' ' : ''}${words}`;

// offPlace is which device it is on, on its card, and offRow all there is to say of it in a list.
export const offPlace = (t: Thing, name: Name): string =>
  t.off?.back
    ? `${name(t.device)}，正在读最新的`
    : apart(name(t.device), '离线');

export const offRow = (t: Thing, name: Name): string =>
  `${offPlace(t, name)}，${wasText(t)}`;

// offBar stands on the page of a thing where its buttons were.
export function offBar(
  t: Thing,
  name: Name,
  now: Date,
): { title: string; until: string; text: string } {
  const act =
    placeOf(t) === 'finished'
      ? endActs.done
      : actsOf(t).main.find((a) => a.act !== 'open');
  const at = t.off ? seenAt(t.off, now) : '';
  return {
    title: t.off?.back
      ? `正在读「${name(t.device)}」上最新的`
      : `「${name(t.device)}」离线了`,
    until: `${t.off?.back ? '读到' : '连上'}后才能${act ? `点「${act.label}」` : '操作'}`,
    text: `上面是${/^\d+:/.test(at) ? '今天 ' : ''}${at} 看到的样子，那以后可能变过。`,
  };
}

export const askAway = (t: Thing, name: Name): string =>
  `「${name(t.device)}」连上后才能接着聊`;
export const talkAway = '以前聊过的也要等连上才看得到';
// For what the user was about to confirm when the device went.
export const wentAway = '那台设备离线了，连上后看一下最新的再点';

const isOpen = (t: Thing) => openColumns.includes(placeOf(t));
const asks = (list: Thing[]) => list.filter((t) => placeOf(t) === 'you').length;

// awayNotes say below the title which devices are away, how many of what is shown is theirs and since when, and how much
// of that waited for the user then: it is in no count.
export function awayNotes(p: {
  boards: Boards;
  shown: Thing[];
  name: Name;
  now: Date;
}): string[] {
  const { name, now } = p;
  const offs = Object.entries(p.boards).flatMap(([device, b]) =>
    b?.off
      ? [
          {
            device,
            off: b.off,
            n: p.shown.filter((t) => t.device === device && isOpen(t)).length,
          },
        ]
      : [],
  );
  const back = offs.filter((x) => x.off.back);
  const away = offs.filter((x) => !x.off.back);
  const grey = away.filter((x) => x.n && !x.off.long);
  const none = away.filter((x) => !x.n);
  const of = (list: typeof offs) =>
    quoted(
      list.map((x) => x.device),
      name,
    );
  const out: string[] = [];
  if (grey.length) {
    const n = grey.reduce((sum, x) => sum + x.n, 0);
    const at =
      grey.length === 1 ? ` ${seenAt(grey[0].off, now)} 看到` : '最后看到';
    const then = asks(
      p.shown.filter((t) => grey.some((x) => x.device === t.device)),
    );
    const live = asks(p.shown.filter((t) => !t.off));
    out.push(
      `${of(grey)}离线，灰的 ${n} 件是${at}的样子` +
        (then
          ? `。其中 ${then} 件当时在等你${live ? `，没算进这 ${live} 件` : ''}`
          : ''),
    );
  }
  if (none.length === 1)
    out.push(
      `${of(none)}离线，${seenAt(none[0].off, now)} 看到时这里没有它的事`,
    );
  else if (none.length) out.push(`${of(none)}离线，最后看到时这里没有它们的事`);
  if (back.length) out.push(`正在读${of(back)}上最新的`);
  return out;
}

// awayHead is the title while no computer is there: what is below is how it was, not that there is nothing. known is
// false until it is known which are there.
export function awayHead(p: {
  boards: Boards;
  shown: Thing[];
  known: boolean;
}): { title: string; sub: string } {
  const open = p.shown.filter(isOpen);
  const then = asks(open.filter((t) => !t.off?.long));
  return {
    title: p.known ? '电脑都离线了' : '正在连接电脑',
    sub: !Object.keys(p.boards).length
      ? '连上后才能看'
      : !open.length
        ? '连上后才能处理。最后看到时这里没有事'
        : `连上后才能处理。下面是最后看到的样子${then ? `，当时有 ${then} 件等你` : ''}`,
  };
}

export type LongAway = {
  device: string;
  title: string;
  note: string;
  things: Thing[];
};

// longAway are the devices that were not there for a week, each in one line that opens.
export function longAway(shown: Thing[], name: Name, now: Date): LongAway[] {
  const by = new Map<string, Thing[]>();
  for (const t of shown)
    if (t.off?.long && isOpen(t))
      by.set(t.device, [...(by.get(t.device) ?? []), t]);
  const rank = (t: Thing) => openColumns.indexOf(placeOf(t));
  return [...by].map(([device, things]) => {
    const at = new Date(things[0].off?.at ?? '');
    const days = Math.floor((now.getTime() - at.getTime()) / 86_400_000);
    const then = asks(things);
    return {
      device,
      title: `${name(device)} ${days} 天没上线`,
      note: `${at.getMonth() + 1} 月 ${at.getDate()} 日看到有 ${things.length} 件没结束${then ? `，其中 ${then} 件在等你` : ''}`,
      things: things.sort((a, b) => rank(a) - rank(b)),
    };
  });
}

// whereOf is the device to name on a thing: on a computer only another one, on a phone, which is none of them, each
// once there are two.
export const whereOf = (
  device: string,
  p: { self: boolean; computers: number; name: Name },
): string => ((p.self ? device !== '' : p.computers > 1) ? p.name(device) : '');
