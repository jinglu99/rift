import { useEffect, useState } from 'react';
import type { WorktreeStatus } from '../../shared/types';
import type { DeviceTask } from '../../shared/state';
import { ConfirmDialog } from './ConfirmDialog';
import {
  canDeleteWorktree,
  worktreeArchiveNote,
} from '../../shared/newworktree';

type Worktree = { status: WorktreeStatus | null; error: string };

// useWorktreeStatus asks what deleting the task's worktree would lose; riftd refuses to tell a shared user, who may not
// delete it.
export function useWorktreeStatus(task: DeviceTask, wanted = true): Worktree {
  const [got, setGot] = useState<Worktree>({ status: null, error: '' });
  const { device, id } = task;
  useEffect(() => {
    if (!wanted) return;
    let live = true;
    void window.rift.worktreeStatus(device, id).then((r) => {
      if (!live) return;
      setGot(
        r.ok ? { status: r.data, error: '' } : { status: null, error: r.error },
      );
    });
    return () => {
      live = false;
    };
  }, [device, id, wanted]);
  return got;
}

// The question whether the worktree goes too, for the dialogs that archive or delete its task.
export function WorktreeChoice(props: {
  task: DeviceTask;
  worktree: Worktree;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  const { status, error } = props.worktree;
  const can = canDeleteWorktree(status);
  return (
    <div className="wt-choice">
      <label className={`init-opt${can ? '' : ' off'}`}>
        <input
          type="checkbox"
          checked={props.checked && can}
          disabled={!can}
          onChange={(e) => props.onChange(e.target.checked)}
        />
        同时删除 worktree 目录
      </label>
      <div className="dialog-path">{props.task.workdir}</div>
      <div className="fork-opt-s">{worktreeArchiveNote(status, error)}</div>
    </div>
  );
}

// Archives a worktree task, optionally deleting its worktree.
export function WorktreeArchiveDialog(props: {
  task: DeviceTask;
  onConfirm: (deleteWorktree: boolean) => void;
  onCancel: () => void;
}) {
  const { task } = props;
  const worktree = useWorktreeStatus(task);
  const [checked, setChecked] = useState(false);
  const del = checked && canDeleteWorktree(worktree.status);
  return (
    <ConfirmDialog
      title={`归档「${task.title}」？`}
      body="归档后可以在左侧栏底部的“已归档”里找回。"
      confirmLabel={del ? '归档并删除' : '归档'}
      onConfirm={() => props.onConfirm(del)}
      onCancel={props.onCancel}
    >
      <WorktreeChoice
        task={task}
        worktree={worktree}
        checked={checked}
        onChange={setChecked}
      />
    </ConfirmDialog>
  );
}
