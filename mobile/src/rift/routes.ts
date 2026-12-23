export function taskHref(device: string, id: string) {
  return {
    pathname: '/task/[device]/[id]' as const,
    params: { device, id },
  };
}

// The archived tasks, of one device when it is given.
export function archivedHref(device?: string) {
  return {
    pathname: '/archived' as const,
    params: device === undefined ? {} : { device },
  };
}

export function deviceHref(id: string) {
  return { pathname: '/devices/[id]' as const, params: { id } };
}
