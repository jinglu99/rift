// Same limit riftd enforces; checking here only spares a round trip.
export const maxTitleLength = 100;

export type TitleCheck = { title: string } | { error: string };

export function checkTitle(raw: string): TitleCheck {
  const title = raw.trim();
  if (!title) return { error: '任务名称不能为空' };
  if ([...title].length > maxTitleLength)
    return { error: `任务名称最长 ${maxTitleLength} 个字` };
  return { title };
}

export type EditKey = 'save' | 'cancel' | null;

// While an input method is composing, Enter picks a candidate and Esc drops it; neither ends the edit.
export function editKey(key: string, composing: boolean): EditKey {
  if (composing) return null;
  if (key === 'Enter') return 'save';
  if (key === 'Escape') return 'cancel';
  return null;
}
