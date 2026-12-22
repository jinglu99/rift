import { useState } from 'react';
import { deletePrompt } from '../../shared/deletion';
import type { DeviceTask } from '../../shared/state';
import { ConfirmDialog } from './ConfirmDialog';
import {
  canDeleteWorktree,
  useWorktreeStatus,
  WorktreeChoice,
} from './WorktreeArchiveDialog';
import type { DeleteOptions } from './routes';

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
  const st = useWorktreeStatus(task, p.worktree);
  const [checked, setChecked] = useState(false);
  const worktree = checked && canDeleteWorktree(st);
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
      onConfirm={() =>
        props.onConfirm(
          // Changes made after this was asked are not what the user agreed to lose.
          worktree ? { worktree, keepDirty: !st?.has_changes } : {},
        )
      }
      onCancel={props.onCancel}
    >
      {st && (
        <WorktreeChoice
          task={task}
          status={st}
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
  return (
    <ConfirmDialog
      danger
      title="后台还有命令在运行"
      body={
        <>
          「{props.task.title}」这一轮已经结束，但后台还有命令或子 Agent 在跑。
          <b>删除会停掉它们。</b>
        </>
      }
      confirmLabel="停掉并删除"
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    />
  );
}
