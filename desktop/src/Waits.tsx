import { createContext, useEffect, useState } from 'react';
import type { TaskWait } from '../../shared/types';
import { howLong, tillNext, whatFor, whenSent } from '../../shared/waits';
import { Icon } from './Icon';

// useTime is the time, told anew after as long as next says.
function useTime(
  wait: TaskWait | undefined,
  next: (wait: TaskWait, now: number) => number,
): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!wait) return;
    let t: ReturnType<typeof setTimeout>;
    const tell = () => {
      const at = Date.now();
      setNow(at);
      t = setTimeout(tell, next(wait, at));
    };
    tell();
    return () => clearTimeout(t);
  }, [wait, next]);
  return now;
}
const aSecond = () => 1_000;

// Waited says what a task waits for and for how long. These words alone are drawn anew each minute, not what they are in.
export function Waited({ wait }: { wait: TaskWait }) {
  const now = useTime(wait, tillNext);
  return (
    <>
      {whatFor(wait)}，
      {/* All of it or nothing: cut off, 14 would read as 1. */}
      <span className="held">{howLong(wait, now)}</span>
    </>
  );
}

// WhenSent says when what is queued gets to the agent.
export function WhenSent({ wait }: { wait?: TaskWait }) {
  return <>{whenSent(wait, useTime(wait, aSecond))}</>;
}

// A clock waits; what turns is at work.
export const WaitIcon = ({ size = 13 }: { size?: number }) => (
  <Icon name="clock" size={size} />
);

export const WaitRun = ({ wait }: { wait: TaskWait }) => (
  <span className="run waits tnum">
    <WaitIcon size={12} />
    <span>
      <span className="what">{whatFor(wait)}，</span>
      {howLong(wait, useTime(wait, tillNext))}
    </span>
  </span>
);

// StepWait is what the task whose steps are shown waits for.
export const StepWait = createContext<TaskWait | undefined>(undefined);
