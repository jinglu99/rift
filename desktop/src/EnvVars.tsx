import { useCallback, useEffect, useState } from 'react';
import {
  canEdit,
  codeToCheck,
  deviceStateText,
  type EnvDevice,
  envVarRows,
  envVarsLead,
  everywhere,
  formSave,
  isPlain,
  isShortValue,
  keepsValue,
  kindOf,
  looksSecret,
  maxNoteLength,
  mayBeSaved,
  nobodyHolds,
  pickedByDefault,
  requestSave,
  saveMark,
  saveNote,
  waitForValue,
} from '../../shared/envvars';
import type {
  Device,
  EnvVarKind,
  EnvVarRef,
  EnvVarsView,
  EnvVarView,
  Event,
} from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { PageHead } from './PageHead';
import { isWeb } from './platform';

function Err({ text }: { text: string }) {
  return text ? (
    <div className="form-err" role="alert">
      {text}
    </div>
  ) : null;
}

const refreshEvery = 5000;

// useEnvVars keeps the list as this device sees it, asked for again while the page is open: values arrive and go by
// themselves.
function useEnvVars() {
  const [list, setList] = useState<EnvVarsView | null>(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    const r = await window.rift.envVars('');
    if (r.ok) setList(r.data);
    setError(r.ok ? '' : r.error);
  }, []);
  useEffect(() => {
    void load();
    const t = setInterval(() => void load(), refreshEvery);
    return () => clearInterval(t);
  }, [load]);
  return { list, error, load };
}

function DeviceStates({ v, rows }: { v: EnvVarView; rows: EnvDevice[] }) {
  if (nobodyHolds(v))
    return <div className="ev-ds none">没有设备保存着这个值</div>;
  if (everywhere(v))
    return (
      <div className="ev-ds">
        <span>
          <i className="nd" />
          所有设备
        </span>
      </div>
    );
  return (
    <div className="ev-ds">
      {v.devices.map((d) => {
        const row = rows.find((r) => r.id === d.device_id);
        const text = deviceStateText(d, row?.online ?? false);
        const dot = d.needs_update ? 'warn' : text ? 'wait' : '';
        return (
          <span key={d.device_id}>
            <i className={`nd ${dot}`} />
            {row?.name ?? '另一台设备'}
            {text && <em>{text}</em>}
          </span>
        );
      })}
    </div>
  );
}

const groups: { kind?: EnvVarKind; title: string; desc: string }[] = [
  {
    kind: 'plain',
    title: '普通',
    desc: '所有电脑和服务器上都有，Agent 能直接看到和使用',
  },
  { title: '秘密', desc: '只在勾选的设备上，Agent 使用前会先问你' },
];

function Row(props: {
  v: EnvVarView;
  rows: EnvDevice[];
  onOpen?: () => void;
  onDelete: () => void;
}) {
  const { v } = props;
  return (
    <div className="ev-row" role="group" aria-label={v.var.name}>
      <div className="ev-body">
        <div className="ev-name">{v.var.name}</div>
        {v.value && <div className="ev-val">{v.value}</div>}
        {v.var.note && <div className="ev-note">{v.var.note}</div>}
        <DeviceStates v={v} rows={props.rows} />
        {v.behind ? (
          <div className="ev-old">
            这台电脑上还是旧的值，正在等别的设备送来最新的
          </div>
        ) : (
          props.onOpen &&
          isPlain(v) &&
          !v.has_value &&
          !nobodyHolds(v) && (
            <div className="ev-old">这台电脑还没有值，正在等别的设备送来</div>
          )
        )}
      </div>
      {props.onOpen && (
        <div className="ev-acts">
          <button className="btn ghost" onClick={props.onOpen}>
            {canEdit(v) ? '编辑' : '重新填写'}
          </button>
          <button
            className="btn ghost"
            aria-label={`删除 ${v.var.name}`}
            onClick={props.onDelete}
          >
            删除
          </button>
        </div>
      )}
    </div>
  );
}

// EnvVarsSection is the list page. The web shows the same list and changes nothing: values are typed in on the device
// that keeps them (decision 0180).
export function EnvVarsSection(props: {
  devices: Device[];
  onOpen: (id: string) => void;
}) {
  const { list, error, load } = useEnvVars();
  const [deleting, setDeleting] = useState<EnvVarView | null>(null);
  const [problem, setProblem] = useState('');
  const web = isWeb();
  const rows = envVarRows(props.devices);
  const remove = async (v: EnvVarView) => {
    setDeleting(null);
    const r = await window.rift.deleteEnvVar(v.var.id, v.var.revision);
    setProblem(r.ok ? '' : r.error);
    await load();
  };
  const away = deleting?.devices
    .map((d) => rows.find((r) => r.id === d.device_id))
    .filter((r) => r && !r.online)
    .map((r) => r!.name);
  const add = !web && (
    <button className="btn primary" onClick={() => props.onOpen('new')}>
      <Icon name="plus" size={14} />
      添加变量
    </button>
  );
  const empty = list?.vars.length === 0;
  return (
    <section aria-label="环境变量">
      <PageHead title="环境变量" desc={empty ? undefined : envVarsLead}>
        {!empty && add}
      </PageHead>
      {web && (
        <div className="gh-note pv-note">
          网页版只能查看，请在桌面端添加和修改。
        </div>
      )}
      {list && !list.synced && (
        <div className="gh-note pv-note">
          暂时连不上服务端，显示的是上次同步的内容。
        </div>
      )}
      <Err text={problem || error} />
      {empty && (
        <div className="grp ev-empty">
          <Icon name="key" size={26} />
          <b>还没有环境变量</b>
          <span>{envVarsLead}</span>
          {add}
        </div>
      )}
      {groups.map((g) => {
        const vars = list?.vars.filter((v) => v.var.kind === g.kind) ?? [];
        return (
          vars.length > 0 && (
            <div key={g.title} role="group" aria-label={g.title}>
              <div className="ev-gh">
                <b>{g.title}</b>
                {g.desc}
              </div>
              <div className="grp">
                {vars.map((v) => (
                  <Row
                    key={v.var.id}
                    v={v}
                    rows={rows}
                    onOpen={web ? undefined : () => props.onOpen(v.var.id)}
                    onDelete={() => setDeleting(v)}
                  />
                ))}
              </div>
            </div>
          )
        );
      })}
      {!web && list?.codes?.[list.self_device_id] && (
        <div className="ev-self">
          这台电脑的核对码 <b>{list.codes[list.self_device_id]}</b>
          。在别的电脑上第一次勾选它时，用来确认没有认错设备。
        </div>
      )}
      {deleting && (
        <ConfirmDialog
          danger
          title={`删除 ${deleting.var.name}？`}
          body={
            <>
              所有设备上的值都会删除，用到它的任务会取不到值。
              {away && away.length > 0 && (
                <>
                  <br />
                  {away.join('、')} 现在离线，上线后才会删除。
                  {!isPlain(deleting) &&
                    '如果设备丢了，请到对应的平台作废这个凭证。'}
                </>
              )}
            </>
          }
          confirmLabel="删除"
          onConfirm={() => void remove(deleting)}
          onCancel={() => setDeleting(null)}
        />
      )}
    </section>
  );
}

function ValueInput(props: {
  value: string;
  placeholder: string;
  disabled?: boolean;
  onChange: (value: string) => void;
}) {
  const [show, setShow] = useState(false);
  return (
    <div className="pv-fi pv-keybox">
      {/* Several lines, such as a private key, would lose their breaks in an input. */}
      <textarea
        id="ev-value"
        className={`mono ev-value${show ? '' : ' hide'}`}
        rows={1}
        autoComplete="off"
        spellCheck={false}
        value={props.value}
        disabled={props.disabled}
        placeholder={props.placeholder}
        onChange={(e) => props.onChange(e.target.value)}
      />
      <button
        type="button"
        className="pv-eye"
        aria-label={show ? '隐藏值' : '显示值'}
        onClick={() => setShow((s) => !s)}
      >
        <Icon name={show ? 'eye-off' : 'eye'} size={14} />
      </button>
    </div>
  );
}

// DevicePicks is where the value goes. note says what a tick means for a device beyond being online or not.
function DevicePicks(props: {
  rows: EnvDevice[];
  picked: string[];
  note?: (row: EnvDevice, on: boolean) => string;
  codes?: Record<string, string>;
  self: string;
  // Devices this computer has recorded for the variable before.
  known: string[];
  // Devices that cannot be unticked here.
  fixed?: string[];
  onChange: (picked: string[]) => void;
}) {
  return (
    <div className="pv-mbox" role="group" aria-label="保存到哪些设备">
      {props.rows.map((r) => {
        const on = props.picked.includes(r.id);
        const code = codeToCheck(props.codes, r.id, on, props);
        return (
          <div key={r.id} className="ev-pickrow">
            <label className="pv-mrow ev-pick">
              <input
                type="checkbox"
                className="pv-cbin"
                checked={on}
                disabled={props.fixed?.includes(r.id)}
                onChange={() =>
                  props.onChange(
                    on
                      ? props.picked.filter((x) => x !== r.id)
                      : [...props.picked, r.id],
                  )
                }
              />
              <span className={`pv-cb${on ? ' on' : ''}`}>
                {on && <Icon name="check" size={11} />}
              </span>
              {r.name}
              <span className="pv-tag">
                {props.note?.(r, on) || (r.online ? '在线' : '离线')}
              </span>
            </label>
            {code && (
              <div className="ev-code">
                核对码 <b>{code}</b>
                <span>
                  第一次送到这台设备前，建议核对：在 {r.name}{' '}
                  上打开“环境变量”设置，或运行 riftd code，看到的应该一样。
                </span>
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}

const kinds: { kind: 'secret' | 'plain'; label: string; desc: string }[] = [
  {
    kind: 'secret',
    label: '秘密',
    desc: '密码、token、密钥。只在你勾选的设备上，Agent 使用前先问你。',
  },
  {
    kind: 'plain',
    label: '普通',
    desc: '地址、账号名、地区。所有设备都有，Agent 能直接看到和使用。',
  },
];

function Kinds(props: {
  kind: 'secret' | 'plain' | null;
  onChange: (kind: 'secret' | 'plain') => void;
}) {
  return (
    <div className="pv-f">
      <div className="pv-lb" id="ev-kind">
        类型
      </div>
      <div className="ev-kinds" role="radiogroup" aria-labelledby="ev-kind">
        {kinds.map((k) => (
          <label
            key={k.label}
            className={`ev-kind${props.kind === k.kind ? ' on' : ''}`}
          >
            <input
              type="radio"
              name="ev-kind"
              aria-label={k.label}
              checked={props.kind === k.kind}
              onChange={() => props.onChange(k.kind)}
            />
            <span>
              <b>{k.label}</b>
              {k.desc}
            </span>
          </label>
        ))}
      </div>
    </div>
  );
}

// EnvVarPage adds a variable (id 'new'), edits one whose latest value is here, or takes a new value for any other.
export function EnvVarPage(props: {
  id: string;
  devices: Device[];
  onTitle: (title: string) => void;
  onDone: () => void;
}) {
  const [list, setList] = useState<EnvVarsView | null>(null);
  const [error, setError] = useState('');
  // The typed value, the kind it was typed for and why it was not saved outlive the form, which starts over when the
  // variable turns out changed. null is not touched yet.
  const [value, setValue] = useState<string | null>(null);
  const [kind, setKind] = useState<'secret' | 'plain' | null>(null);
  const [problem, setProblem] = useState('');
  const { id, onTitle } = props;
  const load = useCallback(async () => {
    const r = await window.rift.envVars('');
    if (r.ok) setList(r.data);
    else setError(r.error);
    return r.ok ? r.data : null;
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  const v = list?.vars.find((x) => x.var.id === id);
  const title = id === 'new' ? '添加变量' : (v?.var.name ?? '');
  useEffect(() => onTitle(title), [title, onTitle]);
  if (error) return <Err text={error} />;
  if (!list) return null;
  if (id !== 'new' && !v) return <Err text="找不到这个环境变量" />;
  // A save that failed may have gone through all the same, or met somebody else's: look again before the next try.
  const failed = async (r: { status: number; error: string }, name: string) => {
    const now = await load();
    const saved = now?.vars.some(
      (x) =>
        mayBeSaved(r) &&
        x.var.name === name &&
        x.has_value &&
        !list.vars.some((o) => o.var.id === x.var.id),
    );
    if (saved) return props.onDone();
    setProblem(r.error);
  };
  return (
    <EnvVarForm
      key={`${id}:${v?.var.revision ?? 0}`}
      v={v}
      self={list.self_device_id}
      codes={list.codes}
      devices={props.devices}
      value={value}
      onValue={(text) => {
        setValue(text);
        // What is typed for one kind is not saved as the other because the variable has changed meanwhile.
        setKind(kindOf(v, kind));
      }}
      kind={kindOf(v, kind)}
      onKind={setKind}
      problem={problem}
      onProblem={setProblem}
      onFailed={failed}
      onDone={props.onDone}
    />
  );
}

function EnvVarForm(props: {
  v?: EnvVarView;
  self: string;
  codes?: Record<string, string>;
  devices: Device[];
  value: string | null;
  onValue: (value: string | null) => void;
  // null until the user has said.
  kind: 'secret' | 'plain' | null;
  onKind: (kind: 'secret' | 'plain') => void;
  problem: string;
  onProblem: (why: string) => void;
  onFailed: (
    r: { status: number; error: string },
    name: string,
  ) => Promise<void>;
  onDone: () => void;
}) {
  const { v, self } = props;
  const plain = props.kind === 'plain';
  const kind: EnvVarKind | undefined = plain ? 'plain' : undefined;
  // The kind stays and the latest value is here.
  const editing = !!v && canEdit(v) && v.var.kind === kind;
  const turning = !!v && v.var.kind !== kind;
  const value = props.value ?? (editing ? (v.value ?? '') : '');
  const rows = envVarRows(props.devices);
  const [name, setName] = useState(v?.var.name ?? '');
  const [note, setNote] = useState(v?.var.note ?? '');
  // What this computer recorded, never the server's list: that could name a device the user did not tick.
  const [picked, setPicked] = useState(
    v && canEdit(v) && !isPlain(v) ? (v.picked ?? []) : [self],
  );
  const [busy, setBusy] = useState(false);
  const [doubt, setDoubt] = useState(false);
  // Where the latest value is: not a device it is about to go from.
  const holders = v
    ? rows
        .filter((r) =>
          v.devices.some((d) => d.device_id === r.id && d.state === 'ready'),
        )
        .map((r) => r.name)
    : [];

  const save = async (plainOK = false) => {
    setDoubt(false);
    const undecided = props.kind === null;
    const todo = formSave(v, {
      name,
      note,
      value,
      kind,
      undecided,
      picked,
      self,
    });
    props.onProblem(typeof todo === 'string' ? todo : '');
    if (typeof todo === 'string') return;
    if (plainOK) todo.req.plain_ok = true;
    setBusy(true);
    const r =
      todo.do === 'create'
        ? await window.rift.createEnvVar(todo.req)
        : todo.do === 'update'
          ? await window.rift.updateEnvVar(todo.id, todo.req)
          : await window.rift.replaceEnvVar(todo.id, todo.req);
    if (looksSecret(r)) setDoubt(true);
    else if (!r.ok) await props.onFailed(r, todo.req.name);
    setBusy(false);
    if (!r.ok) return;
    props.onValue(null);
    props.onDone();
  };

  const stateNote = (r: EnvDevice, on: boolean) => {
    const st = v?.devices.find((d) => d.device_id === r.id);
    if (!st) return '';
    if (turning && isPlain(v))
      return on || st.state !== 'ready'
        ? ''
        : `${r.online ? '保存' : '上线'}后会删除那台上的值`;
    if (!editing) return '';
    if (!on) return '保存后会删除那台上的值';
    return deviceStateText(st, r.online) || '已就绪';
  };

  return (
    <form
      className="grp"
      aria-label={!v ? '添加变量' : canEdit(v) ? '编辑变量' : '重新填写变量'}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="pv-form">
        {v && !canEdit(v) && (
          <div className="pv-banner" role="note">
            <Icon name="info" size={15} />
            <div>
              {v.behind
                ? '这台电脑上还是旧的值，正在等别的设备送来最新的。等不到的话，可以在这里重新填写，所有设备上的旧值都会被删除。'
                : isPlain(v) && holders.length > 0
                  ? '这台电脑还没有值，正在等别的设备送来。等不到的话，可以在这里重新填写。'
                  : holders.length > 0
                    ? `值保存在 ${holders.join('、')} 上，这台电脑没有。只想改说明或设备，请到那里改。在这里重新填写会替换掉旧的，旧值会被删除。`
                    : '没有设备保存着这个值，请重新填写。'}
            </div>
          </div>
        )}
        {editing && v.unconfirmed && (
          <div className="pv-banner" role="note">
            <Icon name="info" size={15} />
            <div>
              这个变量是从别的设备送来的，会送到哪些设备也是那边选的。换新的值之前，请确认下面勾选的都是你要的。
            </div>
          </div>
        )}
        <Kinds kind={props.kind} onChange={props.onKind} />
        {turning && canEdit(v) && (
          <div className="ev-turn" role="note">
            {plain
              ? '秘密保存后不能再显示，要改成普通，请重新填一次值。'
              : '改成秘密后，没勾选的设备上会删除这个值。之前的值可能已经留在对话和正在运行的任务里，要保密请换一个新的。'}
          </div>
        )}
        <div className="pv-f">
          <label htmlFor="ev-name">名字</label>
          <input
            id="ev-name"
            className="pv-fi mono"
            value={name}
            maxLength={64}
            spellCheck={false}
            autoComplete="off"
            onChange={(e) => setName(e.target.value)}
          />
          <div className="pv-help">
            英文字母、数字和下划线，例如 GITHUB_TOKEN。
          </div>
        </div>
        <div className="pv-f">
          <label htmlFor="ev-note">说明</label>
          <input
            id="ev-note"
            className="pv-fi"
            value={note}
            maxLength={maxNoteLength}
            onChange={(e) => setNote(e.target.value)}
          />
          <div className="pv-help">
            告诉 Agent
            这是做什么用的。说明会存到你的服务端，不要把凭证写在这里。
          </div>
        </div>
        <div className="pv-f">
          <label htmlFor="ev-value">值</label>
          {plain ? (
            <textarea
              id="ev-value"
              className="pv-fi mono ev-plain"
              rows={Math.min(value.split('\n').length, 6)}
              autoComplete="off"
              spellCheck={false}
              value={value}
              placeholder={turning ? '重新填写值' : '填写值'}
              onChange={(e) => props.onValue(e.target.value)}
            />
          ) : (
            <ValueInput
              value={value}
              placeholder={
                editing
                  ? '已保存。要替换就填新的值'
                  : keepsValue(v, kind)
                    ? '沿用现在的值。要换就填新的'
                    : '填写值'
              }
              onChange={props.onValue}
            />
          )}
          <div className="pv-help">
            {plain
              ? `会自动存到你所有的电脑和服务器，以后新加的设备也会有。值会出现在对话里，不要填密码或密钥。${editing ? '已经在运行的任务，下次启动 Agent 后才会用上新值。' : ''}`
              : isShortValue(value)
                ? '这个值少于 8 个字符，不会在命令输出里自动打码。'
                : editing
                  ? '留空表示不改。'
                  : '保存后不再显示，只能替换。'}
          </div>
        </div>
        {!plain && (
          <div className="pv-f">
            <div className="pv-lb">保存到哪些设备</div>
            <DevicePicks
              rows={rows}
              picked={picked}
              note={stateNote}
              codes={props.codes}
              self={self}
              known={v?.picked ?? []}
              onChange={setPicked}
            />
            <div className="pv-help">
              值只送到勾选的设备，设备之间加密直传，服务端不保存。公司的凭证建议只留在公司电脑上。
            </div>
          </div>
        )}
        <Err text={props.problem} />
      </div>
      <div className="pv-foot">
        <button type="submit" className="btn primary" disabled={busy}>
          {v && !canEdit(v) ? '替换' : '保存'}
        </button>
        <button
          type="button"
          className="btn secondary"
          disabled={busy}
          onClick={props.onDone}
        >
          取消
        </button>
      </div>
      {doubt && (
        <ConfirmDialog
          title="这个值像是密码或密钥"
          body={
            <>
              存成普通后，所有设备上都会有它，Agent
              能直接看到，也会出现在对话里。
              <br />
              建议存成秘密：只留在你勾选的设备上，使用前先问你。
            </>
          }
          other={{ label: '仍然存为普通', onClick: () => void save(true) }}
          confirmLabel="改为秘密"
          onConfirm={() => {
            setDoubt(false);
            // What was typed stays; the devices are picked next.
            props.onValue(value);
            props.onKind('secret');
          }}
          onCancel={() => setDoubt(false)}
        />
      )}
    </form>
  );
}

function Uses(props: {
  vars: EnvVarRef[];
  note: (v: EnvVarRef) => string;
  mark: (v: EnvVarRef) => string;
}) {
  return (
    <div className="ev-uses">
      {props.vars.map((v) => (
        <div key={v.name}>
          <b>{v.name}</b>
          <span>{props.note(v)}</span>
          {props.mark(v) && <em>{props.mark(v)}</em>}
        </div>
      ))}
    </div>
  );
}

// EnvOnCard is what an approval card adds for a command that uses or saves variables.
export function EnvOnCard({ ev }: { ev: Event }) {
  return (
    <>
      {ev.env_vars && ev.env_vars.length > 0 && (
        <>
          <div className="ev-usesh">
            会用到这些环境变量，批准后本任务内不再单独询问
          </div>
          <Uses
            vars={ev.env_vars}
            note={(v) => v.note ?? ''}
            mark={(v) => (v.has_value ? '' : '这台设备没有值')}
          />
        </>
      )}
      {ev.env_saves && ev.env_saves.length > 0 && (
        <>
          <div className="ev-usesh">会把结果保存成环境变量，值不会进入对话</div>
          <Uses vars={ev.env_saves} note={saveNote} mark={saveMark} />
        </>
      )}
    </>
  );
}

const pause = () => new Promise<void>((done) => setTimeout(done, 500));
// How often a device is asked whether the value has arrived: for some 20 seconds.
const arriveTries = 40;

// EnvRequestCard is the agent asking for a variable. The value typed here goes to this computer's riftd and from there to
// the device the task runs on; only once it is there is the request approved.
export function EnvRequestCard(props: {
  ev: Event;
  // The device the task runs on; '' is this one.
  device: string;
  more: number;
  disabled: boolean;
  onReady: () => void;
  onDecline: () => void;
}) {
  const name = String(props.ev.input?.name ?? '');
  const note = props.ev.env_vars?.[0]?.note ?? '';
  const [devices, setDevices] = useState<Device[]>([]);
  const [list, setList] = useState<EnvVarsView | null>(null);
  const [value, setValue] = useState('');
  const [picked, setPicked] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const web = isWeb();
  const { device } = props;

  const load = useCallback(async () => {
    const [ds, l] = await Promise.all([
      window.rift.devices(),
      window.rift.envVars(''),
    ]);
    if (ds.ok) setDevices(ds.data);
    if (!l.ok) return setError(l.error);
    setList(l.data);
    setPicked((p) =>
      p.length > 0 ? p : pickedByDefault(l.data.self_device_id, device),
    );
  }, [device]);
  useEffect(() => {
    if (!web) void load();
  }, [load, web]);

  const rows = envVarRows(devices);
  const have = list?.vars.find((v) => v.var.name === name);
  const here = !!have && canEdit(have);
  const already = here ? (have.picked ?? []) : [];
  const onItsWay = here && isPlain(have);
  const self = list?.self_device_id ?? '';
  const host = rows.find((r) => r.id === device)?.name ?? '那台设备';

  const save = async () => {
    setError('');
    setBusy(true);
    try {
      const todo = requestSave(have, { name, note, value, picked });
      if (todo) {
        const r =
          todo.do === 'create'
            ? await window.rift.createEnvVar(todo.req)
            : todo.do === 'replace'
              ? await window.rift.replaceEnvVar(todo.id, todo.req)
              : await window.rift.updateEnvVar(todo.id, todo.req);
        // Also after a failure: the server may have taken it, and the next try must start from what is there now.
        await load();
        if (!r.ok) return setError(r.error);
        setValue('');
      }
      if (
        device &&
        !(await waitForValue(
          () => window.rift.envVars(device),
          name,
          pause,
          arriveTries,
        ))
      )
        return setError(
          `已经保存，但还没送到 ${host}。等它在线并更新到最新的 Rift 后，再点一次“保存并继续”。`,
        );
      props.onReady();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className="dock-perm dock-card"
      role="region"
      aria-label="申请环境变量"
    >
      <span className="ic" style={{ height: 20 }}>
        <i className="aw" />
      </span>
      <form
        style={{ minWidth: 0 }}
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <div className="h">
          Agent 需要一个环境变量
          <small>
            任务暂停中，等你决定
            {props.more > 0 ? `（还有 ${props.more} 个）` : ''}
          </small>
        </div>
        <div className="card-body ev-ask">
          {note && <div className="ev-why">{note}</div>}
          <div className="pv-f">
            <div className="pv-lb">名字</div>
            <div className="ev-name">{name}</div>
          </div>
          {web ? (
            <div className="pv-help">
              值只能在电脑上填写。请打开电脑上的
              Rift，在这个任务里填好后会自动继续。
            </div>
          ) : onItsWay ? (
            <div className="pv-help">
              这台电脑上有这个普通变量，它会自动送到 {host}
              ，不用填写。点“保存并继续”，送到后任务就会接着做。
            </div>
          ) : (
            <>
              <div className="pv-f">
                <label htmlFor="ev-value">值</label>
                <ValueInput
                  value={value}
                  disabled={busy}
                  placeholder={
                    here
                      ? '这台电脑上已有这个值，可以不填'
                      : '在这里填写，不会进入对话'
                  }
                  onChange={setValue}
                />
                {have && !here && (
                  <div className="pv-help">
                    别的设备上已有同名的变量，在这里填写会替换掉它，旧值会被删除。
                    {isPlain(have) &&
                      '它原来是普通变量，会变成秘密，只留在下面勾选的设备上。'}
                  </div>
                )}
                {isShortValue(value) && (
                  <div className="pv-help">
                    这个值少于 8 个字符，不会在命令输出里自动打码。
                  </div>
                )}
              </div>
              <div className="pv-f">
                <div className="pv-lb">保存到哪些设备</div>
                <DevicePicks
                  rows={rows}
                  picked={[...new Set([...picked, ...already])]}
                  fixed={[self, device, ...already]}
                  codes={list?.codes}
                  self={self}
                  known={already}
                  note={(r) => (r.id === device ? '任务在这台设备上' : '')}
                  onChange={setPicked}
                />
              </div>
            </>
          )}
          <Err text={error} />
        </div>
        <div className="acts">
          {!web && (
            <button
              type="submit"
              className="btn primary"
              disabled={props.disabled || busy || !list}
            >
              {busy ? '正在保存…' : '保存并继续'}
            </button>
          )}
          <span style={{ flex: 1 }} />
          <button
            type="button"
            className="btn ghost"
            disabled={props.disabled || busy}
            onClick={props.onDecline}
          >
            拒绝并说明
          </button>
        </div>
      </form>
    </div>
  );
}
