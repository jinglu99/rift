import { useLocalSearchParams } from 'expo-router';

import { ThingPage } from '@/components/thing-page';

export default function ThingScreen() {
  const { device, id } = useLocalSearchParams<{ device: string; id: string }>();
  return <ThingPage key={`${device}/${id}`} device={device} id={id} />;
}
