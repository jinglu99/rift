import type { Quote } from '@shared/quote';
import { agentCalled } from '@shared/quotepick';
import type { DeviceTask } from '@shared/state';
import { fileOf, MAX_WHOLE_BYTES, TOO_LONG, wholeOf } from '@shared/wholechat';

import { useBosses } from '@/components/bosses';

import { useRiftClient } from './context';
import { copyOf, dropFile } from './files';
import { useTaskStore } from './tasks';

// useSeal makes a quote what is sent of it, or says why that cannot be. All of a conversation goes as it is by now, as
// far as the phone knows it, and the full text of a long one ahead as a file.
export function useSeal(here: DeviceTask) {
  const client = useRiftClient();
  const { state } = useTaskStore();
  const bosses = useBosses();
  const upToNow = (q: Quote): Quote => {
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
  return async (q: Quote): Promise<Quote | string> => {
    const { raw, ...rest } = upToNow(q);
    if (!raw) return rest;
    const bytes = new TextEncoder().encode(raw);
    if (bytes.length > MAX_WHOLE_BYTES) return TOO_LONG;
    if (!client) return '现在连不上那台设备';
    let uri = '';
    try {
      const file = copyOf(fileOf(rest.chat ?? ''), 'text/markdown', bytes);
      uri = file.uri;
      const ref = await client.upload(here.device, here.id, file);
      return { ...rest, file: ref.id };
    } catch (e) {
      return `「${rest.chat}」的原文没能带上：${e instanceof Error ? e.message : String(e)}`;
    } finally {
      if (uri) dropFile(uri);
    }
  };
}
