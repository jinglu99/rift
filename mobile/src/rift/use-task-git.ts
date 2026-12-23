import { routes } from '@shared/routes';
import type { DeviceTask } from '@shared/state';
import type { TaskGit } from '@shared/types';
import { useEffect, useRef, useState } from 'react';

import { useRiftClient } from './context';

// How long after a step the branch is read again: steps often come in bursts.
const SETTLE = 1000;

// useTaskGit follows which branch the task's folder is on, which the agent's steps may switch; gen grows with them.
// Until the device has told, a task in a worktree of its own shows the branch made for it.
export function useTaskGit(
  task: DeviceTask | undefined,
  online: boolean,
  gen: number,
): TaskGit | null {
  const client = useRiftClient();
  const [got, setGot] = useState<{ key: string; git: TaskGit }>();
  const asked = useRef('');
  const { device = '', id = '', key = '', status, chat } = task ?? {};
  const wanted = online && !!key && !chat;
  useEffect(() => {
    if (!client || !wanted) return;
    let live = true;
    const wait = asked.current === key ? SETTLE : 0;
    asked.current = key;
    const timer = setTimeout(() => {
      client.run<TaskGit>(routes.taskGit(device, id)).then(
        (git) => live && setGot({ key, git }),
        () => {},
      );
    }, wait);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [client, wanted, device, id, key, status, gen]);
  if (got?.key === key) return got.git;
  return task?.branch
    ? { branch: task.branch, worktree: !!task.worktree_of }
    : null;
}
