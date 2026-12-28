// Spot is where the reader is in a conversation: at its end, going along with what comes in, or with the block key
// starting off below the top of what is in sight; off is negative when they are in the middle of it.
export type Spot = 'end' | { key: string; off: number };

// spotIn is where the reader is with top the uppermost they see: at the first of blocks that is not all above it.
export function spotIn(
  blocks: Iterable<{ key: string; top: number; bottom: number }>,
  top: number,
): Spot | undefined {
  for (const b of blocks)
    if (b.bottom > top) return { key: b.key, off: b.top - top };
}
