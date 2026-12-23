import {
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from 'react';
import type {
  BranchSort,
  WorktreeBranch,
  WorktreeOptions,
  WorktreeRepoOption,
} from '../../shared/types';
import {
  baseOf,
  baseSummary,
  canCarryRepo,
  chosenRepos,
  commonBase,
  type GroupChoice,
  readSort,
  reposSummary,
  SORT_KEY,
  sortNames,
  usable,
  withBase,
} from '../../shared/groupworktree';
import { Icon } from './Icon';

// WorktreeTray is the strip under the new-task box: whether the task gets its own worktree, the new branch's name, and
// what children let the user pick on top of that.
export function WorktreeTray(props: {
  on: boolean;
  ok: boolean;
  // Said while it is off, or cannot be on.
  note: string;
  info: string;
  onToggle: (on: boolean) => void;
  branch: string;
  onBranch: (b: string) => void;
  children: ReactNode;
}) {
  const on = props.on && props.ok;
  return (
    <div className="wt-tray">
      <label className={`wt-switch${props.ok ? '' : ' off'}`}>
        <input
          type="checkbox"
          checked={on}
          disabled={!props.ok}
          onChange={(e) => props.onToggle(e.target.checked)}
        />
        新建 worktree
      </label>
      {on ? (
        <>
          <span className="wt-sep" />
          <span className="wt-name">
            <Icon name="branch" size={13} />
            <input
              aria-label="新分支名"
              title="新分支的名字，点一下可以改"
              value={props.branch}
              size={Math.max(8, props.branch.length)}
              spellCheck={false}
              onChange={(e) => props.onBranch(e.target.value)}
            />
          </span>
          {props.children}
          <span
            className="wt-info"
            role="img"
            aria-label={props.info}
            title={props.info}
          >
            <Icon name="info" size={14} />
          </span>
        </>
      ) : (
        <span className="wt-note">{props.note}</span>
      )}
    </div>
  );
}

type At = {
  left: number;
  width: number;
  maxHeight: number;
  top?: number;
  bottom?: number;
};

// Popover opens under its button, or above it when there is more room there.
function Popover(props: {
  label: string;
  title?: string;
  className?: string;
  width: number;
  button: ReactNode;
  children: (close: () => void) => ReactNode;
}) {
  const [at, setAt] = useState<At | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const close = () => {
    setAt(null);
    trigger.current?.focus();
  };
  const open = () => {
    const r = trigger.current!.getBoundingClientRect();
    const width = Math.min(props.width, window.innerWidth - 16);
    const below = window.innerHeight - r.bottom - 20;
    const above = r.top - 20;
    const down = below >= 320 || below >= above;
    setAt({
      left: Math.max(8, Math.min(r.left, window.innerWidth - width - 8)),
      width,
      maxHeight: Math.min(440, down ? below : above),
      ...(down
        ? { top: r.bottom + 10 }
        : { bottom: window.innerHeight - r.top + 10 }),
    });
  };
  const shown = !!at;
  useEffect(() => {
    if (!shown) return;
    const inside = (e: Event) =>
      pop.current?.contains(e.target as Node) ||
      trigger.current?.contains(e.target as Node);
    const leave = (e: Event) => {
      if (!inside(e)) setAt(null);
    };
    const gone = () => setAt(null);
    window.addEventListener('mousedown', leave, true);
    window.addEventListener('scroll', leave, true);
    window.addEventListener('resize', gone);
    return () => {
      window.removeEventListener('mousedown', leave, true);
      window.removeEventListener('scroll', leave, true);
      window.removeEventListener('resize', gone);
    };
  }, [shown]);
  return (
    <>
      <button
        ref={trigger}
        type="button"
        className={`pick shrink ${props.className ?? ''}`}
        aria-label={props.label}
        aria-haspopup="dialog"
        aria-expanded={shown}
        title={props.title}
        onClick={() => (at ? close() : open())}
      >
        {props.button}
        <Icon name="chevron-down" size={12} />
      </button>
      {at && (
        <div
          ref={pop}
          className="wt-pop"
          role="dialog"
          aria-label={props.label}
          style={at}
          onKeyDown={(e) => {
            if (e.key !== 'Escape') return;
            e.preventDefault();
            e.stopPropagation();
            close();
          }}
        >
          {props.children(close)}
        </div>
      )}
    </>
  );
}

function lastSort(group: boolean): BranchSort {
  try {
    return readSort(window.localStorage, group);
  } catch {
    return group ? 'shared' : 'recent';
  }
}

// How long typing pauses before branches are searched again.
const searchDelay = 120;

// BranchList searches the branches of a project, or of every repository of a project group, on its device: a repository
// can have thousands, more than are worth sending. known stands in on a device whose riftd cannot search yet.
function BranchList(props: {
  device: string;
  workdir: string;
  heading: string;
  selected: string;
  known?: string[];
  // The repositories the pick is for, to say which of them lack a branch.
  repos?: string[];
  onPick: (b: WorktreeBranch) => void;
  onBack?: () => void;
}) {
  const { device, workdir, known, repos } = props;
  const [q, setQ] = useState('');
  const [got, setGot] = useState<{ list: WorktreeBranch[]; more: boolean }>();
  const [error, setError] = useState('');
  const [active, setActive] = useState(0);
  const [sort, setSort] = useState(() => lastSort(!!repos));
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const spare = useRef(known);
  spare.current = known;

  useEffect(() => field.current?.focus(), []);
  useEffect(() => {
    let live = true;
    const timer = setTimeout(
      () =>
        void window.rift
          .worktreeBranches(device, workdir, q, sort)
          .then((r) => {
            if (!live) return;
            setActive(0);
            list.current?.scrollTo({ top: 0 });
            if (r.ok) {
              setError('');
              setGot({ list: r.data.branches, more: r.data.more });
            } else if (r.status === 404 && spare.current) {
              const words = q.toLowerCase().split(/\s+/);
              setGot({
                list: spare.current
                  .filter((b) =>
                    words.every((w) => b.toLowerCase().includes(w)),
                  )
                  .map((name) => ({ name })),
                more: false,
              });
            } else setError(r.error);
          }),
      q ? searchDelay : 0,
    );
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [device, workdir, q, sort]);
  useEffect(() => {
    list.current
      ?.querySelector('[data-active="true"]')
      ?.scrollIntoView({ block: 'nearest' });
  }, [active]);

  const shown = got?.list ?? [];
  const key = (e: ReactKeyboardEvent) => {
    if (e.nativeEvent.isComposing) return;
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (step && shown.length) {
      e.preventDefault();
      setActive((active + step + shown.length) % shown.length);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      if (shown[active]) props.onPick(shown[active]);
    } else if (e.key === 'Escape' && props.onBack) {
      e.preventDefault();
      e.stopPropagation();
      props.onBack();
    }
  };
  const lacking = (b: WorktreeBranch) => {
    if (!repos || !b.repos) return '';
    const have = repos.filter((r) => b.repos!.includes(r)).length;
    return have < repos.length ? `${have} / ${repos.length} 个仓库有` : '';
  };

  return (
    <>
      <div className="wt-search">
        {props.onBack ? (
          <button
            type="button"
            className="wt-link"
            aria-label="返回仓库列表"
            onClick={props.onBack}
          >
            <Icon name="back" size={13} />
          </button>
        ) : (
          <Icon name="search" size={13} />
        )}
        <input
          ref={field}
          aria-label="搜索分支"
          placeholder="搜索分支"
          value={q}
          spellCheck={false}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={key}
        />
      </div>
      <div className="wt-head">
        <span className="grow">{props.heading}</span>
        <label className="wt-sort">
          <select
            aria-label="分支排序"
            value={sort}
            onChange={(e) => {
              const next = e.target.value as BranchSort;
              setSort(next);
              field.current?.focus();
              try {
                window.localStorage.setItem(SORT_KEY, next);
              } catch {
                // Without storage the order is only kept while this is open.
              }
            }}
          >
            {(['shared', 'recent', 'name'] as const)
              .filter((v) => v !== 'shared' || repos)
              .map((v) => (
                <option key={v} value={v}>
                  {sortNames[v]}
                </option>
              ))}
          </select>
          <Icon name="chevron-down" size={11} />
        </label>
      </div>
      <ul ref={list} className="wt-rows" role="listbox" aria-label="分支">
        {shown.map((b, i) => (
          <li
            key={b.name}
            role="option"
            aria-selected={b.name === props.selected}
            data-active={i === active}
            className="wt-row pickable"
            title={b.name}
            onMouseMove={() => setActive(i)}
            onClick={() => props.onPick(b)}
          >
            <span className="wt-rname mono">{b.name}</span>
            {lacking(b) && <span className="wt-why">{lacking(b)}</span>}
            {b.name === props.selected && <Icon name="check" size={13} />}
          </li>
        ))}
      </ul>
      {(error || !got || !shown.length || got.more) && (
        <div className={`wt-foot${error ? ' err' : ''}`}>
          {error ||
            (!got
              ? '正在读取…'
              : !shown.length
                ? '没有匹配的分支'
                : '只列出一部分，多输入几个字能找到其他的')}
        </div>
      )}
    </>
  );
}

// BasePicker says and changes where the new branch starts; for a project group, in every repository that has the branch.
export function BasePicker(props: {
  device: string;
  workdir: string;
  value: string;
  // What stands for value when it is not one branch.
  text?: string;
  known?: string[];
  repos?: string[];
  onPick: (b: WorktreeBranch) => void;
}) {
  const text = props.text ?? props.value;
  return (
    <Popover
      label={`基于分支：${text || '当前所在的提交'}`}
      title="新分支从哪里开始"
      width={420}
      button={
        <>
          从
          <span className={`ell${text && text === props.value ? ' mono' : ''}`}>
            {text || '当前所在的提交'}
          </span>
        </>
      }
    >
      {(close) => (
        <BranchList
          device={props.device}
          workdir={props.workdir}
          heading={props.repos ? '选中的仓库都从这里开始' : '新分支从哪里开始'}
          selected={props.value}
          known={props.known}
          repos={props.repos}
          onPick={(b) => {
            props.onPick(b);
            close();
          }}
        />
      )}
    </Popover>
  );
}

// GroupPickers are a project group's own choices in the tray: which repositories, and where their branches start.
export function GroupPickers(props: {
  device: string;
  path: string;
  opts: WorktreeOptions;
  choice: GroupChoice;
  onChange: (c: GroupChoice) => void;
}) {
  const { opts, choice, device, path } = props;
  const chosen = chosenRepos(opts, choice);
  return (
    <>
      <Popover
        label={`仓库：${reposSummary(opts, choice)}`}
        title="选择给哪些仓库新建 worktree"
        className={chosen.length ? '' : 'warn'}
        width={440}
        button={
          <>
            <Icon name="folder" size={13} />
            <span className="ell">{reposSummary(opts, choice)}</span>
          </>
        }
      >
        {() => (
          <RepoList
            device={device}
            path={path}
            opts={opts}
            choice={choice}
            onChange={props.onChange}
          />
        )}
      </Popover>
      {chosen.length > 0 && (
        <BasePicker
          device={device}
          workdir={path}
          value={commonBase(chosen, choice)}
          text={baseSummary(chosen, choice)}
          repos={chosen.map((o) => o.name)}
          onPick={(b) => props.onChange(withBase(opts, choice, b))}
        />
      )}
    </>
  );
}

function RepoList(props: {
  device: string;
  path: string;
  opts: WorktreeOptions;
  choice: GroupChoice;
  onChange: (c: GroupChoice) => void;
}) {
  const { opts, choice } = props;
  const [q, setQ] = useState('');
  // The repository whose branch is being picked; its branches take the list's place.
  const [picking, setPicking] = useState<WorktreeRepoOption | null>(null);
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!picking) field.current?.focus();
  }, [picking]);
  const set = (c: Partial<GroupChoice>) => props.onChange({ ...choice, ...c });

  if (picking)
    return (
      <BranchList
        device={props.device}
        workdir={`${props.path}/${picking.name}`}
        heading={`${picking.name} 从哪里开始`}
        selected={baseOf(picking, choice)}
        onPick={(b) => {
          set({ base: { ...choice.base, [picking.name]: b.name } });
          setPicking(null);
        }}
        onBack={() => setPicking(null)}
      />
    );

  const repos = opts.repos ?? [];
  const names = repos.filter(usable).map((o) => o.name);
  const shown = repos.filter((o) =>
    o.name.toLowerCase().includes(q.trim().toLowerCase()),
  );
  const common = commonBase(chosenRepos(opts, choice), choice);
  return (
    <>
      <div className="wt-search">
        <Icon name="search" size={13} />
        <input
          ref={field}
          aria-label="搜索仓库"
          placeholder="搜索仓库"
          value={q}
          spellCheck={false}
          onChange={(e) => setQ(e.target.value)}
        />
        <button
          type="button"
          className="wt-link"
          onClick={() =>
            set({ off: choice.off.filter((n) => !names.includes(n)) })
          }
        >
          全选
        </button>
        <button
          type="button"
          className="wt-link"
          onClick={() => set({ off: [...new Set([...choice.off, ...names])] })}
        >
          全不选
        </button>
      </div>
      <div className="wt-rows" role="group" aria-label="仓库">
        {shown.map((o) => {
          const on = usable(o) && !choice.off.includes(o.name);
          const base = baseOf(o, choice);
          return (
            <div key={o.name} className={`wt-row${on ? '' : ' dim'}`}>
              <label className="wt-rlabel">
                <input
                  type="checkbox"
                  checked={on}
                  disabled={!usable(o)}
                  onChange={(e) =>
                    set({
                      off: e.target.checked
                        ? choice.off.filter((n) => n !== o.name)
                        : [...choice.off, o.name],
                    })
                  }
                />
                <span className="wt-rname">{o.name}</span>
              </label>
              {o.reason && <span className="wt-why">{o.reason}</span>}
              {on && canCarryRepo(o, choice) && (
                <Carry
                  checked={!!choice.carry[o.name]}
                  onChange={(c) =>
                    set({ carry: { ...choice.carry, [o.name]: c } })
                  }
                />
              )}
              {on && (
                <button
                  type="button"
                  className={`wt-base${base === common ? '' : ' own'}`}
                  aria-label={`${o.name} 基于分支：${base || '当前所在的提交'}`}
                  title={
                    o.no_default && choice.base[o.name] === undefined
                      ? `${base}\n这个仓库没有项目组的默认分支`
                      : base
                  }
                  onClick={() => setPicking(o)}
                >
                  <span className="ell">{base || '当前提交'}</span>
                  <Icon name="chevron-down" size={11} />
                </button>
              )}
            </div>
          );
        })}
        {shown.length === 0 && <div className="wt-none">没有匹配的仓库</div>}
      </div>
      <div className="wt-foot">
        根目录下的其他文件软链到原目录，在任务里改了，原目录也会变。
      </div>
    </>
  );
}

// Carry offers to take the project's uncommitted changes along.
export function Carry(props: {
  checked: boolean;
  onChange: (c: boolean) => void;
}) {
  return (
    <label className="wt-carry">
      <input
        type="checkbox"
        checked={props.checked}
        onChange={(e) => props.onChange(e.target.checked)}
      />
      带上未提交的改动
    </label>
  );
}
