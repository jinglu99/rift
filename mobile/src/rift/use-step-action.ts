import { useCallback, useState } from 'react';

import type { StepAction } from './client';
import { useTaskStore } from './tasks';

// useStepAction stops a step or moves it to the background, keeping why it failed to show.
export function useStepAction(device: string, id: string) {
  const { stepAction } = useTaskStore();
  const [notice, setNotice] = useState('');
  const run = useCallback(
    async (toolUseId: string, action: StepAction) => {
      setNotice('');
      const err = await stepAction(device, id, toolUseId, action);
      if (err)
        setNotice(`${action === 'stop' ? '没能终止' : '没能转到后台'}：${err}`);
    },
    [stepAction, device, id],
  );
  return { notice, run };
}
