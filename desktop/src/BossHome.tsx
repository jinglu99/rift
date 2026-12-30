import './boss.css';
import { type ReactNode, useEffect, useState } from 'react';
import { prefsGroups } from '../../shared/agentpick';
import type { DeviceCategories } from '../../shared/bosses';
import {
  homes,
  living,
  type OwnDevice,
  pageText,
  sleepNote,
  type Standing,
  standing,
  standingText,
  startRequest,
} from '../../shared/bosspage';
import { ago } from '../../shared/devices';
import { allows, loginHost, sourceOf } from '../../shared/sources';
import { type DeviceTask, onlyBackground, taskOf } from '../../shared/state';
import type { Category, ProvidersView } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Face } from './Face';
import { Icon } from './Icon';

// BossHome is the boss itself: whether it works, where it lives, and the ways to start, move or pick it.
export function BossHome(props: {
  category: Category;
  own: OwnDevice[];
  read: OwnDevice;
  categories: DeviceCategories;
  tasks: Record<string, DeviceTask>;
  now: Date;
  // Resolves with why it did not work, or ''.
  onKeep: (task: string) => Promise<string>;
  onOpen: (device: string, task: string) => void;
  onStarted: (device: string, task: string) => void;
}) {
  const { category: c, own, read, tasks } = props;
  const s = standing(c, own, read);
  const [moving, setMoving] = useState(false);
  const going = Object.values(tasks).filter(
    (t) =>
      !t.archived &&
      (t.status === 'running' || onlyBackground(t)) &&
      tasksBoss(tasks, t) === c.id,
  ).length;
  const say = standingText(c, s, going);
  const face = (
    <Face name={c.ways.name} avatar={c.avatar} size={44} gone={say.warn} />
  );
  const words = (
    <div className="grow">
      <b>{say.title}</b>
      <p>{say.text}</p>
    </div>
  );
  if (s.is === 'none')
    return (
      <Begin {...props} face={face} words={words} onStarted={props.onStarted} />
    );
  if (s.is === 'several')
    return <Several {...props} face={face} words={words} />;
  return (
    <div className="boss-start">
      {face}
      {words}
      <button
        className={`btn ${s.is === 'works' ? 'secondary' : 'primary'}`}
        onClick={() => setMoving(true)}
      >
        {s.is === 'works' ? '换一个或换设备…' : '换到别的设备…'}
      </button>
      {s.is === 'works' && (
        <button
          className="btn primary"
          onClick={() => props.onOpen(s.home.at, s.task)}
        >
          打开对话
        </button>
      )}
      {moving && (
        <MoveDialog
          {...props}
          standing={s}
          onClose={() => setMoving(false)}
          onStarted={(device, task) => {
            setMoving(false);
            props.onStarted(device, task);
          }}
        />
      )}
    </div>
  );
}

// tasksBoss is the category whose boss gave t away.
const tasksBoss = (
  tasks: Record<string, DeviceTask>,
  t: DeviceTask,
): string | undefined => {
  const from = t.parent_task_id && taskOf(tasks, t.device, t.parent_task_id);
  return from && from.role ? from.category_id : undefined;
};

type Starting = {
  category: Category;
  own: OwnDevice[];
  read: OwnDevice;
  categories: DeviceCategories;
  onStarted: (device: string, task: string) => void;
};

// Model is the choice of the model on a device; '\n' leaves it as it is or to the login of the agent.
function Model(props: {
  category: Category;
  device: OwnDevice | undefined;
  value: string;
  none: string;
  onPick: (v: string) => void;
}) {
  const at = props.device?.at;
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  useEffect(() => {
    setProviders(null);
    if (at === undefined) return;
    let live = true;
    void window.rift
      .providers(at)
      .then((r) => live && setProviders(r.ok ? r.data : null));
    return () => {
      live = false;
    };
  }, [at]);
  return (
    <label>
      模型
      <select
        className="pv-sel"
        aria-label="用什么模型"
        value={props.value}
        onChange={(e) => props.onPick(e.target.value)}
      >
        <option value={'\n'}>{props.none}</option>
        {prefsGroups('claude-code', props.device?.d.info ?? null, providers)
          .filter((g) =>
            allows(
              props.category.models,
              sourceOf('claude-code', g.provider_id),
              providers,
              loginHost(props.device?.d.info, 'claude-code'),
            ),
          )
          .map((g) => (
            <optgroup key={g.provider_id} label={g.title}>
              {g.models.map((m) => (
                <option key={m.id} value={`${g.provider_id}\n${m.id}`}>
                  {m.label}
                </option>
              ))}
            </optgroup>
          ))}
      </select>
    </label>
  );
}

const picked = (v: string) => {
  const [provider_id = '', model = ''] = v.split('\n');
  return provider_id || model ? { provider_id, model } : undefined;
};

// Begin starts the boss for the first time, on the device picked for it to live on.
function Begin(props: Starting & { face: ReactNode; words: ReactNode }) {
  const { category: c } = props;
  const [at, setAt] = useState<string>();
  const [model, setModel] = useState('\n');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { list, pick } = homes({ ...props, c });
  const home = list.find((h) => h.own.at === (at ?? pick) && !h.no)?.own;
  const start = async () => {
    if (!home) return;
    setBusy(true);
    const r = await window.rift.startBoss(
      home.at,
      c.id,
      startRequest(picked(model), undefined, false),
    );
    setBusy(false);
    setError(r.ok ? '' : r.error);
    if (r.ok) props.onStarted(home.at, r.data.id);
  };
  return (
    <div className="boss-start">
      {props.face}
      <div className="grow">
        {props.words}
        <div className="boss-with">
          <label>
            住在
            <select
              className="pv-sel"
              aria-label={`${c.ways.name}住在哪台设备`}
              value={home?.at ?? ''}
              onChange={(e) => {
                setAt(e.target.value);
                // The other device has models of its own.
                setModel('\n');
              }}
            >
              {list.map((h) => (
                <option key={h.own.at} value={h.own.at} disabled={!!h.no}>
                  {h.own.label}
                  {h.no && `（${h.no}）`}
                </option>
              ))}
            </select>
          </label>
          <Model
            category={c}
            device={home}
            value={model}
            none="Claude Code 登录的账号"
            onPick={setModel}
          />
        </div>
        {home && !home.server && (
          <p className="boss-warn">
            <Icon name="alert" size={13} />
            {sleepNote(c.ways.name)}
          </p>
        )}
        {error && (
          <div className="form-err" role="alert">
            {error}
          </div>
        )}
      </div>
      <button
        className="btn primary"
        disabled={busy || !home}
        onClick={() => void start()}
      >
        让{c.ways.name}开始工作
      </button>
    </div>
  );
}

// MoveDialog has a new one take over, on the same device or another.
function MoveDialog(
  props: Starting & {
    standing: Standing;
    tasks: Record<string, DeviceTask>;
    onClose: () => void;
  },
) {
  const { category: c, standing: s } = props;
  const now = 'home' in s ? s.home : undefined;
  const [at, setAt] = useState<string>();
  const [model, setModel] = useState('\n');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { list, pick } = homes({ ...props, c, now });
  const home = list.find((h) => h.own.at === (at ?? pick) && !h.no)?.own;
  const old = 'home' in s ? taskOf(props.tasks, s.home.at, s.task) : undefined;
  const start = async () => {
    if (!home) return;
    setBusy(true);
    const r = await window.rift.startBoss(
      home.at,
      c.id,
      startRequest(picked(model), old, true),
    );
    setBusy(false);
    setError(r.ok ? '' : r.error);
    if (r.ok) props.onStarted(home.at, r.data.id);
  };
  return (
    <ConfirmDialog
      title={`让${c.ways.name}住到哪台设备？`}
      body={pageText.move}
      confirmLabel={home && home === now ? '换一段新对话' : '换过去'}
      disabled={busy || !home}
      error={error}
      onConfirm={() => void start()}
      onCancel={props.onClose}
    >
      <div
        className="grp boss-pick"
        role="radiogroup"
        aria-label="住在哪台设备"
      >
        {list.map((h) => (
          <Radio
            key={h.own.at}
            label={h.own.label}
            desc={h.note}
            on={h.own === home}
            disabled={!!h.no}
            onPick={() => {
              setAt(h.own.at);
              setModel('\n');
            }}
          />
        ))}
      </div>
      <div className="boss-with">
        <Model
          category={c}
          device={home}
          value={model}
          none="和原来一样"
          onPick={setModel}
        />
      </div>
    </ConfirmDialog>
  );
}

function Radio(props: {
  label: string;
  desc: string;
  on: boolean;
  disabled?: boolean;
  onPick: () => void;
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={props.on}
      disabled={props.disabled}
      className="gr boss-radio"
      onClick={props.onPick}
    >
      <i />
      <span className="gr-l">
        {props.label}
        <span className="gr-d">{props.desc}</span>
      </span>
    </button>
  );
}

// Several has the user pick which of them to keep; each goes on in its own ways until then.
function Several(
  props: Starting & {
    face: ReactNode;
    words: ReactNode;
    tasks: Record<string, DeviceTask>;
    now: Date;
    onKeep: (task: string) => Promise<string>;
    onOpen: (device: string, task: string) => void;
  },
) {
  const { category: c } = props;
  const list = living(c, props.own, props.tasks, (iso) => ago(iso, props.now));
  const [at, setAt] = useState('');
  const [busy, setBusy] = useState(false);
  const pick =
    list.find((b) => b.task === at) ??
    list.find((b) => b.task === c.boss_task_id) ??
    list[0];
  return (
    <div className="boss-start several">
      <div className="boss-top">
        {props.face}
        {props.words}
      </div>
      <div role="radiogroup" aria-label={`留哪一个${c.ways.name}`}>
        {list.map((b) => (
          <div key={b.task} className="boss-one">
            <Radio
              label={b.at}
              desc={b.note}
              on={b === pick}
              onPick={() => setAt(b.task)}
            />
            {b.own?.online && (
              <button
                className="btn ghost sm"
                aria-label={`看${b.at}的对话`}
                onClick={() => props.onOpen(b.own!.at, b.task)}
              >
                看对话
              </button>
            )}
          </div>
        ))}
      </div>
      <div className="boss-one end">
        <p>没选的那个对话归档，不会删除。每台设备上手动选过的项目都保留。</p>
        <button
          className="btn primary"
          disabled={busy || !pick}
          onClick={async () => {
            setBusy(true);
            await props.onKeep(pick.task);
            setBusy(false);
          }}
        >
          就用 {pick?.own?.name ?? '这'} 上的
        </button>
      </div>
    </div>
  );
}
