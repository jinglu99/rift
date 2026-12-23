import { StatusBar } from 'expo-status-bar';
import { useState } from 'react';

import { TaskMenuProvider } from '@/components/task-menu';
import { RootStack } from '@/layout/root-stack';
import { nativeNode } from '@/rift/node';
import { RiftProvider } from '@/rift/session';
import { TasksProvider } from '@/rift/tasks';

export const unstable_settings = { anchor: '(main)' };

export default function RootLayout() {
  const [node] = useState(nativeNode);
  return (
    <RiftProvider node={node}>
      <TasksProvider>
        <TaskMenuProvider>
          <StatusBar style="auto" />
          <RootStack />
        </TaskMenuProvider>
      </TasksProvider>
    </RiftProvider>
  );
}
