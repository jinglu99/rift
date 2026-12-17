import type { Device, Task } from '@shared/types';

export function dev(id: string, name: string, online: boolean): Device {
  return {
    online,
    local: false,
    info: {
      device_id: id,
      name,
      owner: 'u',
      platform: 'darwin/arm64',
      riftd_version: '0.1.1',
      service: { installed: false, managed_by: 'manual' },
      protocol: 1,
      agents: [],
      workdirs: [],
      load: { cpu: 0, mem_used: 0, mem_total: 0, disk: 0, running_tasks: 0 },
    },
  };
}

export function task(
  id: string,
  status: Task['status'],
  over: Partial<Task> = {},
): Task {
  const now = new Date().toISOString();
  return {
    id,
    title: `任务 ${id}`,
    agent: 'claude-code',
    workdir: '/w',
    permission_mode: 'ask',
    status,
    agent_session_id: '',
    model: '',
    created_at: now,
    updated_at: now,
    last_seq: 1,
    last_error: '',
    ...over,
  };
}
