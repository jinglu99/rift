import { useLocalSearchParams } from 'expo-router';

import { RulesPage } from '@/components/settings/rules-page';

export default function ProjectRulesScreen() {
  const { device, path } = useLocalSearchParams<{
    device: string;
    path: string;
  }>();
  return <RulesPage key={`${device} ${path}`} device={device} path={path} />;
}
