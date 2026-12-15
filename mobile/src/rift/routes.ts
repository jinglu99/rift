export function taskHref(device: string, id: string) {
  return {
    pathname: '/task/[device]/[id]' as const,
    params: { device, id },
  };
}
