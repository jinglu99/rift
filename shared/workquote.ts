import { type About, type PanelRow, panelTasks, stateWord } from './bosspanel';
import type { BossRow, BossWork } from './bosswork';
import { isCut, notDone } from './cutoff';
import { localTime, MAX_QUOTES, type Quote } from './quote';
import { hideTasks } from './tasklink';

// A quote that only says which task a message is about, how it stands and how its last result begins; who gets it looks
// up the rest (decision 0263).

const MOST_NAME = 60;
const MOST_RESULT = 200;

const clip = (s: string, most: number) => {
  const all = [...s];
  return all.length > most ? `${all.slice(0, most).join('')}…` : s;
};

// one is words of a task on one line that say nothing to a machine: they name no other task, and no file for Claude Code
// to attach, which it does for an "@" after a space.
const one = (s: string) =>
  hideTasks(s).replace(/\s+/g, ' ').replaceAll('@', '＠').trim();

// calledAs is the name of a task as it stands in a sentence.
export const calledAs = (r: BossRow) => clip(one(r.name), MOST_NAME);

// How it stands, in words for the agent, to whom the user is someone else.
function stands(r: BossRow, p: About): string {
  const { task: t } = r;
  const talk = p.boss.talks.find((x) => x.id === t.parent_task_id);
  const away = !p.online(t.device);
  const state = isCut(t)
    ? notDone
    : t.status === 'waiting'
      ? '有一步要用户批准'
      : r.yours && r.ask && !r.thing
        ? one(r.ask).replaceAll('你', '用户')
        : stateWord(
            t,
            r.thing ? 'you' : r.stage === 'over' ? 'done' : r.stage,
          ).replace('等你', '等用户');
  // First, as it may be all there is room for.
  return [
    away ? `设备离线，最后知道的是“${state}”` : state,
    (t.device !== p.boss.device || away) &&
      `在「${one(p.deviceName(t.device))}」上`,
    talk && `在单独聊「${one(talk.title)}」里派的`,
  ]
    .filter(Boolean)
    .join('，');
}

// How its last result begins, as far as the board has one.
function result(r: BossRow): string {
  const { result: got, card } = r.about ?? {};
  const at = card && (card.blocked || card.doing || card.did?.at(-1));
  const through = r.thing || r.stage === 'finished' || r.stage === 'over';
  const said = (through ? got || at : at || got) || r.task.last_error;
  return clip(one(said ?? ''), MOST_RESULT);
}

// workQuote is what a message that is about r takes along.
export function workQuote(r: BossRow, p: About): Quote {
  const name = calledAs(r);
  const at = localTime(p.now.toISOString());
  return {
    by: '任务板',
    ...(at ? { at } : {}),
    kind: 'work',
    chat: name,
    task: r.task.id,
    text: [
      `[${name.replaceAll('[', '【').replaceAll(']', '】')}](rift-task:${r.task.id})`,
      stands(r, p),
      result(r),
    ]
      .filter(Boolean)
      .join('\n'),
  };
}

// rowsOf are all of the tasks a boss gave away that a message can be about, in the order they are offered: what waits
// for the user, goes on or stands still, then what is through. The talks with it are none.
const rowsOf = (w: BossWork): BossRow[] => {
  const { open, finished, done } = panelTasks(w);
  return [...open, ...finished, ...done];
};

const plain = (s: string) => s.toLowerCase().replace(/\s+/g, '');

// findWork are those with q in their name, also the ones that were over long ago; without q the others.
export function findWork(w: BossWork, q: string): BossRow[] {
  const want = plain(q);
  if (!want) return rowsOf(w);
  return [...rowsOf(w), ...w.past].filter((r) =>
    plain(`${r.name}\n${r.task.title}`).includes(want),
  );
}

export const rowOf = (w: BossWork, task?: string): BossRow | undefined =>
  [...rowsOf(w), ...w.past].find((r) => r.task.id === task);

// workNow is q as things are by now; what is not here any more stays as it was.
export function workNow(
  q: Quote,
  w: BossWork | undefined,
  p: About | undefined,
): Quote {
  const r = q.kind === 'work' && w && p && rowOf(w, q.task);
  return r ? workQuote(r, p) : q;
}

// workAt is where a task is among what a message quotes, or -1.
export const workAt = (quotes: Quote[], task: string): number =>
  quotes.findIndex((q) => q.kind === 'work' && q.task === task);

// standing is what a row of the page says where nothing above it tells what is through.
export const standing = ({ look, text }: PanelRow): string =>
  look === 'finished'
    ? `已完成，${text}`
    : look === 'done'
      ? `${text}结束`
      : text;

// goneNote says of a task that is not here what may have become of it: one on a device that is away may just not be known.
export const goneNote = (away: string[]): string =>
  away.length > 0
    ? `现在看不到这个任务：可能已经删除，也可能在${away.map((d) => `「${d}」`).join('、')}上，现在离线`
    : '这个任务已经删除';

// onlyNames is whether a message says nothing but which tasks it is about.
export function onlyNames(text: string, quotes: Quote[]): boolean {
  const about = quotes.filter((q) => q.kind === 'work');
  const rest = about.reduce((s, q) => s.replaceAll(`「${q.chat}」`, ''), text);
  // A mere question mark asks something.
  return rest !== text && !/[\p{L}\p{N}?？]/u.test(rest);
}
export const ONLY_NAMES = '再写一句要怎么做，才能发送';

// nothingFound says that no task is called q, and which devices may have one that cannot be seen now.
export function nothingFound(
  q: string,
  boss: string,
  away: string[],
): { text: string; note: string } {
  return {
    text: `没有找到叫「${q.trim()}」的任务`,
    note: [
      `只找${boss}派出去的，不含已归档的`,
      away.length > 0 &&
        `${away.map((d) => `「${d}」`).join('、')}现在离线，上面的可能找不到`,
    ]
      .filter(Boolean)
      .join('。'),
  };
}

export const quotesFold = (n: number) =>
  `已引用 ${n} 条，最多 ${MAX_QUOTES} 条`;
