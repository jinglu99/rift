import { useLocalSearchParams } from 'expo-router';

import { NewTask } from '@/components/new-task';

export default function NewTaskScreen() {
  const { device, dir } = useLocalSearchParams<{
    device?: string;
    dir?: string;
  }>();
  return <NewTask device={device} dir={dir} />;
}
