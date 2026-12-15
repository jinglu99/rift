import { isLive, type RunState, runText } from '../../shared/state';
import { Icon } from './Icon';

export function RunStatus({ state }: { state: RunState }) {
  return (
    <span className={`run ${state}`}>
      {isLive(state) ? (
        <span className="spin" aria-hidden />
      ) : (
        state === 'done' && <Icon name="check" size={12} />
      )}
      {runText(state)}
    </span>
  );
}
