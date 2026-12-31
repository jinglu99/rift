import {
  type Boards,
  columns,
  type Place,
  placeOf,
  things,
  type Thing,
} from './board';
import { clockTime } from './format';
import { askedQuote, type Quote } from './quote';
import type { SettledNote, Todo, TodoChange, TodoWords } from './types';

// What was taken off the board without a click of the user: by what they said to a boss, or once they had read it. It is
// always said, and they can take it back (decision 0271).

export const takenTag = '替你收的';
export const TAKE_BACK = '拿回来';
export const theWords = '看原话';

// takenWhy is what it was taken away by; '' when the user ended it, or put it aside, themselves.
export function takenWhy(t: Todo): string {
  const s = t.settled;
  if (!s) return '';
  // Clearing the board is by their words as well (decision 0287).
  if (s.words) return `你说“${s.words.text}”`;
  if (s.by === 'seen') return '你看过，自动收走';
  if (s.by === 'swept') return '你早看过，一起收走的';
  return takenTag;
}

// ownNote is the note of a thing without the words of the user, which riftd has in it for clients from before.
export function ownNote(t: Todo): string {
  const note = t.note ?? '';
  const said = t.settled?.words && `说“${t.settled.words.text}”`;
  const at = said ? note.indexOf(said) : -1;
  return at < 0 || !/^你 \d+ 月 \d+ 日$/.test(note.slice(0, at))
    ? note
    : note.slice(at + said!.length).replace(/^。/, '');
}

const today = (ts: string, now: Date) =>
  new Date(ts).toDateString() === now.toDateString();

export type TakenHow = {
  name: string;
  // What the user wrote then, where and when.
  words?: { text: string; where: string };
  text: string;
};

// takenHow says on the page of a thing how it was taken away; aside is whether they said that in a talk beside the
// conversation with the boss.
export function takenHow(
  t: Todo,
  now: Date,
  aside = false,
): TakenHow | undefined {
  const s = t.settled;
  if (!s) return undefined;
  const name = t.state === 'later' ? '怎么放下的' : '怎么结束的';
  const w = s.words;
  if (!w && s.by === 'said')
    return {
      name,
      text: `${s.boss || '总管'}按你说的话收走的，原话要等那台设备连上才看得到。`,
    };
  if (!w)
    return {
      name,
      text:
        s.by === 'swept'
          ? '只有结论，你早看过，和别的一起收走的。'
          : '只有结论，没有要你定的。你看过 10 分钟后自动收走的，你没有亲手点过。',
    };
  const chat = w.chat || s.boss || '总管';
  const at = clockTime(w.ts, now);
  return {
    name,
    words: {
      text: w.message || w.text,
      where: [
        aside ? `你在单独聊「${chat}」里说的` : `你在和${chat}的对话里说的`,
        at && today(w.ts, now) ? `今天 ${at}` : at,
      ]
        .filter(Boolean)
        .join('，'),
    },
    text: `${(!aside && s.boss) || '总管'}按这句话收走的，你没有亲手点过。`,
  };
}

// backNote says what taking it back comes to.
export const backNote = (t: Todo): string =>
  t.settled?.state === 'later'
    ? `「${TAKE_BACK}」放回「${columns.later}」。`
    : t.task_id
      ? `「${TAKE_BACK}」放回「${columns.you}」，之后只有你能结束它。`
      : `「${TAKE_BACK}」放回「${columns.next}」。`;

export const awayToTakeBack = `离线了，连上后才能${TAKE_BACK}`;
export const notTakenBack = (why: string): string => `没能${TAKE_BACK}：${why}`;

export type TakenNow = {
  note: SettledNote;
  thing?: Thing;
  // Where it is by now.
  state: string;
  // It is still where it was put, and can be taken back from here.
  back: boolean;
};

const putIn = (n: SettledNote): Place =>
  n.state === 'later' ? 'later' : 'done';

// takenNow is how something a boss took away in a conversation on device stands by now. The board tells, not the
// conversation: the user may have taken it back since, also elsewhere.
export function takenNow(
  n: SettledNote,
  p: {
    boards: Boards;
    device: string;
    online: (device: string) => boolean;
  },
): TakenNow {
  const thing = things(p.boards).find((t) => t.id === n.id);
  const to = columns[putIn(n)];
  if (!thing) {
    const device = n.device_id || p.device;
    const board = p.boards[device];
    const state = !p.online(device)
      ? `${to}，那台设备离线了`
      : !board
        ? to
        : board.more_done && putIn(n) === 'done'
          ? `${to}，在任务板上能找到`
          : '不在任务板上了';
    return { note: n, state, back: false };
  }
  const by = thing.settled?.words;
  if (by?.seq === n.words.seq && by.chat_id === n.words.chat_id)
    return p.online(thing.device) && !thing.off
      ? { note: n, thing, state: to, back: true }
      : { note: n, thing, state: `${to}，${awayToTakeBack}`, back: false };
  const place = placeOf(thing);
  return {
    note: n,
    thing,
    state:
      thing.kept && place === 'you'
        ? `拿回来了，在「${columns.you}」`
        : `现在在「${columns[place]}」`,
    back: false,
  };
}

// What the user read before Rift took such things away by itself: in one line, to go together once they say so.
export const readLong = (
  list: Thing[],
  online: (device: string) => boolean,
): Thing[] =>
  list.filter(
    (t) =>
      t.read === 'long' && placeOf(t) === 'you' && online(t.device) && !t.off,
  );
export const longHead = (n: number): string => `有 ${n} 件早看过的结论`;
export const SWEEP = '一起收走';
export const sweepOf = (t: Thing): TodoChange => ({
  version: t.version,
  state: 'done',
  read: true,
});

// sweepAll has all of them go, one after another, and says why some did not, or ''.
export async function sweepAll(
  list: Thing[],
  change: (t: Thing, req: TodoChange) => Promise<string | null>,
): Promise<string> {
  const whys: string[] = [];
  for (const t of list) {
    const why = await change(t, sweepOf(t));
    if (why) whys.push(why);
  }
  return whys.length ? `有 ${whys.length} 件没收走：${whys[0]}` : '';
}

export const takenHead = (n: number): string => `按你说的收走 ${n} 件`;

// wordsQuote leads to where the user said that, from the conversation chat.
export const wordsQuote = (w: TodoWords, chat: string): Quote =>
  askedQuote({
    text: w.message || w.text,
    seq: w.seq,
    ts: w.ts,
    ...(w.chat_id === chat ? {} : { chat_id: w.chat_id, chat: w.chat }),
  });
