import { useEffect, useRef, useState } from 'react';
import {
  type CloseAll,
  closeAllAsk,
  MAX_PORTS,
  movedText,
  type Opened,
  openedNone,
  portAddress,
  portGroups,
  stateText,
} from '../../shared/ports';
import { untilText } from '../../shared/portgrants';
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
  const box = useRef<HTMLDivElement>(null);
  const shut = useRef(props.onClose);
  shut.current = props.onClose;
  const question = useRef(asking);
  question.current = asking;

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
    const r = await window.rift.openPort(m.device_id, m.port, {
      task: m.task_id,
      https: m.https,
    });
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
  const copy = async (m: PortMap) => {
    await window.rift.copy(portAddress(m));
    setCopied(keyOf(m));
    window.setTimeout(() => setCopied((c) => (c === keyOf(m) ? '' : c)), 1_500);
  };

  const web = isWeb();
  const groups = portGroups(maps, closed, props.devices);
  const row = (m: PortMap, off: boolean, online: boolean) => {
    const k = keyOf(m);
    const title = titleOf(m);
    const why = failed[k] || (off ? '' : m.error);
    return (
      <div className={`pf-row${off ? ' off' : ''}`} role="listitem" key={k}>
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
            <button
              className="btn secondary sm"
              aria-label={`打开 ${m.port}`}
              disabled={busy === k || !online}
              onClick={() =>
                void reach(m, (at) => {
                  void window.rift.openExternal(portAddress(at));
                })
              }
            >
              {busy === k ? '连接中' : '打开'}
            </button>
            <button
              className="ibtn icon"
              aria-label={copied === k ? '已复制' : `复制 ${m.port} 的地址`}
              title={copied === k ? '已复制' : '复制地址'}
              onClick={() => void copy(m)}
            >
              <Icon name={copied === k ? 'check' : 'copy'} />
            </button>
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
        </div>
        {maps.length >= MAX_PORTS && (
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
            </div>
          ) : (
            groups.length === 0 && (
              <div className="pf-e">
                <b>现在没有转发</b>
                <p>
                  点开别的设备上的 localhost
                  网址时，会自动接到这台电脑上，列在这里。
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
