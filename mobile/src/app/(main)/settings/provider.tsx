import { useLocalSearchParams } from 'expo-router';

import { ProviderPage } from '@/components/settings/provider-page';

export default function ProviderScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  return <ProviderPage key={id} id={id} />;
}
