import './boss.css';
import { type ReactNode, useCallback, useEffect, useState } from 'react';
import { type DeviceCategories, dutyOf } from '../../shared/bosses';
import {
  type DeviceRow,
  deviceRows,
  held,
  type HeldProject,
  joint,
  type OwnDevice,
  ownDevices,
  pageText,
  type ProjectRow,
  projectRows,
  queueSwitch,
  reaches,
  reachModes,
  reachNote,
  readFrom,
  stopText,
  unseen,
  withDevice,
  withText,
} from '../../shared/bosspage';
import {
  autoCleanText,
  type CleanAsk,
  cleanWaits,
  idleWaits,
  matchWays,
  moreClean,
  moreDesc,
  moreText,
  olderText,
  usualMore,
  waitOf,
} from '../../shared/cleanup';
import { modeName } from '../../shared/format';
import { autoText, styles, workerNote } from '../../shared/hub';
import type { ListedProject } from '../../shared/projects';
import type { SameProject } from '../../shared/sameproject';
import { categoryDesc } from '../../shared/settingsnav';
import type { DeviceTask } from '../../shared/state';
import {
  belongs,
  extensionRows,
  LOGGED_OUT,
  type Ruled,
  ruled,
  TOO_OLD,
  toggled,
  whereText,
  widened,
} from '../../shared/where';
import type {
  Avatar,
  BossStyle,
  Category,
  CategoryChange,
  CleanMore,
  CleanMoreChange,
  Device,
  Extension,
  PermissionMode,
  Project,
  ReachMode,
  WaysChange,
} from '../../shared/types';
import { AvatarDialog } from './AvatarDialog';
import { BossHome } from './BossHome';
import { BossModels } from './BossModels';
import { Cleanup } from './Cleanup';
import { ConfirmDialog } from './ConfirmDialog';
import { Switch } from './DeviceDetail';
import { Face } from './Face';
import { FolderPicker } from './FolderPicker';
import { Icon } from './Icon';
import { PageHead } from './PageHead';
import { clientKind } from './platform';
import { Segmented, SettingRow, Stepper } from './SettingRow';

const MAX_HANDS = 8;
// How often the page looks again: what another device changes comes with no notice.
const AGAIN = 5_000;

// Line is a text setting that is saved when the user leaves it or presses Enter; Escape puts the old one back.
function Line(props: {
  label: string;
  value: string;
  placeholder?: string;
  // It may be left empty.
  blank?: boolean;
  onSave: (v: string) => void;
}) {
  const [text, setText] = useState(props.value);
  useEffect(() => setText(props.value), [props.value]);
  const save = () => {
    const v = text.trim();
    if ((v || props.blank) && v !== props.value) props.onSave(v);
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

function Part(props: {
  title: string;
  aside?: string;
  note?: string;
  children: ReactNode;
}) {
  return (
    <section aria-label={props.title}>
      <div className="gh">
        {props.title}
        {props.aside && <span className="gh-v">{props.aside}</span>}
      </div>
      {props.children}
      {props.note && <div className="gh-note">{props.note}</div>}
    </section>
  );
}

const Tag = ({ children }: { children: ReactNode }) => (
  <span className="boss-at">{children}</span>
);

// Move is a project on its way to a category, once the user agreed where that lets it be worked on in more places.
type Move = { places: HeldProject[]; to?: Category; say: string };

// BossSettings is how the bosses work: one for each kind of business, the same on all of the user's devices, with what
// belongs to it on each of them (decision 0213).
export function BossSettings(props: {
  // The boss to show first, by its category.
  first?: string;
  devices: Device[];
  projects: Record<string, ListedProject[] | undefined>;
  same: Map<string, SameProject>;
  tasks: Record<string, DeviceTask>;
  categories: DeviceCategories;
  now: Date;
  // Tells the rest of the app what a device says of them.
  onRead: (device: string, list: Category[]) => void;
  onProjects: (device: string) => Promise<Project[] | null>;
  onOpenTask: (device: string, id: string) => void;
}) {
  const { categories, onRead } = props;
  const own = ownDevices(props.devices, '（本机）');
  const read = readFrom(own, categories);
  const [at, setAt] = useState(props.first ?? '');
  const [error, setError] = useState('');
  const [adding, setAdding] = useState(false);
  const [moving, setMoving] = useState<Move>();
  const [stopping, setStopping] = useState(false);
  const [cleaning, setCleaning] = useState<'' | 'on' | 'now' | CleanAsk>('');
  const online = own
    .filter((o) => o.online)
    .map((o) => o.at)
    .join('\n');
  const load = useCallback(
    (first?: string) => {
      const ask = async (d: string) => {
        const r = await window.rift.categories(d);
        if (r.ok) onRead(d, r.data);
        return r.ok ? '' : r.error;
      };
      return Promise.all(
        (first === undefined ? online.split('\n') : [first]).map(ask),
      );
    },
    [online, onRead],
  );
  const any = own.some((o) => o.online);
  useEffect(() => {
    if (!any) return;
    // One device alone may be too old to have any.
    void load().then((said) => setError(said.every(Boolean) ? said[0] : ''));
    const t = setInterval(() => void load(), AGAIN);
    return () => clearInterval(t);
  }, [any, load]);

  const all = read && categories[read.at];
  const list = all?.filter((x) => !x.off);
  const stopped = all?.filter((x) => x.off) ?? [];
  const c = list?.find((x) => x.id === at) ?? list?.[0];
  const change = async (
    req: CategoryChange,
    on: OwnDevice | undefined = read,
  ) => {
    if (!c || !on) return '';
    const r = await window.rift.updateCategory(on.at, c.id, req);
    setError(r.ok ? '' : r.error);
    // Another category may have lost a project to this one.
    if (r.ok) await load(on.at);
    return r.ok ? '' : r.error;
  };
  const ways = (w: WaysChange) => void change({ ways: w });
  const queue = async (on: boolean) => {
    if (!c || !read) return;
    const r = await window.rift.setQueue(read.at, c.id, on);
    setError(r.ok ? '' : r.error);
    if (r.ok) await load(read.at);
  };
  const nameOf = (id: string) =>
    own.find((o) => o.id === id)?.name ?? '一台已经不在的设备';
  const rowsOf = (pick: Parameters<typeof projectRows>[0]['pick']) =>
    projectRows({
      own,
      categories,
      projects: props.projects,
      same: props.same,
      pick,
    });
  // put moves projects, each on the device it is on, to a category or out of the one they are in.
  const put = async (places: HeldProject[], to?: Category) => {
    for (const p of places) {
      const there = categories[p.own.at]?.find(
        (x) => x.id === (to ?? p.category)?.id,
      );
      if (!there) {
        setError(`${p.own.name} 还不知道这个总管，过一会儿再试`);
        return;
      }
      const r = await window.rift.updateCategory(p.own.at, there.id, {
        projects: toggled(there.projects, p.path, !!to),
        projects_were: there.projects,
      });
      if (!r.ok) return setError(`${p.own.name}：${r.error}`);
      await load(p.own.at);
    }
    setError('');
  };
  // join has the boss look after projects of another as well, or no longer.
  const join = async (places: HeldProject[], on: boolean) => {
    for (const p of places) {
      const there = categories[p.own.at]?.find((x) => x.id === c?.id);
      if (!there) continue;
      const r = await window.rift.updateCategory(p.own.at, there.id, {
        also: toggled(there.also ?? [], p.path, on),
        also_were: there.also ?? [],
      });
      if (!r.ok) return setError(`${p.own.name}：${r.error}`);
      // An older riftd leaves it as it was without a word.
      if (!r.data.also)
        return setError(`${p.own.name}：${pageText.joinTooOld}`);
      await load(p.own.at);
    }
    setError('');
  };
  const move = (row: ProjectRow, to?: Category) => {
    const say = [
      !to && row.with[0] && `移出后，“${row.name}”主要归${row.with[0]}。`,
      widened(row.places[0]?.category, to, row.name),
    ]
      .filter(Boolean)
      .join('');
    if (say) setMoving({ places: row.places, to, say });
    else void put(row.places, to);
  };

  return (
    <>
      <PageHead title="总管" desc={categoryDesc('bosses', clientKind())}>
        {list && (
          <div className="boss-tabs">
            <Segmented
              label="总管"
              value={c?.id ?? ''}
              options={list.map((x) => [x.id, x.ways.name] as const)}
              onPick={setAt}
            />
            <button
              className="btn secondary sm"
              onClick={() => setAdding(true)}
            >
              <Icon name="plus" size={13} />
              新总管
            </button>
          </div>
        )}
      </PageHead>
      {!read && <div className="gh-note">你的电脑和服务器都不在线。</div>}
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      {adding && read && (
        <NewBoss
          onCancel={() => setAdding(false)}
          onMake={async (name, duty, avatar) => {
            const r = await window.rift.makeCategory(read.at, {
              ways: { name },
              // An older riftd needs one.
              name: duty || name,
              ...(avatar ? { avatar } : {}),
            });
            if (!r.ok) return r.error;
            setAdding(false);
            await load(read.at);
            setAt(r.data.id);
            return '';
          }}
        />
      )}
      {moving && (
        <ConfirmDialog
          title="移过去？"
          body={moving.say}
          confirmLabel="移过去"
          onConfirm={() => {
            setMoving(undefined);
            void put(moving.places, moving.to);
          }}
          onCancel={() => setMoving(undefined)}
        />
      )}
      {c && read && !adding && (
        <div key={c.id}>
          <BossHome
            category={c}
            own={own}
            read={read}
            categories={categories}
            tasks={props.tasks}
            now={props.now}
            onKeep={(keep_boss) => change({ keep_boss })}
            onOpen={props.onOpenTask}
            onStarted={(device, task) => {
              void load();
              props.onOpenTask(device, task);
            }}
          />
          <Who
            category={c}
            onName={(name) => ways({ name })}
            onDuty={(name) => void change({ name })}
            onAvatar={(avatar) => change({ avatar })}
          />
          <Projects
            category={c}
            own={own}
            mine={rowsOf(held(c))}
            free={rowsOf((x, also) => !x && !also.length)}
            others={rowsOf(
              (x, also) => (!!x || also.length > 0) && !held(c)(x, also),
            )}
            unseen={unseen(own, categories)}
            onMove={move}
            onJoin={(r, on) => void join(r.places, on)}
            onAdd={async (o, path) => {
              await props.onProjects(o.at);
              const there = categories[o.at]?.find((x) => x.id === c.id);
              if (there && belongs(there, path)) return;
              await put([{ own: o, path, also: [] }], c);
            }}
            onRepos={(repos) => change({ repos })}
          />
          {ruled(c) ? (
            <Devices
              category={c}
              own={own}
              here={read.id}
              rows={deviceRows({
                c,
                own,
                categories,
                rows: rowsOf(held(c)),
              })}
              onChange={(req, on) => void change(req, on)}
            />
          ) : (
            <div className="gh-note">{TOO_OLD}</div>
          )}
          <BossModels
            category={c}
            own={own}
            read={read}
            tasks={props.tasks}
            projects={rowsOf(held(c)).map((r) => r.name)}
            onChange={change}
            onStarted={(device, task) => {
              void load();
              props.onOpenTask(device, task);
            }}
          />
          {/* An older riftd says nothing of it. */}
          {c.reach && list!.length > 1 && (
            <Part
              title="请别的总管帮忙"
              aside={`它们看不到${c.ways.name}的项目、任务和记忆，只看得到发过去的话`}
            >
              <div className="grp">
                {list!
                  .filter((x) => x.id !== c.id)
                  .map((x) => (
                    <SettingRow
                      key={x.id}
                      label={`${c.ways.name}发给${x.ways.name}`}
                      desc={reachNote(c, x, nameOf)}
                    >
                      <Segmented
                        label={`${c.ways.name}发给${x.ways.name}`}
                        value={reaches(c, x)}
                        options={
                          Object.entries(reachModes) as [ReachMode, string][]
                        }
                        onPick={(mode) =>
                          void change({ reach: { [x.id]: mode } })
                        }
                      />
                    </SettingRow>
                  ))}
              </div>
            </Part>
          )}
          <Part title="怎么做事">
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
            <div className="grp boss-more">
              <SettingRow
                label="派出去的权限"
                desc={workerNote(c.ways.worker_mode)}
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
              <Fold
                label="你的要求"
                desc={wishesText(c.ways.wishes)}
                open="查看和修改"
              >
                <Lines
                  label="加一条要求"
                  placeholder="比如：改界面的事，先给我看稿子再动手"
                  list={c.ways.wishes}
                  onAdd={(add_wish) => ways({ add_wish })}
                  onDrop={(drop_wish) => ways({ drop_wish })}
                />
                <div className="gh-note">
                  用平常的话写就行，它会尽量做到。在对话里说“以后都这样”，也会记到这里。
                </div>
              </Fold>
              <Fold
                label="更多"
                desc="同时做几件、说话长短、合并、免打扰、专用的技能和 MCP"
                open="展开"
              >
                <More
                  category={c}
                  read={read}
                  onWays={ways}
                  onQueue={(on) => void queue(on)}
                  onChange={(req) => void change(req)}
                />
              </Fold>
            </div>
          </Part>
          <Part
            title="结束以后"
            aside={`只管${c.ways.name}派出去的，每个总管各设各的`}
            note={
              c.clean_more && !usualMore(c.clean_more)
                ? olderText(own, categories, c.id)
                : undefined
            }
          >
            <div className="grp">
              {c.clean ? (
                <>
                  <SettingRow
                    label={autoCleanText.label}
                    desc={c.clean.on ? autoCleanText.on : autoCleanText.off}
                  >
                    <Switch
                      label={autoCleanText.label}
                      checked={c.clean.on}
                      onChange={(on) =>
                        on
                          ? setCleaning('on')
                          : void change({ clean: { on: false } })
                      }
                    />
                  </SettingRow>
                  {c.clean.on && (
                    <SettingRow
                      label={autoCleanText.wait}
                      desc={autoCleanText.waitNote}
                      changed={waitOf(c.clean) !== cleanWaits[0][0]}
                    >
                      <Segmented
                        label={autoCleanText.wait}
                        value={waitOf(c.clean)}
                        options={cleanWaits}
                        onPick={(h) =>
                          void change({ clean: { after_hours: Number(h) } })
                        }
                      />
                    </SettingRow>
                  )}
                  {c.clean_more && (
                    <CleanRules
                      more={c.clean_more}
                      on={c.clean.on}
                      onAsk={setCleaning}
                      onChange={(clean_more) => void change({ clean_more })}
                    />
                  )}
                  <SettingRow
                    label={autoCleanText.now}
                    desc={autoCleanText.nowNote}
                  >
                    <button
                      className="btn secondary"
                      onClick={() => setCleaning('now')}
                    >
                      清理…
                    </button>
                  </SettingRow>
                </>
              ) : (
                <div className="gr meta">{autoCleanText.tooOld}</div>
              )}
            </div>
          </Part>
          {cleaning && (
            <Cleanup
              id={c.id}
              name={c.ways.name}
              own={own}
              categories={categories}
              now={props.now}
              onTurnOn={
                cleaning === 'on'
                  ? () => change({ clean: { on: true } })
                  : undefined
              }
              ask={
                typeof cleaning === 'object'
                  ? {
                      rule: cleaning,
                      onAgree: async (on) => {
                        const clean_more =
                          'match' in cleaning
                            ? { match: true }
                            : { idle_hours: cleaning.idle };
                        const said = await change({ clean_more });
                        if (said) return said;
                        // Those that are to clean by it at once do not wait to hear of it from this one.
                        for (const o of on) {
                          if (o.at === read.at) continue;
                          const r = await window.rift.updateCategory(
                            o.at,
                            c.id,
                            { clean_more },
                          );
                          if (!r.ok) return `${o.name}：${r.error}`;
                        }
                        return '';
                      },
                    }
                  : undefined
              }
              onOpenTask={props.onOpenTask}
              onClose={() => setCleaning('')}
            />
          )}
          <Part title="停用">
            <div className="grp">
              <SettingRow label={`不用${c.ways.name}了`} desc={pageText.stop}>
                <button
                  className="btn secondary"
                  onClick={() => setStopping(true)}
                >
                  不用它了…
                </button>
              </SettingRow>
            </div>
          </Part>
          {stopping && (
            <Stop
              text={stopText(c, own, rowsOf(held(c)))}
              onStop={async () => {
                const r = await window.rift.updateCategory(read.at, c.id, {
                  off: true,
                });
                if (!r.ok) return r.error;
                // An older riftd leaves it as it was without a word.
                if (!r.data.off) return pageText.tooOld;
                setStopping(false);
                await load();
                return '';
              }}
              onClose={() => setStopping(false)}
            />
          )}
          <div className="gh-note">{pageText.end}</div>
          {c.can_undo && (
            <button
              className="btn secondary boss-undo"
              onClick={async () => {
                const r = await window.rift.undoCategory(read.at, c.id);
                setError(r.ok ? '' : r.error);
                if (r.ok) await load(read.at);
              }}
            >
              撤销上一次修改
            </button>
          )}
        </div>
      )}
      {read && stopped.length > 0 && (
        <Part title="不用的总管">
          <div className="grp">
            {stopped.map((x) => (
              <div
                key={x.id}
                className="gr"
                role="group"
                aria-label={x.ways.name}
              >
                <Face name={x.ways.name} avatar={x.avatar} size={28} gone />
                <div className="gr-l grow">
                  {x.ways.name}
                  <div className="gr-d">
                    {[dutyOf(x), '对话在已归档里'].filter(Boolean).join(' · ')}
                  </div>
                </div>
                <button
                  className="btn secondary"
                  aria-label={`再请${x.ways.name}回来`}
                  onClick={async () => {
                    const r = await window.rift.updateCategory(read.at, x.id, {
                      off: false,
                    });
                    setError(r.ok ? '' : r.error);
                    if (!r.ok) return;
                    await load();
                    setAdding(false);
                    setAt(x.id);
                  }}
                >
                  再请它回来
                </button>
              </div>
            ))}
          </div>
        </Part>
      )}
    </>
  );
}

// Stop asks before the user does without a boss, and says what stays.
function Stop(props: {
  text: ReturnType<typeof stopText>;
  // Resolves with why it did not work, or ''.
  onStop: () => Promise<string>;
  onClose: () => void;
}) {
  const { text } = props;
  const [error, setError] = useState('');
  return (
    <ConfirmDialog
      title={text.title}
      body={text.body}
      confirmLabel="不用它了"
      error={error}
      onConfirm={() => void props.onStop().then(setError)}
      onCancel={props.onClose}
    >
      <div className="grp boss-pick">
        {text.keeps.map((k) => (
          <SettingRow key={k.title} label={k.title} desc={k.note}>
            {null}
          </SettingRow>
        ))}
      </div>
    </ConfirmDialog>
  );
}

const wishesText = (list: string[]) =>
  list.length === 0
    ? '还没写。比如：改界面的事，先给我看稿子再动手'
    : list.length === 1
      ? list[0]
      : `${list[0]}，等 ${list.length} 条`;

// CleanRules are those seldom changed. One that has more be cleaned is only asked for: the user first sees what it would
// let go (decision 0241).
export function CleanRules(props: {
  more: CleanMore;
  // Whether Rift cleans by itself; without that only what the user cleans is left to have a rule for.
  on: boolean;
  onAsk: (rule: CleanAsk) => void;
  onChange: (req: CleanMoreChange) => void;
}) {
  const { more, on } = props;
  return (
    <Fold label={moreText.label} desc={moreDesc(more, on)} open="展开">
      <div className="grp">
        {on && (
          <SettingRow
            label={moreText.idle}
            desc={moreText.idleNote}
            changed={more.idle_hours > 0}
          >
            <Segmented
              label={moreText.idle}
              value={String(more.idle_hours)}
              options={idleWaits}
              onPick={(v) => {
                const idle = Number(v);
                if (moreClean(more, idle)) props.onAsk({ idle });
                else if (idle !== more.idle_hours)
                  props.onChange({ idle_hours: idle });
              }}
            />
          </SettingRow>
        )}
        <SettingRow
          label={moreText.match}
          desc={moreText.matchNote}
          changed={more.match}
        >
          <Segmented
            label={moreText.match}
            value={more.match ? '1' : ''}
            options={matchWays}
            onPick={(v) => {
              if (v && !more.match) props.onAsk({ match: true });
              if (!v && more.match) props.onChange({ match: false });
            }}
          />
        </SettingRow>
      </div>
      {!usualMore(more) && (
        <div className="clean-back">
          {moreText.backNote}
          <button
            className="btn ghost sm"
            onClick={() => props.onChange({ idle_hours: 0, match: false })}
          >
            {moreText.back}
          </button>
        </div>
      )}
    </Fold>
  );
}

// Fold is a row that opens to more settings.
function Fold(props: {
  label: string;
  desc: string;
  open: string;
  children: ReactNode;
}) {
  const [on, setOn] = useState(false);
  return (
    <>
      <SettingRow label={props.label} desc={props.desc}>
        <button
          className="btn ghost sm"
          aria-expanded={on}
          aria-label={`${on ? '收起' : props.open}：${props.label}`}
          onClick={() => setOn(!on)}
        >
          {on ? '收起' : props.open}
        </button>
      </SettingRow>
      {on && <div className="boss-fold-in">{props.children}</div>}
    </>
  );
}

// Projects is what belongs to the boss, of all devices.
function Projects(props: {
  category: Category;
  own: OwnDevice[];
  mine: ProjectRow[];
  free: ProjectRow[];
  others: ProjectRow[];
  unseen: string[];
  onMove: (row: ProjectRow, to?: Category) => void;
  // Has it look after a project of another as well, or no longer.
  onJoin: (row: ProjectRow, on: boolean) => void;
  // A folder has become a project of that device.
  onAdd: (own: OwnDevice, path: string) => Promise<void>;
  onRepos: (repos: string[]) => Promise<string>;
}) {
  const { category: c, mine, free } = props;
  const name = c.ways.name;
  const [open, setOpen] = useState(false);
  const [adding, setAdding] = useState(false);
  return (
    <Part
      title="管哪些项目"
      note={
        props.unseen.length
          ? `${props.unseen.join('、')} 离线，上线后才能看到那里的项目。`
          : undefined
      }
    >
      <div className="grp">
        {c.repos && (
          <Repos category={c} list={c.repos} onSave={props.onRepos} />
        )}
        {mine.map((r) => (
          <div key={r.key} className="gr" role="group" aria-label={r.name}>
            <span className="boss-p">
              {r.name}
              {withText(r, c) && <small>{withText(r, c)}</small>}
            </span>
            <Places row={r} />
            {joint(r, c) && !r.away ? (
              <button
                className="btn ghost sm"
                aria-label={`${name}不再一起负责${r.name}`}
                onClick={() => props.onJoin(r, false)}
              >
                退出
              </button>
            ) : r.auto ? (
              <span className="boss-how">自动归类</span>
            ) : r.away ? (
              <span className="boss-how">离线</span>
            ) : (
              <button
                className="btn ghost sm"
                aria-label={`把${r.name}移出${name}`}
                onClick={() => props.onMove(r)}
              >
                移出
              </button>
            )}
          </div>
        ))}
        {mine.length === 0 && (
          <div className="gr meta">还没有项目，{name}看不到任何项目里的事</div>
        )}
        {free.length > 0 && (
          <SettingRow
            label={pageText.free(free.length)}
            desc={pageText.freeNote}
          >
            <button
              className="btn ghost sm"
              aria-expanded={open}
              aria-label={`${open ? '收起' : '展开'}没有总管的项目`}
              onClick={() => setOpen(!open)}
            >
              {open ? '收起' : '展开'}
            </button>
          </SettingRow>
        )}
        {open &&
          free.map((r) => (
            <Give
              key={r.key}
              row={r}
              name={name}
              onGive={() => props.onMove(r, c)}
            />
          ))}
        <button className="gr prow" onClick={() => setAdding(true)}>
          <Icon name="plus" size={14} />
          <span className="grow">添加项目…</span>
        </button>
      </div>
      {adding && (
        <AddProject
          name={name}
          own={props.own.filter((o) => o.online)}
          rows={[...free, ...props.others]}
          onGive={(r) => {
            setAdding(false);
            props.onMove(r, c);
          }}
          onJoin={(r) => {
            setAdding(false);
            props.onJoin(r, true);
          }}
          onAdd={props.onAdd}
          onClose={() => setAdding(false)}
        />
      )}
    </Part>
  );
}

const Places = ({ row }: { row: ProjectRow }) => (
  <span className="boss-ats">
    {[...new Set(row.places.map((p) => p.own.name))].map((n) => (
      <Tag key={n}>{n}</Tag>
    ))}
  </span>
);

function Give(props: {
  row: ProjectRow;
  name: string;
  onGive: () => void;
  // Offered for what belongs to another boss.
  onJoin?: () => void;
}) {
  const { row } = props;
  const other = row.places[0]?.category;
  return (
    <div className="gr" role="group" aria-label={row.name}>
      <span className="boss-p">
        {row.name}
        {other && !other.off && <small>现在归{other.ways.name}</small>}
      </span>
      <Places row={row} />
      {props.onJoin && other && !other.off && !row.away && (
        <button
          className="btn secondary sm"
          aria-label={`${props.name}也负责${row.name}`}
          onClick={props.onJoin}
        >
          一起负责
        </button>
      )}
      {row.auto ? (
        <span className="boss-how">自动归类</span>
      ) : row.away ? (
        <span className="boss-how">离线</span>
      ) : (
        <button
          className="btn ghost sm"
          aria-label={`${row.name}归${props.name}`}
          onClick={props.onGive}
        >
          归{props.name}
        </button>
      )}
    </div>
  );
}

// AddProject gives the boss a project there is, or a folder that is to become one.
function AddProject(props: {
  name: string;
  own: OwnDevice[];
  rows: ProjectRow[];
  onGive: (r: ProjectRow) => void;
  onJoin: (r: ProjectRow) => void;
  onAdd: (own: OwnDevice, path: string) => Promise<void>;
  onClose: () => void;
}) {
  const { own } = props;
  const [at, setAt] = useState(own[0]?.at ?? '');
  const [picking, setPicking] = useState(false);
  const device = own.find((o) => o.at === at) ?? own[0];
  const add = async (path: string) => {
    if (!device) return '';
    const r = await window.rift.addWorkdirAt(device.at, path);
    if (!r.ok) return r.error;
    await props.onAdd(device, path);
    props.onClose();
    return '';
  };
  if (picking && device)
    return (
      <FolderPicker
        device={device.at}
        deviceName={device.name}
        onPick={add}
        onCancel={() => setPicking(false)}
      />
    );
  return (
    <ConfirmDialog
      title={`给${props.name}添加项目`}
      body={
        props.rows.length
          ? '选一个已有的项目，或者选一个新的文件夹。'
          : '选一个文件夹，Agent 就能在里面做事。'
      }
      confirmLabel="选文件夹…"
      disabled={!device}
      onConfirm={() => setPicking(true)}
      onCancel={props.onClose}
    >
      {props.rows.length > 0 && (
        <div className="grp boss-pick">
          {props.rows.map((r) => (
            <Give
              key={r.key}
              row={r}
              name={props.name}
              onGive={() => props.onGive(r)}
              onJoin={() => props.onJoin(r)}
            />
          ))}
        </div>
      )}
      {own.length > 1 && (
        <div className="boss-with">
          <label>
            新文件夹在
            <select
              className="pv-sel"
              aria-label="新文件夹在哪台设备上"
              value={device?.at}
              onChange={(e) => setAt(e.target.value)}
            >
              {own.map((o) => (
                <option key={o.at} value={o.at}>
                  {o.label}
                </option>
              ))}
            </select>
          </label>
        </div>
      )}
    </ConfirmDialog>
  );
}

// Repos is how the addresses of its repositories begin.
function Repos(props: {
  category: Category;
  list: string[];
  onSave: (repos: string[]) => Promise<string>;
}) {
  const { list } = props;
  const [adding, setAdding] = useState(false);
  const [text, setText] = useState('');
  const add = async () => {
    const v = text.trim();
    if (!v || (await props.onSave(toggled(list, v, true)))) return;
    setText('');
    setAdding(false);
  };
  return (
    <div className="boss-repos">
      <p>{pageText.repos(props.category)}</p>
      {list.map((r) => (
        <span key={r} className="boss-repo">
          {r}
          <button
            aria-label={`去掉“${r}”`}
            title="去掉"
            onClick={() => void props.onSave(toggled(list, r, false))}
          >
            <Icon name="close" size={12} />
          </button>
        </span>
      ))}
      {adding ? (
        <>
          <input
            className="inp"
            aria-label="加一个仓库地址"
            placeholder="code.example.com/team"
            autoFocus
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === 'Enter') void add();
              if (e.key === 'Escape') {
                e.preventDefault();
                setAdding(false);
              }
            }}
          />
          <button
            className="btn secondary sm"
            disabled={!text.trim()}
            onClick={() => void add()}
          >
            加上
          </button>
        </>
      ) : (
        <button className="btn ghost sm" onClick={() => setAdding(true)}>
          <Icon name="plus" size={12} />
          加一个地址
        </button>
      )}
    </div>
  );
}

// Devices is which of them do this kind of work, and which begin some by themselves.
function Devices(props: {
  category: Ruled;
  own: OwnDevice[];
  // '' before anyone signed in.
  here: string;
  rows: DeviceRow[];
  onChange: (req: CategoryChange, on?: OwnDevice) => void;
}) {
  const { category: c, onChange } = props;
  const signedIn = !!props.here;
  return (
    <>
      {c.clash && (
        <div className="boss-clash" role="alert">
          <span>{whereText.clash}</span>
          <button
            className="btn secondary sm"
            onClick={() => onChange({ settled: true })}
          >
            没问题
          </button>
        </div>
      )}
      <Part
        title="哪些设备能干活"
        aside={pageText.devices(c)}
        note={pageText.autoNote}
      >
        <div className="grp">
          <div className="gr boss-th" aria-hidden>
            <span className="grow">设备</span>
            <span className="boss-c1">{pageText.auto}</span>
            <span className="boss-c2">能干活</span>
          </div>
          {props.rows.map((d) => (
            <div key={d.id || 'here'} className="boss-dev">
              <div className="gr" role="group" aria-label={d.name}>
                <div className={`gr-l grow${d.on ? '' : ' off'}`}>
                  {d.name}
                  {d.note && <div className="gr-d">{d.note}</div>}
                </div>
                <span className="boss-c1">
                  {d.auto ? (
                    <input
                      type="checkbox"
                      role="switch"
                      className="sw"
                      aria-label={`${d.name}空闲时自己找活干`}
                      checked={d.auto.on}
                      disabled={!d.own?.online}
                      onChange={(e) =>
                        onChange(
                          {
                            auto: {
                              on: e.target.checked,
                              per_day: d.auto!.per_day,
                            },
                          },
                          d.own,
                        )
                      }
                    />
                  ) : (
                    <span className="meta">—</span>
                  )}
                </span>
                <span className="boss-c2" title={d.fixed || undefined}>
                  <input
                    type="checkbox"
                    role="switch"
                    className="sw"
                    aria-label={`${d.name}能干${c.ways.name}的活`}
                    checked={d.on}
                    disabled={!!d.fixed || !signedIn}
                    onChange={(e) =>
                      onChange({
                        devices: withDevice(
                          c,
                          props.own,
                          d.id,
                          e.target.checked,
                        ),
                      })
                    }
                  />
                </span>
              </div>
              {d.auto?.on && (
                <div className="boss-day">
                  <span>
                    {autoText.most}，今天做了 {d.auto.today ?? 0} 件
                  </span>
                  <Stepper
                    label={`${d.name}${autoText.most}`}
                    value={d.auto.per_day}
                    range={{ min: 1, max: 50, step: 1 }}
                    onPick={(per_day) =>
                      onChange({ auto: { on: true, per_day } }, d.own)
                    }
                  />
                </div>
              )}
            </div>
          ))}
          <div className="gr">
            <div className="gr-l grow">
              {pageText.anyNew}
              <div className="gr-d">
                {signedIn ? pageText.anyNewNote : LOGGED_OUT}
              </div>
            </div>
            <span className="boss-c1">
              <span className="meta">—</span>
            </span>
            <span className="boss-c2">
              <input
                type="checkbox"
                role="switch"
                className="sw"
                aria-label={`${pageText.anyNew}能干${c.ways.name}的活`}
                checked={c.devices.length === 0}
                disabled={!signedIn}
                onChange={(e) =>
                  onChange({
                    devices: e.target.checked ? [] : props.own.map((o) => o.id),
                  })
                }
              />
            </span>
          </div>
        </div>
      </Part>
    </>
  );
}

// More is what is seldom changed.
function More(props: {
  category: Category;
  read: OwnDevice;
  onWays: (w: WaysChange) => void;
  onQueue: (on: boolean) => void;
  onChange: (req: CategoryChange) => void;
}) {
  const { category: c, onWays } = props;
  const [extensions, setExtensions] = useState<Extension[]>([]);
  const device = props.read.at;
  useEffect(() => {
    void window.rift
      .extensions(device)
      .then((r) => setExtensions(r.ok ? r.data.items : []));
  }, [device]);
  const rows = ruled(c) ? extensionRows(c, extensions) : [];
  return (
    <>
      <div className="grp">
        <SettingRow label="同时最多做几件" desc="Rift 会拦住超出的。">
          <Stepper
            label="同时最多做几件"
            value={c.ways.hands}
            range={{ min: 1, max: MAX_HANDS, step: 1 }}
            onPick={(hands) => onWays({ hands })}
          />
        </SettingRow>
        {props.read.d.info.queues && (
          <SettingRow label={queueSwitch.label} desc={queueSwitch.desc}>
            <Switch
              label={queueSwitch.label}
              checked={!c.queue_off}
              onChange={props.onQueue}
            />
          </SettingRow>
        )}
        <SettingRow label="说话" desc="给你看的话写多长、多细。">
          <Line
            label="说话"
            value={c.ways.talk}
            onSave={(talk) => onWays({ talk })}
          />
        </SettingRow>
        <SettingRow label="合并" desc="攒多少再一起检查。">
          <Line
            label="合并"
            value={c.ways.batch}
            onSave={(batch) => onWays({ batch })}
          />
        </SettingRow>
        <Quiet ways={c.ways} onSave={(quiet) => onWays({ quiet })} />
      </div>
      {ruled(c) && (
        <>
          <div className="gh-sub">专用的技能和 MCP</div>
          <div className="grp">
            {rows.map((x) => (
              <SettingRow key={x.key} label={x.name} desc={x.kind}>
                <input
                  type="checkbox"
                  role="switch"
                  className="sw"
                  aria-label={`${x.name}只给${c.ways.name}用`}
                  checked={x.on}
                  onChange={(e) =>
                    props.onChange({
                      extensions: toggled(
                        c.extensions,
                        x.key,
                        e.target.checked,
                      ),
                    })
                  }
                />
              </SettingRow>
            ))}
            {rows.length === 0 && (
              <div className="gr meta">
                {props.read.name} 的 Rift 里还没有技能和 MCP
              </div>
            )}
          </div>
          <div className="gh-note">{whereText.extensions}</div>
        </>
      )}
    </>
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

// Lines is a list of the user's own lines, each with its way out, and one more to add.
function Lines(props: {
  label: string;
  placeholder: string;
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
          aria-label={props.label}
          placeholder={props.placeholder}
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

function NewBoss(props: {
  // Resolves with why it was not made, or ''.
  onMake: (name: string, duty: string, avatar?: Avatar) => Promise<string>;
  onCancel: () => void;
}) {
  const [name, setName] = useState('');
  const [duty, setDuty] = useState('');
  const [avatar, setAvatar] = useState<Avatar>();
  const [picking, setPicking] = useState(false);
  const [error, setError] = useState('');
  return (
    <>
      <form
        className="grp boss-new"
        aria-label="新总管"
        onSubmit={(e) => {
          e.preventDefault();
          void props.onMake(name.trim(), duty.trim(), avatar).then(setError);
        }}
      >
        <SettingRow label="名字">
          <input
            className="inp boss-line"
            aria-label="新总管的名字"
            placeholder="比如：小满"
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </SettingRow>
        <SettingRow label="头像" desc="不选就用名字的最后一个字">
          <Face name={name || '新'} avatar={avatar} size={28} />
          <button
            type="button"
            className="btn secondary sm"
            onClick={() => setPicking(true)}
          >
            换头像…
          </button>
        </SettingRow>
        <SettingRow label="负责什么" desc="可以不填">
          <input
            className="inp boss-line"
            aria-label="新总管负责什么"
            placeholder="比如：家里的事"
            value={duty}
            onChange={(e) => setDuty(e.target.value)}
          />
        </SettingRow>
        <div className="gr boss-new-end">
          <button type="button" className="btn ghost" onClick={props.onCancel}>
            取消
          </button>
          <button className="btn primary" disabled={!name.trim()}>
            建好
          </button>
        </div>
        {error && (
          <div className="form-err" role="alert">
            {error}
          </div>
        )}
      </form>
      {picking && (
        <AvatarDialog
          name={name.trim() || '新总管'}
          avatar={avatar}
          onPick={async (a) => {
            setAvatar(a);
            return '';
          }}
          onClose={() => setPicking(false)}
        />
      )}
    </>
  );
}

// Who is what a boss is called, how it looks and what it is in charge of.
function Who(props: {
  category: Category;
  onName: (name: string) => void;
  onDuty: (duty: string) => void;
  onAvatar: (a: Avatar) => Promise<string>;
}) {
  const { category: c } = props;
  const [picking, setPicking] = useState(false);
  return (
    <div className="grp boss-who" role="group" aria-label="名字和头像">
      <SettingRow label="名字" desc="到处都用这个名字，不能和别的总管重名">
        <Line label="总管的名字" value={c.ways.name} onSave={props.onName} />
      </SettingRow>
      {/* An older riftd keeps none. */}
      {c.avatar && (
        <SettingRow label="头像" desc="一两个字、一个表情，或者一张图片">
          <Face name={c.ways.name} avatar={c.avatar} size={28} />
          <button className="btn secondary sm" onClick={() => setPicking(true)}>
            换头像…
          </button>
        </SettingRow>
      )}
      <SettingRow label="负责什么" desc="写在名字旁边，可以不填">
        <Line
          label="负责什么"
          value={dutyOf(c)}
          placeholder="比如：工作"
          blank
          onSave={props.onDuty}
        />
      </SettingRow>
      {picking && (
        <AvatarDialog
          name={c.ways.name}
          avatar={c.avatar}
          onPick={props.onAvatar}
          onClose={() => setPicking(false)}
        />
      )}
    </div>
  );
}
