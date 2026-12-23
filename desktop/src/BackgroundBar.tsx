import { isLive } from '../../shared/state';
import { type BackgroundEntry, startTime } from './panels/background';

const shown = 3;

// BackgroundBar keeps what still runs in the background in sight above the message box; each opens in the side panel.
export function BackgroundBar(props: {
  entries: BackgroundEntry[];
  disabled: boolean;
  onOpen: (e: BackgroundEntry) => void;
  onOpenAll: () => void;
  onStop: (toolUseId: string) => void;
}) {
  const live = props.entries
    .map((e) => ({ e, run: e.kind === 'step' ? e.step : e.card }))
    .filter(({ run }) => isLive(run.state));
  if (live.length === 0) return null;
  const more = live.length - shown;
  return (
    <div className="queue bgbar" role="region" aria-label="正在运行的后台任务">
      {live.slice(0, shown).map(({ e, run }) => {
        const at = startTime(run.startedAt);
        return (
          <div key={e.key} className="qrow">
            <button
              className="bgopen"
              title={e.label}
              onClick={() => props.onOpen(e)}
            >
              <span className="spin" aria-hidden />
              <span className="qt">{e.label}</span>
              <span className="bgat tnum">
                后台运行中{at && ` · ${at} 开始`}
              </span>
            </button>
            {run.id && (
              <button
                className="sbtn"
                disabled={props.disabled}
                onClick={() => props.onStop(run.id)}
              >
                终止
              </button>
            )}
          </div>
        );
      })}
      {more > 0 && (
        <div className="qrow">
          <button className="bgopen" onClick={props.onOpenAll}>
            还有 {more} 个后台任务在运行，查看全部
          </button>
        </div>
      )}
    </div>
  );
}
