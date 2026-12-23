import { useState } from 'react';
import { deletePrompt, runningPrompt } from '../../shared/deletion';
import type { DeviceTask } from '../../shared/state';
import { ConfirmDialog } from './ConfirmDialog';
import { deleteOptions } from '../../shared/newworktree';
import type { DeleteOptions } from '../../shared/routes';
import { useWorktreeStatus, WorktreeChoice } from './WorktreeArchiveDialog';

// Asks before a task is deleted, naming what goes with it (decision 0129).
export function DeleteDialog(props: {
  task: DeviceTask;
  tasks: DeviceTask[];
  me: string;
  onConfirm: (opt: DeleteOptions) => void;
  onCancel: () => void;
}) {
  const { task } = props;
  const p = deletePrompt(task, props.tasks, props.me);
  const worktree = useWorktreeStatus(task, p.worktree);
  const [checked, setChecked] = useState(false);
  return (
    <ConfirmDialog
      danger
      title={p.title}
      body={
        <>
          {p.body}
          {p.warning && <b>{p.warning}</b>}
          {p.path && <span className="dialog-path">{p.path}</span>}
        </>
      }
      confirmLabel="删除"
      onConfirm={() => props.onConfirm(deleteOptions(checked, worktree.status))}
      onCancel={props.onCancel}
    >
      {p.worktree && (
        <WorktreeChoice
          task={task}
          worktree={worktree}
          checked={checked}
          onChange={setChecked}
        />
      )}
      {p.notes.map((n) => (
        <div key={n} className="dialog-note">
          {n}
        </div>
      ))}
    </ConfirmDialog>
  );
}

// Asks once more when the turn is over but something it started still runs.
export function DeleteRunningDialog(props: {
  task: DeviceTask;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const p = runningPrompt(props.task);
  return (
    <ConfirmDialog
      danger
      title={p.title}
      body={
        <>
          {p.body}
          <b>{p.warning}</b>
        </>
      }
      confirmLabel={p.confirm}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    />
  );
}
