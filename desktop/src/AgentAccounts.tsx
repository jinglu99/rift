import { agentAccounts, agentsAwayNote } from '../../shared/devices';
import { agentName } from '../../shared/format';
import { agentProxyNote, agentSource } from '../../shared/netproxy';
import type { AgentSetupAt } from '../../shared/settingsnav';
import type { Device } from '../../shared/types';
import { AgentSetup } from './AgentSetup';
import { type ProxyBook, ProxyRow } from './ProxyRow';

// AgentAccounts is where each agent is signed in with its own account, the other source of models next to the providers
// the user adds (decision 0201).
export function AgentAccounts(props: {
  devices: Device[];
  // An agent the user came to install or sign in.
  setup?: AgentSetupAt;
  proxies?: ProxyBook;
}) {
  const { devices, setup, proxies } = props;
  const { accounts, away } = agentAccounts(devices);
  return (
    <section aria-label="Agent 登录状态">
      <div className="gh">设备上登录的 Agent 账号</div>
      {accounts.map(({ kind, on }) => (
        <section
          key={kind}
          className="grp pv-card"
          aria-label={`${agentName[kind]} 账号`}
        >
          <div className="gr">
            <span className="pv-n">{agentName[kind]} 账号</span>
          </div>
          {on.map(({ d, a }) => {
            const device = d.local ? '' : d.info.device_id;
            const start =
              setup?.device === device && setup.agent === kind
                ? setup.need
                : undefined;
            return (
              <AgentSetup
                // Asked for from elsewhere, it starts over to do that.
                key={`${d.info.device_id} ${start ?? ''}`}
                device={device}
                name={d.local ? `${d.info.name}（本机）` : d.info.name}
                a={a}
                start={start}
              />
            );
          })}
          {proxies && (
            <ProxyRow
              source={agentSource(kind)}
              devices={on.map((x) => x.d)}
              book={proxies}
              note={agentProxyNote}
              test={async (device, proxy) => {
                const r = await window.rift.testProxy(device, {
                  source: agentSource(kind),
                  proxy,
                });
                return r.ok ? r.data : { ok: false, message: r.error };
              }}
            />
          )}
        </section>
      ))}
      {accounts.length === 0 && away.length === 0 && (
        <div className="gh-note">没有检查到 Agent。</div>
      )}
      {away.length > 0 && <div className="gh-note">{agentsAwayNote(away)}</div>}
    </section>
  );
}
