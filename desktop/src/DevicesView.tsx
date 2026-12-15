import { useState } from 'react';
import {
  agentLabel,
  agentStatus,
  deviceSubtitle,
  meters,
  sortDevices,
  summary,
} from '../../shared/devices';
import { Icon } from './Icon';
import { qrPath } from './qr';
import type { Device, JoinCommandResponse } from '../../shared/types';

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
          在那台设备的终端里运行下面这条命令，它会装好
          riftd、加入并在后台常驻（24 小时内有效，只能用一次）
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
          如果是 Linux
          服务器，按命令最后的提示再运行一条命令，让它在没人登录时也一直运行
        </li>
        <li>它会自动出现在这里，并检查装好的 Agent</li>
      </ol>
    </section>
  );
}

function AddPhone({
  join,
  onRequest,
  onCopy,
}: {
  join: Join;
  onRequest: () => void;
  onCopy: (text: string) => void;
}) {
  const link = join.state === 'ready' ? (join.cmd.link ?? '') : '';
  const qr = link ? qrPath(link) : null;
  return (
    <section className="dcard join" aria-label="添加手机">
      <div className="dch">
        <Icon name="plus" size={16} />
        <span className="n">添加手机</span>
      </div>
      <p className="dsub">
        安卓手机装好 Rift App 后扫这个码，就能在手机上用你所有的设备。24
        小时内有效，只能用一次。
      </p>
      {qr ? (
        <>
          <svg
            className="qr"
            role="img"
            aria-label="手机加入二维码"
            viewBox={`-4 -4 ${qr.size + 8} ${qr.size + 8}`}
            shapeRendering="crispEdges"
          >
            <rect x={-4} y={-4} width={qr.size + 8} height={qr.size + 8} />
            <path d={qr.d} />
          </svg>
          <div className="cmd">
            <span className="mono">{link}</span>
            <button className="btn ghost" onClick={() => onCopy(link)}>
              {join.state === 'ready' && join.copied ? '已复制' : '复制'}
            </button>
          </div>
        </>
      ) : (
        <div className="acts">
          <button
            className="btn secondary"
            disabled={join.state === 'loading'}
            onClick={onRequest}
          >
            生成手机二维码
          </button>
        </div>
      )}
      {join.state === 'error' && (
        <div className="form-err" role="alert">
          {join.message}
        </div>
      )}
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
  const [phone, setPhone] = useState<Join>({ state: 'idle' });
  const list = sortDevices(devices);

  const ask = async (
    kind: 'client' | undefined,
    set: (j: Join | ((j: Join) => Join)) => void,
  ) => {
    set({ state: 'loading' });
    const r = await window.rift.joinCommand(kind);
    if (r.ok) set({ state: 'ready', cmd: r.data, copied: false });
    else
      set({
        state: 'error',
        message:
          r.status === 409
            ? '这台设备还没有加入 Rift，先在终端运行管理员给你的加入命令，再从这里添加其他设备。'
            : `${kind ? '没能生成手机二维码' : '没能生成加入命令'}：${r.error}`,
      });
  };
  const request = () => ask(undefined, setJoin);
  const copyTo =
    (set: (j: Join | ((j: Join) => Join)) => void) => async (text: string) => {
      await window.rift.copy(text);
      set((j) => (j.state === 'ready' ? { ...j, copied: true } : j));
    };
  const copy = copyTo(setJoin);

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
          <AddPhone
            join={phone}
            onRequest={() => void ask('client', setPhone)}
            onCopy={(t) => void copyTo(setPhone)(t)}
          />
        </div>
      </div>
    </main>
  );
}
