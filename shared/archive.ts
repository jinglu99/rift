import type { Task, TaskStatus } from './types';

// Running and waiting tasks still have an agent at work, so riftd refuses to archive them (decision 0055).
export function canArchive(status: TaskStatus): boolean {
  return status !== 'running' && status !== 'waiting';
}

// Why a task cannot be archived right now, or undefined when it can.
export function archiveBlocker(status: TaskStatus): string | undefined {
  if (status === 'running') return '正在运行，不能归档';
  if (status === 'waiting') return '在等你处理，不能归档';
  return undefined;
}

// Tasks one "archive all" in this project would archive; mirrors riftd's ArchiveWorkdir.
export function archivableIn<T extends Task & { device: string }>(
  tasks: T[],
  device: string,
  workdir: string,
): T[] {
  return tasks.filter(
    (t) =>
      t.device === device &&
      (t.workdir === workdir || t.worktree_of === workdir) &&
      !t.chat &&
      !t.archived &&
      canArchive(t.status),
  );
}

export function inView<T extends Task>(tasks: T[], archived: boolean): T[] {
  return tasks.filter((t) => Boolean(t.archived) === archived);
}
