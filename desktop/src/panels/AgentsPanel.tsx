import type { ReactNode } from 'react';
import { Icon } from '../Icon';
import { RunStatus } from '../RunStatus';
import type { AgentEntry } from './agents';

// AgentsPanel lists every sub-agent of the task, or shows the one opened.
export function AgentsPanel(props: {
  agents: AgentEntry[];
  detail: ReactNode;
  onOpen: (path: string[]) => void;
}) {
  if (props.detail) return props.detail;
  if (props.agents.length === 0)
    return <div className="insp-empty">这个任务还没有子 agent</div>;
  return (
    <div className="pbody alist" aria-label="子 agent 列表">
      {props.agents.map(({ card, path, depth }) => (
        <button
          key={path.join('/')}
          className="arow"
          title={card.description}
          style={{ paddingLeft: 12 + depth * 16 }}
          onClick={() => props.onOpen(path)}
        >
          <Icon name="bot" />
          <span className="n grow">{card.description || '子 agent'}</span>
          <span className="st tnum">
            <RunStatus state={card.state} /> · {card.steps} 步
          </span>
          <Icon name="chevron" />
        </button>
      ))}
    </div>
  );
}
