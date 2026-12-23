import type { AgentKind } from '@shared/types';
import { useLocalSearchParams } from 'expo-router';

import { AgentsPage } from '@/components/settings/agents-page';

export default function AgentsScreen() {
  const { agent, device } = useLocalSearchParams<{
    agent?: AgentKind;
    device?: string;
  }>();
  return <AgentsPage agent={agent} device={device} />;
}
