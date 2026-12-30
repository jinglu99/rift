import { useState } from 'react';
import { isLive } from '../../shared/state';
import { Icon } from './Icon';
import { type BackgroundEntry, startTime } from '../../shared/background';
import type { TaskWait } from '../../shared/types';
import { Waited, WaitIcon } from './Waits';

const shown = 3;

type Props = {
  entries: BackgroundEntry[];
  disabled: boolean;
  // Set when the task does nothing but wait for them.
  wait?: TaskWait;
  onOpen: (e: BackgroundEntry) => void;
  onOpenAll: () => void;
  onStop: (toolUseId: string) => void;
};

// BackgroundBar keeps what still runs in the background in sight above the message box; each opens in the side panel.
export function BackgroundBar(props: Props) {
  const [open, setOpen] = useState(false);
  return (
    <BackgroundBarView
      {...props}
      open={open}
      onToggle={() => setOpen((o) => !o)}
    />
  );
}

// BackgroundBarView folds two or more into a single line so they do not push the conversation up.
export function BackgroundBarView(
  props: Props & { open: boolean; onToggle: () => void },
) {
  const live = props.entries
    .map((e) => ({ e, run: e.kind === 'step' ? e.step : e.card }))
    .filter(({ run }) => isLive(run.state));
  if (live.length === 0) return null;
  const folds = live.length > 1;
  const rows = folds && !props.open ? [] : live.slice(0, shown);
  const more = rows.length > 0 ? live.length - rows.length : 0;
  const mark = props.wait ? (
    <WaitIcon />
  ) : (
    <span className="spin" aria-hidden />
  );
  return (
    <div className="queue bgbar" role="region" aria-label="正在运行的后台任务">
      {folds && (
        <div className="qrow">
          <button
            className="bgopen"
            aria-expanded={props.open}
            onClick={props.onToggle}
          >
            {mark}
            <span className="qt">{live.length} 个后台任务在运行</span>
            {props.wait && (
              <span className="bgat tnum">
                <Waited wait={props.wait} />
              </span>
            )}
            <span className={props.open ? 'bgfold on' : 'bgfold'}>
              <Icon name="chevron" />
            </span>
          </button>
        </div>
      )}
      {rows.map(({ e, run }) => {
        const at = startTime(run.startedAt);
        return (
          <div key={e.key} className="qrow">
            <button
              className="bgopen"
              title={e.label}
              onClick={() => props.onOpen(e)}
            >
              {mark}
              <span className="qt">{e.label}</span>
              <span className="bgat tnum">
                {props.wait && !folds ? (
                  <Waited wait={props.wait} />
                ) : (
                  `后台运行中${at && ` · ${at} 开始`}`
                )}
              </span>
            </button>
            {run.id && (
              <button
                className="iact"
                aria-label="终止"
                disabled={props.disabled}
                onClick={() => props.onStop(run.id)}
              >
                <Icon name="square" />
                <span className="tip">终止</span>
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
