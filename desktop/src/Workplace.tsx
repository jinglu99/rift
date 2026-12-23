import { useEffect, useRef, useState } from 'react';
import { dirName, type DeviceTask } from '../../shared/state';
import type { TaskGit } from '../../shared/types';
import { repoBranch, reposLabel } from '../../shared/groupworktree';
import { Icon } from './Icon';
import { Menu } from './Menu';

// How long after a step the branch is read again: steps often come in bursts.
const settleMs = 1000;

// useTaskGit follows which branch the task's folder is on: read when the task opens and again after the agent's steps,
// as those may switch it. Until the answer is there, a task with a worktree of its own shows the branch made for it.
export function useTaskGit(
  task: DeviceTask,
  online: boolean,
  gen: number,
): TaskGit | null {
  const { device, id, key, status } = task;
  const [got, setGot] = useState<{ key: string; git: TaskGit } | null>(null);
  const asked = useRef('');
  const wanted = online && !task.chat;
  useEffect(() => {
    if (!wanted) return;
    let live = true;
    const wait = asked.current === key ? settleMs : 0;
    asked.current = key;
    const timer = setTimeout(() => {
      void window.rift.taskGit(device, id).then((r) => {
        if (live && r.ok) setGot({ key, git: r.data });
      });
    }, wait);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [wanted, device, id, key, status, gen]);
  if (got?.key === key) return got.git;
  return task.branch
    ? { branch: task.branch, worktree: !!task.worktree_of }
    : null;
}

// Workplace says where the task works: device, folder and branch. The folder opens in the file manager when it is on
// this computer, otherwise in the files panel.
export function Workplace(props: {
  task: DeviceTask;
  deviceName: string;
  git: TaskGit | null;
  here: boolean;
  disabled: boolean;
  onOpen: () => void;
}) {
  const { task, git } = props;
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  const tree = git?.worktree || !!task.worktree_of;
  const kind = task.chat ? '对话文件夹' : tree ? '工作区' : '项目目录';
  return (
    <span className="route grow">
      <span className="wp-part wp-dev">
        <Icon name="laptop" size={12} />
        {props.deviceName}
      </span>
      <button
        className="wp-part wp-dir"
        aria-label={`打开${kind} ${dirName(task.workdir)}`}
        title={`${kind}：${task.workdir}\n${props.here ? '点击在访达中打开' : '点击在右侧文件浏览器里打开'}`}
        disabled={props.disabled}
        onClick={props.onOpen}
      >
        <Icon name="folder" size={12} />
        <span className="wp-t">{dirName(task.workdir)}</span>
        {tree && <span className="wp-tag">工作区</span>}
      </button>
      {!!git?.repos?.length && (
        <button
          className="wp-part wp-dir"
          aria-haspopup="menu"
          aria-expanded={menu !== null}
          title="查看每个仓库现在的分支"
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            setMenu(menu ? null : { x: r.left, y: r.bottom + 4 });
          }}
        >
          <Icon name="branch" size={12} />
          <span className="wp-t">{reposLabel(git.repos)}</span>
        </button>
      )}
      {menu && !!git?.repos?.length && (
        <Menu
          x={menu.x}
          y={menu.y}
          label="每个仓库现在的分支，点一下复制"
          items={git.repos.map((r) => ({
            label: r.name,
            path: repoBranch(r),
            onPick: () => void window.rift.copy(r.branch || r.commit || ''),
          }))}
          onClose={() => setMenu(null)}
        />
      )}
      {git?.branch && (
        <span className="wp-part" title={`当前分支：${git.branch}`}>
          <Icon name="branch" size={12} />
          <span className="wp-t">{git.branch}</span>
        </span>
      )}
      {git?.commit && (
        <span
          className="wp-part"
          title={`没有在任何分支上，停在提交 ${git.commit}`}
        >
          <Icon name="branch" size={12} />
          <span className="wp-t">不在分支上（{git.commit}）</span>
        </span>
      )}
    </span>
  );
}
