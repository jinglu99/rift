// fitting is which devices, by index, have room in the row above the list; the picked one always has.
export function fitting(o: {
  room: number;
  gap: number;
  // How wide "全部" and "…" are.
  all: number;
  more: number;
  widths: number[];
  // The index of the picked device, -1 for none.
  picked: number;
}): number[] {
  const width = (at: number[]) =>
    at.reduce((sum, i) => sum + o.gap + o.widths[i], o.all);
  const every = o.widths.map((_, i) => i);
  if (width(every) <= o.room) return every;
  const shown = o.picked < 0 ? [] : [o.picked];
  for (const i of every) {
    if (i === o.picked) continue;
    if (width([...shown, i]) + o.gap + o.more > o.room) break;
    shown.push(i);
  }
  return shown.sort((a, b) => a - b);
}
