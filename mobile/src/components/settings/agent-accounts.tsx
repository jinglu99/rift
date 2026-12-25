import { agentAccounts, agentsAwayNote } from '@shared/devices';
import { agentName } from '@shared/format';
import type { AgentSetupAt } from '@shared/settingsnav';

import { Group, Note } from '@/components/setting-page';
import { AgentSetup } from '@/components/settings/agent-setup';
import { useTaskStore } from '@/rift/tasks';

// AgentAccounts is where each agent is signed in with its own account, the other source of models next to the providers
// the user adds (decision 0201).
export function AgentAccounts({ setup }: { setup?: AgentSetupAt }) {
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
        </Group>
      ))}
      {!accounts.length && !away.length && <Note>没有检查到 Agent。</Note>}
      {away.length > 0 && <Note>{agentsAwayNote(away)}</Note>}
    </>
  );
}
