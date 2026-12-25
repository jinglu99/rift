import type { AgentSetupAt } from '@shared/settingsnav';
import { useLocalSearchParams } from 'expo-router';

import { ProvidersPage } from '@/components/settings/providers-page';

export default function ProvidersScreen() {
  const { device, agent, need } = useLocalSearchParams<Partial<AgentSetupAt>>();
  return (
    <ProvidersPage
      setup={device && agent && need ? { device, agent, need } : undefined}
    />
  );
}
