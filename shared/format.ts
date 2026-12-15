// relativeTime is the short timestamp shown in the sidebar.
export function relativeTime(iso: string, now: Date): string {
  const t = new Date(iso);
  const mins = Math.floor((now.getTime() - t.getTime()) / 60_000);
  if (mins < 1) return '刚刚';
  if (mins < 60) return `${mins} 分钟`;
  const sameDay = t.toDateString() === now.toDateString();
  const hm = `${String(t.getHours()).padStart(2, '0')}:${String(t.getMinutes()).padStart(2, '0')}`;
  return sameDay ? hm : `${t.getMonth() + 1}月${t.getDate()}日`;
}

export const agentName = {
  'claude-code': 'Claude Code',
  agy: 'Antigravity',
} as const;
export const agentShort = { 'claude-code': 'CC', agy: 'agy' } as const;
export const modeName = {
  ask: '每次询问',
  auto: '自动',
  all: '完全放行',
} as const;
