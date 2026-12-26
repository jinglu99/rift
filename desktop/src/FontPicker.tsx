import { useEffect, useRef, useState } from 'react';
import { Icon } from './Icon';

type FontData = { family: string };

// Read once per run: the browser asks for permission each time otherwise, and fonts seldom change. A read that gave
// nothing is tried again the next time the list is opened.
let known: Promise<string[]> | null = null;
export function localFonts(): Promise<string[]> {
  known ??= read().then((fonts) => {
    if (!fonts.length) known = null;
    return fonts;
  });
  return known;
}

async function read(): Promise<string[]> {
  const query = (
    window as { queryLocalFonts?: () => Promise<FontData[]> }
  ).queryLocalFonts?.bind(window);
  if (!query) return [];
  try {
    const all = await query();
    return [...new Set(all.map((f) => f.family))].sort((a, b) =>
      a.localeCompare(b, 'zh-Hans-CN'),
    );
  } catch {
    return [];
  }
}

// matching lists the fonts to offer for what was typed, best first; a name that is not among them can still be used.
export function matching(
  fonts: string[],
  typed: string,
): { fonts: string[]; own: string } {
  const q = typed.trim();
  const low = q.toLowerCase();
  const hits = fonts.filter((f) => f.toLowerCase().includes(low));
  hits.sort(
    (a, b) =>
      Number(b.toLowerCase().startsWith(low)) -
      Number(a.toLowerCase().startsWith(low)),
  );
  const own = q && !fonts.some((f) => f.toLowerCase() === low) ? q : '';
  return { fonts: hits.slice(0, 200), own };
}

// FontPicker chooses a font installed on this computer; '' is the built-in one.
export function FontPicker(props: {
  label: string;
  value: string;
  builtIn: string;
  onPick: (font: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [typed, setTyped] = useState('');
  const [fonts, setFonts] = useState<string[] | null>(null);
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const down = (e: MouseEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false);
    };
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      setOpen(false);
    };
    window.addEventListener('mousedown', down);
    window.addEventListener('keydown', key, true);
    return () => {
      window.removeEventListener('mousedown', down);
      window.removeEventListener('keydown', key, true);
    };
  }, [open]);

  const pick = (f: string) => {
    props.onPick(f);
    setOpen(false);
  };
  const shown = matching(fonts ?? [], typed);
  const css = (f: string) => ({ fontFamily: `"${f}"` });

  return (
    <div className="fontpick" ref={box}>
      <button
        type="button"
        className="fontpick-b"
        aria-label={`${props.label}：${props.value || props.builtIn}`}
        aria-haspopup="listbox"
        aria-expanded={open}
        style={props.value ? css(props.value) : undefined}
        onClick={() => {
          setOpen(!open);
          setTyped('');
          // Asked for from the click itself: browsers only allow it then.
          void localFonts().then(setFonts);
        }}
      >
        <span>{props.value || props.builtIn}</span>
        <Icon name="chevron-down" size={13} />
      </button>
      {open && (
        <div className="fontpick-m">
          <input
            aria-label="搜索字体"
            placeholder={
              fonts?.length === 0 ? '输入字体名称' : '搜索或输入字体名称'
            }
            autoFocus
            spellCheck={false}
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
              e.preventDefault();
              const first = shown.own || shown.fonts[0];
              if (typed.trim() && first) pick(first);
            }}
          />
          <div className="fontpick-l" role="listbox" aria-label={props.label}>
            {!typed.trim() && (
              <button
                role="option"
                aria-selected={!props.value}
                onClick={() => pick('')}
              >
                <span>{props.builtIn}</span>
                {!props.value && <Icon name="check" size={14} />}
              </button>
            )}
            {shown.own && (
              <button
                role="option"
                aria-selected={false}
                onClick={() => pick(shown.own)}
              >
                <span>使用「{shown.own}」</span>
              </button>
            )}
            {shown.fonts.map((f) => (
              <button
                key={f}
                role="option"
                aria-selected={f === props.value}
                style={css(f)}
                onClick={() => pick(f)}
              >
                <span>{f}</span>
                {f === props.value && <Icon name="check" size={14} />}
              </button>
            ))}
            {fonts === null && <div className="fontpick-n">正在读取字体…</div>}
            {fonts?.length === 0 && !shown.own && (
              <div className="fontpick-n">
                读不到字体列表，可以直接输入字体名称
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
