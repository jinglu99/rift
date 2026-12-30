import { useEffect, useRef, useState } from 'react';
import {
  addable,
  type Added,
  addAgain,
  addFirst,
  byHand,
  type CloseAll,
  closeAllAsk,
  copyText,
  loadAdded,
  MAX_PORTS,
  movedText,
  type Opened,
  openedNone,
  pageOf,
  portAddress,
  portGroups,
  PORTS_OFF,
  saveAdded,
  stateText,
} from '../../shared/ports';
import { portError, untilText } from '../../shared/portgrants';
import type { Device, PortMap } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { isWeb } from './platform';
import './ports.css';

const keyOf = (m: PortMap) => `${m.device_id} ${m.port}`;

// PortsButton stands beside 设置: how many ports of other devices are open here, and how many pages others may open.
export function PortsButton(props: {
  count: number;
  shared: number;
  open: boolean;
  toggle: () => void;
}) {
  const { count, shared } = props;
  return (
    <button
      className={`pf-in${props.open ? ' on' : ''}`}
      aria-label={[
        '端口转发',
        count > 0 && `${count} 个`,
        shared > 0 && `${shared} 个网页开放给了别人`,
      ]
        .filter(Boolean)
        .join('，')}
      aria-haspopup="dialog"
      aria-expanded={props.open}
      data-ports=""
      onClick={props.toggle}
    >
      <Icon name="globe" />
      端口转发
      {count > 0 && <span className="pf-n tnum">{count}</span>}
      {shared > 0 && (
        <span className="pf-who tnum">
          <Icon name="users" size={13} />
          {shared}
        </span>
      )}
    </button>
  );
}

// PortsPanel lists the ports of other devices open on this computer, and what the user's devices have opened to others.
export function PortsPanel(props: {
  maps: PortMap[];
  opened: Opened[];
  devices: Device[];
  now: Date;
  // The task whose page it is, by its title; undefined when it is not known.
  titleOf: (m: PortMap) => string | undefined;
  onTask: (m: PortMap) => void;
  // The settings of a device, for what is turned off there.
  onDevice: (device: string) => void;
  onLoad: () => Promise<void>;
  onLoadOpened: () => Promise<void>;
  onClose: () => void;
  // Above the button that opens it, or in the corner when the sidebar is folded.
  above: boolean;
}) {
  const { maps, opened, titleOf, onLoad } = props;
  const [closed, setClosed] = useState<PortMap[]>([]);
  const [busy, setBusy] = useState('');
  const [copied, setCopied] = useState('');
  const [failed, setFailed] = useState<Record<string, string>>({});
  const [asking, setAsking] = useState<CloseAll | null>(null);
  const [error, setError] = useState('');
  const [adding, setAdding] = useState(false);
  // The one just asked for by its number, and whether it was there before.
  const [fresh, setFresh] = useState<{ key: string; old: boolean } | null>(
    null,
  );
  const box = useRef<HTMLDivElement>(null);
  const shut = useRef(props.onClose);
  shut.current = props.onClose;
  const question = useRef(asking);
  question.current = asking;
  const form = useRef(adding);
  form.current = adding;

  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    box.current?.querySelector<HTMLElement>('.pf')?.focus();
    const down = (e: MouseEvent) => {
      const at = e.target as Element;
      // The button that opened it closes it with its own click.
      if (!box.current?.contains(at) && !at.closest('[data-ports]'))
        shut.current();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || question.current) return;
      e.preventDefault();
      e.stopPropagation();
      if (form.current) return setAdding(false);
      shut.current();
      opener?.focus();
    };
    // A click in the web page beside it comes to this window only as a loss of focus.
    const blur = () =>
      document.activeElement?.tagName === 'WEBVIEW' && shut.current();
    window.addEventListener('mousedown', down, true);
    window.addEventListener('keydown', key, true);
    window.addEventListener('blur', blur);
    return () => {
      window.removeEventListener('mousedown', down, true);
      window.removeEventListener('keydown', key, true);
      window.removeEventListener('blur', blur);
    };
  }, []);

  // reach asks for the port once more, which says at once when the device is away or the service has stopped.
  const reach = async (m: PortMap, then?: (now: PortMap) => void) => {
    const k = keyOf(m);
    setBusy(k);
    setFailed((f) => ({ ...f, [k]: '' }));
    const r = await window.rift.openPort(m.device_id, m.port, pageOf(m));
    setBusy('');
    if (r.ok) {
      setClosed((c) => c.filter((x) => keyOf(x) !== k));
      then?.(r.data);
    } else setFailed((f) => ({ ...f, [k]: r.error }));
    await onLoad();
  };
  const close = async (list: PortMap[]) => {
    setError('');
    const gone: PortMap[] = [];
    let why = '';
    for (const m of list) {
      const r = await window.rift.closePort(m.id);
      if (r.ok) gone.push(m);
      else why = r.error;
    }
    setClosed((c) => [
      ...c.filter((x) => !gone.some((m) => keyOf(m) === keyOf(x))),
      ...gone,
    ]);
    setError(why && `没能关掉：${why}`);
    await onLoad();
  };
  const closeAll = () => {
    const ask = closeAllAsk(maps, titleOf, '这台电脑');
    if (ask) setAsking(ask);
    else void close(maps);
  };
  const added = async (m: PortMap) => {
    // One a page was opened with, or that stood in the list, was here before.
    const old = !m.manual || maps.some((x) => x.id === m.id);
    setFresh({ key: keyOf(m), old });
    setClosed((c) => c.filter((x) => keyOf(x) !== keyOf(m)));
    setFailed((f) => ({ ...f, [keyOf(m)]: '' }));
    setAdding(false);
    await onLoad();
  };
  const copy = async (m: PortMap) => {
    await window.rift.copy(copyText(m));
    setCopied(keyOf(m));
    window.setTimeout(() => setCopied((c) => (c === keyOf(m) ? '' : c)), 1_500);
  };

  const open = (m: PortMap) =>
    void reach(m, (at) => {
      void window.rift.openExternal(portAddress(at));
    });

  const web = isWeb();
  const full = maps.length >= MAX_PORTS;
  const groups = portGroups(maps, closed, props.devices);
  const row = (m: PortMap, off: boolean, online: boolean) => {
    const k = keyOf(m);
    const title = titleOf(m);
    const hand = byHand(m);
    const isNew = fresh?.key === k;
    const why = failed[k] || (off ? '' : m.error);
    return (
      <div
        className={`pf-row${off ? ' off' : ''}${!off && isNew ? ' new' : ''}`}
        role="listitem"
        key={k}
      >
        <div className="pf-w">
          <div className="pf-a">
            端口 {m.port}
            <Icon name="forward" size={12} />
            <span className="mono">localhost:{m.local_port}</span>
          </div>
          {!off && title && (
            <button
              className="pf-t"
              title="打开这个任务"
              onClick={() => props.onTask(m)}
            >
              任务：{title}
            </button>
          )}
          {!off && hand && <div className="pf-t">手动加的</div>}
          {!off && isNew && fresh.old && (
            <div className="pf-s">已经在转发了，就是这一条</div>
          )}
          {!off && movedText(m, '这台电脑') && (
            <div className="pf-s">{movedText(m, '这台电脑')}</div>
          )}
          {why && (
            <div className="pf-s bad" role="alert">
              没连上：{why}
            </div>
          )}
          {off ? (
            <div className="pf-s">已关掉</div>
          ) : (
            stateText(m, props.now) && (
              <div className="pf-s">
                <i className={`nd${m.connected ? '' : ' off'}`} />
                {stateText(m, props.now)}
              </div>
            )
          )}
        </div>
        {off ? (
          <button
            className="btn ghost sm"
            aria-label={`重新打开 ${m.port}`}
            disabled={busy === k || !online}
            onClick={() => void reach(m)}
          >
            {busy === k ? '连接中' : '重新打开'}
          </button>
        ) : (
          <div className="pf-b">
            {hand ? (
              <>
                <button
                  className="btn secondary sm"
                  aria-label={`复制 ${m.port} 的地址`}
                  onClick={() => void copy(m)}
                >
                  {copied === k ? '已复制' : '复制地址'}
                </button>
                <button
                  className="ibtn icon"
                  aria-label={`在浏览器打开 ${m.port}`}
                  title="在浏览器打开"
                  disabled={busy === k || !online}
                  onClick={() => open(m)}
                >
                  <Icon name="external" />
                </button>
              </>
            ) : (
              <>
                <button
                  className="btn secondary sm"
                  aria-label={`打开 ${m.port}`}
                  disabled={busy === k || !online}
                  onClick={() => open(m)}
                >
                  {busy === k ? '连接中' : '打开'}
                </button>
                <button
                  className="ibtn icon"
                  aria-label={`复制 ${m.port} 的地址`}
                  title={copied === k ? '已复制' : '复制地址'}
                  onClick={() => void copy(m)}
                >
                  <Icon name={copied === k ? 'check' : 'copy'} />
                </button>
              </>
            )}
            <button
              className="ibtn icon"
              aria-label={`关掉 ${m.port}`}
              title="关掉"
              onClick={() => void close([m])}
            >
              <Icon name="close" />
            </button>
          </div>
        )}
      </div>
    );
  };

  return (
    <div className={`pf-at${props.above ? ' above' : ''}`} ref={box}>
      <section className="pf" role="dialog" aria-label="端口转发" tabIndex={-1}>
        <div className="pf-h">
          <div className="pf-w">
            <h3>端口转发</h3>
            <p>
              {web
                ? '在其他设备上打开的网页'
                : '只列这台电脑上的。30 分钟没人用就自动关。'}
            </p>
          </div>
          {maps.length > 0 && (
            <button className="btn ghost sm" onClick={closeAll}>
              全部关掉
            </button>
          )}
          {!web && (
            <button
              className={`btn secondary sm pf-new${adding ? ' on' : ''}`}
              aria-expanded={adding}
              disabled={full}
              onClick={() => {
                setFresh(null);
                setAdding(!adding);
              }}
            >
              <Icon name="plus" size={13} />
              新加
            </button>
          )}
        </div>
        {adding && !full && (
          <AddPort
            devices={props.devices}
            maps={maps}
            onAdded={added}
            onDevice={props.onDevice}
          />
        )}
        {full && (
          <div className="pf-full" role="status">
            <b>{maps.length} 个，已经满了</b>关掉几个才能打开新的。
          </div>
        )}
        {error && (
          <div className="pf-s bad pf-pad" role="alert">
            {error}
          </div>
        )}
        <div className="pf-l">
          {web ? (
            <div className="pf-e">
              <b>网页版不用端口转发</b>
              <p>
                点开 localhost 网址时，由服务端转发网页，服务端能看到网页内容。
              </p>
              <p>30 分钟没人看就失效，最长 8 小时，不用自己关。</p>
              <p>
                网页版不能手动新加，浏览器开不了这台电脑的端口。请用电脑上的
                Rift 加。
              </p>
            </div>
          ) : (
            groups.length === 0 && (
              <div className="pf-e">
                <b>现在没有转发</b>
                <p>
                  点开别的设备上的 localhost
                  网址时，会自动接到这台电脑上，列在这里。也可以点「新加」，自己选设备和端口。
                </p>
              </div>
            )
          )}
          {groups.map((g) => (
            <div role="list" aria-label={g.name} key={g.device}>
              <div className="pf-d">
                <Icon name={g.kind === 'server' ? 'server' : 'monitor'} />
                <b>{g.name}</b>
                {!g.online && <span className="pf-off">离线</span>}
              </div>
              {g.rows.map((r) => row(r.map, r.closed, g.online))}
            </div>
          ))}
        </div>
        <OpenedToOthers
          opened={opened}
          now={props.now}
          onLoad={props.onLoadOpened}
        />
      </section>
      {asking && (
        <ConfirmDialog
          title={asking.title}
          body={asking.body}
          confirmLabel="全部关掉"
          other={
            asking.idle.length > 0
              ? {
                  label: `只关没连着的 ${asking.idle.length} 个`,
                  onClick: () => {
                    setAsking(null);
                    void close(asking.idle);
                  },
                }
              : undefined
          }
          onCancel={() => setAsking(null)}
          onConfirm={() => {
            setAsking(null);
            void close(maps);
          }}
        />
      )}
    </div>
  );
}

// AddPort asks for a port of another device by its number. What is there is often no page, and may have no password.
export function AddPort(props: {
  devices: Device[];
  maps: PortMap[];
  onAdded: (m: PortMap) => Promise<void>;
  onDevice: (device: string) => void;
}) {
  const list = addable(props.devices);
  const [past] = useState<Added[]>(() => loadAdded(window.localStorage));
  const [picked, setPicked] = useState('');
  const [port, setPort] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const device = picked || addFirst(past, list);
  const again = addAgain(past, list, props.maps);
  const add = async () => {
    const bad = portError(port);
    if (bad) return setError(bad);
    setBusy(true);
    setError('');
    const r = await window.rift.openPort(device, Number(port), {
      manual: true,
    });
    setBusy(false);
    if (!r.ok) return setError(r.error);
    saveAdded(window.localStorage, { device, port: Number(port) });
    await props.onAdded(r.data);
  };
  if (!list.length)
    return (
      <div className="pf-form pf-s">
        还没有其他电脑或服务器。在另一台上装好 Rift 并登录后，就能转发它的端口。
      </div>
    );
  return (
    <form
      className="pf-form"
      aria-label="新加一个转发"
      onSubmit={(e) => {
        e.preventDefault();
        if (device && port && !busy) void add();
      }}
    >
      <div className="pf-line">
        <label>
          设备
          <select
            value={device}
            onChange={(e) => {
              setPicked(e.target.value);
              setError('');
            }}
          >
            {!device && <option value="">都不在线</option>}
            {list.map((d) => (
              <option key={d.id} value={d.id} disabled={!d.online}>
                {d.online ? d.name : `${d.name}（离线）`}
              </option>
            ))}
          </select>
        </label>
        <label>
          端口
          <input
            className={error ? 'bad' : ''}
            inputMode="numeric"
            autoFocus
            value={port}
            onChange={(e) => {
              setPort(e.target.value);
              setError('');
            }}
          />
        </label>
        <button
          className="btn primary sm"
          type="submit"
          disabled={!device || !port || busy}
        >
          {busy ? '连接中' : '转发'}
        </button>
      </div>
      {error && (
        <div className="pf-s bad" role="alert">
          {error}
          {error === PORTS_OFF && (
            <button
              className="pf-link"
              type="button"
              onClick={() => props.onDevice(device)}
            >
              去它的设置
            </button>
          )}
        </div>
      )}
      {again && (
        <div className="pf-s">
          最近加过：
          <button
            className="pf-link"
            type="button"
            onClick={() => {
              setPicked(again.device);
              setPort(String(again.port));
              setError('');
            }}
          >
            {again.name} {again.port}
          </button>
        </div>
      )}
      <p>这台电脑上的其他程序也能连上它。没设密码的，用完记得关。</p>
    </form>
  );
}

// OpenedToOthers is what people the user's devices are shared with may open (decision 0169), on every device at once.
export function OpenedToOthers(props: {
  opened: Opened[];
  now: Date;
  onLoad: () => Promise<void>;
}) {
  const { opened } = props;
  const [error, setError] = useState('');
  const notes = opened.flatMap((o) => o.why ?? []);
  if (!opened.some((o) => o.grants.length))
    return (
      <div className="pf-g none">
        <Icon name="users" />
        <div>
          {openedNone(opened)}
          {notes.map((n) => (
            <div key={n}>{n}</div>
          ))}
        </div>
      </div>
    );
  return (
    <section className="pf-g" aria-label="别人能看到的">
      <div className="pf-gh">
        <Icon name="users" />
        <b>别人能看到的</b>
      </div>
      {opened.flatMap((o) =>
        o.grants.map((g) => (
          <div className="pf-row" key={`${o.device} ${g.port} ${g.user_id}`}>
            <div className="pf-w">
              <div className="pf-a">
                {o.name}的 {g.port}
              </div>
              <div className="pf-s">
                {g.user_name}能打开，{untilText(g.expires_at, props.now)}
              </div>
            </div>
            <button
              className="btn secondary sm"
              aria-label={`收回 ${g.user_name} 的 ${o.name} ${g.port}`}
              onClick={() =>
                void window.rift
                  .removePortGrant(o.device, g.port, g.user_id)
                  .then((r) => {
                    setError(r.ok ? '' : `没能收回：${r.error}`);
                    return props.onLoad();
                  })
              }
            >
              收回
            </button>
          </div>
        )),
      )}
      {error && (
        <div className="pf-s bad pf-pad" role="alert">
          {error}
        </div>
      )}
      {notes.map((n) => (
        <div className="pf-s pf-pad" key={n}>
          {n}
        </div>
      ))}
    </section>
  );
}
