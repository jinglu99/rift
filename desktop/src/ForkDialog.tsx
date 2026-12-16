import { useEffect, useState } from 'react';
import type { ForkOptions, ForkWorktree } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';

// Asks where a fork works: in the source task's directory, or in a new git worktree on a new branch.
export function ForkDialog(props: {
  device: string;
  taskId: string;
  busy: boolean;
  onConfirm: (worktree?: ForkWorktree) => void;
  onCancel: () => void;
}) {
  const [opts, setOpts] = useState<ForkOptions | null>(null);
  const [optsErr, setOptsErr] = useState('');
  const [where, setWhere] = useState<'same' | 'worktree'>('same');
  const [branch, setBranch] = useState('');
  const [carry, setCarry] = useState(true);
  useEffect(() => {
    let live = true;
    void window.rift.forkOptions(props.device, props.taskId).then((r) => {
      if (!live) return;
      if (!r.ok) return setOptsErr(r.error);
      setOpts(r.data);
      setBranch(r.data.default_branch ?? '');
    });
    return () => {
      live = false;
    };
  }, [props.device, props.taskId]);

  const worktreeHint = optsErr
    ? `没能检查：${optsErr}`
    : !opts
      ? '正在检查…'
      : !opts.worktree_ok
        ? (opts.worktree_reason ?? '不能新建 worktree')
        : '在新分支的独立目录里改代码，和原任务的文件互不影响';
  const inWorktree = where === 'worktree';
  return (
    <ConfirmDialog
      title="从这一轮分叉出新任务？"
      body="新任务带着到这一轮为止的对话，Agent 也记得这些内容，之后两个任务互不影响。分叉只复制对话，不会把文件恢复到这一轮时的样子。"
      confirmLabel={props.busy ? '正在分叉…' : '分叉'}
      disabled={props.busy || (inWorktree && !branch.trim())}
      onConfirm={() =>
        props.onConfirm(
          inWorktree
            ? { branch: branch.trim(), carry_changes: carry && !!opts?.dirty }
            : undefined,
        )
      }
      onCancel={props.onCancel}
    >
      <div
        className="fork-where"
        role="radiogroup"
        aria-label="新任务在哪里工作"
      >
        <label className="fork-opt">
          <input
            type="radio"
            name="fork-where"
            checked={!inWorktree}
            onChange={() => setWhere('same')}
          />
          <span>
            <span className="fork-opt-t">留在当前目录</span>
            <span className="fork-opt-s">和原任务用同一个目录里的文件</span>
          </span>
        </label>
        <label className={`fork-opt${opts?.worktree_ok ? '' : ' off'}`}>
          <input
            type="radio"
            name="fork-where"
            checked={inWorktree}
            disabled={!opts?.worktree_ok}
            onChange={() => setWhere('worktree')}
          />
          <span>
            <span className="fork-opt-t">新建 worktree</span>
            <span className="fork-opt-s">{worktreeHint}</span>
          </span>
        </label>
      </div>
      {inWorktree && (
        <div className="fork-wt">
          <div className="pfield">
            <label htmlFor="fork-branch">分支名</label>
            <input
              id="fork-branch"
              className="inp mono"
              value={branch}
              spellCheck={false}
              onChange={(e) => setBranch(e.target.value)}
            />
          </div>
          {opts?.dirty && (
            <label className="init-opt">
              <input
                type="checkbox"
                checked={carry}
                onChange={(e) => setCarry(e.target.checked)}
              />
              带上未提交的改动
            </label>
          )}
        </div>
      )}
    </ConfirmDialog>
  );
}
