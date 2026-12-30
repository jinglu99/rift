import { createContext, useContext, useEffect, useState } from 'react';
import { type OwnDevice, standing, withDevice } from '../../shared/bosspage';
import {
  type ChoiceGroup,
  choiceFrom,
  choiceGroups,
  choiceOf,
  choiceValue,
  crosses,
  firstLimit,
  type Halted,
  modelsText as say,
  oldText,
  type SourceRow,
  sourceRows,
  tooOld,
  widening,
  withSource,
} from '../../shared/sources';
import { passedOn, saysTo } from '../../shared/recipient';
import { type DeviceTask, taskOf } from '../../shared/state';
import type {
  AgentKind,
  Category,
  CategoryChange,
  ModelLimit,
  ProvidersView,
} from '../../shared/types';
import type { Reply } from './riftd';
import { ConfirmDialog } from './ConfirmDialog';
import { Switch } from './DeviceDetail';
import { Icon } from './Icon';
import { Segmented, SettingRow } from './SettingRow';

const claude: AgentKind[] = ['claude-code'];
const all: AgentKind[] = ['claude-code', 'agy'];

type Asking =
  | { is: 'widen'; row?: SourceRow; to: ModelLimit }
  | { is: 'old'; to: ModelLimit; old: OwnDevice[] }
  | { is: 'renew'; value: string };

// BossModels is which models the work of a boss may use, and which it uses when nobody said (decision 0268).
export function BossModels(props: {
  category: Category;
  own: OwnDevice[];
  read: OwnDevice;
  tasks: Record<string, DeviceTask>;
  // Names of the projects it looks after.
  projects: string[];
  // Resolves with why it did not work, or ''.
  onChange: (req: CategoryChange) => Promise<string>;
  onStarted: (device: string, task: string) => void;
}) {
  const { category: c, own, read, onChange } = props;
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  const [asking, setAsking] = useState<Asking>();
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    void window.rift
      .providers(read.at)
      .then((r) => live && setProviders(r.ok ? r.data : null));
    return () => {
      live = false;
    };
  }, [read.at]);
  if (!c.models) return <div className="gh-note">{say.tooOld}</div>;
  const name = c.ways.name;
  const s = standing(c, own, read);
  const home = 'home' in s ? s.home : undefined;
  const boss = 'home' in s ? taskOf(props.tasks, s.home.at, s.task) : undefined;
  const rows = sourceRows({ c, own, providers, boss, home });
  const on = c.models.on;
  const now = boss && {
    agent: boss.agent,
    provider_id: boss.provider_id,
    model: boss.model,
  };
  const groups = (agents: AgentKind[], at: OwnDevice | undefined, pick = now) =>
    choiceGroups({
      c,
      info: (at ?? read).d.info,
      providers,
      agents,
      now: pick,
    });
  const save = async (req: CategoryChange) => {
    const e = await onChange(req);
    setError(asking ? e : '');
    if (!e) setAsking(undefined);
  };
  // begin has a limit hold, once no device is left that would not keep to it.
  const begin = () => {
    const to = firstLimit(c.models, boss, home);
    const old = tooOld(c, own);
    setError('');
    if (old.length) setAsking({ is: 'old', to, old });
    else void save({ models: to });
  };
  const flip = (row: SourceRow, to: boolean) => {
    const next = withSource(c.models!, row, to);
    setError('');
    if (to) setAsking({ is: 'widen', row, to: next });
    else void save({ models: next });
  };
  const use = async (value: string, renew: boolean) => {
    if (!boss || !home) return;
    const to = choiceOf(value);
    let r: Reply<unknown>;
    if (renew) {
      const started = await window.rift.startBoss(home.at, c.id, {
        fresh: true,
        provider_id: to.provider_id,
        model: to.model,
        effort: boss.effort,
      });
      if (started.ok) {
        setAsking(undefined);
        props.onStarted(home.at, started.data.id);
        return;
      }
      r = started;
    } else if ((to.provider_id ?? '') !== (boss.provider_id ?? ''))
      r = await window.rift.setProvider(
        home.at,
        boss.id,
        to.provider_id ?? '',
        to.model ?? '',
      );
    else r = await window.rift.setModel(home.at, boss.id, to.model ?? '');
    setError(r.ok ? '' : r.error);
  };
  const pickOwn = (value: string) =>
    boss && crosses(boss, choiceOf(value))
      ? (setError(''), setAsking({ is: 'renew', value }))
      : void use(value, false);

  return (
    <>
      <section aria-label={say.title}>
        <div className="gh">
          {say.title}
          <span className="gh-v">{say.aside(name)}</span>
        </div>
        {error && !asking && (
          <div className="form-err" role="alert">
            {error}
          </div>
        )}
        <div className="grp">
          <SettingRow label={say.label} desc={on ? say.only(name) : say.any}>
            <Segmented
              label={say.label}
              value={on ? 'only' : 'any'}
              options={say.modes}
              onPick={(v) => {
                if (v === (on ? 'only' : 'any')) return;
                if (v === 'only') begin();
                else {
                  setError('');
                  setAsking({
                    is: 'widen',
                    to: { ...c.models!, on: false },
                  });
                }
              }}
            />
          </SettingRow>
          {on &&
            rows.map((r) => (
              <div
                key={r.key}
                className={`gr src${r.on ? '' : ' off'}`}
                role="group"
                aria-label={r.label}
              >
                <div className="gr-l grow">
                  {r.name}
                  <div className="gr-d">
                    {r.to && (
                      <>
                        {passedOn(r.host) ? (
                          saysTo(r.host)
                        ) : (
                          <>
                            内容发给 <b>{r.to}</b>
                          </>
                        )}
                        {r.note && ' · '}
                      </>
                    )}
                    {r.note}
                  </div>
                </div>
                <span className="src-on" title={r.fixed || undefined}>
                  <Switch
                    label={`${name}能用${r.label}`}
                    checked={r.on}
                    disabled={!!r.fixed || (!r.to && !r.on && !r.moved)}
                    onChange={(to) => flip(r, to)}
                  />
                </span>
              </div>
            ))}
        </div>
        {on && <div className="gh-note">{say.later}</div>}
      </section>
      <section aria-label={say.use}>
        <div className="gh">
          {say.use}
          <span className="gh-v">{on ? say.useOnly : say.useNote}</span>
        </div>
        <div className="grp">
          <SettingRow
            label={`${name}自己用`}
            desc={
              boss
                ? from(groups(claude, home), choiceValue(now), say.own)
                : say.notStarted
            }
          >
            {boss && (
              <Choices
                label={`${name}自己用哪个模型`}
                value={choiceValue(now)}
                groups={groups(claude, home)}
                disabled={!home?.online}
                onPick={pickOwn}
              />
            )}
          </SettingRow>
          <SettingRow
            label="派出去默认用"
            desc={from(
              groups(all, home, c.worker_model as typeof now),
              choiceValue(c.worker_model),
              on ? say.worker : say.anyWorker,
            )}
          >
            <Choices
              label="派出去默认用哪个模型"
              value={choiceValue(c.worker_model)}
              none={say.same(name)}
              groups={groups(all, home, c.worker_model as typeof now)}
              onPick={(v) => void save({ worker_model: choiceOf(v) })}
            />
          </SettingRow>
        </div>
        {on && (
          <div className="src-cannot">
            <b>它挡不住的：</b>
            {say.cannot}
          </div>
        )}
      </section>
      {asking?.is === 'widen' && (
        <Widen
          category={c}
          row={asking.row}
          projects={props.projects}
          error={error}
          onYes={() => void save({ models: asking.to })}
          onNo={() => setAsking(undefined)}
        />
      )}
      {asking?.is === 'old' &&
        (() => {
          const left = asking.old.reduce(
            (list, o) => withDevice({ ...c, devices: list }, own, o.id, false),
            c.devices ?? [],
          );
          const t = oldText(c, asking.old, left.length > 0);
          return (
            <ConfirmDialog
              title={t.title}
              body={t.body}
              confirmLabel={t.yes}
              cancelLabel={t.no}
              disabled={left.length === 0}
              error={error}
              onConfirm={() => void save({ models: asking.to, devices: left })}
              onCancel={() => setAsking(undefined)}
            />
          );
        })()}
      {asking?.is === 'renew' && (
        <ConfirmDialog
          title={say.renew(name)}
          body={say.renewNote}
          confirmLabel="换一段新对话"
          error={error}
          onConfirm={() => void use(asking.value, true)}
          onCancel={() => setAsking(undefined)}
        />
      )}
    </>
  );
}

const from = (groups: ChoiceGroup[], value: string, more: string) =>
  [choiceFrom(groups, value), more].filter(Boolean).join(' · ');

function Widen(props: {
  category: Category;
  row?: SourceRow;
  projects: string[];
  error: string;
  onYes: () => void;
  onNo: () => void;
}) {
  const w = widening(props.category, props.row, props.projects);
  return (
    <ConfirmDialog
      title={w.title}
      body={
        <>
          {w.body[0]}
          <b>{w.body[1]}</b>
          {w.body[2]}
        </>
      }
      confirmLabel={w.yes}
      cancelLabel={w.no}
      error={props.error}
      onConfirm={props.onYes}
      onCancel={props.onNo}
    >
      <div className="src-facts">
        {w.facts.map(([k, v]) => (
          <div key={k}>
            <span>{k}</span>
            <span>{v}</span>
          </div>
        ))}
      </div>
      <div className="dialog-note">{w.note}</div>
    </ConfirmDialog>
  );
}

function Choices(props: {
  label: string;
  value: string;
  // What it is without a choice; there has to be one when it is left out.
  none?: string;
  groups: ChoiceGroup[];
  disabled?: boolean;
  onPick: (v: string) => void;
}) {
  return (
    <select
      className="pv-sel src-sel"
      aria-label={props.label}
      value={props.value}
      disabled={props.disabled}
      onChange={(e) => props.onPick(e.target.value)}
    >
      {props.none !== undefined && <option value="">{props.none}</option>}
      {props.groups.map((g) => (
        <optgroup key={g.title} label={g.title}>
          {g.options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </optgroup>
      ))}
    </select>
  );
}

// LimitPage leads to the settings of the boss whose limit something is about.
export const LimitPage = createContext<(category: string) => void>(() => {});

function LimitLine(props: {
  title: string;
  text: string;
  category: string;
  warn?: boolean;
  next?: { label: string; disabled: boolean; go: () => void };
}) {
  const open = useContext(LimitPage);
  return (
    <div
      className={`limit-line${props.warn ? ' warn' : ''}`}
      role="alert"
      aria-label={props.title}
    >
      <Icon name="alert" size={16} />
      <span className="w">
        {props.title}
        {props.text && <small>{props.text}</small>}
      </span>
      <button className="btn secondary" onClick={() => open(props.category)}>
        去改名单
      </button>
      {props.next && (
        <button
          className="btn primary"
          disabled={props.next.disabled}
          onClick={props.next.go}
        >
          {props.next.label}
        </button>
      )}
    </div>
  );
}

// NotGiven is where a boss was kept from giving something away; text says what, and after a comma what came of it.
export function NotGiven(props: { text: string; category: string }) {
  const [title, ...rest] = props.text.split('，');
  return (
    <LimitLine title={title} text={rest.join('，')} category={props.category} />
  );
}

// HaltedDock is a task whose model its boss may not use any more.
export function HaltedDock(props: {
  halted: Halted | undefined;
  disabled: boolean;
  onGoOn: () => void;
}) {
  const h = props.halted;
  if (!h) return null;
  return (
    <div className="limit-dock">
      <LimitLine
        title={h.title}
        text={h.text}
        category={h.category}
        warn
        next={
          h.next && {
            label: `换成${/^[!-~]/.test(h.nextName!) ? ' ' : ''}${h.nextName} 接着做`,
            disabled: props.disabled,
            go: props.onGoOn,
          }
        }
      />
    </div>
  );
}
