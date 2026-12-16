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

const pad = (n: number) => String(n).padStart(2, '0');

// clockTime is when a message was sent: the time today, then 昨天, then the date, with the year when it differs.
export function clockTime(iso: string, now: Date): string {
  const t = new Date(iso);
  if (!iso || Number.isNaN(t.getTime())) return '';
  const hm = `${pad(t.getHours())}:${pad(t.getMinutes())}`;
  if (t.toDateString() === now.toDateString()) return hm;
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  if (t.toDateString() === yesterday.toDateString()) return `昨天 ${hm}`;
  const md = `${t.getMonth() + 1}月${t.getDate()}日 ${hm}`;
  return t.getFullYear() === now.getFullYear()
    ? md
    : `${t.getFullYear()}年${md}`;
}

// fullTime is the exact time shown on hover.
export function fullTime(iso: string): string {
  const t = new Date(iso);
  if (!iso || Number.isNaN(t.getTime())) return '';
  return `${t.getFullYear()}年${t.getMonth() + 1}月${t.getDate()}日 ${pad(t.getHours())}:${pad(t.getMinutes())}:${pad(t.getSeconds())}`;
}

// duration is how long a turn ran, to the second under an hour and to the minute above.
export function duration(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s} 秒`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} 分 ${pad(s % 60)} 秒`;
  return `${Math.floor(m / 60)} 小时 ${pad(m % 60)} 分`;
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
