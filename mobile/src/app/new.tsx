import { useLocalSearchParams } from 'expo-router';

import { NewTask } from '@/components/new-task';

export default function NewTaskScreen() {
  const { device } = useLocalSearchParams<{ device?: string }>();
  return <NewTask device={device} />;
}
