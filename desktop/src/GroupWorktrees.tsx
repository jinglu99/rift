import { useId, useState } from 'react';
import type { WorktreeOptions, WorktreeRepoOption } from '../../shared/types';
import {
  baseOf,
  canCarryRepo,
  chosenRepos,
  type GroupChoice,
  groupHint,
  usable,
} from './groupworktree';
import { Icon } from './Icon';

// The new-task page's worktree choice for a project group: one branch name for all, and per repository whether it is
// taken along and from which branch.
export function GroupWorktrees(props: {
  device: string;
  path: string;
  opts: WorktreeOptions | null;
  error: string;
  branch: string;
  onBranch: (b: string) => void;
  choice: GroupChoice;
  onChange: (c: GroupChoice) => void;
}) {
  const { opts, choice } = props;
  const [open, setOpen] = useState(false);
  const id = useId();
  const repos = opts?.repos ?? [];
  const able = repos.filter(usable);
  const chosen = opts ? chosenRepos(opts, choice) : [];
  const set = (c: Partial<GroupChoice>) => props.onChange({ ...choice, ...c });
  const names = able.map((o) => o.name);
  return (
    <div className="nt-wt">
      <label className={`init-opt${opts?.ok ? '' : ' off'}`}>
        <input
          type="checkbox"
          checked={choice.on && !!opts?.ok}
          disabled={!opts?.ok}
          onChange={(e) => set({ on: e.target.checked })}
        />
        新建 worktree
        <span className="nt-wt-s">{groupHint(opts, props.error)}</span>
      </label>
      {choice.on && opts?.ok && (
        <>
          <div className="nt-wt-f">
            <div className="pfield">
              <label htmlFor={`${id}-branch`}>新分支名</label>
              <input
                id={`${id}-branch`}
                className="inp mono"
                value={props.branch}
                spellCheck={false}
                onChange={(e) => props.onBranch(e.target.value)}
              />
            </div>
            <button
              type="button"
              className="btn ghost"
              aria-expanded={open}
              onClick={() => setOpen(!open)}
            >
              已选 {chosen.length} / {repos.length} 个仓库
              <Icon name="down" size={12} />
            </button>
          </div>
          {open && (
            <div className="nt-repos" role="group" aria-label="仓库">
              <div className="nt-repos-h">
                <button
                  type="button"
                  className="btn ghost"
                  onClick={() =>
                    set({ off: choice.off.filter((n) => !names.includes(n)) })
                  }
                >
                  全选
                </button>
                <button
                  type="button"
                  className="btn ghost"
                  onClick={() =>
                    set({ off: [...new Set([...choice.off, ...names])] })
                  }
                >
                  全不选
                </button>
              </div>
              {repos.map((o) => (
                <RepoRow
                  key={o.name}
                  device={props.device}
                  path={props.path}
                  repo={o}
                  choice={choice}
                  onChange={set}
                />
              ))}
            </div>
          )}
        </>
      )}
    </div>
  );
}

function RepoRow(props: {
  device: string;
  path: string;
  repo: WorktreeRepoOption;
  choice: GroupChoice;
  onChange: (c: Partial<GroupChoice>) => void;
}) {
  const { repo: o, choice } = props;
  const id = useId();
  // A group can have thousands of branches in all, so each list is read when its field is used.
  const [branches, setBranches] = useState<string[] | null>(null);
  const load = async () => {
    if (branches) return;
    setBranches([]);
    const r = await window.rift.worktreeOptions(
      props.device,
      `${props.path}/${o.name}`,
    );
    setBranches(r.ok ? (r.data.branches ?? []) : null);
  };
  const on = usable(o) && !choice.off.includes(o.name);
  return (
    <div className="nt-repo">
      <label className={`init-opt${usable(o) ? '' : ' off'}`}>
        <input
          type="checkbox"
          checked={on}
          disabled={!usable(o)}
          onChange={(e) =>
            props.onChange({
              off: e.target.checked
                ? choice.off.filter((n) => n !== o.name)
                : [...choice.off, o.name],
            })
          }
        />
        <span className="ell">{o.name}</span>
      </label>
      {o.reason && <span className="meta">{o.reason}</span>}
      {on && (
        <>
          <input
            className="inp mono"
            aria-label={`${o.name} 基于分支`}
            list={`${id}-b`}
            value={baseOf(o, choice)}
            placeholder={o.current || '当前所在的提交'}
            spellCheck={false}
            onFocus={() => void load()}
            onChange={(e) =>
              props.onChange({
                base: { ...choice.base, [o.name]: e.target.value },
              })
            }
          />
          <datalist id={`${id}-b`}>
            {(branches ?? []).map((b) => (
              <option key={b} value={b} />
            ))}
          </datalist>
          {o.no_default && choice.base[o.name] === undefined && (
            <span className="meta">没有项目组的默认分支</span>
          )}
          {canCarryRepo(o, choice) && (
            <label className="init-opt">
              <input
                type="checkbox"
                checked={!!choice.carry[o.name]}
                onChange={(e) =>
                  props.onChange({
                    carry: { ...choice.carry, [o.name]: e.target.checked },
                  })
                }
              />
              带上未提交的改动
            </label>
          )}
        </>
      )}
    </div>
  );
}
