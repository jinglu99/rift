import { agentAccounts, agentsAwayNote } from '@shared/devices';
import { agentName } from '@shared/format';
import { agentSource } from '@shared/netproxy';
import type { AgentSetupAt } from '@shared/settingsnav';
import type { DeviceSettings } from '@shared/types';

import { Group, Note } from '@/components/setting-page';
import { AgentSetup } from '@/components/settings/agent-setup';
import { ProxyEntry } from '@/components/settings/proxy-entry';
import { useTaskStore } from '@/rift/tasks';

// AgentAccounts is where each agent is signed in with its own account, the other source of models next to the providers
// the user adds (decision 0201).
export function AgentAccounts({
  setup,
  settings,
}: {
  setup?: AgentSetupAt;
  // Of each device that has answered, for its proxies.
  settings: Record<string, DeviceSettings | undefined>;
}) {
  const { devices } = useTaskStore();
  if (devices === null) return <Note>正在读取设备…</Note>;
  const { accounts, away } = agentAccounts(devices);
  return (
    <>
      {accounts.map(({ kind, on }) => (
        <Group key={kind} title={`${agentName[kind]} 账号`}>
          {on.map(({ d, a }) => (
            <AgentSetup
              key={d.info.device_id}
              device={d.info.device_id}
              label={d.info.name || d.info.device_id}
              a={a}
              start={
                setup?.device === d.info.device_id && setup.agent === kind
                  ? setup.need
                  : undefined
              }
            />
          ))}
          <ProxyEntry
            source={agentSource(kind)}
            devices={on.map((x) => x.d)}
            settings={settings}
          />
        </Group>
      ))}
      {!accounts.length && !away.length && <Note>没有检查到 Agent。</Note>}
      {away.length > 0 && <Note>{agentsAwayNote(away)}</Note>}
    </>
  );
}
