import { useLocalSearchParams } from 'expo-router';

import { TaskDetail } from '@/components/task-detail';

export default function TaskScreen() {
  const { device, id } = useLocalSearchParams<{ device: string; id: string }>();
  return <TaskDetail device={device} id={id} />;
}
