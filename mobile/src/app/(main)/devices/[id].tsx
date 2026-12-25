import { useLocalSearchParams } from 'expo-router';

import { DeviceDetail } from '@/components/device-detail';

export default function DeviceScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  return <DeviceDetail key={id} id={id} />;
}
