import { useLocalSearchParams } from 'expo-router';

import { MemoryPage } from '@/components/settings/memory-page';

export default function MemoryScreen() {
  const { on } = useLocalSearchParams<{ on?: string }>();
  return <MemoryPage on={on} />;
}
