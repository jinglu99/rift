import './workplace.css';
import {
  createContext,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import type { DeviceTask } from '../../shared/state';
import type { TaskGit } from '../../shared/types';
import { repoBranch, reposLabel } from '../../shared/groupworktree';
import {
  goneText,
  type PlaceAct,
  placeTitle,
  workplace,
  type Workplace as Where,
} from '../../shared/workplace';
import { useCopied } from './Addresses';
import { Icon } from './Icon';
import { Menu } from './Menu';
import { isWeb } from './platform';
import { ProjectIcon } from './ProjectIcon';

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

// What the app knows of where any task works.
export type PlaceFacts = {
  project: string;
  deviceName: string;
  online: boolean;
  server: boolean;
  me: string;
};

// Places is that for every task on screen, and the way to its folder beside its conversation.
export const Places = createContext<{
  of: (t: DeviceTask) => PlaceFacts;
  open: (t: DeviceTask, act: Exclude<PlaceAct, 'finder'>) => void;
}>({
  of: () => ({
    project: '',
    deviceName: '',
    online: false,
    server: false,
    me: '',
  }),
  open: () => {},
});

export const placeFor = (
  task: DeviceTask,
  git: TaskGit | null,
  facts: PlaceFacts,
  web = isWeb(),
): Where =>
  workplace({ task, git, ...facts, here: task.device === '' && !web, web });

// Workplace says at the top of a task where it works: its device, its project and what kind of folder, all of which a
// click tells in full, and then its branch.
export function Workplace(props: {
  task: DeviceTask;
  git: TaskGit | null;
  onOpen?: (act: Exclude<PlaceAct, 'finder'>) => void;
}) {
  const { git } = props;
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  return (
    <span className="route grow">
      <PlaceButton {...props} />
      {!!git?.repos?.length && (
        <button
          className="wp-part wp-dir wp-branch"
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
        <span className="wp-part wp-branch" title={`当前分支：${git.branch}`}>
          <Icon name="branch" size={12} />
          <span className="wp-t">{git.branch}</span>
        </span>
      )}
      {git?.commit && (
        <span
          className="wp-part wp-branch"
          title={`没有在任何分支上，停在提交 ${git.commit}`}
        >
          <Icon name="branch" size={12} />
          <span className="wp-t">不在分支上（{git.commit}）</span>
        </span>
      )}
    </span>
  );
}

// PlaceButton says where a task works in short and opens the card that says it in full.
export function PlaceButton(props: {
  task: DeviceTask;
  git: TaskGit | null;
  // Missing where the conversation is not on screen: that is opened first.
  onOpen?: (act: Exclude<PlaceAct, 'finder'>) => void;
}) {
  const { task, git } = props;
  const [at, setAt] = useState<{ key: string; box: DOMRect } | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const w = placeFor(task, git, useContext(Places).of(task));
  const open = at?.key === task.key;
  return (
    <>
      <button
        ref={button}
        className="wp-where"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`${placeTitle}：${[w.device, w.project, w.kind].filter(Boolean).join('，')}`}
        title={w.path}
        onClick={(e) =>
          setAt(
            open
              ? null
              : {
                  key: task.key,
                  box: e.currentTarget.getBoundingClientRect(),
                },
          )
        }
      >
        <span className="wp-dev">
          <Icon name={w.icon} size={13} />
          <span className="wp-t">{w.device}</span>
          <i>/</i>
        </span>
        {w.project !== undefined && (
          <span className="wp-proj">
            <ProjectIcon name={w.project.split(' · ')[0]} size={14} />
            <span className="wp-t">{w.project}</span>
            <i>/</i>
          </span>
        )}
        <span className="wp-kind">
          <Icon name="folder" size={13} />
          {w.kind}
        </span>
        <span className="wp-down">
          <Icon name="chevron" size={11} />
        </span>
      </button>
      {open && (
        <PlaceCard
          task={task}
          git={git}
          box={at.box}
          opener={button.current}
          onOpen={props.onOpen}
          onClose={() => setAt(null)}
        />
      )}
    </>
  );
}

const WIDTH = 400;

// PlaceCard is where a task works in full, below what opened it.
function PlaceCard(props: {
  task: DeviceTask;
  git: TaskGit | null;
  box: DOMRect;
  opener: HTMLElement | null;
  onOpen?: (act: Exclude<PlaceAct, 'finder'>) => void;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;
  const { opener } = props;
  useEffect(() => {
    ref.current?.querySelector('button')?.focus({ preventScroll: true });
    const down = (e: MouseEvent) => {
      const at = e.target as Node;
      if (!ref.current?.contains(at) && !opener?.contains(at)) close.current();
    };
    // Captured first, so that Esc closes only this.
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
      opener?.focus();
    };
    const gone = () => close.current();
    window.addEventListener('mousedown', down, true);
    window.addEventListener('keydown', key, true);
    window.addEventListener('resize', gone);
    return () => {
      window.removeEventListener('mousedown', down, true);
      window.removeEventListener('keydown', key, true);
      window.removeEventListener('resize', gone);
    };
  }, [opener]);
  // Out of the head, whose edges would cut it off.
  return createPortal(
    <div
      ref={ref}
      className="wp-float"
      style={{
        top: props.box.bottom + 6,
        left: Math.max(
          8,
          Math.min(props.box.left, window.innerWidth - WIDTH - 8),
        ),
      }}
    >
      <PlaceBody {...props} />
    </div>,
    document.body,
  );
}

// PlaceBeside is the same card beside a menu, for a task that is not on screen: its branch is asked for here.
export function PlaceBeside(props: {
  task: DeviceTask;
  // What in the menu opened it.
  from: DOMRect;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const { online } = useContext(Places).of(props.task);
  const git = useTaskGit(props.task, online, 0);
  const { from } = props;
  const [at, setAt] = useState({ left: from.right + 8, top: from.top - 14 });
  useLayoutEffect(() => {
    const r = ref.current?.getBoundingClientRect();
    if (!r) return;
    const over = from.right + 8 + r.width > window.innerWidth - 8;
    setAt({
      left: Math.max(8, over ? from.left - r.width - 8 : from.right + 8),
      top: Math.max(
        8,
        Math.min(from.top - 14, window.innerHeight - r.height - 8),
      ),
    });
  }, [from, git]);
  return (
    <div ref={ref} className="wp-float" style={at}>
      <PlaceBody task={props.task} git={git} onClose={props.onClose} />
    </div>
  );
}

function PlaceBody(props: {
  task: DeviceTask;
  git: TaskGit | null;
  onOpen?: (act: Exclude<PlaceAct, 'finder'>) => void;
  onClose: () => void;
}) {
  const { task } = props;
  const places = useContext(Places);
  const w = placeFor(task, props.git, places.of(task));
  const [failed, setFailed] = useState('');
  const run = async (act: PlaceAct) => {
    if (act !== 'finder') {
      props.onClose();
      (props.onOpen ?? ((a) => places.open(task, a)))(act);
      return;
    }
    const r = await window.rift.openTaskFolder(task.id);
    if (r.ok) props.onClose();
    else setFailed(r.status === 404 ? goneText : `没能打开：${r.error}`);
  };
  return <PlaceText w={w} failed={failed} onAct={(a) => void run(a)} />;
}

// PlaceText is what the card says. The path can be read and copied also while its device is away.
export function PlaceText(props: {
  w: Where;
  // Why the folder could not be opened, or ''.
  failed: string;
  onAct: (act: PlaceAct) => void;
}) {
  const { w } = props;
  const [copied, copy] = useCopied();
  return (
    <div className="wcard" role="dialog" aria-label={placeTitle}>
      <div className="ln">
        <Icon name={w.icon} size={15} />
        <span>{w.device}</span>
        {w.how && <small>{w.how}</small>}
      </div>
      {(w.project !== undefined || w.branch) && (
        <div className="ln">
          {w.project !== undefined && (
            <>
              <ProjectIcon name={w.project.split(' · ')[0]} size={15} />
              <span>{w.project}</span>
            </>
          )}
          {w.branch && (
            <small className="br" title={w.branch}>
              分支 {w.branch}
            </small>
          )}
          {w.copy && (
            <button
              className="cp"
              aria-label={copied === w.copy ? '已复制分支' : '复制分支'}
              title="复制分支"
              onClick={() => copy(w.copy!)}
            >
              <Icon name={copied === w.copy ? 'check' : 'copy'} size={13} />
            </button>
          )}
        </div>
      )}
      <div className="kd">
        <b>
          {w.kind}
          {w.tag && <code>{w.tag}</code>}
        </b>
        <span>{w.about}</span>
      </div>
      <div className="pth">
        <span>{w.path}</span>
        <button onClick={() => copy(w.path)}>
          <Icon name={copied === w.path ? 'check' : 'copy'} size={12} />
          {copied === w.path ? '已复制' : '复制'}
        </button>
      </div>
      {props.failed && (
        <p className="no" role="alert">
          {props.failed}
        </p>
      )}
      <hr />
      {w.acts.map((a) => (
        <button
          key={a.act}
          className="do"
          disabled={a.why !== undefined}
          onClick={() => props.onAct(a.act)}
        >
          <Icon name={a.icon} size={15} />
          {a.label}
          {a.why && <small>{a.why}</small>}
        </button>
      ))}
    </div>
  );
}
