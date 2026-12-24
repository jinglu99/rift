import { useCallback, useEffect, useState } from 'react';
import { portError, untilText } from '../../shared/portgrants';
import type { PortGrant, PortGrants as Grants } from '../../shared/types';
import { Icon } from './Icon';
import { openHere } from './panels/remotepage';
import { isWeb } from './platform';
import type { Reply } from './riftd';

// useGrants reads which pages of a device are open to whom; old devices have none.
function useGrants(device: string) {
  const [data, setData] = useState<Grants | null>(null);
  const [error, setError] = useState('');
  const take = useCallback((r: Reply<Grants>) => {
    if (r.ok) setData(r.data);
    return r.ok;
  }, []);
  useEffect(() => {
    let live = true;
    const read = () =>
      void window.rift.portGrants(device).then((r) => live && take(r));
    read();
    // Whoever the device was just shared with, or no longer is, shows up by itself.
    const again = window.setInterval(read, 5_000);
    return () => {
      live = false;
      window.clearInterval(again);
    };
  }, [device, take]);
  return { data, error, setError, take };
}

// OpenedPages is for the device's owner: which of its pages people it is shared with may open (decision 0169).
export function OpenedPages(props: { device: string; port?: number }) {
  const { device } = props;
  const { data, error, setError, take } = useGrants(device);
  const [port, setPort] = useState(props.port ? String(props.port) : '');
  const [user, setUser] = useState('');
  useEffect(() => {
    if (props.port) setPort(String(props.port));
  }, [props.port]);
  // Not the owner, or a device too old for this.
  if (!data?.people) return null;
  const who = user || data.people[0]?.user_id || '';
  const open = async () => {
    const bad = portError(port);
    if (bad) return setError(bad);
    const r = await window.rift.putPortGrant(device, {
      port: Number(port),
      user_id: who,
    });
    if (!r.ok) return setError(r.error);
    take(r);
    if (!props.port) setPort('');
  };
  return (
    <>
      {data.grants.map((g) => (
        <div className="gr" key={`${g.port} ${g.user_id}`}>
          <Icon name="globe" size={16} />
          <div className="pv-dev">
            <span className="pv-dn">
              localhost:{g.port} 开放给 {g.user_name}
            </span>
            <span className="pv-dm">{untilText(g.expires_at, new Date())}</span>
          </div>
          <span className="grow" />
          <button
            className="btn ghost sm"
            aria-label={`收回 ${g.user_name} 的 ${g.port}`}
            onClick={() =>
              void window.rift
                .removePortGrant(device, g.port, g.user_id)
                .then((r) => take(r) || setError(r.ok ? '' : r.error))
            }
          >
            收回
          </button>
        </div>
      ))}
      {data.people.length > 0 ? (
        <form
          className="gr pg-form"
          aria-label="开放网页"
          onSubmit={(e) => {
            e.preventDefault();
            void open();
          }}
        >
          <span className="pv-dn">把端口</span>
          <input
            className="pg-port"
            aria-label="端口"
            inputMode="numeric"
            placeholder="3000"
            value={port}
            onChange={(e) => {
              setPort(e.target.value);
              setError('');
            }}
          />
          <span className="pv-dn">开放给</span>
          <select
            aria-label="开放给谁"
            value={who}
            onChange={(e) => setUser(e.target.value)}
          >
            {data.people.map((p) => (
              <option key={p.user_id} value={p.user_id}>
                {p.name}
              </option>
            ))}
          </select>
          <button className="btn secondary sm" type="submit" disabled={!port}>
            开放
          </button>
          <span className="pv-dm pg-note">
            24 小时后自动收回。只认端口：期间换成别的服务，对方也能看到。
          </span>
        </form>
      ) : (
        props.port !== undefined && (
          <div className="gr pv-dm">先把这台设备分享给别人，才能开放网页。</div>
        )
      )}
      {error && (
        <div className="gr form-err" role="alert">
          {error}
        </div>
      )}
    </>
  );
}

// PagesForMe lists what the owner of a shared device opened to this user.
export function PagesForMe({ device }: { device: string }) {
  const { data, error, setError } = useGrants(device);
  const open = async (g: PortGrant) => {
    const url = `http://localhost:${g.port}/`;
    setError('');
    if (isWeb())
      return setError((await window.rift.openPreview?.(device, url)) ?? '');
    const r = await openHere(window.rift.openPort, device, url);
    if (r.ok) await window.rift.openExternal(r.url);
    else setError(r.error);
  };
  if (!data?.grants.length && !error) return null;
  return (
    <section className="dblk" aria-label="开放给你的网页">
      <h2>开放给你的网页</h2>
      <div className="grp">
        {data?.grants.map((g) => (
          <div className="gr" key={g.port}>
            <Icon name="globe" size={16} />
            <div className="pv-dev">
              <span className="pv-dn">localhost:{g.port}</span>
              <span className="pv-dm">
                {untilText(g.expires_at, new Date())}
              </span>
            </div>
            <span className="grow" />
            <button
              className="btn secondary sm"
              aria-label={`打开 ${g.port}`}
              onClick={() => void open(g)}
            >
              打开
            </button>
          </div>
        ))}
        {error && (
          <div className="gr form-err" role="alert">
            {error}
          </div>
        )}
      </div>
      {isWeb() && (
        <p className="dblk-hint">由服务端转发，服务端能看到网页内容。</p>
      )}
    </section>
  );
}
