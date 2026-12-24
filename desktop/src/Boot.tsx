import { useEffect, useState } from 'react';
import icon from '../../assets/icon/rounded.svg';
import type { Boot } from './startup';
import { Icon } from './Icon';
import { isWeb } from './platform';
import { variant } from './variant';

// The whole window while this device's background service starts, and when it does not (decision 0081).
export function BootPage({
  boot,
  onRetry,
}: {
  boot: Boot;
  onRetry: () => Promise<void> | void;
}) {
  const [busy, setBusy] = useState(false);
  return (
    <div className="boot">
      <div className="boot-card" role={boot.failed ? 'alert' : 'status'}>
        <img className="boot-icon" src={icon} alt="" />
        <h1>{boot.title}</h1>
        {boot.subtitle && <p className="boot-sub">{boot.subtitle}</p>}
        {boot.steps.length > 0 && (
          <ol className="boot-steps">
            {boot.steps.map((s) => (
              <li key={s.label} className={s.state}>
                <span className="boot-mark">
                  {s.state === 'done' && <Icon name="check" size={14} />}
                  {s.state === 'failed' && <Icon name="alert" size={15} />}
                  {s.state === 'active' && <span className="spin" />}
                  {s.state === 'pending' && <span className="boot-dot" />}
                </span>
                <span className="boot-label">{s.label}</span>
                {s.note && <span className="boot-note tnum">{s.note}</span>}
              </li>
            ))}
          </ol>
        )}
        {boot.detail && (
          <div className="boot-detail">
            <p>{boot.detail}</p>
            {!isWeb() && (
              <p className="mono">日志：~/{variant.dataDir}/riftd.log</p>
            )}
          </div>
        )}
        {boot.failed && (
          <div className="boot-actions">
            {!isWeb() && (
              <button
                className="btn secondary"
                onClick={() => void window.rift.openLog()}
              >
                打开日志
              </button>
            )}
            <button
              className="btn primary"
              disabled={busy}
              onClick={() => {
                setBusy(true);
                void Promise.resolve(onRetry()).finally(() => setBusy(false));
              }}
            >
              {busy ? '正在重试…' : '重试'}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

// useTick re-renders every ms while on, so waits can count up.
export function useTick(on: boolean, ms: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!on) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(t);
  }, [on, ms]);
  return now;
}
