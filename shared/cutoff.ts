import type { Note } from './notify';
import type { DeviceTask } from './state';
import type { CutCause, CutOff, Task } from './types';

// Tasks that something other than the user cut off at their work, a sleep of the computer or a restart, and that go on
// when the user says so (decision 0223).

export const isCut = (t: Task): t is Task & { cut_off: CutOff } =>
  t.status === 'interrupted' && !!t.cut_off;

// remindsOf is whether the lists put t before the user: later on it can still go on from its conversation.
export const remindsOf = (t: Task): boolean =>
  isCut(t) && !t.archived && !t.cut_off.later;

const whys: Record<CutCause, string> = {
  sleep: '电脑睡眠时断开',
  restart: '重启时断开',
  '': '没做完就断开了',
};

// cutWhy says in a few words what cut it off; a cause from a newer riftd is not known here.
export const cutWhy = (c: Pick<CutOff, 'cause'>): string =>
  whys[c.cause ?? ''] ?? whys[''];

export const cutHead = (n: number): string => `${n} 个任务上次没做完`;

export const waitingForNet = '正在等网络恢复…';
export const notDone = '上次没做完';

const stripped = (s: string) => s.trim().replace(/[。.]$/, '');

// cutDock is what the conversation of t says above the message box.
export function cutDock(c: CutOff): {
  title: string;
  text: string;
  bad?: boolean;
  button: string;
} {
  if (c.going) return { title: notDone, text: waitingForNet, button: '继续' };
  if (c.failed)
    return {
      title: '没能继续',
      text: `${stripped(c.failed)}。什么都没有执行，可以再试一次`,
      bad: true,
      button: '再试一次',
    };
  return {
    title: notDone,
    text: `${cutWhy(c)}${c.cause ? '了' : ''}。继续后会先核对做到哪了，再接着做`,
    button: '继续',
  };
}

// cutLine is the line below its title in the lists; place is where it is.
export function cutLine(
  c: CutOff,
  place: (string | undefined)[],
  boss?: string,
): { text: string; bad?: boolean } {
  if (c.going) return { text: waitingForNet };
  if (c.failed) return { text: stripped(c.failed), bad: true };
  return {
    text: [...place, boss ? `${boss}派出的` : cutWhy(c)]
      .filter(Boolean)
      .join(' · '),
  };
}

const TOLD_KEY = 'rift.notify.cuts';
const KEPT = 50;

type Store = Pick<Storage, 'getItem' | 'setItem'>;

// CutNews tells of each sleep or restart once, whatever it cut off, also over a restart of this client.
export class CutNews {
  private told: string[];

  constructor(private store: Store) {
    this.told = [];
    try {
      const v: unknown = JSON.parse(store.getItem(TOLD_KEY) ?? '[]');
      if (Array.isArray(v)) this.told = v.map(String);
    } catch {
      // It may be told of once more.
    }
  }

  // see returns the notification for t, or null when it is not news.
  see(t: DeviceTask): Note | null {
    if (!remindsOf(t) || !t.cut_off) return null;
    const id = `${t.device} ${t.cut_off.break}`;
    if (this.told.includes(id)) return null;
    this.told = [...this.told, id].slice(-KEPT);
    try {
      this.store.setItem(TOLD_KEY, JSON.stringify(this.told));
    } catch {
      // As above.
    }
    return {
      key: t.key,
      title: '有任务上次没做完',
      body: `${cutWhy(t.cut_off)}：${t.title}。打开 Rift 可以继续`,
    };
  }
}
