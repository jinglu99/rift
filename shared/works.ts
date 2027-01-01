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

// A task that is not on the board, such as a check or a merge.
export function partOfTask(t: Task): WorkPart {
  const at = (column: TodoColumn, wait?: TodoWait): WorkPart => ({
    task_id: t.id,
    column,
    wait,
  });
  if (t.status === 'waiting') return at('you', 'ask');
  if (t.cut_off?.going) return at('now');
  if (t.status === 'error' || t.status === 'interrupted')
    return at('you', 'stopped');
  return at(t.status === 'running' || t.background_running ? 'now' : 'done');
}

// Where a work stands as a whole: what one of its tasks needs of the user comes first, and that they can try it only once
// all of them are through. riftd works out the same for what it keeps; what waits in line on the device of the boss is for
// a client to add.
export function standOf(ended: boolean, parts: WorkPart[]): WorkStand {
  const see: WorkPart[] = [];
  const tries: WorkPart[] = [];
  let [doing, waiting, done, over] = [0, 0, 0, 0];
  for (const p of parts) {
    if (p.dropped || p.column === 'later') continue;
    if (p.column === 'you' && p.wait !== 'test') see.push(p);
    else if (p.column === 'you') {
      done++;
      tries.push(p);
    } else if (p.column === 'finished') done++;
    else if (p.column === 'done') {
      done++;
      over++;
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
  if (ended) return { column: 'ended', ...counts };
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
  if (!done) return { column: 'empty', ...counts };
  if (over === done) return { column: 'ended', ...counts };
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
