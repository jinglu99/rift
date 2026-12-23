import { useLocalSearchParams } from 'expo-router';

import { ProjectPage } from '@/components/settings/project-page';

export default function ProjectScreen() {
  const { device, path } = useLocalSearchParams<{
    device: string;
    path: string;
  }>();
  return <ProjectPage key={`${device} ${path}`} device={device} path={path} />;
}
