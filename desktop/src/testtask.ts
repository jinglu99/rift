import type { Task } from '../../shared/types';

// A finished Claude Code task for tests, with whatever the test is about changed.
export const aTask = (over: Partial<Task> = {}): Task => ({
  id: 't1',
  title: '任务',
  agent: 'claude-code',
  workdir: '/w',
  permission_mode: 'ask',
  status: 'idle',
  agent_session_id: 's',
  model: '',
  created_at: '2026-12-14T08:00:00Z',
  updated_at: '2026-12-14T08:00:00Z',
  last_seq: 0,
  last_error: '',
  archived: false,
  ...over,
});
