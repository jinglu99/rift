import { useCallback, useEffect, useState } from 'react';
import {
  knowsProxies,
  proxyDraft,
  type ProxyDraft,
  proxyExample,
  proxyHint,
  proxyModes,
  proxyProblem,
  proxySetting,
  proxySummary,
  proxyTooOld,
} from '../../shared/netproxy';
import type {
  Device,
  DeviceSettings,
  ProxySetting,
  ProxyTestResult,
} from '../../shared/types';
import { ownDevices } from './AgentSettings';
import { isWeb } from './platform';

// ProxyBook is how each of the user's own devices online reaches what models come from; '' is this device.
export type ProxyBook = {
  settings: Record<string, DeviceSettings | undefined>;
  // save resolves with why it failed, or ''.
  save: (
    devices: string[],
    source: string,
    set: ProxySetting,
  ) => Promise<string>;
};

export function useProxies(devices: Device[]): ProxyBook {
  const [settings, setSettings] = useState<ProxyBook['settings']>({});
  const online = ownDevices(devices)
    .filter((c) => c.d.online)
    .map((c) => c.id)
    .join('\n');
  const some = devices.length > 0;
  useEffect(() => {
    if (!some) return;
    let live = true;
    for (const id of online.split('\n'))
      void window.rift.deviceSettings(id).then((r) => {
        if (live && r.ok) setSettings((m) => ({ ...m, [id]: r.data }));
      });
    return () => {
      live = false;
    };
  }, [online, some]);
  const save = useCallback(
    async (ids: string[], source: string, set: ProxySetting) => {
      const failed = await Promise.all(
        ids.map(async (id) => {
          const r = await window.rift.setDeviceSettings(id, {
            proxies: { [source]: set },
          });
          if (r.ok) setSettings((m) => ({ ...m, [id]: r.data }));
          return r.ok ? '' : r.error;
        }),
      );
      return failed.find(Boolean) ?? '';
    },
    [],
  );
  return { settings, save };
}

// ProxyFields is the choice itself, also part of the form that adds a provider.
export function ProxyFields(props: {
  value: ProxyDraft;
  disabled?: boolean;
  // A password is kept for the address shown.
  kept?: boolean;
  onChange: (d: ProxyDraft) => void;
  onBlur?: () => void;
}) {
  const { value: d } = props;
  return (
    <>
      <div>
        <div className="pv-seg" role="radiogroup" aria-label="代理">
          {proxyModes.map(([mode, label]) => (
            <button
              key={mode}
              type="button"
              role="radio"
              aria-checked={d.mode === mode}
              className={d.mode === mode ? 'on' : ''}
              disabled={props.disabled}
              onClick={() => props.onChange({ ...d, mode })}
            >
              {label}
            </button>
          ))}
        </div>
      </div>
      {d.mode === 'custom' && (
        <input
          className="pv-fi mono"
          aria-label="代理地址"
          value={d.url}
          disabled={props.disabled}
          spellCheck={false}
          autoComplete="off"
          placeholder={proxyExample}
          onChange={(e) => props.onChange({ ...d, url: e.target.value })}
          onBlur={props.onBlur}
        />
      )}
      <div className="pv-help">
        {proxyHint[d.mode]}
        {d.mode === 'custom' &&
          (props.kept
            ? '密码已保存，地址不变就不用再填。'
            : '支持 http、https、socks5；要密码就写成 http://用户名:密码@地址:端口，密码只存在用它的设备上。')}
      </div>
    </>
  );
}

// ProxyRow is the proxy of one source of models: a line saying what it is on each device, which opens to change it on
// one or more of them (decision 0202).
export function ProxyRow(props: {
  // A provider ID, or an agent's own account.
  source: string;
  // The user's own devices online that send requests to it.
  devices: Device[];
  book: ProxyBook;
  note?: string;
  test: (device: string, set: ProxySetting) => Promise<ProxyTestResult>;
}) {
  const { source, book } = props;
  const at = ownDevices(props.devices).filter((c) => book.settings[c.id]);
  const list = at.filter((c) => knowsProxies(book.settings[c.id]));
  const [open, setOpen] = useState(false);
  if (at.length === 0) return null;
  const saved = (id: string) => book.settings[id]?.proxies?.[source];
  return (
    <>
      <div className="gr" aria-label="代理">
        代理
        <span className="v">
          {list.length > 0
            ? proxySummary(
                list.map((c) => ({ name: c.name, set: saved(c.id) })),
              )
            : proxyTooOld}
        </span>
        {list.length > 0 && (
          <button
            type="button"
            className="sbtn"
            aria-expanded={open}
            onClick={() => setOpen((v) => !v)}
          >
            {open ? '收起' : '设置'}
          </button>
        )}
      </div>
      {open && list.length > 0 && (
        <ProxyForm
          list={list}
          saved={saved}
          note={props.note}
          test={props.test}
          onSave={async (ids, set) => {
            const err = await book.save(ids, source, set);
            if (!err) setOpen(false);
            return err;
          }}
        />
      )}
    </>
  );
}

function ProxyForm(props: {
  list: ReturnType<typeof ownDevices>;
  saved: (device: string) => ProxySetting | undefined;
  note?: string;
  test: (device: string, set: ProxySetting) => Promise<ProxyTestResult>;
  onSave: (devices: string[], set: ProxySetting) => Promise<string>;
}) {
  const { list, saved } = props;
  const [device, setDevice] = useState(
    // The one that has something set is the likeliest to be changed.
    () => (list.find((c) => saved(c.id)) ?? list[0]).id,
  );
  const [d, setD] = useState(() => proxyDraft(saved(device)));
  const [also, setAlso] = useState<string[]>([]);
  const [busy, setBusy] = useState<'' | 'save' | 'test'>('');
  const [error, setError] = useState('');
  const [result, setResult] = useState<ProxyTestResult>();
  const now = saved(device);
  const change = (next: ProxyDraft) => {
    setD(next);
    setError('');
    setResult(undefined);
  };
  const go = async (what: 'save' | 'test') => {
    const bad = proxyProblem(d, isWeb());
    setError(bad);
    setResult(undefined);
    if (bad) return;
    setBusy(what);
    if (what === 'test') setResult(await props.test(device, proxySetting(d)));
    else setError(await props.onSave([device, ...also], proxySetting(d)));
    setBusy('');
  };
  const others = list.filter((c) => c.id !== device);
  return (
    <div className="gr stack px-form" role="group" aria-label="代理设置">
      {list.length > 1 && (
        <div className="pv-f">
          <span className="pv-lb">设备</span>
          <select
            className="pv-fi"
            aria-label="在哪台设备上"
            value={device}
            disabled={!!busy}
            onChange={(e) => {
              setDevice(e.target.value);
              setAlso([]);
              change(proxyDraft(saved(e.target.value)));
            }}
          >
            {list.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </div>
      )}
      <div className="pv-f">
        <span className="pv-lb">怎么连接</span>
        <ProxyFields
          value={d}
          disabled={!!busy}
          kept={now?.has_password && now.url === d.url.trim()}
          onChange={change}
        />
        {props.note && <div className="pv-help">{props.note}</div>}
      </div>
      {others.length > 0 && (
        <div className="pv-f">
          <span className="pv-lb">同时用到</span>
          <div className="px-also">
            {others.map((c) => (
              <label key={c.id}>
                <input
                  type="checkbox"
                  checked={also.includes(c.id)}
                  disabled={!!busy}
                  onChange={(e) =>
                    setAlso((a) =>
                      e.target.checked
                        ? [...a, c.id]
                        : a.filter((x) => x !== c.id),
                    )
                  }
                />
                {c.name}
              </label>
            ))}
          </div>
          {also.length > 0 && now?.has_password && now.url === d.url.trim() && (
            <div className="pv-help">
              已保存的密码不会带到其他设备，要带过去请重新填写完整地址。
            </div>
          )}
        </div>
      )}
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      {result && (
        <span className={`pv-stat ${result.ok ? 'ok' : 'bad'}`} role="status">
          <i className="nd" />
          {result.ok
            ? `能连上 · ${((result.latency_ms ?? 0) / 1000).toFixed(1)} 秒`
            : result.message}
        </span>
      )}
      <div className="px-acts">
        <button
          type="button"
          className="btn primary"
          disabled={!!busy}
          onClick={() => void go('save')}
        >
          {busy === 'save' ? '保存中…' : '保存'}
        </button>
        <button
          type="button"
          className="btn secondary"
          disabled={!!busy}
          onClick={() => void go('test')}
        >
          {busy === 'test' ? '测试中…' : '测试'}
        </button>
      </div>
    </div>
  );
}
