import type { Block } from './state';
import type { TaskSearchHit } from './types';

export type Segment = { text: string; mark: boolean };

// highlight splits text around every occurrence of q, ignoring case.
export function highlight(text: string, q: string): Segment[] {
  const needle = q.trim().toLowerCase();
  if (!needle) return text ? [{ text, mark: false }] : [];
  const hay = text.toLowerCase();
  const out: Segment[] = [];
  let at = 0;
  for (;;) {
    const i = hay.indexOf(needle, at);
    if (i < 0) break;
    if (i > at) out.push({ text: text.slice(at, i), mark: false });
    out.push({ text: text.slice(i, i + needle.length), mark: true });
    at = i + needle.length;
  }
  if (at < text.length) out.push({ text: text.slice(at), mark: false });
  return out;
}

// asked says which devices to search: those that are online, for a project those it is on. away are those of them that
// cannot be asked now, so that finding nothing is not taken for there being nothing.
export function asked(
  devices: { id: string; online: boolean }[],
  places: { device: string }[] | null,
): { ask: string[]; away: string[] } {
  const online = devices.filter((d) => d.online).map((d) => d.id);
  if (!places)
    return {
      ask: online,
      away: devices.filter((d) => !d.online).map((d) => d.id),
    };
  const on = [...new Set(places.map((p) => p.device))];
  return {
    ask: online.filter((id) => on.includes(id)),
    away: on.filter((id) => !online.includes(id)),
  };
}

export type DeviceResult = { hits?: TaskSearchHit[]; error?: string };
export type SearchRow = { device: string; hit: TaskSearchHit };

// merge lists hits device by device in the given order, and the devices whose search failed.
export function merge(
  order: string[],
  byDevice: Record<string, DeviceResult | undefined>,
): { rows: SearchRow[]; failed: { device: string; error: string }[] } {
  const rows: SearchRow[] = [];
  const failed: { device: string; error: string }[] = [];
  for (const device of order) {
    const r = byDevice[device];
    if (r?.error) failed.push({ device, error: r.error });
    for (const hit of r?.hits ?? []) rows.push({ device, hit });
  }
  return { rows, failed };
}

// jumpTarget picks the message a search hit at seq lands on. An answer's block is keyed by its first
// streamed chunk, before the assistant_text the index points at, so it is the last user message or
// answer starting at or before seq.
export function jumpTarget(blocks: Block[], seq: number): string | null {
  let key: string | null = null;
  for (const b of blocks) {
    if (b.kind !== 'user' && b.kind !== 'say' && b.kind !== 'answer') continue;
    if (Number(b.key) > seq) break;
    key = b.key;
  }
  return key;
}
