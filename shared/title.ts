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
