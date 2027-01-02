import './works.css';
import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useState,
} from 'react';
import { clockTime, relativeTime } from '../../shared/format';
import type { DeviceTask } from '../../shared/state';
import type {
  ArchiveWorkResponse,
  WorkDecided,
  WorkHow,
  WorkNote,
  WorkRef,
} from '../../shared/types';
import {
  archiveText,
  callsIn,
  decidedOf,
  type FateRow,
  fateRow,
  foldFates,
  foldPieces,
  foldPlaces,
  heldText,
  type HereWork,
  howNote,
  howOf,
  keepsOthers,
  keepsText,
  LET_OTHERS,
  markOfWork,
  moreWorks,
  noteLine,
  orderText,
  type PieceLook,
  pieceNote,
  type PieceRow,
  pieceRows,
  type PlaceRow,
  placeRows,
  settleText,
  shortOf,
  sidePieces,
  sideWorks,
  stepsIn,
  talkAway,
  WORK_FIRST,
  WORKS_FIRST,
  workActs,
  type WorkBoss,
  workNote,
  workSum,
} from '../../shared/workview';
import { moreText } from '../../shared/bosswork';
import { useCopied } from './Addresses';
import { OtherTasks } from './Bosses';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { Markdown } from './Markdown';
import type { MenuEntry } from './Menu';
import { LookIcon } from './panels/BossPanel';
import { isWeb } from './platform';
import { ProjectIcon } from './ProjectIcon';
import { UnreadCount, UnseenDot } from './SessionList';
import { TitleEditor } from './TitleEditor';
import { Waited } from './Waits';

// What the app knows of works, and what can be done with them from wherever one shows (decision 0296).
export const Works = createContext<{
  works: HereWork[];
  bossOf: (w: HereWork) => WorkBoss;
  // Whether a device keeps works; undefined while that is not known.
  keeps: (device: string) => boolean | undefined;
  // Opens its conversation, or what there is to see of it without; write has the user write there at once.
  open: (w: HereWork, write?: boolean) => void;
  // Opens what was changed by a task, beside its conversation.
  review: (t: DeviceTask) => void;
  // Each resolves with why it was not done, or null.
  end: (w: HereWork) => Promise<string | null>;
  letOthers: (t: DeviceTask) => Promise<string | null>;
  // Puts a task away that the work is not to wait for any more.
  putAway: (t: DeviceTask) => Promise<string | null>;
  // Asks what would become of its folders, and then puts it away.
  archive: (w: HereWork) => void;
}>({
  works: [],
  bossOf: () => ({ name: '总管', off: false }),
  keeps: () => undefined,
  open: () => {},
  review: () => {},
  end: async () => null,
  letOthers: async () => null,
  putAway: async () => null,
  archive: () => {},
});

const PieceIcon = ({ look }: { look: PieceLook }) =>
  look === 'lined' ? (
    <span className="ic">
      <i className="bd-dash" />
    </span>
  ) : (
    <LookIcon look={look} />
  );

const Chevron = ({ open }: { open: boolean }) => (
  <span className={`chev${open ? ' open' : ''}`}>
    <Icon name="chevron" size={12} />
  </span>
);

// WorkFlag is the mark of a work, with what waits for the user at its corner.
const WorkFlag = ({ w }: { w: HereWork }) => (
  <span className="wk-flag">
    <Icon name="flag" size={16} />
    {markOfWork(w) === 'you' && (
      <i className="aw" role="img" aria-label="有等你的" />
    )}
  </span>
);

// workMenu is what can be done with a work, in the list and on its page.
export function workMenu(
  w: HereWork,
  p: { onRename?: () => void; onArchive: () => void },
): MenuEntry[] {
  const off = w.away;
  const items: MenuEntry[] = [
    ...(p.onRename && !w.archived_at
      ? [
          {
            label: '重命名',
            icon: 'pen' as const,
            disabled: off,
            onPick: p.onRename,
          },
        ]
      : []),
    ...(w.archived_at
      ? []
      : [
          {
            label: '归档…',
            icon: 'archive' as const,
            disabled: off,
            onPick: p.onArchive,
          },
        ]),
    {
      label: '复制文件夹路径',
      icon: 'copy' as const,
      onPick: () => void window.rift.copy(w.root),
    },
  ];
  return off ? [{ note: '设备离线，现在不能操作' }, ...items] : items;
}

// SideWorks is the part of the sidebar with the works, below the bosses; only the one on screen shows its tasks.
export function SideWorks(props: {
  // Those to be shown, and what is to be said below them.
  works: HereWork[];
  notes: string[];
  // There are several bosses, so each work says whose it is.
  several: boolean;
  selected: string | null;
  now: Date;
  online: (device: string) => boolean;
  // How many answers the user has not read, and whether a task ended since they looked.
  unread: (t: DeviceTask) => number;
  unseen: (t: DeviceTask) => boolean;
  // The work that is being given another name, by its key.
  editing: string | null;
  expanded: ReadonlySet<string>;
  onExpand: (key: string) => void;
  onSelect: (key: string) => void;
  onMenu: (w: HereWork, x: number, y: number) => void;
  onTaskMenu: (t: DeviceTask, x: number, y: number) => void;
  onRename: (w: HereWork, title: string) => void;
  onEdited: () => void;
}) {
  const { works, notes, selected, now, online, expanded } = props;
  const { bossOf, open: openWork } = useContext(Works);
  const { openThing } = useContext(OtherTasks);
  if (works.length + notes.length === 0) return null;
  const all = expanded.has('works');
  const side = sideWorks(works, { on: selected, all });
  const row = (w: HereWork) => {
    const key = w.talkTask?.key;
    if (props.editing === w.key)
      return (
        <div className={`item editing${key === selected ? ' on' : ''}`}>
          <WorkFlag w={w} />
          <TitleEditor
            className="t-input"
            value={w.title}
            onSave={(title) => props.onRename(w, title)}
            onClose={props.onEdited}
          />
        </div>
      );
    const unread = w.talkTask ? props.unread(w.talkTask) : 0;
    return (
      <button
        className={`item${key && key === selected ? ' on' : ''}${w.away ? ' off' : ''}`}
        title={w.away ? `${w.title}（设备离线）` : w.title}
        onClick={() => (key ? props.onSelect(key) : openWork(w))}
        onContextMenu={(e) => {
          e.preventDefault();
          props.onMenu(w, e.clientX, e.clientY);
        }}
      >
        <span className="ic">
          <WorkFlag w={w} />
        </span>
        <div style={{ minWidth: 0 }}>
          <div className="t">{w.title}</div>
          <span className="s">
            {workNote(w, { several: props.several, boss: bossOf(w), online })}
          </span>
        </div>
        <span className="time">
          <UnreadCount n={unread} />
          {relativeTime(w.active_at, now)}
        </span>
      </button>
    );
  };
  const under = (w: HereWork) => {
    const fold = `work:${w.key}`;
    const { rows, more, yours } = sidePieces(w, {
      on: selected,
      all: expanded.has(fold),
      online,
    });
    if (rows.length === 0) return null;
    return (
      <div className="boss-under">
        {rows.map((r) => {
          const { task: t, thing } = r.piece;
          const onBoard = thing && openThing && r.opens === 'thing';
          return (
            <button
              key={r.key}
              className={`item${t?.key === selected ? ' on' : ''}${r.look === 'done' ? ' muted' : ''}`}
              title={r.hint ?? r.name}
              disabled={!t && !onBoard}
              onClick={() =>
                onBoard ? openThing(thing) : t && props.onSelect(t.key)
              }
              onContextMenu={(e) => {
                e.preventDefault();
                if (t) props.onTaskMenu(t, e.clientX, e.clientY);
              }}
            >
              <PieceIcon look={r.look} />
              <div style={{ minWidth: 0 }}>
                <div className="t">{r.name}</div>
                <span className="s">{pieceNote(r)}</span>
              </div>
              <span className="time">
                {t && props.unseen(t) && <UnseenDot />}
                {t && relativeTime(t.active_at || t.updated_at, now)}
              </span>
            </button>
          );
        })}
        {(more > 0 || expanded.has(fold)) && (
          <button
            className="rest"
            aria-expanded={expanded.has(fold)}
            onClick={() => props.onExpand(fold)}
          >
            {yours && <i className="aw" role="img" aria-label="有等你的" />}
            {more > 0 ? moreText(more, '件') : '收起'}
          </button>
        )}
      </div>
    );
  };
  return (
    <section aria-label="工作" className="wk-side">
      <div className="sec top">
        <span className="name">工作</span>
      </div>
      {side.rows.map(({ work, open }) => (
        <div key={work.key}>
          {row(work)}
          {open && under(work)}
        </div>
      ))}
      {(side.more > 0 || (all && works.length > WORKS_FIRST)) && (
        <button
          className="rest"
          aria-expanded={all}
          onClick={() => props.onExpand('works')}
        >
          {side.yours && <i className="aw" role="img" aria-label="有等你的" />}
          {side.more > 0 ? moreWorks(side.more) : '收起'}
        </button>
      )}
      {notes.map((n) => (
        <p key={n} className="empty-hint" role="note">
          {n}
        </p>
      ))}
    </section>
  );
}

// WorkHead says beside the name of a work who looks after it, and leads there.
export function WorkHead({ w, onBoss }: { w: HereWork; onBoss?: () => void }) {
  const boss = useContext(Works).bossOf(w);
  const text = boss.off ? `${boss.name}停用了` : `${boss.name}在管`;
  return onBoss && !boss.off ? (
    <button
      className="chip wk-boss"
      title={`打开你和${boss.name}的主对话`}
      onClick={onBoss}
    >
      {text}
    </button>
  ) : (
    <span className="chip">{text}</span>
  );
}

// workCall is what the button that opens the page of a work says while it is closed.
export function workCall(
  w: HereWork,
  online: (device: string) => boolean,
): { text: string; waits: number } | null {
  return callsIn(w)
    ? { text: shortOf(w, pieceRows(w, online)), waits: 1 }
    : null;
}

const FoldLine = (props: {
  look?: PieceLook;
  text: string;
  open: boolean;
  onFlip: () => void;
}) => (
  <button
    className="wk-ln wk-fold"
    aria-expanded={props.open}
    onClick={props.onFlip}
  >
    {props.look ? <PieceIcon look={props.look} /> : <span className="ic" />}
    <span className="n">{props.text}</span>
    <Chevron open={props.open} />
  </button>
);

// WorkPanel is the page beside the conversation of a work: how it stands, its tasks, its projects and what was settled.
export function WorkPanel(props: {
  w: HereWork;
  // The user says what is still wrong, in the conversation where there is one.
  onWrite?: () => void;
  // The user goes elsewhere from here.
  onLeave: () => void;
}) {
  const { w } = props;
  const { bossOf, end, archive } = useContext(Works);
  const { deviceName, online } = useContext(OtherTasks);
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const flip = (k: string) =>
    setUnfolded((s) => {
      const next = new Set(s);
      if (!next.delete(k)) next.add(k);
      return next;
    });
  const rows = pieceRows(w, online);
  const places = placeRows(w, rows);
  const sum = workSum(w, rows, { boss: bossOf(w), deviceName });
  const tasks = foldPieces(rows);
  const folders = foldPlaces(places);
  const steps = stepsIn(sum.ready);
  const fine = async () => {
    setBusy(true);
    setError('');
    const why = await end(w);
    setError(why ?? '');
    setBusy(false);
  };
  const acts = sum.acts.length > 0 && (
    <div className="wk-acts">
      {sum.acts.map((a) => (
        <button
          key={a}
          className={`btn ${a === 'fine' ? 'primary' : 'secondary'}`}
          disabled={busy}
          onClick={() =>
            a === 'fine'
              ? void fine()
              : a === 'back'
                ? props.onWrite?.()
                : archive(w)
          }
        >
          {workActs[a]}
        </button>
      ))}
    </div>
  );
  const piece = (r: PieceRow) => (
    <Piece key={r.key} r={r} w={w} onLeave={props.onLeave} />
  );
  const place = (r: PlaceRow) => (
    <Folder
      key={r.place.id}
      r={r}
      w={w}
      open={unfolded.has(r.place.id)}
      onFlip={() => flip(r.place.id)}
    />
  );
  return (
    <div className="wk">
      <div className="wk-in">
        <div className="wk-sum">
          <b role="status">{sum.title}</b>
          {sum.sub && <small>{sum.sub}</small>}
          {steps.length > 0 ? (
            <>
              <small>一共 {steps.length} 步</small>
              <ol>
                {steps.map((s, i) => (
                  // oxlint-disable-next-line react/no-array-index-key -- the steps have nothing else
                  <li key={i}>{s}</li>
                ))}
              </ol>
            </>
          ) : (
            sum.ready && (
              <div className="md">
                <Markdown text={sum.ready} />
              </div>
            )
          )}
          {!steps.length && acts}
          {!steps.length && error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
        </div>
        {rows.length > 0 && (
          <section aria-label="任务">
            <h3>
              任务
              {tasks.folds.length > 0 && rows.length > WORK_FIRST && (
                <i>{rows.length} 个</i>
              )}
            </h3>
            {tasks.shown.map(piece)}
            {tasks.folds.map((f) =>
              f.rows.length === 1 ? (
                piece(f.rows[0])
              ) : (
                <div key={f.look}>
                  <FoldLine
                    look={f.look}
                    text={f.text}
                    open={unfolded.has(`t:${f.look}`)}
                    onFlip={() => flip(`t:${f.look}`)}
                  />
                  {unfolded.has(`t:${f.look}`) && f.rows.map(piece)}
                </div>
              ),
            )}
          </section>
        )}
        {!w.archived_at && places.length > 0 && (
          <section aria-label="项目">
            <h3>
              项目<i>{deviceName(w.device)}</i>
            </h3>
            {folders.shown.map(place)}
            {folders.folds.map((f) => (
              <div key="rest">
                <FoldLine
                  text={f.text}
                  open={unfolded.has('places')}
                  onFlip={() => flip('places')}
                />
                {unfolded.has('places') && f.rows.map(place)}
              </div>
            ))}
          </section>
        )}
        {!!w.archived_at && !!w.left?.length && (
          <section aria-label="留下的文件夹">
            <h3>
              留下的文件夹<i>{deviceName(w.device)}</i>
            </h3>
            {w.left.map((f) => (
              <Left
                key={f.place_id}
                w={w}
                id={f.place_id}
                name={f.name}
                why={f.why}
                dir={f.dir}
              />
            ))}
          </section>
        )}
        <Recorded w={w} />
      </div>
      {steps.length > 0 && acts && (
        <div className="wk-foot">
          {error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
          {acts}
        </div>
      )}
    </div>
  );
}

function Piece(props: { r: PieceRow; w: HereWork; onLeave: () => void }) {
  const { r } = props;
  const { task, thing } = r.piece;
  const { open, openThing } = useContext(OtherTasks);
  const { putAway } = useContext(Works);
  const [failed, setFailed] = useState('');
  const onBoard = thing && openThing && (() => openThing(thing));
  const settle =
    r.settles === 'archive' && task
      ? () => void putAway(task).then((why) => setFailed(why ?? ''))
      : r.settles === 'board' && onBoard
        ? () => {
            props.onLeave();
            onBoard();
          }
        : undefined;
  const go = () => {
    props.onLeave();
    if (onBoard && r.opens === 'thing') onBoard();
    else if (task) open(task.key, 'asked');
  };
  const { note } = r;
  return (
    <div className="wk-row">
      <button
        className={`wk-ln${note || r.wait ? ' two' : ''}`}
        title={r.hint ?? r.name}
        disabled={!task && !onBoard}
        onClick={go}
      >
        <PieceIcon look={r.look} />
        <span className="n">
          {r.name}
          {r.wait && !note && (
            <small>
              <Waited wait={r.wait} />
            </small>
          )}
          {note && (
            <small
              className={r.look === 'bad' ? 'bad' : undefined}
              title={note}
            >
              {note}
            </small>
          )}
        </span>
        <em>
          {r.aside}
          {r.place && (
            <span role="img" aria-label={`改 ${r.place.name}`}>
              <span title={r.place.name}>
                <ProjectIcon name={r.place.name} size={16} />
              </span>
            </span>
          )}
        </em>
      </button>
      {r.settles && settle && (
        <div className="wk-links wk-settle">
          <button title={settleText[r.settles].hint} onClick={settle}>
            {settleText[r.settles].label}
          </button>
          {failed && (
            <span className="bad" role="alert">
              没能归档：{failed}
            </span>
          )}
        </div>
      )}
    </div>
  );
}

const HowTag = ({ how }: { how: WorkHow }) => {
  const { name, tag } = howOf({ how });
  return (
    <span className="wk-how">
      {name} <small>{tag}</small>
    </span>
  );
};

function Folder(props: {
  r: PlaceRow;
  w: HereWork;
  open: boolean;
  onFlip: () => void;
}) {
  const { r, w, open } = props;
  const { place } = r;
  const { review } = useContext(Works);
  const looks = place.how === 'look';
  return (
    <>
      <button
        className={`wk-ln p${looks ? ' looks' : ''}${open ? ' on' : ''}`}
        aria-expanded={open}
        title={place.name}
        onClick={props.onFlip}
      >
        <span className="ic">
          {looks ? (
            <Icon name="eye" size={15} />
          ) : (
            <ProjectIcon name={place.name} size={18} />
          )}
        </span>
        <span className="n">{place.name}</span>
        {open ? (
          <Chevron open />
        ) : (
          <em className={r.bad ? 'bad' : undefined}>{r.note}</em>
        )}
      </button>
      {open && (
        <div className="wk-open">
          <p>
            <HowTag how={place.how} />
            {place.branch && `　分支 ${place.branch}`}
          </p>
          {(r.why || r.bad) && <p className="bad">{r.why || r.note}</p>}
          {!r.bad && !looks && (
            <p>{[r.note, howNote(place)].filter(Boolean).join('。')}</p>
          )}
          <FolderPath
            w={w}
            id={place.id}
            dir={place.dir}
            onReview={
              !looks && r.last && !w.away ? () => review(r.last!) : undefined
            }
            reviewOf={r.last?.title}
          />
        </div>
      )}
    </>
  );
}

// FolderPath is where a folder is, and what can be done with it. The path can be copied also while its device is away.
function FolderPath(props: {
  w: HereWork;
  id: string;
  dir: string;
  onReview?: () => void;
  reviewOf?: string;
}) {
  const { w, dir } = props;
  const [copied, copy] = useCopied();
  const [failed, setFailed] = useState('');
  return (
    <>
      <code>{dir}</code>
      <div className="wk-links">
        <button onClick={() => copy(dir)}>
          {copied === dir ? '已复制' : '复制路径'}
        </button>
        {w.device === '' && !isWeb() && (
          <button
            onClick={() =>
              void window.rift
                .openWorkFolder(w.id, props.id)
                .then((r) => setFailed(r.ok ? '' : `没能打开：${r.error}`))
            }
          >
            打开文件夹
          </button>
        )}
        {props.onReview && (
          <button
            title={`看「${props.reviewOf}」改了什么`}
            onClick={props.onReview}
          >
            看改动
          </button>
        )}
      </div>
      {failed && (
        <p className="bad" role="alert">
          {failed}
        </p>
      )}
    </>
  );
}

const Left = (props: {
  w: HereWork;
  id: string;
  name: string;
  why?: string;
  dir?: string;
}) => (
  <div className="wk-left">
    <span className="ic err">
      <Icon name="alert" />
    </span>
    <div>
      <b>{props.name}</b>
      <p className="bad">{props.why}</p>
      {props.dir && <FolderPath w={props.w} id={props.id} dir={props.dir} />}
    </div>
  </div>
);

// Recorded is what the work is to come to, what the user settled and in which order it is to be merged.
function Recorded({ w }: { w: HereWork }) {
  const [all, setAll] = useState(false);
  const { goal } = w.record;
  const { last, before } = decidedOf(w);
  const order = orderText(w);
  if (!goal && !order && last.length === 0) return null;
  return (
    <section aria-label="记录">
      <h3>记录</h3>
      <dl className="wk-rec">
        {goal && (
          <>
            <dt>要做成</dt>
            <dd>{goal}</dd>
          </>
        )}
        {last.length > 0 && (
          <>
            <dt>你定过</dt>
            <dd>
              {(all ? [...before, ...last] : last).map((d) => (
                <Settled key={d.at + d.text} d={d} device={w.device} />
              ))}
            </dd>
          </>
        )}
        {order && (
          <>
            <dt>先后</dt>
            <dd>{order}</dd>
          </>
        )}
      </dl>
      {before.length > 0 && (
        <FoldLine
          text={all ? '收起更早定过的' : `更早定过的 ${before.length} 条`}
          open={all}
          onFlip={() => setAll(!all)}
        />
      )}
    </section>
  );
}

// Settled is one such thing in two lines at most; a click has all of it, with the user's own words.
function Settled({ d, device }: { d: WorkDecided; device: string }) {
  const [open, setOpen] = useState(false);
  const [why, setWhy] = useState('');
  const { toWords } = useContext(OtherTasks);
  const { said, task_id: chat, seq } = d;
  return (
    <div className={`wk-dec${open ? ' open' : ''}`}>
      <button aria-expanded={open} onClick={() => setOpen(!open)}>
        {d.text}
      </button>
      {open && (
        <p>
          {said ? `你说“${said}”` : '由总管记下'}，{clockTime(d.at, new Date())}
          {said && chat && seq !== undefined && toWords && (
            <button
              className="words"
              onClick={() =>
                setWhy(
                  toWords({ text: said, seq, ts: d.at, chat_id: chat }, device),
                )
              }
            >
              看原话
            </button>
          )}
        </p>
      )}
      {why && (
        <p className="bad" role="alert">
          {why}
        </p>
      )}
    </div>
  );
}

// WorkMade is what the conversation of the boss says of a work: a card with the way there while it goes on.
export function WorkMade(props: {
  k: string;
  n: WorkNote;
  device: string;
  // The conversation it stands in, which needs no way to itself.
  here?: string;
}) {
  const { n } = props;
  const { works, open, keeps } = useContext(Works);
  const { deviceName, find, open: go } = useContext(OtherTasks);
  const [more, setMore] = useState<ReadonlySet<string>>(new Set());
  const w = works.find((x) => x.id === n.id);
  if (n.did !== 'made' || !w) {
    const talk =
      n.talk_id && n.talk_id !== props.here
        ? find(props.device, n.talk_id)
        : undefined;
    const at = n.device_id ?? props.device;
    const old = !w && n.did === 'made' && keeps(at) === false;
    return (
      <div className="note aside" data-key={props.k}>
        {noteLine(n)}
        {old && `。「${deviceName(at)}」上的 Rift 要更新，才能看这个工作`}
        {talk && (
          <>
            <span aria-hidden> · </span>
            <button onClick={() => go(talk.key)}>看对话</button>
          </>
        )}
      </div>
    );
  }
  const changes = w.places.filter((p) => p.how !== 'look');
  const looks = w.places.filter((p) => p.how === 'look');
  const few = w.places.length <= WORK_FIRST;
  const row = (p: (typeof w.places)[number]) => (
    <div key={p.id} className="wk-made-r">
      <span className="ic">
        {p.how === 'look' ? (
          <Icon name="eye" size={15} />
        ) : (
          <ProjectIcon name={p.name} size={18} />
        )}
      </span>
      <span className="n">
        <b>{p.name}</b>
        <small>
          {p.how === 'look' ? '用原来的那份' : '要改'}。{deviceName(w.device)}
        </small>
      </span>
      <HowTag how={p.how} />
    </div>
  );
  const fold = (
    key: string,
    icon: ReactNode,
    text: string,
    rows: typeof w.places,
  ) =>
    rows.length === 1 ? (
      row(rows[0])
    ) : rows.length ? (
      <div key={key}>
        <button
          className="wk-made-more"
          aria-expanded={more.has(key)}
          onClick={() =>
            setMore((s) => {
              const next = new Set(s);
              if (!next.delete(key)) next.add(key);
              return next;
            })
          }
        >
          <span className="ic">{icon}</span>
          <span className="grow">{text}</span>
          <Chevron open={more.has(key)} />
        </button>
        {more.has(key) && rows.map(row)}
      </div>
    ) : null;
  const rest = few ? [] : changes.slice(WORK_FIRST);
  return (
    <section
      className="wk-made"
      data-key={props.k}
      aria-label={`工作：${w.title}`}
    >
      <header>
        <b>{w.title}</b>
        {w.record.goal && <small>{w.record.goal}</small>}
      </header>
      {(few ? w.places : changes.slice(0, WORK_FIRST)).map(row)}
      {fold(
        'changes',
        <i className="bd-dash" />,
        `还有 ${rest.length} 个要改的`,
        rest,
      )}
      {!few &&
        fold(
          'looks',
          <Icon name="eye" size={14} />,
          `${looks.length} 个只看的`,
          looks,
        )}
      <footer>
        <button className="btn primary" onClick={() => open(w)}>
          打开这个工作
        </button>
      </footer>
    </section>
  );
}

// HeldDock is above the message box while a task stands still half way with a folder others wait for.
export function HeldDock(props: {
  tasks: DeviceTask[];
  // The conversation is that of the task itself, which goes by another name there.
  own?: boolean;
  disabled: boolean;
}) {
  const { letOthers } = useContext(Works);
  const { nameOf, open } = useContext(OtherTasks);
  const [busy, setBusy] = useState('');
  const [failed, setFailed] = useState<Record<string, string>>({});
  return props.tasks
    .filter((t) => keepsOthers(t) > 0)
    .map((t) => {
      const name = nameOf?.(t.id) || t.title;
      return (
        <div
          key={t.key}
          className="cut-dock"
          role="region"
          aria-label={`${name}停在半路`}
        >
          <i className="aw" />
          <span className="w">
            <b>{props.own ? '后面的在等它' : name}</b>
            <small
              className={failed[t.key] ? 'bad' : undefined}
              role={failed[t.key] ? 'alert' : undefined}
            >
              {failed[t.key] || keepsText(t)}
            </small>
          </span>
          {!props.own && (
            <button className="btn ghost" onClick={() => open(t.key, 'asked')}>
              去看看
            </button>
          )}
          <button
            className="btn secondary"
            disabled={props.disabled || busy === t.key}
            onClick={() => {
              setBusy(t.key);
              void letOthers(t).then((why) => {
                setFailed((f) => ({ ...f, [t.key]: why ?? '' }));
                setBusy('');
              });
            }}
          >
            {LET_OTHERS}
          </button>
        </div>
      );
    });
}

// WaitsForFolder says above what is queued for a task why it is not sent yet, with the way to the one it waits for.
export function WaitsForFolder({ task }: { task: DeviceTask }) {
  const { find, open } = useContext(OtherTasks);
  const w = task.waits_for;
  if (!w) return null;
  const other = find(task.device, w.task_id);
  return (
    <p className="wk-waits" role="status">
      {heldText(w)}。
      {w.halfway && other && (
        <button onClick={() => open(other.key, 'asked')}>去看看</button>
      )}
    </p>
  );
}

// InWork leads from a task to the work it is part of.
export function InWork({ task }: { task: { work?: WorkRef } }) {
  const { works, open } = useContext(Works);
  const w = works.find((x) => x.id === task.work?.id);
  return (
    w && (
      <button
        className="chip wk-in-work"
        title={`打开工作「${w.title}」`}
        onClick={() => open(w)}
      >
        <Icon name="flag" size={12} />
        <span>{w.title}</span>
      </button>
    )
  );
}

// WorkPeek is all there is to see and do of a work while its conversation is out of reach.
export function WorkPeek({ w, onClose }: { w: HereWork; onClose: () => void }) {
  const { deviceName, online } = useContext(OtherTasks);
  return (
    <ConfirmDialog
      title={w.title}
      body={`${talkAway(w, { deviceName, online })}。工作本身还能看。`}
      confirmLabel="关闭"
      only
      onConfirm={onClose}
      onCancel={onClose}
    >
      <div className="wk-peek">
        <WorkPanel w={w} onLeave={onClose} />
      </div>
    </ConfirmDialog>
  );
}

const fateIcon = (kind: FateRow['kind']) =>
  kind === 'stays' ? (
    <span className="ic err">
      <Icon name="alert" />
    </span>
  ) : kind === 'goes' ? (
    <span className="ic done">
      <Icon name="check" />
    </span>
  ) : (
    <span className="ic muted">
      <Icon name="eye" />
    </span>
  );

// ArchiveWork says what would become of each folder before a work is put away.
export function ArchiveWork(props: {
  w: HereWork;
  onDone: (r: ArchiveWorkResponse) => void;
  onClose: () => void;
}) {
  const { w } = props;
  const [told, setTold] = useState<ArchiveWorkResponse | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set());
  const { device, id, version } = w;
  useEffect(() => {
    let live = true;
    void window.rift.archiveWork(device, id, version).then((r) => {
      if (!live) return;
      setTold(r.ok ? r.data : null);
      setError(r.ok ? '' : r.error);
    });
    return () => {
      live = false;
    };
  }, [device, id, version]);
  const titleOf = (task: string) =>
    w.pieces.find((p) => p.task_id === task)?.title;
  const text = archiveText(w, told?.fates ?? []);
  const { shown, folds } = foldFates(
    (told?.fates ?? []).map((f) => fateRow(f, titleOf)),
  );
  const row = (r: FateRow) => (
    <div key={r.key} className="wk-fate" title={r.dir}>
      {fateIcon(r.kind)}
      <b>{r.name}</b>
      <small className={r.kind === 'stays' ? 'bad' : undefined}>{r.note}</small>
    </div>
  );
  const confirm = async () => {
    if (!told) return;
    setBusy(true);
    // What was looked at is what is agreed to: when it changed since, riftd refuses.
    const r = await window.rift.archiveWork(
      device,
      id,
      told.work.version,
      true,
    );
    setBusy(false);
    if (r.ok && !r.data.busy) return props.onDone(r.data);
    setError(r.ok ? (r.data.busy ?? '') : r.error);
  };
  return (
    <ConfirmDialog
      title={text.title}
      body={
        told?.busy ? (
          told.busy
        ) : told ? (
          text.body
        ) : error ? (
          '没能查清里面有没有没合的改动，先不归档。'
        ) : (
          <span className="wk-checking">
            <span className="spin" /> 正在查每个文件夹里有没有没合的改动…
          </span>
        )
      }
      confirmLabel={text.confirm}
      cancelLabel={told?.busy || (error && !told) ? '知道了' : text.cancel}
      disabled={!told || !!told.busy || busy}
      error={error}
      onConfirm={() => void confirm()}
      onCancel={props.onClose}
    >
      {told && !told.busy && shown.length + folds.length > 0 && (
        <div className="wk-fates">
          <div>{shown.map(row)}</div>
          {folds.map((f) => (
            <div key={f.kind}>
              <button
                className="wk-made-more"
                aria-expanded={unfolded.has(f.kind)}
                onClick={() =>
                  setUnfolded((s) => {
                    const next = new Set(s);
                    if (!next.delete(f.kind)) next.add(f.kind);
                    return next;
                  })
                }
              >
                {fateIcon(f.kind)}
                <span className="grow">{f.text}</span>
                <Chevron open={unfolded.has(f.kind)} />
              </button>
              {unfolded.has(f.kind) && f.rows.map(row)}
            </div>
          ))}
        </div>
      )}
    </ConfirmDialog>
  );
}
