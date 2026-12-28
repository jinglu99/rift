import { StatusBar } from 'expo-status-bar';
import { useEffect, useState } from 'react';

import { TaskMenuProvider } from '@/components/task-menu';
import { RootStack } from '@/layout/root-stack';
import { DiffViewProvider } from '@/rift/diff-view';
import { loadLocal } from '@/rift/local';
import { nativeNode } from '@/rift/node';
import { RiftProvider } from '@/rift/session';
import { TasksProvider } from '@/rift/tasks';

export const unstable_settings = { anchor: '(main)' };

export default function RootLayout() {
  const [node] = useState(nativeNode);
  const [ready, setReady] = useState(false);
  useEffect(() => void loadLocal().then(() => setReady(true)), []);
  // What the user chose on this phone is there from the first page on; the splash screen stays that long.
  if (!ready) return null;
  return (
    <RiftProvider node={node}>
      <TasksProvider>
        <TaskMenuProvider>
          <DiffViewProvider>
            <StatusBar style="auto" />
            <RootStack />
          </DiffViewProvider>
        </TaskMenuProvider>
      </TasksProvider>
    </RiftProvider>
  );
}
