import { useLocalSearchParams } from 'expo-router';
import { useState } from 'react';

import { TaskList } from '@/components/task-list';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';

export default function ArchivedScreen() {
  const { device } = useLocalSearchParams<{ device?: string }>();
  const [only, setOnly] = useState(device);
  return (
    <Page>
      <PageHead title="已归档" back={{ go: goBack }} />
      <TaskList archived only={only} onOnly={setOnly} />
    </Page>
  );
}
