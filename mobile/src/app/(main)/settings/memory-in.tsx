import { useLocalSearchParams } from 'expo-router';

import { MemoryInside } from '@/components/settings/memory-page';

export default function MemoryInsideScreen() {
  const { on, scope, memory, legacy, plan } = useLocalSearchParams<{
    on: string;
    scope?: string;
    memory?: string;
    legacy?: string;
    plan?: string;
  }>();
  return (
    <MemoryInside
      key={`${on} ${scope} ${memory}`}
      at={{ on, scope, memory, legacy: !!legacy, plan: !!plan }}
    />
  );
}
