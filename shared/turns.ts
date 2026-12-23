import { type AgentCard, type Block, isLive } from './state';
import type { Event } from './types';

// TurnEnd is how one turn ended: a turn runs from the message (or init script) that started it
// until its turn_done, an interruption or an error.
export type TurnEnd = {
  start: string;
  end: string;
  endSeq: number;
  // Undefined when either time is missing or unreadable.
  ms?: number;
  outcome: 'done' | 'interrupted' | 'error';
  // Set when a turn_done ended the turn: its seq, and whether the agent named the message a fork resumes at.
  fork?: { seq: number; ok: boolean };
};

export type TurnTimes = { ended: TurnEnd[]; running?: string };

const span = (a: string, b: string) => {
  const ms = Date.parse(b) - Date.parse(a);
  return Number.isNaN(ms) ? undefined : Math.max(0, ms);
};

// turnTimes times the task's turns; running is when the unfinished turn started. A message sent
// during a turn (steer), approvals and sub-agent events do not start or end one.
export function turnTimes(events: Event[]): TurnTimes {
  const ended: TurnEnd[] = [];
  let start: string | undefined;
  const begin = (e: Event) => {
    if (start === undefined) start = e.ts;
  };
  const finish = (e: Event, outcome: TurnEnd['outcome']) => {
    if (start === undefined) return;
    ended.push({
      start,
      end: e.ts,
      endSeq: e.seq,
      ms: span(start, e.ts),
      outcome,
      ...(e.type === 'turn_done'
        ? { fork: { seq: e.seq, ok: !!e.agent_msg_id } }
        : {}),
    });
    start = undefined;
  };
  for (const e of events) {
    if (e.parent_tool_use_id) continue;
    switch (e.type) {
      case 'user_message':
      case 'init_script_start':
        begin(e);
        break;
      case 'status':
        if (e.status === 'running') begin(e);
        else if (e.status === 'interrupted') finish(e, 'interrupted');
        else if (e.status === 'error') finish(e, 'error');
        else if (e.status === 'idle') finish(e, 'done');
        break;
      case 'turn_done':
        finish(e, e.is_error ? 'error' : 'done');
        break;
    }
  }
  return start === undefined ? { ended } : { ended, running: start };
}

// turnEnds says which block each turn's end follows: the last top-level block started before it ended.
export function turnEnds(
  items: Block[],
  ended: TurnEnd[],
): Map<string, TurnEnd> {
  const out = new Map<string, TurnEnd>();
  let i = 0;
  let last: string | undefined;
  for (const t of ended) {
    while (i < items.length) {
      const n = Number(items[i].key);
      if (Number.isNaN(n)) {
        i++;
        continue;
      }
      if (n > t.endSeq) break;
      last = items[i].key;
      i++;
    }
    if (last !== undefined && !out.has(last)) out.set(last, t);
  }
  return out;
}

// endedSteps lists the groups of steps whose turn is over, so that what the reader opened in them
// folds. Everything up to the newest turn end is over; a group counts by its newest step, so one
// the agent goes on with afterwards belongs to the turn that is still running.
export function endedSteps(items: Block[], ended: TurnEnd[]): Set<string> {
  const last = ended[ended.length - 1]?.endSeq ?? -1;
  return new Set(
    items.flatMap((b) => {
      if (b.kind !== 'steps') return [];
      const newest = Math.max(...b.steps.map((s) => Number(s.key)));
      return newest <= last ? [b.key] : [];
    }),
  );
}

// agentStepsEnded is endedSteps for a sub-agent's conversation: its steps end with the sub-agent,
// which may outlive the turn that started it.
export function agentStepsEnded(card: AgentCard): Set<string> {
  return new Set(
    isLive(card.state)
      ? []
      : card.items.flatMap((b) => (b.kind === 'steps' ? [b.key] : [])),
  );
}
