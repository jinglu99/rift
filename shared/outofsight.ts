import type { Boards } from './board';
import { ownMachines } from './devices';
import type { Device } from './types';

// What is not on the screen because a device cannot be asked is said to be out of sight, with the device and the reason,
// never to be nothing or deleted (decision 0262).

const OFFLINE = '现在离线';

const names = (list: string[]) => list.map((n) => `「${n}」`).join('、');

// whyAway is why a device that is not online cannot be asked. Of what it says itself only a version that does not fit is
// for the user.
const whyAway = (d: Device) => (d.error?.includes('版本') ? d.error : OFFLINE);

const nameOf = (d: Device) => d.info.name || d.info.device_id;

// perReason puts devices with the same reason into one line.
function perReason(
  list: { name: string; why: string }[],
  line: (who: string, why: string) => string,
): string[] {
  const by = new Map<string, string[]>();
  for (const { name, why } of list) by.set(why, [...(by.get(why) ?? []), name]);
  return [...by].map(([why, who]) => line(names(who), why));
}

export const UNLISTED = '还没连上服务端，看不到其他设备上的';

// boardNotes say what the board does not show, or shows as it was: failed are the devices whose board could not be read,
// and unlisted is that rift-server was not reached, so that there may be other devices.
export function boardNotes(p: {
  devices: Device[];
  boards: Boards;
  failed: Record<string, string>;
  unlisted: boolean;
}): string[] {
  const out: { name: string; why: string; kept: boolean }[] = [];
  for (const d of ownMachines(p.devices)) {
    if (d.local) continue;
    const id = d.info.device_id;
    // How it was then is on the board, which says so (boardaway.ts).
    if (!d.online && p.boards[id]?.off) continue;
    const why = d.online ? p.failed[id] : whyAway(d);
    if (why) out.push({ name: nameOf(d), why, kept: !!p.boards[id] });
  }
  return [
    ...perReason(
      out.filter((x) => !x.kept),
      (who, why) => `看不到${who}上的事：${why}`,
    ),
    ...perReason(
      out.filter((x) => x.kept),
      (who, why) => `${who}上的事可能不是最新：${why}`,
    ),
    ...(p.unlisted && !p.devices.some((d) => !d.local)
      ? [`${UNLISTED}事`]
      : []),
  ];
}

// tasksAway says of the devices that are off and have no task in the list that theirs are not to be seen.
export function tasksAway(
  devices: Device[],
  tasks: { device: string }[],
  only?: string,
): string[] {
  const off = ownMachines(devices).filter(
    (d) =>
      !d.local &&
      !d.online &&
      (only === undefined || only === d.info.device_id) &&
      !tasks.some((t) => t.device === d.info.device_id),
  );
  return perReason(
    off.map((d) => ({ name: nameOf(d), why: whyAway(d) })),
    (who, why) => `看不到${who}上的任务：${why}`,
  );
}

// Look is what a client knows of who can have a task.
export type Look = {
  gone: Record<string, true>;
  heard: Record<string, true>;
  // The devices tasks can be on.
  order: string[];
  online: (device: string) => boolean;
  deviceName: (device: string) => string;
};

// missing says of a task that is not in the list whether it is deleted: only when that was told, or every device has
// answered. what is what it is called there.
export function missing(what: string, id: string, look: Look): string {
  if (Object.keys(look.gone).some((k) => k === id || k.endsWith(`/${id}`)))
    return `${what}已经删除`;
  const off = look.order.filter((d) => !look.online(d));
  if (off.length)
    return `${names(off.map(look.deviceName))}${OFFLINE}，看不到${what}`;
  const silent = look.order.filter((d) => !look.heard[d]);
  if (silent.length)
    return `${names(silent.map(look.deviceName))}还没有回应，看不到${what}`;
  return `找不到${what}，可能已经删除`;
}
