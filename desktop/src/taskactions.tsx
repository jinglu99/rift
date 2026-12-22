import { type ReactNode, useState } from 'react';
import { chatArchivePrompt, chatFolderUsers } from '../../shared/chat';
import { deleteReply, leftBehind, tooOld } from '../../shared/deletion';
import type { DeviceTask } from '../../shared/state';
import { ConfirmDialog } from './ConfirmDialog';
import { DeleteDialog, DeleteRunningDialog } from './DeleteDialog';
import type { DeleteOptions } from './routes';
import type { TaskAction } from './taskmenu';
import { WorktreeArchiveDialog } from './WorktreeArchiveDialog';

type Asking =
  | { about: 'archive' | 'delete'; task: DeviceTask }
  | { about: 'running'; task: DeviceTask; opt: DeleteOptions };

// useTaskActions does what the task menus offer, asking first where something is lost. The dialog it returns has to be
// shown; deleting is the key of the task being deleted.
export function useTaskActions(p: {
  tasks: DeviceTask[];
  me: string;
  onNotice: (text: string) => void;
  onDeleted: (task: DeviceTask) => void;
}): {
  act: (task: DeviceTask, action: TaskAction) => void;
  archive: (task: DeviceTask) => Promise<string>;
  dialog: ReactNode;
  deleting: string;
} {
  const [asking, setAsking] = useState<Asking | null>(null);
  const [deleting, setDeleting] = useState('');

  // archive resolves with what went wrong, or ''.
  const archive = async (
    t: DeviceTask,
    archived = true,
    deleteWorktree?: boolean,
  ) => {
    const r = await window.rift.setArchived(
      t.device,
      t.id,
      archived,
      deleteWorktree,
    );
    return r.ok ? '' : r.error;
  };
  const setArchived = async (
    t: DeviceTask,
    archived: boolean,
    deleteWorktree?: boolean,
  ) => {
    const why = await archive(t, archived, deleteWorktree);
    if (why) p.onNotice(`没能${archived ? '归档' : '取消归档'}：${why}`);
  };
  const setPinned = async (t: DeviceTask, pinned: boolean) => {
    const r = await window.rift.setPinned(t.device, t.id, pinned);
    // An older riftd has no such route, and says so in plain text.
    if (!r.ok)
      p.onNotice(
        `没能${pinned ? '置顶' : '取消置顶'}：${r.status === 404 && !r.data ? tooOld : r.error}`,
      );
  };
  const remove = async (t: DeviceTask, opt: DeleteOptions) => {
    setAsking(null);
    setDeleting(t.key);
    const r = await window.rift.deleteTask(t.device, t.id, opt);
    const got = deleteReply(r);
    setDeleting('');
    if (got.background) setAsking({ about: 'running', task: t, opt });
    else if (got.error) p.onNotice(`没能删除：${got.error}`);
    else {
      p.onDeleted(t);
      const left = r.ok ? leftBehind(t, r.data) : '';
      if (left) p.onNotice(left);
    }
  };

  const act = (t: DeviceTask, action: TaskAction) => {
    if (action === 'pin' || action === 'unpin')
      void setPinned(t, action === 'pin');
    else if (action === 'unarchive') void setArchived(t, false);
    else if (action === 'archive' && !t.chat && !t.worktree_of)
      void setArchived(t, true);
    else setAsking({ about: action, task: t });
  };

  const cancel = () => setAsking(null);
  const dialog = !asking ? null : asking.about === 'running' ? (
    <DeleteRunningDialog
      task={asking.task}
      onCancel={cancel}
      onConfirm={() =>
        void remove(asking.task, { ...asking.opt, stopBackground: true })
      }
    />
  ) : asking.about === 'delete' ? (
    <DeleteDialog
      task={asking.task}
      tasks={p.tasks}
      me={p.me}
      onCancel={cancel}
      onConfirm={(opt) => void remove(asking.task, opt)}
    />
  ) : asking.task.chat ? (
    <ArchiveChatDialog
      task={asking.task}
      users={chatFolderUsers(p.tasks, asking.task)}
      onCancel={cancel}
      onConfirm={() => {
        cancel();
        void setArchived(asking.task, true);
      }}
    />
  ) : (
    <WorktreeArchiveDialog
      task={asking.task}
      onCancel={cancel}
      onConfirm={(del) => {
        cancel();
        void setArchived(asking.task, true, del);
      }}
    />
  );
  return { act, archive, dialog, deleting };
}

function ArchiveChatDialog(props: {
  task: DeviceTask;
  users: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <ConfirmDialog
      title={`归档「${props.task.title}」？`}
      body={chatArchivePrompt(props.task.workdir, props.users)}
      confirmLabel={props.users ? '归档' : '归档并删除'}
      onCancel={props.onCancel}
      onConfirm={props.onConfirm}
    />
  );
}
