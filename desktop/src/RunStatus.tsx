import { useContext } from 'react';
import { isLive, type RunState, runText } from '../../shared/state';
import { isWaited } from '../../shared/waits';
import { Icon } from './Icon';
import { StepWait, WaitRun } from './Waits';

export function RunStatus({ state }: { state: RunState }) {
  const wait = useContext(StepWait);
  const waits = isWaited(state, wait);
  if (wait && waits && state === 'running') return <WaitRun wait={wait} />;
  return (
    <span className={`run ${state}`}>
      {isLive(state)
        ? !waits && <span className="spin" aria-hidden />
        : state === 'done' && <Icon name="check" size={12} />}
      {runText(state)}
    </span>
  );
}
