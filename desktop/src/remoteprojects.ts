import type { Device, Project } from '../../shared/types';

// projectsToLoad lists other online devices whose projects should be asked for again: never received from the device
// itself, or received empty. A device that has just joined may not be reachable yet, or may get its first project a
// moment later.
export function projectsToLoad(
  devices: Device[],
  projects: Record<string, Project[]>,
  received: ReadonlySet<string>,
): string[] {
  return devices
    .filter((d) => d.online && !d.local)
    .map((d) => d.info.device_id)
    .filter((id) => !received.has(id) || !projects[id]?.length);
}
