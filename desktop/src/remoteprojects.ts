import type { Device, Project } from '../../shared/types';

// projectsToLoad lists other online devices whose projects should be asked for again: never received, or
// received empty. A device that has just joined may not be reachable yet, or may get its first project a moment later.
export function projectsToLoad(
  devices: Device[],
  projects: Record<string, Project[]>,
): string[] {
  return devices
    .filter((d) => d.online && !d.local)
    .map((d) => d.info.device_id)
    .filter((id) => !projects[id]?.length);
}
