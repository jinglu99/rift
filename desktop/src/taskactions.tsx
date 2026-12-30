import { type ReactNode, useReducer, useState } from 'react';
import type { EndAct } from '../../shared/board';
import { chatArchivePrompt, chatFolderUsers } from '../../shared/chat';
import { deleteReply, leftBehind, tooOld } from '../../shared/deletion';
import type { DeviceTask } from '../../shared/state';
import { ConfirmDialog } from './ConfirmDialog';
import { DeleteDialog, DeleteRunningDialog } from './DeleteDialog';
import type { DeleteOptions } from '../../shared/routes';
import type { TaskAction } from './taskmenu';
import { WorktreeArchiveDialog } from './WorktreeArchiveDialog';

export type Asking =
  | { about: 'archive' | 'delete'; task: DeviceTask }
  | { about: 'running'; task: DeviceTask; opt: DeleteOptions };

// line is the questions to ask, the first one on screen. One that comes up later waits: swapping it in would put it
// under a click meant for the other.
export const line = (q: Asking[], a: Asking | 'answered'): Asking[] =>
  a === 'answered' ? q.slice(1) : [...q, a];

// useTaskActions does what the task menus offer, asking first where something is lost. The dialog it returns has to be
// shown; deleting has the keys of the tasks being deleted.
export function useTaskActions(p: {
  tasks: DeviceTask[];
  me: string;
  onNotice: (text: string) => void;
  onDeleted: (task: DeviceTask) => void;
  // The user need not look at it.
  onRead: (task: DeviceTask) => void;
  // Ends what it did on the board, or takes that back.
  onEnd: (task: DeviceTask, act: EndAct) => void;
}): {
  act: (task: DeviceTask, action: TaskAction) => void;
  archive: (task: DeviceTask) => Promise<string>;
  dialog: ReactNode;
  deleting: ReadonlySet<string>;
} {
  const [questions, ask] = useReducer(line, []);
  const [deleting, setDeleting] = useState<ReadonlySet<string>>(new Set());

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
    setDeleting((d) => new Set(d).add(t.key));
    const r = await window.rift.deleteTask(t.device, t.id, opt);
    const got = deleteReply(r);
    setDeleting((d) => new Set([...d].filter((key) => key !== t.key)));
    if (got.background) ask({ about: 'running', task: t, opt });
    else if (got.error) p.onNotice(`没能删除：${got.error}`);
    else {
      p.onDeleted(t);
      const left = r.ok ? leftBehind(t, r.data) : '';
      if (left) p.onNotice(left);
    }
  };

  const act = (t: DeviceTask, action: TaskAction) => {
    if (action === 'read') p.onRead(t);
    else if (action === 'end' || action === 'unend')
      p.onEnd(t, action === 'end' ? 'done' : 'next');
    else if (action === 'pin' || action === 'unpin')
      void setPinned(t, action === 'pin');
    else if (action === 'unarchive') void setArchived(t, false);
    else if (action === 'archive' && !t.chat && !t.worktree_of)
      void setArchived(t, true);
    else ask({ about: action, task: t });
  };

  const asking = questions[0];
  const answered = () => ask('answered');
  // The key keeps what was ticked in one question out of the next.
  const key = asking && `${asking.about} ${asking.task.key}`;
  const dialog = !asking ? null : asking.about === 'running' ? (
    <DeleteRunningDialog
      key={key}
      task={asking.task}
      onCancel={answered}
      onConfirm={() => {
        answered();
        void remove(asking.task, { ...asking.opt, stopBackground: true });
      }}
    />
  ) : asking.about === 'delete' ? (
    <DeleteDialog
      key={key}
      task={asking.task}
      tasks={p.tasks}
      me={p.me}
      onCancel={answered}
      onConfirm={(opt) => {
        answered();
        void remove(asking.task, opt);
      }}
    />
  ) : asking.task.chat ? (
    <ArchiveChatDialog
      key={key}
      task={asking.task}
      users={chatFolderUsers(p.tasks, asking.task)}
      onCancel={answered}
      onConfirm={() => {
        answered();
        void setArchived(asking.task, true);
      }}
    />
  ) : (
    <WorktreeArchiveDialog
      key={key}
      task={asking.task}
      onCancel={answered}
      onConfirm={(del) => {
        answered();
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
