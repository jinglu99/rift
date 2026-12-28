// at is the event of the message to show, or 'asked' for what the task asks of the user, if anything; without it the page
// opens where the user has not read on yet.
export function taskHref(device: string, id: string, at?: number | 'asked') {
  return {
    pathname: '/task/[device]/[id]' as const,
    params: { device, id, ...(at ? { at: String(at) } : {}) },
  };
}

// The search, of one project when a task of it is given by its key.
export function searchHref(of?: string) {
  return { pathname: '/search' as const, params: of ? { of } : {} };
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

export function thingHref(device: string, id: string) {
  return { pathname: '/thing/[device]/[id]' as const, params: { device, id } };
}
