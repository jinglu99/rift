import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from 'react';
import type { EnvDevice } from '../../shared/envvars';
import {
  agreedTo,
  askText,
  bossScopes,
  difference,
  groupNote,
  legacyLeft,
  legacyPicked,
  maxSummary,
  maxTitle,
  type MemoryAt,
  memoryBy,
  memoryChangeText,
  memoryDeviceDot,
  memoryDeviceText,
  memoryLead,
  memoryProblem,
  memoryRows,
  mergeText,
  pickedDevices,
  placeBrief,
  planCards,
  planText,
  planWaits,
  type PlaceRow,
  placeRows,
  projectScopes,
  sameTitles,
  scopeName,
  searchMemories,
  shareRows,
  userScope,
  ofCategory,
  whoseText,
} from '../../shared/memory';
import type {
  Device,
  DeviceSettings,
  LegacyProject,
  Memory,
  MemoryDevice,
  MemoryNote,
  MemoryPlan,
  MemoryScopeView,
  MemoryVersion,
  SetMemoryDevicesRequest,
} from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { PageHead } from './PageHead';
import { isWeb } from './platform';
import type { Reply } from './riftd';
import { SettingRow } from './SettingRow';

const refreshEvery = 5000;

function Err({ text }: { text: string }) {
  return text ? (
    <div className="form-err" role="alert">
      {text}
    </div>
  ) : null;
}

// useAsked keeps what a device answers, asked for again while the page is open: memories come and go by themselves.
function useAsked<T>(ask: () => Promise<Reply<T>>) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    const r = await ask();
    if (r.ok) setData(r.data);
    setError(r.ok ? '' : r.error);
  }, [ask]);
  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), refreshEvery);
    return () => clearInterval(t);
  }, [load]);
  return { data, error, load };
}

const useScopes = (on: string) =>
  useAsked<MemoryScopeView[]>(
    useCallback(() => window.rift.memoryScopes(on), [on]),
  );

const usePlan = (on: string) =>
  useAsked<MemoryPlan>(useCallback(() => window.rift.memoryPlan(on), [on]));

const useMemories = (on: string, scope: string, deleted: boolean) =>
  useAsked<Memory[]>(
    useCallback(
      () => window.rift.memories(on, scope, deleted),
      [on, scope, deleted],
    ),
  );

type PageProps = {
  at: MemoryAt;
  devices: Device[];
  now: Date;
  onGo: (at: MemoryAt) => void;
};

const nameIn = (devices: Device[]) => (id: string) =>
  devices.find((d) => d.info.device_id === id)?.info.name ?? '';

function Dots({ v, rows }: { v: MemoryScopeView; rows: EnvDevice[] }) {
  if (v.auto) {
    const brief = placeBrief(v, rows);
    return (
      <span className="ev-ds">
        {brief.rows.map((r) => (
          <span key={r.id}>
            <i className={`nd ${r.dot}`} />
            {r.name}
            {(r.dot || r.state === '等你同意') && <em>{r.state || r.why}</em>}
          </span>
        ))}
        {brief.only && <em>{brief.only}</em>}
      </span>
    );
  }
  return (
    <span className="ev-ds">
      {v.devices.map((d) => {
        const row = rows.find((r) => r.id === d.device_id);
        const text = memoryDeviceText(d, row?.online ?? false);
        return (
          <span key={d.device_id}>
            <i className={`nd ${memoryDeviceDot(d)}`} />
            {row?.name ?? '另一台设备'}
            {text && <em>{text}</em>}
          </span>
        );
      })}
      {v.join_scope ? (
        <em>还没放进项目，只在这台</em>
      ) : (
        !v.shareable && !ofCategory(v) && <em>没有仓库地址，只能留在这台</em>
      )}
    </span>
  );
}

function ScopeRow(props: {
  v: MemoryScopeView;
  rows: EnvDevice[];
  onOpen: () => void;
}) {
  const { v } = props;
  return (
    <button className="mm-row" onClick={props.onOpen}>
      <span className="ev-body">
        <span className="mm-name">
          {scopeName(v)}
          <small>{v.count} 条</small>
          {v.conflicts > 0 && (
            <em className="mm-tag">{v.conflicts} 条有冲突</em>
          )}
          {!!v.same_titles && (
            <em className="mm-tag">{v.same_titles} 条标题一样</em>
          )}
        </span>
        <Dots v={v} rows={props.rows} />
      </span>
      <Icon name="chevron" size={16} />
    </button>
  );
}

// Picks is a list of devices to tick.
function Picks(props: {
  label: string;
  rows: EnvDevice[];
  picked: string[];
  note: (r: EnvDevice, on: boolean) => ReactNode;
  disabled?: boolean;
  onToggle: (id: string, on: boolean) => void;
}) {
  return (
    <div className="pv-mbox mm-picks" role="group" aria-label={props.label}>
      {props.rows.map((r) => {
        const on = props.picked.includes(r.id);
        return (
          <label key={r.id} className="pv-mrow ev-pick">
            <input
              type="checkbox"
              className="pv-cbin"
              checked={on}
              disabled={props.disabled}
              onChange={() => props.onToggle(r.id, !on)}
            />
            <span className={`pv-cb${on ? ' on' : ''}`}>
              {on && <Icon name="check" size={11} />}
            </span>
            {r.name}
            <span className="pv-tag">{props.note(r, on)}</span>
          </label>
        );
      })}
    </div>
  );
}

function Switches({ on }: { on: string }) {
  const [settings, setSettings] = useState<DeviceSettings | null>(null);
  const [error, setError] = useState('');
  const [turningOff, setTurningOff] = useState(false);
  useEffect(() => {
    void window.rift.deviceSettings(on).then((r) => {
      if (r.ok) setSettings(r.data);
      else setError(r.error);
    });
  }, [on]);
  const save = async (change: DeviceSettings) => {
    const r = await window.rift.setDeviceSettings(on, change);
    if (r.ok) setSettings(r.data);
    setError(r.ok ? '' : r.error);
  };
  if (!settings) return <Err text={error} />;
  return (
    <>
      <div className="grp">
        <SettingRow
          label="让 Agent 使用记忆"
          desc="关掉后，新开始的任务不再读取和保存这里的记忆，Claude Code 改用它自带的。"
        >
          <input
            type="checkbox"
            role="switch"
            className="sw"
            aria-label="让 Agent 使用记忆"
            checked={settings.memory !== false}
            onChange={(e) =>
              e.target.checked
                ? void save({ memory: true })
                : setTurningOff(true)
            }
          />
        </SettingRow>
      </div>
      <Err text={error} />
      {turningOff && (
        <ConfirmDialog
          title="关掉记忆？"
          body="之后新开始的任务不再读取和保存这里的记忆，Claude Code 改用它自带的。已经记下的内容都保留，再打开就能接着用。"
          confirmLabel="关掉"
          onConfirm={() => {
            setTurningOff(false);
            void save({ memory: false });
          }}
          onCancel={() => setTurningOff(false)}
        />
      )}
    </>
  );
}

const isSelf = (r: EnvDevice) => r.name.endsWith('（本机）');

// MemorySection is the first page: the switches, what applies everywhere, and the projects.
function MemoryList({ at, devices, onGo }: PageProps) {
  const { on } = at;
  const { data, error } = useScopes(on);
  // A Rift from before has none, which is nothing to tell the user.
  const plan = usePlan(on).data;
  const [legacy, setLegacy] = useState<LegacyProject[] | null>(null);
  useEffect(() => {
    void window.rift.legacyMemories(on).then((r) => r.ok && setLegacy(r.data));
  }, [on]);
  const rows = memoryRows(devices);
  const user = data?.find((v) => v.scope === userScope);
  const bosses = bossScopes(data ?? []);
  const projects = projectScopes(data ?? []);
  const left = legacyLeft(legacy);
  const empty = !!data && !user?.count && bosses.length + projects.length === 0;
  const web = isWeb();
  return (
    <section aria-label="记忆">
      <PageHead title="记忆" desc={memoryLead}>
        {web && (
          <select
            className="inp mm-dev"
            aria-label="看哪台设备上的记忆"
            value={on}
            onChange={(e) => onGo({ on: e.target.value })}
          >
            {rows.map((r) => (
              <option key={r.id} value={r.id} disabled={!r.online}>
                {r.name}
                {r.online ? '' : '（离线）'}
              </option>
            ))}
          </select>
        )}
      </PageHead>
      {left.length > 0 && (
        <div className="pv-banner mm-banner" role="note">
          <Icon name="info" size={15} />
          <div>
            {left.map((p) => p.name).join('、')} 有 Claude Code
            以前记下的内容，处理之前{left.length > 1 ? '这些项目' : '这个项目'}
            还用它自己的记忆。
          </div>
          <button
            className="btn secondary"
            onClick={() => onGo({ on, legacy: true })}
          >
            查看
          </button>
        </div>
      )}
      {planWaits(plan) && (
        <div className="pv-banner mm-banner" role="note">
          <Icon name="info" size={15} />
          <div>{planText.banner}</div>
          <button
            className="btn secondary"
            onClick={() => onGo({ on, plan: true })}
          >
            看看放到哪
          </button>
        </div>
      )}
      <Switches key={on} on={on} />
      <Err text={error} />
      {empty && (
        <div className="grp ev-empty mm-gap">
          <Icon name="bookmark" size={26} />
          <b>还没有记忆</b>
          <span>在对话里纠正 Agent 的做法，或者说“记住……”，它就会记下来。</span>
          <button
            className="btn secondary"
            onClick={() => onGo({ on, scope: userScope, memory: 'new' })}
          >
            自己写一条
          </button>
        </div>
      )}
      {user && !empty && (
        <>
          <div className="gh">
            所有项目都用<span className="gh-v">{groupNote.user}</span>
          </div>
          <div className="grp">
            <ScopeRow
              v={user}
              rows={rows}
              onOpen={() => onGo({ on, scope: userScope })}
            />
          </div>
        </>
      )}
      {bosses.length > 0 && (
        <>
          <div className="gh">
            总管<span className="gh-v">{groupNote.boss}</span>
          </div>
          <div className="grp">
            {bosses.map((v) => (
              <ScopeRow
                key={v.scope}
                v={v}
                rows={rows}
                onOpen={() => onGo({ on, scope: v.scope })}
              />
            ))}
          </div>
        </>
      )}
      {projects.length > 0 && (
        <>
          <div className="gh">
            项目
            {projects.some((v) => v.auto || !v.shareable) && (
              <span className="gh-v">
                {projects.some((v) => v.paused)
                  ? '还没开始自动共用'
                  : groupNote.project}
              </span>
            )}
          </div>
          <div className="grp">
            {projects.map((v) => (
              <ScopeRow
                key={v.scope}
                v={v}
                rows={rows}
                onOpen={() => onGo({ on, scope: v.scope })}
              />
            ))}
          </div>
        </>
      )}
      {web && (
        <div className="gh-note">
          不想放在哪台，请在桌面端设置。在网页版里看记忆时，内容和对话一样会经过服务端。
        </div>
      )}
    </section>
  );
}

const placeLabel = { off: '不放这台', on: '放到这台', drop: '删掉那台的' };

function PlaceLine(props: {
  r: PlaceRow;
  busy: boolean;
  onAct?: (r: PlaceRow) => void;
}) {
  const { r } = props;
  return (
    <div role="group" aria-label={r.name} className="pv-mrow ev-pick mm-place">
      <i className={`nd ${r.dot}`} />
      <span className="mm-who">
        <span className={r.dot === 'none' ? 'dim' : ''}>{r.name}</span>
        <span className="pv-mdn">{r.why}</span>
      </span>
      <span className="pv-tag">{r.state}</span>
      {r.act && props.onAct && (
        <button
          className="mm-link"
          disabled={props.busy}
          aria-label={`${r.name}：${placeLabel[r.act]}`}
          onClick={() => props.onAct?.(r)}
        >
          {placeLabel[r.act]}
        </button>
      )}
    </div>
  );
}

// PlanPage shows where the memories of each project go, and has them shared once the user agrees.
function PlanPage({ at, devices, onGo }: PageProps) {
  const { on } = at;
  const { data: plan, error, load } = usePlan(on);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  if (!plan) return <Err text={error} />;
  const { cards, same } = planCards(plan, memoryRows(devices));
  const here = !isWeb() && !on;
  const run = async (r: Promise<Reply<unknown>>) => {
    setBusy(true);
    const done = await r;
    setBusy(false);
    setProblem(done.ok ? '' : done.error);
    await load();
    return done.ok;
  };
  const self = memoryRows(devices).find(isSelf)?.id ?? '';
  if (plan.begun)
    return (
      <div className="grp ev-empty">
        <b>已经开始共用</b>
        <span>有这个项目的设备会自动跟上，没连上的等上线后。</span>
        <button className="btn secondary" onClick={() => onGo({ on })}>
          看看记忆
        </button>
      </div>
    );
  return (
    <section aria-label="记忆会放到哪">
      <div className="gh-note mm-first">{planText.lead}</div>
      {cards.map((c) => (
        <section key={c.scope} aria-label={c.name}>
          <div className="gh">
            {c.name}
            <span className="gh-v">
              {[c.whose, c.together].filter(Boolean).join(' · ')}
            </span>
          </div>
          <div className="pv-mbox mm-picks">
            {c.rows.map((r) => (
              <PlaceLine
                key={r.id}
                r={r}
                busy={busy}
                onAct={
                  here
                    ? (x) =>
                        void run(
                          window.rift.setMemoryDevices({
                            scope: c.scope,
                            device_ids: [self],
                            [x.act === 'on' ? 'take_back' : 'leave_out']: [
                              x.id,
                            ],
                          }),
                        )
                    : undefined
                }
              />
            ))}
          </div>
        </section>
      ))}
      {same.length > 0 && (
        <div className="gh-note">
          另外 {same.length} 个项目没有变化，只在现在的设备上：
          {same.join('、')}。
        </div>
      )}
      <div className="gh-note">{planText.after(here)}</div>
      <Err text={problem || error} />
      {here ? (
        <div className="mm-acts">
          <button
            className="btn primary"
            disabled={busy}
            onClick={() => void run(window.rift.shareMemories())}
          >
            开始共用
          </button>
          <button
            className="btn ghost"
            disabled={busy}
            onClick={() => onGo({ on })}
          >
            先不开始
          </button>
        </div>
      ) : (
        <div className="gh-note">请在电脑的桌面端点“开始共用”。</div>
      )}
    </section>
  );
}

// Places says on which devices a project's memories are and why. That follows from where the project is; on this
// device's own desktop app the user can keep one of them out.
function Places(props: {
  v: MemoryScopeView;
  rows: EnvDevice[];
  here: boolean;
  onChanged: () => void;
}) {
  const { v, rows } = props;
  const [asking, setAsking] = useState<PlaceRow | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const places = placeRows(v, rows);
  const picked = pickedDevices(v);
  const ask = props.here && !v.paused ? askText(v, rows) : null;
  const self = v.devices.find((d) => d.state === 'self')?.device_id;
  const set = async (
    ids: string[],
    more: Pick<
      SetMemoryDevicesRequest,
      'take_off' | 'leave_out' | 'take_back'
    > = {},
  ) => {
    setBusy(true);
    const r = await window.rift.setMemoryDevices({
      scope: v.scope,
      device_ids: ids,
      ...more,
    });
    setBusy(false);
    setError(r.ok ? '' : r.error);
    props.onChanged();
  };
  // The last one has nobody to hand them to.
  const can = (r: PlaceRow) =>
    props.here && !(r.id === self && picked.length < 2);
  const act = (r: PlaceRow) => {
    // Those without any of it are only noted, for when the sharing begins.
    const inside = picked.includes(r.id);
    if (r.act === 'on')
      void (v.paused
        ? set(picked, { take_back: [r.id] })
        : set([...picked, r.id]));
    else if (inside) setAsking(r);
    else void set(picked, { leave_out: [r.id] });
  };
  const others = places
    .filter((r) => r.id !== asking?.id && r.act === 'off' && r.id !== self)
    .map((r) => r.name)
    .join('、');
  return (
    <>
      <div className="gh">
        在哪几台上<span className="gh-v">{whoseText(v)}</span>
      </div>
      <div className="pv-mbox mm-picks" role="group" aria-label="在哪几台上">
        {places.map((r) => (
          <PlaceLine
            key={r.id}
            r={r}
            busy={busy}
            onAct={can(r) ? act : undefined}
          />
        ))}
      </div>
      <Err text={error} />
      <div className="gh-note">
        有这个项目的设备各存一份，改动互相同步。内容经服务端中转时是加密的，服务端看不到。设备丢了的话，它上面已有的内容没法远程删除。
      </div>
      {ask && (
        <div className="pv-banner mm-banner mm-ask" role="note">
          <Icon name="info" size={15} />
          <div>{ask.text}</div>
          <button
            className="btn secondary"
            disabled={busy}
            onClick={() => void set([...new Set([...picked, ...ask.ids])])}
          >
            {ask.button}
          </button>
        </div>
      )}
      {asking && (
        <ConfirmDialog
          danger
          title={
            asking.act === 'drop'
              ? `删掉 ${asking.name} 上 ${scopeName(v)} 的记忆？`
              : `不在 ${asking.name} 上放 ${scopeName(v)} 的记忆？`
          }
          body={
            asking.id === self
              ? `先把最新内容交给 ${others || '其他设备'}，确认收齐后，再删掉这台上的 ${v.count} 条。之后这台设备上的 Agent 看不到这些内容，也不会自动放回来。`
              : `它先把只有它有的交出来，再删掉那台上的。离线的话，等它上线后再做。之后不会自动放回去，想放时在这里点“放到这台”。`
          }
          confirmLabel={asking.act === 'drop' ? '删掉' : '不放'}
          onConfirm={() => {
            const id = asking.id;
            setAsking(null);
            void set(
              picked.filter((x) => x !== id),
              { take_off: [id] },
            );
          }}
          onCancel={() => setAsking(null)}
        />
      )}
    </>
  );
}

// ShareDevices is where the scope is kept. Every tick counts at once; what would mix memories or take them off this
// device is asked first.
function ShareDevices(props: {
  v: MemoryScopeView;
  rows: EnvDevice[];
  nameOf: (id: string) => string;
  onChanged: (v: MemoryScopeView) => void;
}) {
  const { v } = props;
  const rows = shareRows(props.rows, v);
  const [merging, setMerging] = useState<{
    ids: string[];
    unmerged: MemoryDevice[];
  } | null>(null);
  const [leaving, setLeaving] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const picked = pickedDevices(v);
  const self = rows.find(isSelf)?.id ?? '';
  const pick = async (ids: string[], agreed: string[] = []) => {
    setBusy(true);
    const r = await window.rift.setMemoryDevices({
      scope: v.scope,
      device_ids: ids,
      agreed,
    });
    setBusy(false);
    setError(r.ok ? '' : r.error);
    if (!r.ok) return;
    setMerging(
      r.data.unmerged?.length ? { ids, unmerged: r.data.unmerged } : null,
    );
    props.onChanged(r.data.scope);
  };
  const waiting = v.devices.filter((d) => d.state === 'unmerged');
  const text = merging && mergeText(v, merging.unmerged, props.nameOf);
  const stay = picked.filter((id) => id !== self).map(props.nameOf);
  return (
    <>
      <div className="gh">保存到哪些设备</div>
      <Picks
        label="保存到哪些设备"
        rows={rows}
        picked={picked}
        disabled={busy}
        note={(r, on) => {
          const d = v.devices.find((x) => x.device_id === r.id);
          if (d?.state === 'self') return `${v.count} 条`;
          if (d) return memoryDeviceText(d, r.online) || '已同步';
          return on || r.online ? '' : '离线';
        }}
        onToggle={(id, on) => {
          setError('');
          if (on) void pick([...picked, id]);
          else if (id !== self) void pick(picked.filter((x) => x !== id));
          else if (stay.length === 0)
            setError(
              '至少要留一台设备。要换到别的设备，先勾选它，等它同步好。',
            );
          else setLeaving(true);
        }}
      />
      <Err text={error} />
      {waiting.length > 0 && !merging && (
        <div className="pv-banner mm-banner" role="note">
          <Icon name="info" size={15} />
          <div>
            {waiting.map((d) => props.nameOf(d.device_id)).join('、')}{' '}
            已有自己的记忆，你同意合并前两边都不传内容。
          </div>
          <button
            className="btn secondary"
            onClick={() => setMerging({ ids: picked, unmerged: waiting })}
          >
            合并…
          </button>
        </div>
      )}
      <div className="gh-note">
        勾选的设备各存一份，改动互相同步。内容经服务端中转时是加密的，服务端看不到。设备丢了的话，它上面已有的内容没法远程删除。
      </div>
      {merging && text && (
        <ConfirmDialog
          title={text.title}
          body={text.body.map((line) => (
            <p key={line} className="mm-p">
              {line}
            </p>
          ))}
          confirmLabel="合并"
          disabled={busy}
          onConfirm={() => void pick(merging.ids, agreedTo(merging.unmerged))}
          onCancel={() => setMerging(null)}
        />
      )}
      {leaving && (
        <ConfirmDialog
          danger
          title={`不在这台设备上保存 ${scopeName(v)} 的记忆？`}
          body={`先把最新内容交给 ${stay.join('、')}，确认收齐后，再删掉这台上的 ${v.count} 条。之后这台设备上的 Agent 看不到这些内容。`}
          confirmLabel="移除"
          onConfirm={() => {
            setLeaving(false);
            void pick(picked.filter((x) => x !== self));
          }}
          onCancel={() => setLeaving(false)}
        />
      )}
    </>
  );
}

// JoinProject is for what a folder remembered before it had a repository, whose own memories other devices share.
function JoinProject(props: {
  v: MemoryScopeView;
  into?: MemoryScopeView;
  nameOf: (id: string) => string;
  here: boolean;
  onJoined: () => void;
}) {
  const { v, into } = props;
  const [error, setError] = useState('');
  const others = (into?.devices ?? [])
    .filter((d) => d.state !== 'self' && d.state !== 'removing')
    .map((d) => props.nameOf(d.device_id) || '另一台设备');
  const join = async () => {
    const r = await window.rift.joinMemoryScope(v.scope);
    if (r.ok) props.onJoined();
    else setError(r.error);
  };
  return (
    <>
      <div className="pv-banner mm-banner" role="note">
        <Icon name="info" size={15} />
        <div>
          这些是 {scopeName(v)} 配上仓库地址之前记的，现在只在这台设备上，这台的
          Agent 能看到。放进项目后，会和有这个项目的设备共用
          {others.length > 0 ? `，现在是 ${others.join('、')}。` : '。'}
          {!props.here && '请到这台设备的桌面端操作。'}
        </div>
        {props.here && (
          <button className="btn secondary" onClick={() => void join()}>
            放进项目
          </button>
        )}
      </div>
      <Err text={error} />
    </>
  );
}

function ScopePage({ at, devices, now, onGo }: PageProps) {
  const { on } = at;
  const scope = at.scope ?? '';
  const scopes = useScopes(on);
  const live = useMemories(on, scope, false);
  const gone = useMemories(on, scope, true);
  const [query, setQuery] = useState('');
  const [showGone, setShowGone] = useState(false);
  const [onlySame, setOnlySame] = useState(false);
  const [problem, setProblem] = useState('');
  const v = scopes.data?.find((x) => x.scope === scope);
  const nameOf = nameIn(devices);
  const rows = memoryRows(devices);
  const reload = () =>
    Promise.all([scopes.load(), live.load(), gone.load()]).then(() => {});
  const restore = async (m: Memory) => {
    const old = await window.rift.memoryVersions(on, m.id);
    const last = old.ok ? old.data[0]?.memory.version : undefined;
    const r = last
      ? await window.rift.restoreMemory(on, m.id, last)
      : { ok: false as const, error: old.ok ? '已经清理掉了' : old.error };
    setProblem(r.ok ? '' : r.error);
    await reload();
  };
  if (scopes.error) return <Err text={scopes.error} />;
  if (!scopes.data || !live.data) return null;
  const same = sameTitles(live.data);
  const only = onlySame && same.size > 0;
  const found = searchMemories(live.data, query)
    .filter((m) => !only || same.has(m.id))
    .sort((a, b) => (only ? a.title.localeCompare(b.title, 'zh') : 0));
  return (
    <section aria-label="项目的记忆">
      {v?.auto && (
        <Places
          v={v}
          rows={rows}
          here={!isWeb() && !on}
          onChanged={() => void reload()}
        />
      )}
      {v && !v.auto && !isWeb() && !on && v.shareable && (
        <ShareDevices
          v={v}
          rows={rows}
          nameOf={nameOf}
          onChanged={() => void reload()}
        />
      )}
      {v?.join_scope && (
        <JoinProject
          v={v}
          into={scopes.data.find((x) => x.scope === v.join_scope)}
          nameOf={nameOf}
          here={!isWeb() && !on}
          onJoined={() => onGo({ on, scope: v.join_scope })}
        />
      )}
      {v && !v.shareable && !v.join_scope && (
        <div className="gh-note mm-first">
          {ofCategory(v)
            ? '总管的记忆在能干它的活的设备之间自动共享。哪些设备能干活，在“设置 → 总管”里选。'
            : '这个项目没有 git 仓库地址，认不出别的设备上哪个文件夹是同一个项目，所以记忆只留在这台设备。'}
        </div>
      )}
      {same.size > 0 && (
        <div className="pv-banner mm-banner mm-ask" role="note">
          <Icon name="info" size={15} />
          <div>
            有 {same.size}{' '}
            条标题一样，可能是几台设备各记过一次。都留着，内容不一定相同，看看要不要合成一条。
          </div>
          <button
            className="btn secondary"
            aria-pressed={only}
            onClick={() => setOnlySame((x) => !x)}
          >
            {only ? '看全部' : `只看这 ${same.size} 条`}
          </button>
        </div>
      )}
      <div className="mm-bar">
        <div className="gh">{live.data.length} 条记忆</div>
        <input
          className="inp"
          aria-label="搜索记忆"
          placeholder="搜索"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <button
          className="btn secondary"
          onClick={() => onGo({ on, scope, memory: 'new' })}
        >
          <Icon name="plus" size={14} />
          添加
        </button>
      </div>
      <Err text={problem || live.error} />
      {found.length > 0 ? (
        <div className="grp" role="list" aria-label="记忆">
          {found.map((m) => (
            <button
              key={m.id}
              role="listitem"
              className="mm-row"
              onClick={() => onGo({ on, scope, memory: m.id })}
            >
              <span className="ev-body">
                <span className="mm-name">
                  {m.title}
                  {m.conflict && <em className="mm-tag">有冲突</em>}
                  {same.has(m.id) && <em className="mm-tag">标题一样</em>}
                </span>
                {m.summary && <span className="ev-note">{m.summary}</span>}
                <span className="mm-by">{memoryBy(m, nameOf, now)}</span>
              </span>
              <Icon name="chevron" size={16} />
            </button>
          ))}
        </div>
      ) : (
        <div className="gh-note">
          {query ? '没有找到相关的记忆。' : '还没有记忆。'}
        </div>
      )}
      {(gone.data?.length ?? 0) > 0 && (
        <>
          <div className="gh-note">
            最近删除的 {gone.data!.length} 条可以在 30 天内找回。
            <button
              className="mm-link"
              aria-expanded={showGone}
              onClick={() => setShowGone((s) => !s)}
            >
              {showGone ? '收起' : '查看'}
            </button>
          </div>
          {showGone && (
            <div className="grp" role="group" aria-label="最近删除">
              {gone.data!.map((m) => (
                <div key={m.id} className="mm-ver">
                  <span className="grow">{m.title}</span>
                  <button
                    className="btn secondary"
                    aria-label={`恢复 ${m.title}`}
                    onClick={() => void restore(m)}
                  >
                    恢复
                  </button>
                </div>
              ))}
            </div>
          )}
        </>
      )}
    </section>
  );
}

function Side(props: {
  m: Memory;
  where: string;
  parts: [string, string, string];
  children: ReactNode;
}) {
  const [before, mid, after] = props.parts;
  return (
    <div className="grp mm-side">
      <div className="mm-by">{props.where}</div>
      <h3>{props.m.title}</h3>
      {props.m.summary && <p className="ev-note">{props.m.summary}</p>}
      <p>
        {before}
        {mid && <mark>{mid}</mark>}
        {after}
      </p>
      {props.children}
    </div>
  );
}

function MemoryPage({ at, devices, now, onGo }: PageProps) {
  const { on, memory: id = '' } = at;
  const scope = at.scope ?? '';
  const [m, setM] = useState<Memory | null>(null);
  const [old, setOld] = useState<MemoryVersion[]>([]);
  const [typing, setTyping] = useState(false);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    if (id === 'new') return;
    const [list, versions] = await Promise.all([
      window.rift.memories(on, scope, false),
      window.rift.memoryVersions(on, id),
    ]);
    if (!list.ok) return setError(list.error);
    const found = list.data.find((x) => x.id === id);
    setM(found ?? null);
    setOld(versions.ok ? versions.data : []);
    setError(found ? '' : '这条记忆已经删除了');
  }, [on, scope, id]);
  useEffect(() => void load(), [load]);
  const back = () => onGo({ on, scope });
  const nameOf = nameIn(devices);
  const act = async (r: Promise<Reply<unknown>>) => {
    const done = await r;
    setError(done.ok ? '' : done.error);
    if (done.ok) await load();
    return done.ok;
  };
  if (error && !m) return <Err text={error} />;
  if (id !== 'new' && !m) return null;
  // Whoever is writing goes on with that; what came in between is settled afterwards.
  const rival =
    m?.conflict && !typing ? old.find((v) => v.conflict) : undefined;
  if (m && rival) {
    const [mine, theirs] = difference(m.body, rival.memory.body);
    const at = (x: Memory) => memoryBy(x, nameOf, now);
    return (
      <section aria-label="有冲突的记忆">
        <div className="gh-note mm-first">
          两台设备同时改了这条。现在用的是左边这份，Agent 看到的也是它。
        </div>
        <Err text={error} />
        <div className="mm-two">
          <Side m={m} where={`现在用的 · ${at(m)}`} parts={mine}>
            <button
              className="btn primary"
              onClick={() => void act(window.rift.keepMemory(on, id))}
            >
              保留这份
            </button>
          </Side>
          <Side
            m={rival.memory}
            where={`另一份 · ${at(rival.memory)}`}
            parts={theirs}
          >
            <button
              className="btn secondary"
              onClick={() =>
                void act(
                  window.rift.restoreMemory(on, id, rival.memory.version ?? ''),
                )
              }
            >
              改用这份
            </button>
          </Side>
        </div>
        <div className="gh-note">
          两边都有用时，点“保留这份”后再编辑，把另一份的内容补进去。没用上的那份仍在旧版本里。
        </div>
      </section>
    );
  }
  return (
    <>
      <Err text={error} />
      <MemoryForm
        key={id}
        m={m ?? undefined}
        on={on}
        scope={scope}
        onChanged={() => {
          setTyping(true);
          return load();
        }}
        onDone={back}
      />
      {old.length > 0 && (
        <OldVersions
          old={old}
          say={(x) => memoryBy(x, nameOf, now)}
          onRestore={(version) =>
            void act(window.rift.restoreMemory(on, id, version)).then(
              (done) => done && back(),
            )
          }
        />
      )}
    </>
  );
}

function OldVersions(props: {
  old: MemoryVersion[];
  say: (m: Memory) => string;
  onRestore: (version: string) => void;
}) {
  const [open, setOpen] = useState('');
  return (
    <section aria-label="旧版本">
      <div className="gh">旧版本</div>
      <div className="grp">
        {props.old.map(({ memory: m }) => {
          const version = m.version ?? '';
          return (
            <div key={version}>
              <div className="mm-ver">
                <span className="grow">{props.say(m)}</span>
                <button
                  className="btn ghost"
                  aria-expanded={open === version}
                  onClick={() => setOpen(open === version ? '' : version)}
                >
                  {open === version ? '收起' : '查看'}
                </button>
                <button
                  className="btn secondary"
                  onClick={() => props.onRestore(version)}
                >
                  恢复
                </button>
              </div>
              {open === version && (
                <div className="mm-old">
                  <b>{m.title}</b>
                  {m.summary && <p>{m.summary}</p>}
                  <p>{m.body}</p>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

function MemoryForm(props: {
  m?: Memory;
  on: string;
  scope: string;
  onChanged: () => Promise<void>;
  onDone: () => void;
}) {
  const { m, on, scope } = props;
  const [title, setTitle] = useState(m?.title ?? '');
  const [summary, setSummary] = useState(m?.summary ?? '');
  const [body, setBody] = useState(m?.body ?? '');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [secret, setSecret] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const save = async (sure: boolean) => {
    const wrong = memoryProblem({ title, summary, body });
    setProblem(wrong);
    setSecret(false);
    if (wrong) return;
    setBusy(true);
    const r = await window.rift.saveMemory(on, {
      id: m?.id,
      version: m?.version,
      scope,
      title,
      summary,
      body,
      not_a_secret: sure,
    });
    setBusy(false);
    if (r.ok) return props.onDone();
    if (r.status === 422 && !sure) return setSecret(true);
    if (r.status === 409 && m) {
      // What was typed stays; the version it goes over is now the one just read.
      await props.onChanged();
      return setProblem(
        '这条记忆刚刚在别处改过。再点一次“保存”会用你写的覆盖，那边的内容留在旧版本里。',
      );
    }
    setProblem(r.error);
  };
  const remove = async () => {
    setDeleting(false);
    const r = await window.rift.deleteMemory(on, m!.id);
    if (r.ok) props.onDone();
    else setProblem(r.error);
  };
  return (
    <form
      className="grp"
      aria-label={m ? '编辑记忆' : '添加记忆'}
      onSubmit={(e) => {
        e.preventDefault();
        void save(false);
      }}
    >
      <div className="pv-form">
        <div className="pv-f">
          <label htmlFor="mm-title">标题</label>
          <input
            id="mm-title"
            className="pv-fi"
            value={title}
            maxLength={maxTitle}
            onChange={(e) => setTitle(e.target.value)}
          />
        </div>
        <div className="pv-f">
          <label htmlFor="mm-summary">摘要</label>
          <input
            id="mm-summary"
            className="pv-fi"
            value={summary}
            maxLength={maxSummary}
            onChange={(e) => setSummary(e.target.value)}
          />
          <div className="pv-help">
            Agent 平时只看到标题和摘要，觉得有用才读正文。
          </div>
        </div>
        <div className="pv-f">
          <label htmlFor="mm-body">正文</label>
          <textarea
            id="mm-body"
            className="pv-fi mm-text"
            rows={9}
            value={body}
            onChange={(e) => setBody(e.target.value)}
          />
        </div>
        <Err text={problem} />
      </div>
      <div className="pv-foot">
        <button type="submit" className="btn primary" disabled={busy}>
          保存
        </button>
        <button
          type="button"
          className="btn secondary"
          disabled={busy}
          onClick={props.onDone}
        >
          取消
        </button>
        {m && (
          <button
            type="button"
            className="btn ghost mm-del"
            disabled={busy}
            onClick={() => setDeleting(true)}
          >
            删除
          </button>
        )}
      </div>
      {secret && (
        <ConfirmDialog
          title="里面有像密码的内容"
          body={
            <>
              记忆会存到共用它的设备，Agent
              也会读到。凭证请存成环境变量，这里只写变量名。
              <br />
              Rift 只能认出常见的写法，没有提示不代表没有凭证。
            </>
          }
          confirmLabel="这不是凭证，仍要保存"
          danger
          onConfirm={() => void save(true)}
          onCancel={() => setSecret(false)}
        />
      )}
      {deleting && (
        <ConfirmDialog
          danger
          title={`删除“${m!.title}”？`}
          body="共享这份记忆的设备上都会删除，Agent 不会再看到它。30 天内可以在“最近删除”里找回。"
          confirmLabel="删除"
          onConfirm={() => void remove()}
          onCancel={() => setDeleting(false)}
        />
      )}
    </form>
  );
}

function LegacyPage({ at, onGo }: PageProps) {
  const { on } = at;
  const [list, setList] = useState<LegacyProject[] | null>(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    const r = await window.rift.legacyMemories(on);
    if (r.ok) setList(r.data);
    setError(r.ok ? '' : r.error);
  }, [on]);
  useEffect(() => void load(), [load]);
  if (!list) return <Err text={error} />;
  const left = legacyLeft(list);
  return (
    <section aria-label="以前的记忆">
      <div className="gh-note mm-first">
        复制进 Rift 的记忆，原来的文件不变。处理之后，这个项目新开始的任务就改用
        Rift 的记忆，放到有这个项目的设备上。
      </div>
      <Err text={error} />
      {left.length === 0 && (
        <div className="grp ev-empty">
          <b>都处理好了</b>
          <button className="btn secondary" onClick={() => onGo({ on })}>
            看看记忆
          </button>
        </div>
      )}
      {left.map((p) => (
        <LegacyProjectRows key={p.path} p={p} on={on} onDone={load} />
      ))}
    </section>
  );
}

function LegacyProjectRows(props: {
  p: LegacyProject;
  on: string;
  onDone: () => Promise<void>;
}) {
  const { p } = props;
  const [picked, setPicked] = useState(() => legacyPicked(p));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const settle = async (files: string[]) => {
    setBusy(true);
    const r = await window.rift.importMemories(props.on, {
      path: p.path,
      files,
    });
    setBusy(false);
    if (!r.ok) return setError(r.error);
    await props.onDone();
  };
  return (
    <section aria-label={p.name} className="mm-legacy">
      <div className="gh">
        {p.name} · {p.memories.length} 条
      </div>
      <div className="pv-mbox mm-picks">
        {p.memories.map((m) => {
          const on = picked.includes(m.file);
          return (
            <label
              key={m.file}
              className={`pv-mrow ev-pick${m.problem ? ' off' : ''}`}
            >
              <input
                type="checkbox"
                className="pv-cbin"
                checked={on}
                disabled={!!m.problem}
                onChange={() =>
                  setPicked(
                    on
                      ? picked.filter((f) => f !== m.file)
                      : [...picked, m.file],
                  )
                }
              />
              <span className={`pv-cb${on ? ' on' : ''}`}>
                {on && <Icon name="check" size={11} />}
              </span>
              <span className="mm-lt">{m.title}</span>
              <span className={m.problem ? 'mm-why' : 'mm-ls'}>
                {m.problem ||
                  (m.scope === userScope ? '放到“我的偏好”' : m.summary)}
              </span>
            </label>
          );
        })}
      </div>
      <Err text={error} />
      <div className="mm-acts">
        <button
          className="btn primary"
          disabled={busy || picked.length === 0}
          onClick={() => void settle(picked)}
        >
          导入选中的 {picked.length} 条
        </button>
        <button
          className="btn ghost"
          disabled={busy}
          onClick={() => void settle([])}
        >
          这个项目不导入
        </button>
      </div>
    </section>
  );
}

// MemorySettings is whichever page of the memory settings at names. The web app always looks at a device it names.
export function MemorySettings(props: PageProps) {
  const { at, devices } = props;
  const first = useMemo(
    () => memoryRows(devices).find((r) => r.online)?.id ?? '',
    [devices],
  );
  const on = at.on || (isWeb() ? first : '');
  if (isWeb() && !on)
    return <Err text="你的电脑和服务器都不在线，暂时看不到记忆" />;
  const next = { ...props, at: { ...at, on } };
  if (at.legacy) return <LegacyPage {...next} />;
  if (at.plan) return <PlanPage key={on} {...next} />;
  if (at.memory) return <MemoryPage key={`${on} ${at.memory}`} {...next} />;
  if (at.scope) return <ScopePage key={`${on} ${at.scope}`} {...next} />;
  return <MemoryList {...next} />;
}

// memoryCrumb is what the page is called and where back leads; null for the first one.
export function memoryCrumb(
  at: MemoryAt,
  scopes: MemoryScopeView[],
): { title: string; back: string; to: MemoryAt } | null {
  if (at.legacy)
    return { title: '以前的记忆', back: '记忆', to: { on: at.on } };
  if (at.plan)
    return { title: '记忆会放到哪', back: '记忆', to: { on: at.on } };
  if (!at.scope) return null;
  const v = scopes.find((x) => x.scope === at.scope) ?? { scope: at.scope };
  if (!at.memory)
    return { title: scopeName(v), back: '记忆', to: { on: at.on } };
  return {
    title: at.memory === 'new' ? '添加记忆' : '编辑记忆',
    back: scopeName(v),
    to: { on: at.on, scope: at.scope },
  };
}

// MemoryLine is a change the agent made to its memory, in the conversation it made it in.
export function MemoryLine(props: {
  note: MemoryNote;
  undone: boolean;
  device: string;
  taskId: string;
}) {
  const { note } = props;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (note.change === 'undone') return null;
  const undo = async () => {
    setBusy(true);
    const r = await window.rift.undoMemory(
      props.device,
      note.id,
      note.version,
      props.taskId,
    );
    setBusy(false);
    setError(r.ok ? '' : r.error);
  };
  return (
    <div className="mm-line" role="note" aria-label="记忆">
      <Icon name="bookmark" size={14} />
      <span>{memoryChangeText[note.change]}</span>
      <b>{note.title}</b>
      {props.undone ? (
        <span>· 已撤销</span>
      ) : (
        <button disabled={busy} onClick={() => void undo()}>
          撤销
        </button>
      )}
      {error && <em role="alert">{error}</em>}
    </div>
  );
}
