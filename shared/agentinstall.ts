import type { AgentInfo, AgentInstallState } from './types';

// What an agent's row in device detail offers its owner (decision 0099).
export type AgentAction =
  | { type: 'none' }
  | { type: 'install' }
  | { type: 'installing'; text: string; output: string }
  | { type: 'failed'; error: string; manual: string; output: string }
  | { type: 'login' };

// agentAction maps an agent's detected state and its latest install to the row's action; mine is false for shared devices.
export function agentAction(
  a: AgentInfo,
  st: AgentInstallState | undefined,
  mine: boolean,
): AgentAction {
  if (!mine) return { type: 'none' };
  if (st?.status === 'running')
    return { type: 'installing', text: '正在安装…', output: st.output ?? '' };
  if (a.installed) return a.logged_in ? { type: 'none' } : { type: 'login' };
  if (st?.status === 'done')
    return {
      type: 'installing',
      text: '装好了，正在刷新状态…',
      output: st.output ?? '',
    };
  if (st?.status === 'failed')
    return {
      type: 'failed',
      error: st.error ?? '',
      manual: st.manual_command ?? '',
      output: st.output ?? '',
    };
  return { type: 'install' };
}

// watchAgent says whether the row should read the device's own info: the device list reaches other devices only on a heartbeat.
export function watchAgent(
  device: string,
  a: AgentInfo,
  st: AgentInstallState | undefined,
  login: boolean,
): boolean {
  if (device === '') return false;
  if (login) return a.installed && !a.logged_in;
  return st?.status === 'done' && !a.installed;
}
