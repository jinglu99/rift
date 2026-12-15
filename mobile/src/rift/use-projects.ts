import type { Device, Project } from '@shared/types';
import { useCallback, useEffect, useState } from 'react';

import type { RiftClient } from './client';

export type Projects = {
  projects: Record<string, Project[] | undefined>;
  reload(device: string): void;
};

// Reads the projects of every online device when it comes online; a device whose riftd cannot
// list them (older version, an error) keeps none, so its directories show by name.
export function useProjects(
  client: RiftClient | null,
  devices: Device[] | null,
): Projects {
  const [projects, setProjects] = useState<
    Record<string, Project[] | undefined>
  >({});
  const reload = useCallback(
    (device: string) => {
      if (!client) return;
      client.projects(device).then(
        (list) => setProjects((p) => ({ ...p, [device]: list })),
        () => setProjects((p) => ({ ...p, [device]: undefined })),
      );
    },
    [client],
  );
  const online = (devices ?? [])
    .filter((d) => d.online && !d.local)
    .map((d) => d.info.device_id)
    .sort()
    .join(',');
  useEffect(() => {
    if (online) for (const id of online.split(',')) reload(id);
  }, [online, reload]);
  return { projects, reload };
}
