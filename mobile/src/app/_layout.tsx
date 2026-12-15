import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { useState } from 'react';

import { nativeNode } from '@/rift/node';
import { RiftProvider } from '@/rift/session';

export default function RootLayout() {
  const [node] = useState(nativeNode);
  return (
    <RiftProvider node={node}>
      <StatusBar style="auto" />
      <Stack screenOptions={{ headerShown: false }} />
    </RiftProvider>
  );
}
