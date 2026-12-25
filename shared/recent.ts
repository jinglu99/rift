import { bossy } from './bosses';
import { placeKey, taskDir } from './sameproject';
import { isPinned, type Row, type SessionList } from './sessionlist';
import { activeAt, type DeviceTask } from './state';

const FIRST = 4;

// recentRows are the tasks at hand and the pinned ones together, the last active first (decision 0161). Of the
// projects in hidden only what is pinned shows.
export function recentRows(
  list: SessionList,
  hidden: ReadonlySet<string> = new Set(),
): Row[] {
  const pinned = new Set(list.pinned.map((r) => r.task.key));
  const shows = (t: DeviceTask) =>
    t.chat || bossy(t) || !hidden.has(placeKey(t.device, taskDir(t)));
  return [
    ...list.pinned,
    ...list.recent.filter((r) => !pinned.has(r.task.key) && shows(r.task)),
  ]
    .map((r) => ({ ...r, time: activeAt(r.task) }))
    .sort((a, b) => Date.parse(b.time) - Date.parse(a.time));
}

// firstRows are those that show before the user asks for all: a pinned one is never folded away.
export const firstRows = (rows: Row[], me: string): Row[] =>
  rows.filter((r, i) => i < FIRST || isPinned(r.task, me));
