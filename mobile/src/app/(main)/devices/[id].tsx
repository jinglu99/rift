import type { AgentKind } from '@shared/types';
import { useLocalSearchParams } from 'expo-router';

import { DeviceDetail } from '@/components/device-detail';

export default function DeviceScreen() {
  const { id, setup, need } = useLocalSearchParams<{
    id: string;
    setup?: AgentKind;
    need?: 'install' | 'login';
  }>();
  return <DeviceDetail key={id} id={id} setup={setup} need={need} />;
}
