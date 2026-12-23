import { useCallback, useEffect, useState } from 'react';
import { isLive, type Step } from '../../../shared/state';
import type { StepOutput } from '../../../shared/types';
import { Icon } from '../Icon';
import { RunStatus } from '../RunStatus';
import { type BackgroundEntry, startTime } from '../../../shared/background';
import { usePoll } from './usePoll';

type Where = { device: string; taskId: string };

// BackgroundPanel lists what ran in the background; a command opens its output, a sub-agent its conversation.
export function BackgroundPanel(
  props: Where & {
    entries: BackgroundEntry[];
    // Key of the command whose output is open, or '' for the list.
    openKey: string;
    onOpenKey: (key: string) => void;
    onStop: (toolUseId: string) => void;
    onOpenAgent: (path: string[]) => void;
  },
) {
  const { openKey, onOpenKey } = props;
  const open = props.entries.find(
    (e): e is Extract<BackgroundEntry, { kind: 'step' }> =>
      e.kind === 'step' && e.key === openKey,
  );
  if (open)
    return (
      <StepOutputView
        device={props.device}
        taskId={props.taskId}
        label={open.label}
        step={open.step}
        onStop={props.onStop}
        onBack={() => onOpenKey('')}
      />
    );
  if (props.entries.length === 0)
    return <div className="insp-empty">这个任务还没有在后台运行的步骤</div>;
  return (
    <div className="pbody alist" aria-label="后台任务列表">
      {props.entries.map((e) => {
        const state = e.kind === 'step' ? e.step.state : e.card.state;
        const id = e.kind === 'step' ? e.step.id : e.card.id;
        const at = startTime(
          e.kind === 'step' ? e.step.startedAt : e.card.startedAt,
        );
        return (
          <div key={e.key} className="brow">
            <button
              className="arow"
              title={e.label}
              onClick={() =>
                e.kind === 'step' ? onOpenKey(e.key) : props.onOpenAgent(e.path)
              }
            >
              <Icon name={e.kind === 'step' ? 'terminal' : 'bot'} />
              <span className="n grow">{e.label}</span>
              <span className="st tnum">
                <RunStatus state={state} />
                {at && ` · ${at} 开始`}
              </span>
              <Icon name="chevron" />
            </button>
            {isLive(state) && id && (
              <button
                className="iact"
                aria-label="终止"
                onClick={() => props.onStop(id)}
              >
                <Icon name="square" />
                <span className="tip">终止</span>
              </button>
            )}
          </div>
        );
      })}
    </div>
  );
}

// StepOutputView polls the command's output while it runs and reads it once more when it ends.
function StepOutputView(
  props: Where & {
    label: string;
    step: Step;
    onStop: (toolUseId: string) => void;
    onBack: () => void;
  },
) {
  const { device, taskId, step } = props;
  const live = isLive(step.state);
  const [out, setOut] = useState<StepOutput | null>(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    const r = await window.rift.stepOutput(device, taskId, step.id);
    if (r.ok) {
      setOut(r.data);
      setError('');
    } else setError(r.error || '读不到输出');
  }, [device, taskId, step.id]);
  useEffect(() => {
    void load();
  }, [load, live]);
  usePoll(() => void load(), 2000, live);
  return (
    <>
      <div className="adhead">
        <button className="ibtn" onClick={props.onBack}>
          <Icon name="back" />
          返回列表
        </button>
        <span className="dtitle grow">{props.label}</span>
        <span className="dstate tnum">
          <RunStatus state={step.state} />
        </span>
        {live && (
          <button
            className="iact"
            aria-label="终止"
            onClick={() => props.onStop(step.id)}
          >
            <Icon name="square" />
            <span className="tip">终止</span>
          </button>
        )}
      </div>
      <div className="pbody" aria-label="后台输出">
        {error && (
          <div className="perr" role="alert">
            读不到输出：{error}
          </div>
        )}
        {out?.truncated && (
          <div className="pnote">
            输出较长，只显示最后 8 KB（共 {kb(out.total_bytes)}）
          </div>
        )}
        {out && <pre className="bout">{out.output || '还没有输出'}</pre>}
      </div>
    </>
  );
}

const kb = (n: number) =>
  n < 1024 ? `${n} 字节` : `${Math.round(n / 1024)} KB`;
