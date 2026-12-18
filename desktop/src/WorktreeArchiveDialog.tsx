import { useEffect, useState } from 'react';
import type { WorktreeStatus } from '../../shared/types';
import type { DeviceTask } from '../../shared/state';
import { ConfirmDialog } from './ConfirmDialog';
import { worktreeArchiveNote } from './newworktree';

// Archives a worktree task, optionally deleting its worktree; a shared user's riftd refuses the status, so they
// only get to archive.
export function WorktreeArchiveDialog(props: {
  task: DeviceTask;
  onConfirm: (deleteWorktree: boolean) => void;
  onCancel: () => void;
}) {
  const { task } = props;
  const [st, setSt] = useState<WorktreeStatus | null>(null);
  const [checked, setChecked] = useState(false);
  useEffect(() => {
    let live = true;
    void window.rift.worktreeStatus(task.device, task.id).then((r) => {
      if (live && r.ok) setSt(r.data);
    });
    return () => {
      live = false;
    };
  }, [task.device, task.id]);
  const canDelete = !!st && !st.blocker;
  const del = checked && canDelete;
  return (
    <ConfirmDialog
      title={`归档「${task.title}」？`}
      body="归档后可以在左侧栏底部的“已归档”里找回。"
      confirmLabel={del ? '归档并删除' : '归档'}
      onConfirm={() => props.onConfirm(del)}
      onCancel={props.onCancel}
    >
      {st && (
        <div className="fork-wt">
          <label className={`init-opt${canDelete ? '' : ' off'}`}>
            <input
              type="checkbox"
              checked={del}
              disabled={!canDelete}
              onChange={(e) => setChecked(e.target.checked)}
            />
            同时删除 worktree 目录
          </label>
          <div className="nt-wt-s mono">{task.workdir}</div>
          <div className="fork-opt-s">{worktreeArchiveNote(st)}</div>
        </div>
      )}
    </ConfirmDialog>
  );
}
