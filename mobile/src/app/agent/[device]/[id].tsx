import { useLocalSearchParams } from 'expo-router';

import { AgentDetail } from '@/components/agent-detail';

export default function AgentScreen() {
  const { device, id, path } = useLocalSearchParams<{
    device: string;
    id: string;
    path: string;
  }>();
  return (
    <AgentDetail
      device={device}
      id={id}
      path={(path ?? '').split(',').filter(Boolean)}
    />
  );
}
