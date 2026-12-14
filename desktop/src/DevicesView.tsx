import { useState } from 'react';
import {
  agentLabel,
  agentStatus,
  deviceSubtitle,
  meters,
  sortDevices,
  summary,
} from './devices';
import { Icon } from './Icon';
import type { Device, JoinCommandResponse } from './types';

function DeviceCard({ d, now }: { d: Device; now: Date }) {
  const icon = d.info.platform.startsWith('linux') ? 'server' : 'laptop';
  return (
    <section
      className={`dcard${d.online ? '' : ' off'}`}
      aria-label={d.info.name || d.info.device_id}
    >
      <div className="dch">
        <Icon name={icon} size={16} />
        <span className="n">{d.info.name || d.info.device_id}</span>
        <i className={`nd${d.online ? '' : ' off'}`} />
      </div>
      <div className="dsub">{deviceSubtitle(d, now)}</div>
      {d.online && (
        <>
          <div className="meters">
            {meters(d).map((m) => (
              <div key={m.label}>
                <div className="ml">
                  {m.label}
                  <b>{m.value}</b>
                </div>
                <div className="barm">
                  <i
                    className={m.hot ? 'hot' : ''}
                    style={{ width: `${m.percent}%` }}
                  />
                </div>
              </div>
            ))}
          </div>
          {(d.info.agents ?? []).length > 0 && (
            <div className="ags">
              {(d.info.agents ?? []).map((a) => {
                const st = agentStatus(a);
                return (
                  <div className="ag" key={a.kind}>
                    {agentLabel(a)}
                    {a.version && <span className="v">{a.version}</span>}
                    <span className={st.warn ? 'warn' : 'ok'}>{st.text}</span>
                  </div>
                );
              })}
            </div>
          )}
        </>
      )}
    </section>
  );
}

type Join =
  | { state: 'idle' }
  | { state: 'loading' }
  | { state: 'ready'; cmd: JoinCommandResponse; copied: boolean }
  | { state: 'error'; message: string };

function AddDevice({
  join,
  onRequest,
  onCopy,
}: {
  join: Join;
  onRequest: () => void;
  onCopy: (text: string) => void;
}) {
  return (
    <section className="dcard join" aria-label="添加设备">
      <div className="dch">
        <Icon name="plus" size={16} />
        <span className="n">添加设备</span>
      </div>
      <ol className="steps">
        <li>
          在那台设备上装好 riftd，然后运行下面这条命令加入（24
          小时内有效，只能用一次）
          {join.state === 'ready' ? (
            <div className="cmd">
              <span className="mono">{join.cmd.command}</span>
              <button
                className="btn ghost"
                onClick={() => onCopy(join.cmd.command)}
              >
                {join.copied ? '已复制' : '复制'}
              </button>
            </div>
          ) : (
            <div className="acts">
              <button
                className="btn secondary"
                disabled={join.state === 'loading'}
                onClick={onRequest}
              >
                生成加入命令
              </button>
            </div>
          )}
          {join.state === 'error' && (
            <div className="form-err" role="alert">
              {join.message}
            </div>
          )}
        </li>
        <li>
          加入后按 Ctrl-C 停掉它，运行
          <span className="mono"> riftd service install </span>
          让它在后台常驻
        </li>
        <li>它会自动出现在这里，并检查装好的 Agent</li>
      </ol>
    </section>
  );
}

export function DevicesView({
  devices,
  now,
}: {
  devices: Device[];
  now: Date;
}) {
  const [join, setJoin] = useState<Join>({ state: 'idle' });
  const list = sortDevices(devices);

  const request = async () => {
    setJoin({ state: 'loading' });
    const r = await window.rift.joinCommand();
    if (r.ok) setJoin({ state: 'ready', cmd: r.data, copied: false });
    else
      setJoin({
        state: 'error',
        message:
          r.status === 409
            ? '这台设备还没有加入 Rift，先在终端用 riftd up --join 加入，再从这里添加其他设备。'
            : `没能生成加入命令：${r.error}`,
      });
  };
  const copy = async (text: string) => {
    await window.rift.copy(text);
    setJoin((j) => (j.state === 'ready' ? { ...j, copied: true } : j));
  };

  return (
    <main className="main">
      <div className="head">
        <span className="title">设备</span>
        <span className="route">{summary(list)}</span>
        <span className="grow" />
        <button className="hbtn" onClick={() => void request()}>
          <Icon name="plus" size={14} />
          添加设备
        </button>
      </div>
      <div className="dbody">
        <div className="dgrid">
          {list.map((d) => (
            <DeviceCard key={d.info.device_id || 'local'} d={d} now={now} />
          ))}
          <AddDevice
            join={join}
            onRequest={() => void request()}
            onCopy={(t) => void copy(t)}
          />
        </div>
      </div>
    </main>
  );
}
