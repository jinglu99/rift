import qrcode from 'qrcode-generator';

// One SVG path covering the dark modules, so the code renders with theme colors and no innerHTML.
export function qrPath(text: string): { size: number; d: string } {
  const q = qrcode(0, 'M');
  q.addData(text, 'Byte');
  q.make();
  const size = q.getModuleCount();
  let d = '';
  for (let r = 0; r < size; r++)
    for (let c = 0; c < size; c++)
      if (q.isDark(r, c)) d += `M${c} ${r}h1v1h-1z`;
  return { size, d };
}
