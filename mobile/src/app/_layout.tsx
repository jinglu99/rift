import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { useState } from 'react';

import { TaskMenuProvider } from '@/components/task-menu';
import { nativeNode } from '@/rift/node';
import { RiftProvider } from '@/rift/session';
import { TasksProvider } from '@/rift/tasks';

export default function RootLayout() {
  const [node] = useState(nativeNode);
  return (
    <RiftProvider node={node}>
      <TasksProvider>
        <TaskMenuProvider>
          <StatusBar style="auto" />
          <Stack screenOptions={{ headerShown: false }} />
        </TaskMenuProvider>
      </TasksProvider>
    </RiftProvider>
  );
}
