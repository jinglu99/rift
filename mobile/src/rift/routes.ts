export function taskHref(device: string, id: string) {
  return {
    pathname: '/task/[device]/[id]' as const,
    params: { device, id },
  };
}

// path is the chain of sub-agent card keys from the task's conversation down to the one shown.
export function agentHref(device: string, id: string, path: string[]) {
  return {
    pathname: '/agent/[device]/[id]' as const,
    params: { device, id, path: path.join(',') },
  };
}
