import type { Category, Extension } from './types';

// Ruled is a category of a riftd that knows of rules; an older one says nothing of them.
export type Ruled = Category &
  Required<Pick<Category, 'repos' | 'devices' | 'extensions'>>;

export const ruled = (c: Category): c is Ruled =>
  !!c.repos && !!c.devices && !!c.extensions;

export const TOO_OLD =
  '更新这台设备上的 Rift 后，可以限定总管的事在哪些设备上做。';

// Which category the user's projects belong to and where the work of each may be done (decision 0207).

export const belongs = (c: Category, path: string): boolean =>
  c.projects.includes(path) || !!c.matched?.includes(path);

// byAddress is whether only the address of its repository puts a project into c: that cannot be switched off for one.
export const byAddress = (c: Category, path: string): boolean =>
  !c.projects.includes(path) && !!c.matched?.includes(path);

export const LOGGED_OUT = '登录后才能限定设备。';

// widened says what the user should know before a project goes from one category to another, or to none: work kept to
// some devices could then be done on others. Empty when nothing gets wider.
export function widened(
  from: Category | undefined,
  to: Category | undefined,
  project: string,
): string {
  if (!from?.devices?.length) return '';
  if (
    to?.devices?.length &&
    to.devices.every((id) => from.devices?.includes(id))
  )
    return '';
  const where = to ? to.ways.name : '没有总管的项目';
  return `${from.ways.name}的事只在选中的设备上做，${where}${to?.devices?.length ? '能用的设备不一样' : '不限设备'}。移过去以后，别的设备上也能给“${project}”派活，它的记忆也可以送过去。`;
}

export type ExtensionRow = {
  key: string;
  name: string;
  kind: string;
  on: boolean;
};

// extensionRows are the skills and MCP servers of this device, and those kept for c that only other devices have.
export function extensionRows(c: Ruled, items: Extension[]): ExtensionRow[] {
  const kinds = { skill: '技能', mcp: 'MCP' } as Record<string, string>;
  const keys = [
    ...new Set([...items.map((x) => `${x.kind}:${x.name}`), ...c.extensions]),
  ];
  return keys
    .map((key) => {
      const i = key.indexOf(':');
      const kind = key.slice(0, i);
      return {
        key,
        name: key.slice(i + 1),
        kind: kinds[kind] ?? kind,
        on: c.extensions.includes(key),
      };
    })
    .sort((a, b) => a.name.localeCompare(b.name) || (a.key < b.key ? -1 : 1));
}

export const toggled = (list: string[], v: string, on: boolean): string[] =>
  on ? [...new Set([...list, v])] : list.filter((x) => x !== v);

export const whereText = {
  extensions:
    '打开后只有它和它派的任务用得到，也不能复制到限定以外的设备。只能管 Rift 里的，Agent 自己装的管不到。',
  clash:
    '两台设备同时改过能用的设备、模型这几项，现在用的是限制更严的那份。看一下对不对。',
};
