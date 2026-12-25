import { useLocalSearchParams } from 'expo-router';

import { ProxyPage } from '@/components/settings/proxy-page';

export default function ProxyScreen() {
  const { source } = useLocalSearchParams<{ source: string }>();
  return <ProxyPage key={source} source={source} />;
}
