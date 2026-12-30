import {
  type ModelPick,
  type PickPlace,
  prefsGroups,
  taskPick,
} from './agentpick';
import { does, type OwnDevice } from './bosspage';
import { agentName } from './format';
import { leftOut } from './providers';
import { goesTo, passedOn, saysTo, theProgram } from './recipient';
import type {
  AgentKind,
  Category,
  Info,
  ModelChoice,
  ModelLimit,
  ModelSource,
  ProvidersView,
  Task,
} from './types';

// Which models a boss may use (decision 0268). What counts is who gets what is said, not which agent says it.

export const sourceOf = (agent: string, provider_id?: string): ModelSource =>
  provider_id ? `provider:${provider_id}` : `login:${agent}`;

export const providerIn = (s: ModelSource): string =>
  s.startsWith('provider:') ? s.slice('provider:'.length) : '';

const loginIn = (s: ModelSource): string =>
  s.startsWith('login:') ? s.slice('login:'.length) : '';

// UNKNOWN is where a login goes when its device cannot tell: no limit allows that.
export const UNKNOWN = '?';

// loginHost is who gets what is said to an agent's own login on a device: '' is the agent's maker.
export function loginHost(
  info: Info | null | undefined,
  agent: string,
): string {
  const to = info?.agents?.find((a) => a.kind === agent)?.sends_to;
  return to ? to.to || UNKNOWN : '';
}

// companyOf is who makes an agent, and gets what is said to its login unless that was set otherwise: any device that
// has it says so on its card.
const companyOf = (agent: string, own: OwnDevice[]): string =>
  own
    .flatMap((o) => o.d.info.agents ?? [])
    .find((a) => a.kind === agent && a.card?.company)?.card?.company ??
  '不知道是谁';

const hostOf = (url: string): string => {
  try {
    return new URL(url).host.toLowerCase();
  } catch {
    return '';
  }
};

export const loginName = (agent: string): string =>
  `${agentName[agent as AgentKind] ?? agent} 登录的账号`;

const providerOf = (s: ModelSource, providers: ProvidersView | null) =>
  providers?.providers.find((v) => v.provider.id === providerIn(s));

// sourceName is what the user calls a source.
export const sourceName = (
  s: ModelSource,
  providers: ProvidersView | null,
): string =>
  loginIn(s)
    ? loginName(loginIn(s))
    : (providerOf(s, providers)?.provider.name ?? '一个已经删掉的供应商');

// calledAt is sourceName with who gets it, where that is not the one its name says.
const calledAt = (
  s: ModelSource,
  providers: ProvidersView | null,
  host: string,
): string =>
  sourceName(s, providers) +
  (!loginIn(s) || !host
    ? ''
    : host === UNKNOWN
      ? '（不知道内容会发给谁）'
      : `（${saysTo(host)}）`);

// allows is whether l lets a source be used; of one that is at another server now it says no until the user allows it
// anew. Without a list of providers its server is not known. host is who gets what is said to a login (loginHost).
export function allows(
  l: ModelLimit | undefined,
  s: ModelSource,
  providers: ProvidersView | null,
  host = '',
): boolean {
  if (!l?.on) return true;
  if (loginIn(s))
    return (
      host !== UNKNOWN &&
      l.sources.some((x) => x.source === s && (x.host ?? '') === host)
    );
  const a = l.sources.find((x) => x.source === s);
  if (!a) return false;
  const v = providerOf(s, providers);
  return !v || !a.host || a.host === hostOf(v.provider.base_url);
}

// limitsOn are the bosses whose limit holds for a task now.
export const limitsOn = (
  task: Pick<Task, 'kept_by'>,
  categories: Category[] | undefined,
): Category[] =>
  (task.kept_by ?? []).flatMap(
    (id) => categories?.filter((c) => c.id === id && c.models?.on) ?? [],
  );

// barredBy is the boss whose limit keeps a task from a source; undefined for none.
export const barredBy = (
  limits: Category[],
  s: ModelSource,
  providers: ProvidersView | null,
  host = '',
): Category | undefined =>
  limits.find((c) => !allows(c.models, s, providers, host));

// hostIn is loginHost for the device an agent runs on, '' for the execution device.
const hostIn = (place: PickPlace, agent: string, device: string): string =>
  loginHost(
    (device ? place.hosts.find((h) => h.id === device) : place.hosts[0])?.info,
    agent,
  );

export const outsideText = (c: Category): string =>
  `不在${c.ways.name}的名单里`;

export type Barred = { short: string; note: string; category: string };

// barred says why a pick cannot be had in a task, before anything else about it; undefined when it can.
export function barred(
  p: ModelPick,
  task: Task | undefined,
  limits: Category[],
  place: PickPlace,
): Barred | undefined {
  const s = sourceOf(p.agent, p.provider_id);
  const host = hostIn(place, p.agent, p.host);
  const c = barredBy(limits, s, place.providers, host);
  if (!c) return undefined;
  const name = calledAt(s, place.providers, host);
  const boss = task?.role === 'boss' || task?.role === 'boss_chat';
  return {
    short: outsideText(c),
    category: c.id,
    note: boss
      ? `${name}${outsideText(c)}，${c.ways.name}用不了。`
      : `这个任务是总管派的，只能用${c.ways.name}名单里的。要用${name}，可以自己新开一个，不受名单限制。`,
  };
}

// GO_ON is what the user says with the button that has it go on with another model.
export const GO_ON = '换了模型，请接着做';

export type Halted = {
  title: string;
  text: string;
  category: string;
  // What it can go on with at once, and its name.
  next?: ModelPick;
  nextName?: string;
};

// halted is what to tell of a task that cannot go on with the model it is on, for the limit of its boss.
export function halted(
  task: Task,
  limits: Category[],
  place: PickPlace,
  // The agents that could go on instead.
  others: AgentKind[] = [],
): Halted | undefined {
  if (task.archived || task.status === 'running' || task.status === 'waiting')
    return undefined;
  const s = sourceOf(task.agent, task.provider_id);
  const host = hostIn(place, task.agent, task.agent_device_id ?? '');
  const c = barredBy(limits, s, place.providers, host);
  if (!c) return undefined;
  // Without the list of providers the name is not known yet.
  if (providerIn(s) && !place.providers) return undefined;
  const v = !task.provider_id
    ? undefined
    : place.providers?.providers.find(
        (x) =>
          x.self.ready &&
          !leftOut(x) &&
          x.provider.models.length > 0 &&
          x.provider.id !== task.provider_id &&
          !barredBy(
            limits,
            sourceOf(task.agent, x.provider.id),
            place.providers,
          ),
      );
  const m = v?.provider.models[0];
  const next: ModelPick | undefined = v &&
    m && {
      agent: task.agent,
      host: '',
      provider_id: v.provider.id,
      model: m.id,
      effort: task.effort ?? '',
    };
  const goes = next && goesTo(next, taskPick(task), place);
  return {
    title: `停下了：${calledAt(s, place.providers, host)}${outsideText(c)}`,
    text: next
      ? `没有再发给它。改过的文件和对话都在${goes ? `；换过去后，${goes.strong ?? goes.text}` : ''}`
      : others.length
        ? '没有再发给它。改过的文件和对话都在；要接着做，可以在模型里换一个 Agent，在名单里打开它，或者自己新开一个任务'
        : '没有再发给它。改过的文件和对话都在；要接着做，就在名单里打开它，或者自己新开一个任务',
    category: c.id,
    ...(next && m ? { next, nextName: m.name || m.id } : {}),
  };
}

export type SourceRow = {
  // There may be several of a login, one for each that gets what is said to it.
  key: string;
  source: ModelSource;
  host: string;
  name: string;
  // label tells it from the others of the same name.
  label: string;
  // Who gets what is said, and what else there is to know of it.
  to: string;
  note: string;
  on: boolean;
  // Why it cannot be switched off, or ''.
  fixed: string;
  // It is at another server than when it was allowed.
  moved: boolean;
};

// rank has the maker of an agent first, and what nobody can tell last.
const rank = (host: string): number =>
  host === '' ? 0 : host === UNKNOWN ? 2 : 1;

// sourceRows are the sources there are to allow, those of the limit that are gone at the end.
export function sourceRows(p: {
  c: Category;
  own: OwnDevice[];
  providers: ProvidersView | null;
  // The boss's own conversation, where that is known, and the device it is on.
  boss: Task | undefined;
  home?: OwnDevice;
}): SourceRow[] {
  const { c, own, providers } = p;
  const allowed = c.models?.sources ?? [];
  const mine = p.boss && sourceOf(p.boss.agent, p.boss.provider_id);
  const kinds = (Object.keys(agentName) as AgentKind[]).filter(
    (k) =>
      k === 'claude-code' ||
      own.some((o) =>
        o.d.info.agents?.some((a) => a.kind === k && a.installed),
      ),
  );
  const mineAt = p.boss ? loginHost(p.home?.d.info, p.boss.agent) : '';
  const row = (
    source: ModelSource,
    to: string,
    note: string,
    // Who gets it, of a login.
    host = '',
  ): SourceRow => {
    const login = !!loginIn(source);
    const at = allowed.find(
      (a) => a.source === source && (!login || (a.host ?? '') === host),
    );
    const on =
      !!at && allows({ on: true, sources: allowed }, source, providers, host);
    const used = source === mine && (!login || host === mineAt);
    return {
      key: `${source} ${host}`,
      source,
      host,
      name: sourceName(source, providers),
      label: calledAt(source, providers, host),
      to,
      note: [
        note,
        at && !on ? '换了服务地址，重新打开才能用' : '',
        used ? `${c.ways.name}自己在用` : '',
      ]
        .filter(Boolean)
        .join(' · '),
      on,
      moved: !!at && !on,
      fixed: on && used ? `${c.ways.name}自己正在用它，先给它换一个` : '',
    };
  };
  // One login may be set to go to somebody else on each device: every one who gets something is a row of its own.
  const logins = (k: AgentKind): SourceRow[] => {
    const at = new Map<string, string[]>();
    for (const o of own) {
      const a = o.d.info.agents?.find((x) => x.kind === k);
      if (!does(c, o.id) || !a?.installed || !(a.logged_in || a.sends_to))
        continue;
      const host = loginHost(o.d.info, k);
      at.set(host, [...(at.get(host) ?? []), o.name]);
    }
    const s = sourceOf(k);
    for (const a of allowed)
      if (a.source === s && !at.has(a.host ?? '')) at.set(a.host ?? '', []);
    if (!at.size) at.set('', []);
    return [...at]
      .sort(([a], [b]) => rank(a) - rank(b) || (a < b ? -1 : 1))
      .map(([host, names]) =>
        host === UNKNOWN
          ? row(
              s,
              '',
              `${names.map((n) => `“${n}”`).join('、')}上的不知道内容会发给谁，不能用`,
              host,
            )
          : row(
              s,
              host || companyOf(k, own),
              at.size > 1
                ? names.map((n) => `“${n}”`).join('、') || '现在没有设备发给它'
                : '',
              host,
            ),
      );
  };
  const where = (v: ProvidersView['providers'][number]) => {
    const can = own.filter(
      (o) =>
        does(c, o.id) &&
        (v.devices.find((d) => d.device_id === o.id)?.mode ?? 'off') !== 'off',
    );
    const may = own.filter((o) => does(c, o.id));
    if (can.length === may.length) return hostOf(v.provider.base_url);
    return can.length
      ? `只有“${can.map((o) => o.name).join('、')}”连得上`
      : `${c.ways.name}能用的设备都连不上`;
  };
  const listed = [
    ...kinds.flatMap(logins),
    ...(providers?.providers ?? []).map((v) =>
      row(sourceOf('', v.provider.id), v.provider.name, where(v)),
    ),
  ];
  const gone = !providers
    ? []
    : allowed
        .filter((a) => !listed.some((r) => r.source === a.source))
        .map((a) => row(a.source, '', '不算数，可以去掉'));
  return [...listed, ...gone];
}

type Allowed = { source: ModelSource; host?: string };

const sameSource = (a: Allowed, b: Allowed): boolean =>
  a.source === b.source &&
  (!loginIn(a.source) || (a.host ?? '') === (b.host ?? ''));

// withSource is the limit once a source is allowed or no longer. A provider is allowed for where it is now, which riftd
// notes; a login for who gets it on some device.
export const withSource = (
  l: ModelLimit,
  row: Allowed,
  on: boolean,
): ModelLimit => ({
  on: l.on,
  sources: [
    ...l.sources.filter((a) => !sameSource(a, row)),
    ...(on
      ? [
          {
            source: row.source,
            ...(loginIn(row.source) && row.host ? { host: row.host } : {}),
          },
        ]
      : []),
  ],
});

// firstLimit is what a limit begins with: what was picked before, and what the boss uses itself on its device.
export function firstLimit(
  l: ModelLimit | undefined,
  boss: Task | undefined,
  home?: OwnDevice,
): ModelLimit {
  const agent = boss?.agent ?? 'claude-code';
  const host = loginHost(home?.d.info, agent);
  // One nobody knows cannot be allowed: riftd then says what to do.
  const mine = {
    source: sourceOf(agent, boss?.provider_id),
    host: host === UNKNOWN ? '' : host,
  };
  const kept = { on: true, sources: l?.sources ?? [] };
  return kept.sources.some((a) => sameSource(a, mine))
    ? kept
    : withSource(kept, mine, true);
}

// tooOld are the devices that do the work of c without knowing such limits.
export const tooOld = (c: Category, own: OwnDevice[]): OwnDevice[] =>
  own.filter((o) => does(c, o.id) && !o.d.info.model_limits);

export type Widening = {
  title: string;
  // The part in between is what must not be missed.
  body: [string, string, string];
  facts: [string, string][];
  yes: string;
  no: string;
};

// after puts a space between Chinese and a name that begins otherwise.
const after = (name: string): string => (/^[!-~]/.test(name) ? ' ' : '') + name;

const NOTE = (name: string) =>
  `只有你能点这一下。${name}自己改不了，权限是“完全放行”也一样。`;

// widening is what the user agrees to with one more source, or with none kept out any more.
export function widening(
  c: Category,
  row: SourceRow | undefined,
  projects: string[],
): Widening & { note: string } {
  const name = c.ways.name;
  const all: [string, string] = [
    '涉及项目',
    projects.length ? projects.join('、') : '现在还没有项目',
  ];
  const later: [string, string] = ['以后', '不再逐次问你，随时可以改回来'];
  if (!row)
    return {
      title: `不再限制${name}能用的模型？`,
      body: [
        `以后${name}和它派出去的任务可以把`,
        '对话、代码和图片发给任何一家',
        '，新加的供应商也算。发出去的收不回来。',
      ],
      facts: [all, later],
      yes: '不限制',
      no: '还是限制',
      note: NOTE(name),
    };
  const via = passedOn(row.host) && theProgram(row.host);
  const to = via ? via.gets : row.to || row.name;
  return {
    title: `让${name}也能用${after(row.label)}？`,
    body: [
      `打开后，${name}和它派出去的任务可以把`,
      `对话、代码和图片${via ? '交给' : '发给'}${after(to)}`,
      `${via ? `，${via.lastly}` : ''}。发出去的收不回来。`,
    ],
    facts: [
      ['发到', [to, via && via.lastly, row.note].filter(Boolean).join(' · ')],
      all,
      later,
    ],
    yes: `打开${after(row.name)}`,
    no: '先不开',
    note: NOTE(name),
  };
}

export const modelsText = {
  title: '能用哪些模型',
  aside: (name: string) => `${name}自己和它派出去的任务`,
  label: '能用的模型',
  any: '哪家的都能用，以后新加的也能，和现在一样',
  only: (name: string) => `名单外的由 Rift 拦住，${name}自己放不开`,
  modes: [
    ['any', '不限制'],
    ['only', '只用选中的'],
  ] as const,
  later:
    '以后新加的供应商和 Agent 默认不能用，要你来这里打开。你自己新开的任务不受限制。',
  cannot:
    '任务自己上网、用命令把内容发出去；名单里的供应商再转给别人；你自己新开的任务用了名单外的模型。',
  tooOld: '更新这台设备上的 Rift 后，才能设总管能用哪些模型',
  use: '用哪个',
  useNote: '不设就和现在一样',
  useOnly: '只能从上面打开的里选',
  own: '在登录账号和供应商之间换，要换一段新对话',
  worker: '你点名要别的，在名单里就按你说的',
  anyWorker: '你点名要别的，就按你说的',
  same: (name: string) => `和${name}一样`,
  // On the phone, where there is less room.
  mobile: (name: string) =>
    `管${name}自己和它派出去的任务，名单外的由 Rift 拦住。你自己新开的不限。`,
  renew: (name: string) => `给${name}换一段新对话？`,
  renewNote:
    '登录账号和供应商之间不能在一段对话里换。它的设置、你的要求和记忆都跟着走，原来的对话归档，派出去的照常做。',
  notStarted: '还没开始工作，启动时再选',
};

// oldText asks what to do about devices that would not keep to a limit.
export const oldText = (c: Category, old: OwnDevice[], more: boolean) => {
  const names = old.map((o) => `“${o.name}”`).join('、');
  const it = old.length > 1 ? '它们' : '它';
  return {
    title: `${names}的 Rift 太旧，管不住`,
    body: more
      ? `${it}不认识模型名单。更新之前，先不让${it}做${c.ways.name}的事，免得内容发到名单外。你自己在那里开的、${c.ways.name}管的项目里的任务，这期间也会停用。`
      : `${it}不认识模型名单，而${c.ways.name}能用的设备都是这样。先更新，再设名单。`,
    yes: '先停用',
    no: '先不设名单',
  };
};

export type ChoiceGroup = {
  title: string;
  options: { value: string; label: string }[];
};

const SEP = '\n';

export const choiceValue = (c: ModelChoice | undefined): string =>
  c?.agent ? [c.agent, c.provider_id ?? '', c.model ?? ''].join(SEP) : '';

export function choiceOf(value: string): ModelChoice {
  const [agent, provider_id, model] = value.split(SEP);
  if (!agent) return {};
  return {
    agent: agent as AgentKind,
    ...(provider_id ? { provider_id } : {}),
    ...(model ? { model } : {}),
  };
}

// choiceGroups are the models within the limit of c, by source; one that is set and not on any list is there, too.
export function choiceGroups(p: {
  c: Category;
  info: Info | null;
  providers: ProvidersView | null;
  agents: AgentKind[];
  now?: ModelChoice;
}): ChoiceGroup[] {
  const out: ChoiceGroup[] = [];
  for (const agent of p.agents) {
    if (
      agent !== 'claude-code' &&
      !p.info?.agents?.some((a) => a.kind === agent && a.installed)
    )
      continue;
    for (const g of prefsGroups(agent, p.info, p.providers)) {
      const s = sourceOf(agent, g.provider_id);
      const named =
        !p.c.models?.on || p.c.models.sources.some((a) => a.source === s);
      if (loginIn(s) ? !named : !allows(p.c.models, s, p.providers)) continue;
      const options = g.models.map((m) => ({
        value: choiceValue({ agent, provider_id: g.provider_id, model: m.id }),
        label: m.label,
      }));
      if (!g.provider_id && options.length === 0)
        options.push({ value: choiceValue({ agent }), label: '默认模型' });
      if (options.length)
        out.push({
          title: g.provider_id ? g.title : loginName(agent),
          options,
        });
    }
  }
  const now = choiceValue(p.now);
  if (now && !out.some((g) => g.options.some((o) => o.value === now)))
    out.unshift({
      title: sourceName(
        sourceOf(p.now!.agent!, p.now!.provider_id),
        p.providers,
      ),
      options: [{ value: now, label: p.now!.model || '默认模型' }],
    });
  return out;
}

// choiceFrom is where a choice is from, as said beside what else there is to say of it; '' without one.
export const choiceFrom = (groups: ChoiceGroup[], value: string): string =>
  groups.find((g) => value && g.options.some((o) => o.value === value))
    ?.title ?? '';

// crosses is whether the boss has to begin a new conversation to go on with another choice.
export const crosses = (boss: Task, to: ModelChoice): boolean =>
  !boss.provider_id !== !to.provider_id;
