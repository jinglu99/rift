// portError is why a typed port cannot be opened to anyone, or '' when it can.
export function portError(typed: string): string {
  const n = Number(typed);
  return /^\d{1,5}$/.test(typed.trim()) && n >= 1 && n <= 65535
    ? ''
    : '端口是 1 到 65535 之间的数字';
}

// untilText says how long a page stays open to someone.
export function untilText(expiresAt: string, now: Date): string {
  const minutes = Math.ceil((Date.parse(expiresAt) - now.getTime()) / 60_000);
  if (!(minutes > 0)) return '已经收回';
  return minutes >= 60
    ? `还有 ${Math.round(minutes / 60)} 小时自动收回`
    : `还有 ${minutes} 分钟自动收回`;
}
