import { agentName } from './format';
import { type Boss, bossFor, bossy } from './bosses';
import { MAX_QUOTES, type Quote, TOO_MANY_QUOTES } from './quote';
import { activeAt, type DeviceTask } from './state';

// How many conversations are listed before anything is searched for.
const RECENT = 30;

export type Chats = {
  recent: DeviceTask[];
  bosses: DeviceTask[];
  // Those on devices that cannot be reached now.
  away: DeviceTask[];
};

// chatsToQuote are the user's conversations besides here, the last one first.
export function chatsToQuote(
  tasks: DeviceTask[],
  here: DeviceTask,
  me: string,
  online: (device: string) => boolean,
): Chats {
  const mine = tasks
    .filter(
      (t) =>
        t.key !== here.key &&
        !t.archived &&
        (!t.created_by || t.created_by === me),
    )
    .sort((a, b) => Date.parse(activeAt(b)) - Date.parse(activeAt(a)));
  const near = mine.filter((t) => online(t.device));
  return {
    bosses: near.filter((t) => t.role === 'boss'),
    recent: near.filter((t) => t.role !== 'boss').slice(0, RECENT),
    away: mine.filter((t) => !online(t.device)).slice(0, RECENT),
  };
}

// agentCalled is what the one who answers in t is called.
export const agentCalled = (t: DeviceTask, bosses: Boss[]): string =>
  (bossy(t) && bossFor(bosses, t)?.name) || agentName[t.agent];

// strangers names the boss that a conversation belongs to when it is not the one of here, who would not see it by
// itself. gave names the boss that gave a task away (byBoss).
export function strangers(
  from: DeviceTask,
  here: DeviceTask,
  bosses: Boss[],
  gave: Map<string, string>,
): string {
  const of = (t: DeviceTask) =>
    bossy(t) ? bossFor(bosses, t)?.name : gave.get(t.key);
  const name = of(from);
  return name && name !== of(here) ? name : '';
}

export const strangerNote = (
  from: string,
  here: string,
  boss: boolean,
  n: number,
) =>
  `这段来自${from}。发出后，${here}${boss ? '和它派出的任务' : ''}会看到这 ${n} 条，看不到其他的`;

// chosenNote says how many are chosen, along with those the message has already.
export function chosenNote(had: number, n: number): string {
  if (had + n > MAX_QUOTES) return TOO_MANY_QUOTES;
  if (n === 0)
    return had
      ? `已经引用 ${had} 条，最多 ${MAX_QUOTES} 条`
      : `勾选要引用的，最多 ${MAX_QUOTES} 条`;
  return had
    ? `已选 ${n} 条，加上已有的共 ${had + n} 条，最多 ${MAX_QUOTES} 条`
    : `已选 ${n} 条，最多 ${MAX_QUOTES} 条`;
}

// fromChat is q as quoted in here: one from elsewhere says which conversation it is from.
export const fromChat = (
  q: Quote,
  from: DeviceTask,
  here: DeviceTask,
): Quote =>
  from.key === here.key ? q : { ...q, chat: from.title, task: from.id };
