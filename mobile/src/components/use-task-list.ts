import { isUnseen } from '@shared/seen';
import { needsYou, type Row, sessionList } from '@shared/sessionlist';
import { askText, type DeviceTask, pendingRequests } from '@shared/state';
import type { Decision } from '@shared/types';
import { useCallback, useMemo } from 'react';

import { useTaskMenu } from '@/components/task-menu';
import { useSettled } from '@/components/use-settled';
import { open } from '@/layout/go';
import { usePanes } from '@/layout/panes';
import { hiddenProjects } from '@/rift/marks';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useNow } from '@/rift/use-now';

const nothing: ReadonlySet<string> = new Set();

// useTaskList is the tasks as every client lays them out (decision 0130), and what can be done with them from a list.
export function useTaskList(p: {
  // The archived tasks instead of the others.
  archived?: boolean;
  // The one device to show, if any.
  only: string | undefined;
  // Groups hold all of their tasks, also those that are on top.
  whole?: boolean;
  limit?: number;
  expanded?: ReadonlySet<string>;
}) {
  const { archived = false, whole = false, limit = Infinity } = p;
  const { expanded = nothing } = p;
  const store = useTaskStore();
  const { state, decide, me, order, deviceName, deviceOnline, same } = store;
  const { view, history, earlierHistory, seen } = store;
  const hidden = hiddenProjects.useAll();
  const now = useNow();
  const openMenu = useTaskMenu();
  const { split, task: shown } = usePanes();
  const openTask = useCallback(
    (t: DeviceTask) => {
      if (t.key !== shown || !split)
        open(taskHref(t.device, t.id), split && shown !== undefined);
    },
    [split, shown],
  );

  // A device that is gone from the account takes the filter with it.
  const only =
    p.only !== undefined && order.includes(p.only) ? p.only : undefined;
  const tasks = useMemo(() => Object.values(state.tasks), [state.tasks]);
  const list = useMemo(
    () =>
      sessionList({
        tasks,
        archived,
        view,
        device: only,
        me,
        online: deviceOnline,
        same,
        hidden,
        order,
        deviceName,
        expanded,
        limit,
        whole,
        seen,
        now,
      }),
    [
      tasks,
      archived,
      view,
      only,
      me,
      deviceOnline,
      same,
      hidden,
      order,
      deviceName,
      expanded,
      limit,
      whole,
      seen,
      now,
    ],
  );

  // The request of each task that waits for the user, once its history is there.
  const asks = new Map(
    list.waiting.map(({ task: t }) => [
      t.key,
      pendingRequests(state.events[t.key] ?? [])[0],
    ]),
  );
  // Another request at the top moves all the others, under a tap that was meant for one of them.
  const settled = useSettled(
    [...asks].map(([key, ask]) => `${key} ${ask?.request_id}`).join(),
  );
  const answer = useCallback(
    (t: DeviceTask, requestId: string, decision: Decision) =>
      settled()
        ? decide(t.device, t.id, requestId, { decision })
        : Promise.resolve(null),
    [settled, decide],
  );
  // What is at the top of the first page: what is going on, what was a short while ago and what was pinned.
  const { recent } = list;
  const there = new Set(recent.map((r) => r.task.key));
  const pinned = list.pinned.filter((r) => !there.has(r.task.key));
  const top = {
    rows: [...recent, ...pinned],
    name: [recent.length && '最近', pinned.length && '置顶']
      .filter(Boolean)
      .join('和'),
  };
  const problem = (t: DeviceTask) => {
    if (!asks.has(t.key)) return '';
    return (
      history(t.device, t.id).error || earlierHistory(t.device, t.id).error
    );
  };
  return {
    list,
    top,
    tasks,
    only,
    now,
    openTask,
    openMenu,
    answer,
    problem,
    asks,
    waitingOn: (id: string) =>
      tasks.filter((t) => t.device === id && needsYou(t, me, deviceOnline))
        .length,
    inArchive: tasks.filter(
      (t) => t.archived && (only === undefined || t.device === only),
    ).length,
    // What a TaskRow is told about its row.
    rowProps: (row: Row) => ({
      row,
      me,
      ask: asks.has(row.task.key) ? askText(asks.get(row.task.key)) : undefined,
      problem: problem(row.task),
      selected: split && row.task.key === shown,
      unseen: isUnseen(row.task, me, seen),
      deviceName,
      now,
      onOpen: openTask,
      onLongPress: openMenu,
    }),
  };
}

export type TaskListing = ReturnType<typeof useTaskList>;
