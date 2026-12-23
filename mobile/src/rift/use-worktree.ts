import {
  freshChoice,
  type GroupChoice,
  groupRequest,
  readChoice,
  readyRepos,
  rememberChoice,
} from '@shared/groupworktree';
import { type WorktreeChoice, worktreeRequest } from '@shared/newworktree';
import { routes } from '@shared/routes';
import type { NewWorktree, Project, WorktreeOptions } from '@shared/types';
import { useEffect, useState } from 'react';

import { useRiftClient } from './context';
import { useKept } from './kept';
import { local } from './local';

type Form = WorktreeChoice & {
  // The device and folder it is about; another one starts over.
  of: string;
  group: GroupChoice;
};

const blank = (of: string): Form => ({
  of,
  on: false,
  branch: '',
  base: '',
  carry: false,
  group: freshChoice,
});

export const WORKTREE = 'new.worktree';

// useWorktree is whether a new task gets a worktree of its own, and how. Only the device's owner may make one, so
// offered is false for others, and for a chat.
export function useWorktree(p: {
  device: string;
  workdir: string;
  project: Project | undefined;
  offered: boolean;
}) {
  const { device, workdir, project, offered } = p;
  const client = useRiftClient();
  const of = `${device}\n${workdir}`;
  const [kept, keep] = useKept<Form>(WORKTREE, () => blank(''));
  const form = kept.of === of ? kept : blank(of);
  const [got, setGot] = useState<{
    of: string;
    opts?: WorktreeOptions;
    error?: string;
  }>({ of: '' });
  const isGroup = !!project?.multi_repo;
  const ready = readyRepos(project);
  const set = (to: Partial<Form>) =>
    keep((f) => ({ ...(f.of === of ? f : blank(of)), ...to }));

  useEffect(() => {
    if (!client || !offered) return;
    let live = true;
    setGot({ of });
    client.run<WorktreeOptions>(routes.worktreeOptions(device, workdir)).then(
      (opts) => {
        if (!live) return;
        setGot({ of, opts });
        keep((f) =>
          f.of === of
            ? f
            : {
                ...blank(of),
                branch: opts.default_branch ?? '',
                base: opts.current ?? '',
                group: isGroup
                  ? readChoice(local, device, workdir)
                  : freshChoice,
              },
        );
      },
      (e: unknown) =>
        live &&
        setGot({ of, error: e instanceof Error ? e.message : String(e) }),
    );
    return () => {
      live = false;
    };
  }, [client, offered, of, device, workdir, isGroup, ready, keep]);

  const opts = offered && got.of === of ? (got.opts ?? null) : null;
  const error = got.of === of ? (got.error ?? '') : '';
  const on = isGroup ? form.group.on : form.on;
  const request: NewWorktree | undefined = isGroup
    ? groupRequest(opts, form.branch, form.group)
    : worktreeRequest(opts, form);
  return {
    offered,
    isGroup,
    opts,
    error,
    form,
    set,
    on: on && !!opts?.ok,
    toggle: (to: boolean) =>
      isGroup ? set({ group: { ...form.group, on: to } }) : set({ on: to }),
    request,
    // Why a task cannot start with this, or ''.
    problem:
      isGroup && offered && on && !opts && !error
        ? '还在检查项目组里的仓库，请稍等'
        : request && !request.branch
          ? '先填写 worktree 的分支名'
          : request?.repos?.length === 0
            ? '至少选一个仓库，或者关掉“新建 worktree”'
            : '',
    started: () => {
      if (isGroup && opts?.ok)
        rememberChoice(local, device, workdir, form.group);
    },
  };
}

export type WorktreeStore = ReturnType<typeof useWorktree>;
