import { complete, matchCommands, shouldFetchCommands } from '@shared/slash';
import { routes } from '@shared/routes';
import type { AgentKind, SlashCommand } from '@shared/types';
import { useEffect, useRef, useState } from 'react';

import { useRiftClient } from './context';

// useCommands completes a "/" at the start of what is typed with the commands of the agent there. They are fetched
// ahead of the first "/", which can take the device seconds; one that cannot say leaves the text as it is.
export function useCommands(p: {
  device: string;
  agent: AgentKind;
  // '' for a new chat, which has no folder yet.
  workdir: string;
  ready: boolean;
  text: string;
}): { items: SlashCommand[]; complete(c: SlashCommand): string } {
  const { device, agent, workdir, ready, text } = p;
  const client = useRiftClient();
  const key = `${device}\n${agent}\n${workdir}`;
  const [got, setGot] = useState<{ key: string; list: SlashCommand[] }>();
  const [failed, setFailed] = useState<string>();
  const loading = useRef<string>(undefined);
  const typing = text.startsWith('/');
  useEffect(() => {
    if (
      !client ||
      !shouldFetchCommands({
        ready,
        key,
        typing,
        have: got?.key,
        loading: loading.current,
        failed,
      })
    )
      return;
    loading.current = key;
    client.run<SlashCommand[]>(routes.commands(device, agent, workdir)).then(
      (list) => {
        if (loading.current !== key) return;
        loading.current = undefined;
        setGot({ key, list });
      },
      () => {
        if (loading.current !== key) return;
        loading.current = undefined;
        setFailed(key);
      },
    );
  }, [client, ready, key, typing, failed, got, device, agent, workdir]);
  return {
    items:
      typing && got?.key === key ? (matchCommands(got.list, text) ?? []) : [],
    complete,
  };
}
