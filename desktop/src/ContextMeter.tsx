import { useEffect, useRef, useState } from 'react';
import { contextCategory, contextLevel, tokenCount } from '../../shared/format';
import type { DeviceTask } from '../../shared/state';
import type { ContextUsage } from '../../shared/types';

const ring = 2 * Math.PI * 6;

// ContextMeter shows how full the conversation's context is; clicking it reads the breakdown from the agent.
export function ContextMeter(props: { task: DeviceTask }) {
  const { task } = props;
  const [at, setAt] = useState<{ left: number; bottom: number } | null>(null);
  const [live, setLive] = useState<ContextUsage | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!at) return;
    const down = (e: MouseEvent) => {
      const t = e.target as Node;
      if (!pop.current?.contains(t) && !trigger.current?.contains(t))
        setAt(null);
    };
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      setAt(null);
      trigger.current?.focus();
    };
    const gone = () => setAt(null);
    window.addEventListener('mousedown', down);
    window.addEventListener('keydown', key, true);
    window.addEventListener('blur', gone);
    window.addEventListener('resize', gone);
    return () => {
      window.removeEventListener('mousedown', down);
      window.removeEventListener('keydown', key, true);
      window.removeEventListener('blur', gone);
      window.removeEventListener('resize', gone);
    };
  }, [at]);

  const max = task.context_max_tokens ?? 0;
  if (max <= 0) return null;
  const tokens = task.context_tokens ?? 0;
  const percent = (tokens * 100) / max;
  const level = contextLevel(percent);
  const shown = Math.round(percent);

  const toggle = () => {
    if (at) return setAt(null);
    const r = trigger.current!.getBoundingClientRect();
    setAt({
      left: Math.max(8, Math.min(r.left, window.innerWidth - 268)),
      bottom: window.innerHeight - r.top + 6,
    });
    setLive(null);
    void window.rift.contextUsage(task.device, task.id).then((r) => {
      if (r.ok) setLive(r.data);
    });
  };

  const u: ContextUsage = live ?? {
    tokens,
    max_tokens: max,
    percent,
    live: true,
  };
  const uLevel = contextLevel(u.percent);
  return (
    <>
      <button
        ref={trigger}
        type="button"
        className={`pick ctx-meter ${level}`}
        aria-label={`上下文已用 ${shown}%`}
        aria-haspopup="dialog"
        aria-expanded={!!at}
        title={`上下文已用 ${tokenCount(tokens)} / ${tokenCount(max)}`}
        onClick={toggle}
      >
        <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden>
          <circle className="track" cx="8" cy="8" r="6" />
          <circle
            className="used"
            cx="8"
            cy="8"
            r="6"
            strokeDasharray={`${(Math.min(percent, 100) / 100) * ring} ${ring}`}
            transform="rotate(-90 8 8)"
          />
        </svg>
        {shown}%
      </button>
      {at && (
        <div
          ref={pop}
          className="ctx-menu ctx-pop"
          role="dialog"
          aria-label="上下文用量"
          style={at}
        >
          <div className="ctx-total">
            已用 {tokenCount(u.tokens)} / {tokenCount(u.max_tokens)}
            <span className={`ctx-pct ${uLevel}`}>
              {Math.round(u.percent)}%
            </span>
          </div>
          {uLevel !== 'ok' && (
            <div className={`ctx-warn ${uLevel}`}>
              快满了，Claude 会自动压缩较早的对话
            </div>
          )}
          {u.categories && u.categories.length > 0 && (
            <ul className="ctx-cats">
              {u.categories.map((c) => (
                <li key={c.name}>
                  <span>{contextCategory(c.name)}</span>
                  <span className="mono">{tokenCount(c.tokens)}</span>
                </li>
              ))}
            </ul>
          )}
          {!u.live && <div className="meta">上次一轮结束时的用量</div>}
        </div>
      )}
    </>
  );
}
