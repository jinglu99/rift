import type { Task, Todo, TodoColumn, TodoWait, WorkStand } from './types';

// How one task of a work stands on the board, or what is to become one. internal/works/stand.go has the same, and both go
// by shared/examples/works/stands.json.
export type WorkPart = {
  task_id?: string;
  todo_id?: string;
  column: TodoColumn;
  wait?: TodoWait;
  ready?: string;
  dropped?: boolean;
};

// What the user is told first of several things that wait for them.
const waitRank: TodoWait[] = ['ask', 'stopped', 'major', 'remind'];
const rank = (w?: TodoWait): number => {
  const i = w ? waitRank.indexOf(w) : -1;
  return i < 0 ? waitRank.length : i;
};

export const partOfTodo = (t: Todo): WorkPart => ({
  task_id: t.task_id,
  todo_id: t.id,
  column: t.shows ?? t.column,
  wait: t.wait,
  ready: t.ready,
  dropped: t.state === 'dropped',
});

// A task that is not on the board, such as a check or a merge. internal/tasks/workview.go has the same, and both go by
// shared/examples/works/columns.json.
export function partOfTask(t: Task): WorkPart {
  const at = (column: TodoColumn, wait?: TodoWait): WorkPart => ({
    task_id: t.id,
    column,
    wait,
  });
  // The user put it away: nothing waits for it any more.
  if (t.archived) return at('done');
  if (t.status === 'waiting') return at('you', 'ask');
  if (
    t.status === 'running' ||
    (t.status === 'idle' && t.background_running) ||
    t.cut_off?.going
  )
    return at('now');
  // Also one that had stopped: what it was told since goes out by itself once the folder is free.
  if (t.waits_for) return at('next');
  return t.status === 'error' || t.status === 'interrupted'
    ? at('you', 'stopped')
    : at('done');
}

// Where a work stands as a whole: what one of its tasks needs of the user comes first, and that they can try it only once
// all of them are through. riftd works out the same for what it keeps; what waits in line on the device of the boss is for
// a client to add. Ended is that the user said it is right, which goes for what there was by then: whatever is given away
// later counts anew, on the board or not.
export function standOf(ended: boolean, parts: WorkPart[]): WorkStand {
  const see: WorkPart[] = [];
  const tries: WorkPart[] = [];
  // Over are those the board says are over, aside those that were never on it and are through: nobody called them right.
  let [doing, waiting, done, over, aside] = [0, 0, 0, 0, 0];
  for (const p of parts) {
    if (p.dropped || p.column === 'later') continue;
    if (p.column === 'you' && p.wait !== 'test') see.push(p);
    else if (p.column === 'you') {
      done++;
      tries.push(p);
    } else if (p.column === 'finished') done++;
    else if (p.column === 'done') {
      done++;
      if (p.todo_id) over++;
      else aside++;
    } else if (p.column === 'next') waiting++;
    else doing++;
  }
  const counts = {
    ...(doing ? { doing } : {}),
    ...(waiting ? { waiting } : {}),
    ...(done ? { done } : {}),
  };
  const named = (of: WorkPart[]): Partial<WorkStand> => {
    const task_ids = of.flatMap((p) => p.task_id ?? []);
    const todo_ids = of.flatMap((p) => p.todo_id ?? []);
    return {
      ...(task_ids.length ? { task_ids } : {}),
      ...(todo_ids.length ? { todo_ids } : {}),
    };
  };
  if (see.length) {
    const wait = see.reduce((a, b) =>
      rank(b.wait) < rank(a.wait) ? b : a,
    ).wait;
    return {
      column: 'you',
      ...(wait ? { wait } : {}),
      ...named(see),
      ...counts,
    };
  }
  if (doing + waiting > 0) return { column: 'now', ...counts };
  if (over + aside === done && (ended || over > 0))
    return { column: 'ended', ...counts };
  if (!done) return { column: 'empty', ...counts };
  if (tries.length) {
    const ready = tries[0].ready;
    return {
      column: 'you',
      wait: 'test',
      ...(ready ? { ready } : {}),
      ...named(tries),
      ...counts,
    };
  }
  return { column: 'checking', ...counts };
}

// Which of two goes before the other, as standOf has it.
const before = (s: WorkStand): number =>
  s.column === 'you'
    ? s.wait === 'test'
      ? 2
      : 0
    : ({ now: 1, checking: 3, ended: 4, empty: 5 }[s.column] ?? 1);

// joined is where a work stands of some of whose tasks only a says how they are, and b of the others.
export function joined(a: WorkStand, b: WorkStand): WorkStand {
  const [first, other] = before(b) < before(a) ? [b, a] : [a, b];
  const both = before(a) === before(b);
  const ids = (k: 'task_ids' | 'todo_ids') => {
    const all = [...(first[k] ?? []), ...((both && other[k]) || [])];
    return all.length ? { [k]: all } : {};
  };
  const sum = (k: 'doing' | 'waiting' | 'done') => {
    const n = (a[k] ?? 0) + (b[k] ?? 0);
    return n ? { [k]: n } : {};
  };
  const wait =
    both && rank(other.wait) < rank(first.wait) ? other.wait : first.wait;
  return {
    column: first.column,
    ...(wait ? { wait } : {}),
    ...(first.ready ? { ready: first.ready } : {}),
    ...ids('task_ids'),
    ...ids('todo_ids'),
    ...sum('doing'),
    ...sum('waiting'),
    ...sum('done'),
  };
}
