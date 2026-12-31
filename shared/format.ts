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

// dayText and hourText are the two halves of that, for lists with a line for each day.
export function dayText(iso: string, now: Date): string {
  const said = clockTime(iso, now);
  return said && (said.includes(' ') ? said.split(' ')[0] : '今天');
}
export const hourText = (iso: string): string => {
  const t = new Date(iso);
  return clockTime(iso, t);
};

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

// contextLevel is how close the conversation is to filling the model's context: warn from 80%, danger from 95%.
export function contextLevel(percent: number): 'ok' | 'warn' | 'danger' {
  if (percent >= 95) return 'danger';
  if (percent >= 80) return 'warn';
  return 'ok';
}

export function tokenCount(n: number): string {
  const short = (v: number) => String(Number(v.toFixed(1)));
  if (n < 1000) return String(n);
  if (n < 1_000_000) return `${short(n / 1000)}k`;
  return `${short(n / 1_000_000)}M`;
}

const contextCategories: Record<string, string> = {
  'System prompt': '系统提示',
  'System tools': '内置工具',
  'MCP tools': 'MCP 工具',
  'Custom agents': '自定义子 Agent',
  'Memory files': '记忆文件',
  Skills: 'Skills',
  Messages: '对话消息',
  'Free space': '剩余空间',
  'Autocompact buffer': '自动压缩预留',
};

// contextCategory names a part of the context the way the interface shows it.
export function contextCategory(name: string): string {
  return contextCategories[name] ?? name;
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

// baseName is the last part of a path from either system, for a short label; the full path goes in a tooltip.
export function baseName(path: string): string {
  return (
    path
      .replace(/[\\/]+$/, '')
      .split(/[\\/]/)
      .pop() || path
  );
}
