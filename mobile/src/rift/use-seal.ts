import type { Quote } from '@shared/quote';
import { agentCalled } from '@shared/quotepick';
import type { DeviceTask } from '@shared/state';
import { fileOf, wholeOf } from '@shared/wholechat';

import { useBosses } from '@/components/bosses';

import { useRiftClient } from './context';
import { copyOf, dropFile } from './files';
import { useTaskStore } from './tasks';

// useSeal is for the quotes of a message that is sent. upToNow has all of a conversation go as it is by now, as far as
// the phone knows it; seal then sends the full text of a long one ahead as a file, or says why that cannot be.
export function useSeal(
  here: DeviceTask,
  // How a task stands that the message is about, or what is in a project group.
  workNow: (q: Quote) => Quote,
) {
  const client = useRiftClient();
  const { state } = useTaskStore();
  const bosses = useBosses();
  const upToNow = (q: Quote): Quote => {
    if (q.kind === 'work' || q.kind === 'project') return workNow(q);
    const t =
      q.kind === 'chat' && !q.file
        ? Object.values(state.tasks).find((x) => x.id === q.task)
        : undefined;
    if (!t || !state.complete[t.key]) return q;
    return wholeOf(
      state.events[t.key] ?? [],
      agentCalled(t, bosses),
      { title: t.title, task: t.id },
      new Date(),
    );
  };
  const seal = async (q: Quote): Promise<Quote | string> => {
    const { raw, ...rest } = q;
    if (!raw) return rest;
    if (!client) return '现在连不上那台设备';
    let uri = '';
    try {
      const file = copyOf(
        fileOf(rest.chat ?? ''),
        'text/markdown',
        new TextEncoder().encode(raw),
      );
      uri = file.uri;
      const ref = await client.upload(here.device, here.id, file);
      return { ...rest, file: ref.id };
    } catch (e) {
      return `「${rest.chat}」的原文没能带上：${e instanceof Error ? e.message : String(e)}`;
    } finally {
      if (uri) dropFile(uri);
    }
  };
  return { upToNow, seal };
}
