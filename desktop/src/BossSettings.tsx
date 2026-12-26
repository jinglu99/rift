import './boss.css';
import { type ReactNode, useCallback, useEffect, useState } from 'react';
import { prefsGroups } from '../../shared/agentpick';
import { bossTitle } from '../../shared/bosses';
import { modeName } from '../../shared/format';
import { styles, workerModes } from '../../shared/hub';
import { type ListedProject, projectLabels } from '../../shared/projects';
import type {
  BossStyle,
  Category,
  CategoryChange,
  Device,
  PermissionMode,
  ProvidersView,
  WaysChange,
} from '../../shared/types';
import { ownDevices } from './AgentSettings';
import { Icon } from './Icon';
import { Segmented, SettingRow, Stepper } from './SettingRow';

const MAX_HANDS = 8;

// Line is a text setting that is saved when the user leaves it or presses Enter; Escape puts the old one back.
function Line(props: {
  label: string;
  value: string;
  placeholder?: string;
  onSave: (v: string) => void;
}) {
  const [text, setText] = useState(props.value);
  useEffect(() => setText(props.value), [props.value]);
  const save = () => {
    const v = text.trim();
    if (v && v !== props.value) props.onSave(v);
    else setText(props.value);
  };
  return (
    <input
      className="inp boss-line"
      aria-label={props.label}
      value={text}
      placeholder={props.placeholder}
      onChange={(e) => setText(e.target.value)}
      onBlur={save}
      onKeyDown={(e) => {
        if (e.nativeEvent.isComposing) return;
        if (e.key === 'Enter') e.currentTarget.blur();
        if (e.key === 'Escape') {
          e.preventDefault();
          setText(props.value);
        }
      }}
    />
  );
}

function Part(props: { title: string; note?: string; children: ReactNode }) {
  return (
    <section aria-label={props.title}>
      <div className="gh">{props.title}</div>
      {props.children}
      {props.note && <div className="gh-note">{props.note}</div>}
    </section>
  );
}

// BossSettings is how the bosses on one device work: the categories, what belongs to each, and the ways of its boss.
export function BossSettings(props: {
  devices: Device[];
  projects: Record<string, ListedProject[] | undefined>;
  // Tells the rest of the app that they changed.
  onChanged: (device: string, list: Category[]) => void;
  onOpenTask: (device: string, id: string) => void;
}) {
  const own = ownDevices(props.devices).filter((d) => d.d.online);
  const [on, setOn] = useState<string>();
  const device = own.find((d) => d.id === on) ?? own[0];
  const id = device?.id;
  const [list, setList] = useState<Category[]>();
  const [at, setAt] = useState('');
  const [error, setError] = useState('');
  const [adding, setAdding] = useState(false);
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  const { onChanged } = props;
  const load = useCallback(async () => {
    if (id === undefined) return;
    const r = await window.rift.categories(id);
    if (!r.ok) return setError(r.error);
    setList(r.data);
    onChanged(id, r.data);
  }, [id, onChanged]);
  useEffect(() => {
    setList(undefined);
    setError('');
    setProviders(null);
    if (id === undefined) return;
    void load();
    void window.rift
      .providers(id)
      .then((r) => setProviders(r.ok ? r.data : null));
  }, [id, load]);

  if (!device) return <div className="gh-note">你的电脑和服务器都不在线。</div>;
  const c = list?.find((x) => x.id === at) ?? list?.[0];
  const labels = projectLabels(props.projects[device.id] ?? []);
  const change = async (req: CategoryChange) => {
    if (!c) return;
    const r = await window.rift.updateCategory(device.id, c.id, req);
    setError(r.ok ? '' : r.error);
    // Another category may have lost a project to this one.
    if (r.ok) await load();
  };
  const ways = (w: WaysChange) => void change({ ways: w });

  return (
    <>
      <div className="boss-tabs">
        {own.length > 1 && (
          <Segmented
            label="设备"
            value={device.id}
            options={own.map((d) => [d.id, d.name] as const)}
            onPick={setOn}
          />
        )}
        {list && (
          <Segmented
            label="分类"
            value={c?.id ?? ''}
            options={list.map((x) => [x.id, x.name] as const)}
            onPick={setAt}
          />
        )}
        <button className="btn secondary sm" onClick={() => setAdding(true)}>
          <Icon name="plus" size={13} />
          新分类
        </button>
      </div>
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      {adding && (
        <NewCategory
          onCancel={() => setAdding(false)}
          onMake={async (name, boss) => {
            const r = await window.rift.makeCategory(device.id, {
              name,
              ways: { name: boss },
            });
            if (!r.ok) return r.error;
            setAdding(false);
            await load();
            setAt(r.data.id);
            return '';
          }}
        />
      )}
      {c && (
        <div key={`${device.id} ${c.id}`}>
          <Start
            category={c}
            device={device.id}
            groups={prefsGroups('claude-code', device.d.info, providers)}
            onStarted={(task) => {
              void load();
              props.onOpenTask(device.id, task);
            }}
          />
          <Part title="名字">
            <div className="grp">
              <SettingRow
                label="总管的名字"
                desc={`旁边会一直写着“${bossTitle(c)}”。`}
              >
                <Line
                  label="总管的名字"
                  value={c.ways.name}
                  onSave={(name) => ways({ name })}
                />
              </SettingRow>
              <SettingRow label="分类的名字">
                <Line
                  label="分类的名字"
                  value={c.name}
                  onSave={(name) => void change({ name })}
                />
              </SettingRow>
            </div>
          </Part>
          <Part
            title="管哪些项目"
            note="一个项目只归一个总管。没选的项目，哪个总管都看不到。"
          >
            <div className="grp">
              {[...labels].map(([path, name]) => {
                const other = list?.find(
                  (x) => x !== c && x.projects.includes(path),
                );
                return (
                  <SettingRow
                    key={path}
                    label={name}
                    desc={other ? `现在归${other.ways.name}管` : undefined}
                  >
                    <input
                      type="checkbox"
                      role="switch"
                      className="sw"
                      aria-label={`${name}归${c.ways.name}管`}
                      checked={c.projects.includes(path)}
                      onChange={(e) =>
                        void change({
                          projects: e.target.checked
                            ? [...c.projects, path]
                            : c.projects.filter((p) => p !== path),
                        })
                      }
                    />
                  </SettingRow>
                );
              })}
              {labels.size === 0 && (
                <div className="gr meta">这台设备上还没有项目</div>
              )}
            </div>
          </Part>
          <Part title="做事风格">
            <div
              className="boss-styles"
              role="radiogroup"
              aria-label="做事风格"
            >
              {(Object.keys(styles) as BossStyle[]).map((s) => (
                <button
                  key={s}
                  role="radio"
                  aria-checked={c.ways.style === s}
                  onClick={() => ways({ style: s })}
                >
                  <b>{styles[s].name}</b>
                  <span>{styles[s].desc}</span>
                </button>
              ))}
            </div>
          </Part>
          <Part title="细节">
            <div className="grp">
              <SettingRow
                label="派出去的权限"
                desc={workerModes[c.ways.worker_mode]}
              >
                <Segmented
                  label="派出去的权限"
                  value={c.ways.worker_mode}
                  options={
                    Object.entries(modeName) as [PermissionMode, string][]
                  }
                  onPick={(worker_mode) => ways({ worker_mode })}
                />
              </SettingRow>
              <SettingRow label="同时最多做几件" desc="Rift 会拦住超出的。">
                <Stepper
                  label="同时最多做几件"
                  value={c.ways.hands}
                  range={{ min: 1, max: MAX_HANDS, step: 1 }}
                  onPick={(hands) => ways({ hands })}
                />
              </SettingRow>
              <SettingRow label="说话" desc="给你看的话写多长、多细。">
                <Line
                  label="说话"
                  value={c.ways.talk}
                  onSave={(talk) => ways({ talk })}
                />
              </SettingRow>
              <SettingRow label="合并" desc="攒多少再一起检查。">
                <Line
                  label="合并"
                  value={c.ways.batch}
                  onSave={(batch) => ways({ batch })}
                />
              </SettingRow>
              <Quiet ways={c.ways} onSave={(quiet) => ways({ quiet })} />
            </div>
          </Part>
          <Part
            title="你的要求"
            note="用平常的话写就行，它会尽量做到。在对话里说“以后都这样”，也会记到这里。"
          >
            <Wishes
              list={c.ways.wishes}
              onAdd={(add_wish) => ways({ add_wish })}
              onDrop={(drop_wish) => ways({ drop_wish })}
            />
          </Part>
          <div className="gh-note">
            不管怎么设置，它都不能替你批准，也看不到别的分类的任务和记忆。
          </div>
          {c.can_undo && (
            <button
              className="btn secondary boss-undo"
              onClick={async () => {
                const r = await window.rift.undoCategory(device.id, c.id);
                setError(r.ok ? '' : r.error);
                if (r.ok) await load();
              }}
            >
              撤销上一次修改
            </button>
          )}
        </div>
      )}
    </>
  );
}

// Start opens the boss's conversation for the first time, or has another one take over.
function Start(props: {
  category: Category;
  device: string;
  groups: ReturnType<typeof prefsGroups>;
  onStarted: (task: string) => void;
}) {
  const { category: c } = props;
  const there = !!c.boss_task_id;
  const [pick, setPick] = useState('\n');
  const [again, setAgain] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const start = async () => {
    setBusy(true);
    const [provider_id, model] = pick.split('\n');
    const r = await window.rift.startBoss(props.device, c.id, {
      fresh: there,
      ...(provider_id ? { provider_id } : {}),
      ...(model ? { model } : {}),
    });
    setBusy(false);
    setError(r.ok ? '' : r.error);
    if (r.ok) props.onStarted(r.data.id);
  };
  if (there && !again)
    return (
      <div className="boss-start">
        <span className="face">{[...c.ways.name].at(-1)}</span>
        <div className="grow">
          <b>{c.ways.name}在工作</b>
          <p>左侧栏里能找到它。对话太长或者想换模型时，可以换一个新的接手。</p>
        </div>
        <button
          className="btn secondary"
          onClick={() => props.onStarted(c.boss_task_id!)}
        >
          打开会话
        </button>
        <button className="btn secondary" onClick={() => setAgain(true)}>
          换一个新的
        </button>
      </div>
    );
  return (
    <div className="boss-start">
      <span className="face">{[...c.ways.name].at(-1)}</span>
      <div className="grow">
        <b>
          {there ? `换一个新的${c.ways.name}` : `${c.ways.name}还没开始工作`}
        </b>
        <p>
          {there
            ? '设置、记忆和派出去的事都由新的接手，原来的对话归档。'
            : '你跟它说要做什么，它拆开派给几个 Agent，做完合在一起检查，再告诉你可以测了。它只管你选给它的项目。'}
        </p>
        <select
          className="pv-sel"
          aria-label="用什么模型"
          value={pick}
          onChange={(e) => setPick(e.target.value)}
        >
          <option value={'\n'}>
            {there ? '模型和原来一样' : '用 Claude Code 登录的账号'}
          </option>
          {props.groups.map((g) => (
            <optgroup key={g.provider_id} label={g.title}>
              {g.models.map((m) => (
                <option key={m.id} value={`${g.provider_id}\n${m.id}`}>
                  {m.label}
                </option>
              ))}
            </optgroup>
          ))}
        </select>
        {error && (
          <div className="form-err" role="alert">
            {error}
          </div>
        )}
      </div>
      {there && (
        <button className="btn ghost" onClick={() => setAgain(false)}>
          取消
        </button>
      )}
      <button
        className="btn primary"
        disabled={busy}
        onClick={() => void start()}
      >
        {there ? '换' : `让${c.ways.name}开始工作`}
      </button>
    </div>
  );
}

function Quiet(props: {
  ways: Category['ways'];
  onSave: (quiet: string) => void;
}) {
  const { quiet_from: from = '', quiet_to: to = '' } = props.ways;
  const on = !!from;
  return (
    <SettingRow label="免打扰" desc="这段时间只有它要问你的和出错的才弹通知。">
      {on && (
        <span className="boss-quiet">
          <input
            type="time"
            className="inp"
            aria-label="免打扰从几点开始"
            defaultValue={from}
            onBlur={(e) =>
              e.target.value &&
              e.target.value !== from &&
              props.onSave(`${e.target.value}-${to}`)
            }
          />
          到
          <input
            type="time"
            className="inp"
            aria-label="免打扰到几点结束"
            defaultValue={to}
            onBlur={(e) =>
              e.target.value &&
              e.target.value !== to &&
              props.onSave(`${from}-${e.target.value}`)
            }
          />
        </span>
      )}
      <input
        type="checkbox"
        role="switch"
        className="sw"
        aria-label="免打扰"
        checked={on}
        onChange={(e) => props.onSave(e.target.checked ? '22:00-09:00' : '')}
      />
    </SettingRow>
  );
}

function Wishes(props: {
  list: string[];
  onAdd: (w: string) => void;
  onDrop: (w: string) => void;
}) {
  const [text, setText] = useState('');
  const add = () => {
    if (!text.trim()) return;
    props.onAdd(text.trim());
    setText('');
  };
  return (
    <div className="grp">
      {props.list.map((w) => (
        <div key={w} className="gr">
          <span className="gr-l">{w}</span>
          <span className="grow" />
          <button
            className="hbtn icon"
            aria-label={`去掉“${w}”`}
            title="去掉"
            onClick={() => props.onDrop(w)}
          >
            <Icon name="close" />
          </button>
        </div>
      ))}
      <div className="gr">
        <input
          className="inp"
          aria-label="加一条要求"
          placeholder="比如：改界面的事，先给我看稿子再动手"
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) add();
          }}
        />
        <button className="btn secondary" disabled={!text.trim()} onClick={add}>
          加上
        </button>
      </div>
    </div>
  );
}

function NewCategory(props: {
  // Resolves with why it was not made, or ''.
  onMake: (name: string, boss: string) => Promise<string>;
  onCancel: () => void;
}) {
  const [name, setName] = useState('');
  const [boss, setBoss] = useState('');
  const [error, setError] = useState('');
  return (
    <form
      className="grp boss-new"
      aria-label="新分类"
      onSubmit={(e) => {
        e.preventDefault();
        void props.onMake(name.trim(), boss.trim()).then(setError);
      }}
    >
      <div className="gr">
        <input
          className="inp"
          aria-label="新分类的名字"
          placeholder="分类，比如：家里的事"
          autoFocus
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <input
          className="inp"
          aria-label="新总管的名字"
          placeholder="总管叫什么"
          value={boss}
          onChange={(e) => setBoss(e.target.value)}
        />
        <button type="button" className="btn ghost" onClick={props.onCancel}>
          取消
        </button>
        <button className="btn primary" disabled={!name.trim() || !boss.trim()}>
          建好
        </button>
      </div>
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
    </form>
  );
}
