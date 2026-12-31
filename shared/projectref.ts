import { localTime, MAX_QUOTES, type Quote, TOO_MANY_QUOTES } from './quote';
import { pathTail } from './projects';
import type { SameProject } from './sameproject';
import type { Boss, DeviceCategories } from './bosses';

// Which projects a message to a boss is about (decision 0294). The sentence keeps the name of each, and all of them go
// along in one quote, which says what each is on which device. riftd looks them up in its own list before the agent gets
// them (internal/protocol/projectref.go reads the same form).

export const MAX_PROJECTS = 8;
export const TOO_MANY_PROJECTS = `一条消息最多引用 ${MAX_PROJECTS} 个项目，先去掉一个再加`;

const BY = '项目';
const MOST_NAME = 60;

// Offer is what a "#" can become: a project, a whole project group, or one repository in a group.
export type Offer = {
  key: string;
  name: string;
  // As it stands in the sentence.
  label: string;
  repo?: string;
  repoDir?: string;
  // The devices it is on, that of the boss first; device is what the user calls it.
  places: OfferPlace[];
  // The repositories in a project group.
  repos?: string[];
  // The group a single repository is in.
  of?: Offer;
  // Whether the boss looks after it; undefined while that cannot be told.
  mine?: boolean;
};

export type OfferPlace = {
  id: string;
  device: string;
  path: string;
  online: boolean;
  repos?: string[];
};

// one is a name on one line that says nothing to a machine: it closes neither the brackets it is written in nor names a
// file for Claude Code to attach.
const one = (s: string) =>
  s
    .replace(/\s+/g, ' ')
    .replaceAll('@', '＠')
    .replaceAll('[', '【')
    .replaceAll(']', '】')
    .replaceAll('「', '『')
    .replaceAll('」', '』')
    .trim();

const clip = (s: string) => {
  const all = [...s];
  return all.length > MOST_NAME ? `${all.slice(0, MOST_NAME).join('')}…` : s;
};

// address is where a repository is, without who signs in there.
const address = (repo: string) =>
  repo
    .replace(/^[a-z+]+:\/\//i, '')
    .replace(/^[^/]*@/, '')
    .replace(/[?#\s].*$/, '');

const lines = (path: string) => /[\n\r]/.test(path);

// offersOf are the user's projects in the order they are offered: those the boss looks after first, then by when they
// were last used.
export function offersOf(p: {
  same: Iterable<SameProject>;
  // The name of a device as it goes by among all of them, not "this one".
  deviceName: (device: string) => string;
  online: (device: string) => boolean;
  // Only the user's own devices: a boss gets to no others.
  own: (device: string) => boolean;
  boss?: Boss;
  categories?: DeviceCategories;
}): Offer[] {
  const seen = new Set<string>();
  const out: { offer: Offer; used: number }[] = [];
  const holds = holder(p.boss, p.categories ?? {});
  for (const s of p.same) {
    if (seen.has(s.key)) continue;
    seen.add(s.key);
    const at = s.places.filter(
      (x) => x.project && p.own(x.device) && !lines(x.path),
    );
    if (at.length === 0) continue;
    // Where the boss is comes first.
    const near = (x: { device: string }) => Number(x.device === p.boss?.device);
    at.sort((a, b) => near(b) - near(a));
    const places = at.map((x): OfferPlace => {
      const repos = x.project!.multi_repo
        ? (x.project!.repos ?? [])
            .filter((r) => r.state === 'ready' && !lines(r.name))
            .map((r) => r.name)
        : undefined;
      return {
        id: x.device,
        device: one(p.deviceName(x.device)),
        path: x.path,
        online: p.online(x.device),
        ...(repos ? { repos } : {}),
      };
    });
    const repos = [...new Set(places.flatMap((x) => x.repos ?? []))].sort(
      (a, b) => a.localeCompare(b),
    );
    const from = at.find((x) => x.project!.repo)?.project;
    const held = at.map((x) => holds(x.device, x.path));
    const mine = held.includes(true)
      ? true
      : held.includes(undefined)
        ? undefined
        : false;
    out.push({
      used: Math.max(
        ...at.map((x) => Date.parse(x.project!.last_used_at ?? '') || 0),
      ),
      offer: {
        key: s.key,
        name: one(s.name),
        label: clip(one(s.name)),
        places,
        ...(from ? { repo: address(from.repo!) } : {}),
        ...(from?.repo_dir ? { repoDir: from.repo_dir } : {}),
        ...(places.some((x) => x.repos) ? { repos } : {}),
        ...(p.boss && mine !== undefined ? { mine } : {}),
      },
    });
  }
  return out
    .sort(
      (a, b) =>
        Number(b.offer.mine === true) - Number(a.offer.mine === true) ||
        b.used - a.used ||
        a.offer.name.localeCompare(b.offer.name),
    )
    .map((x) => x.offer);
}

// holder tells whether a boss looks after a project, as far as the device it is on has said so.
function holder(boss: Boss | undefined, all: DeviceCategories) {
  return (device: string, path: string): boolean | undefined => {
    const list = all[device];
    const c = list?.find((x) => x.id === boss?.task.category_id);
    if (!c?.matched) return undefined;
    return (
      c.projects.includes(path) ||
      c.matched.includes(path) ||
      !!c.also?.includes(path)
    );
  };
}

// member is one repository of a project group as something to refer to.
const member = (g: Offer, repo: string): Offer => ({
  key: `${g.key}/${repo}`,
  name: one(repo),
  label: clip(one(`${g.name}/${repo}`)),
  places: g.places.filter((x) => x.repos?.includes(repo)),
  of: g,
  ...(g.mine === undefined ? {} : { mine: g.mine }),
});

const plain = (s: string) => s.toLowerCase().replace(/\s+/g, '');

// findOffers are those with q in their name, also the repositories in groups; those that begin with it come first.
// Without q they are the projects and groups.
export function findOffers(all: Offer[], q: string): Offer[] {
  const want = plain(q);
  if (!want) return all;
  const found = all.flatMap((o) => [
    ...(plain(o.name).includes(want) ? [o] : []),
    ...(o.repos ?? [])
      .filter((r) =>
        plain(want.includes('/') ? `${o.name}/${r}` : r).includes(want),
      )
      .map((r) => member(o, r)),
  ]);
  const first = (o: Offer) => plain(o.name).startsWith(want);
  return [...found.filter(first), ...found.filter((o) => !first(o))];
}

// offerSays is the line below a name in the list.
export function offerSays(
  o: Offer,
  p: {
    // The boss and the device it is on.
    boss: string;
    home: string;
    // The devices its work may be done on; none for any.
    devices?: string[];
    // Repositories of groups are listed as well.
    mixed?: boolean;
  },
): string {
  if (o.of) return `${o.of.name}里的，只引用这一个`;
  const names = o.places.map((x) => x.device).join('、');
  const near = o.places.some((x) => x.id === p.home);
  const off = o.places.every((x) => !x.online) ? '，现在离线' : '';
  const asks = o.mine === false ? `。不归${p.boss}管，它会先问你` : '';
  const goes =
    !near &&
    !off &&
    o.mine &&
    (!p.devices?.length || o.places.some((x) => p.devices!.includes(x.id)))
      ? `。${p.boss}能派过去`
      : '';
  if (o.repos)
    return `项目组，${o.repos.length} 个，点一下是整组${near && !off ? '' : `。在${names}上${off}`}${asks}`;
  return near
    ? `${p.mixed ? '单独的项目，' : ''}${names}${off}${asks}`
    : `在${names}上${off}${asks || goes}`;
}

// Named is one project a message is about: its name in the sentence and what the agent is told of it.
export type Named = { label: string; text: string };

const at = (device: string) => `在「${device}」上`;

// refer is what is sent of an offer, or of some of the repositories in a group.
export function refer(o: Offer, picked?: string[]): Named {
  const some = picked && o.repos && picked.length < o.repos.length;
  if (some && picked.length === 1) return refer(member(o, picked[0]));
  const { label, what, places, paths } = some
    ? {
        label: clip(`${o.name} ${picked.length} 个`),
        what: `项目组「${o.name}」里的 ${picked.length} 个仓库，`,
        // Where it is without some of them, only the others are named.
        places: o.places.filter((x) =>
          picked.some((r) => x.repos?.includes(r)),
        ),
        paths: (x: OfferPlace) =>
          picked
            .filter((r) => x.repos?.includes(r))
            .map((r) => `${x.path}/${r}`),
      }
    : {
        label: o.label,
        what: o.of
          ? `项目组「${o.of.name}」里的 ${o.name}，`
          : o.repos
            ? `整个项目组，${o.repos.length} 个仓库，`
            : '',
        places: o.places,
        paths: (x: OfferPlace) => [
          o.of ? `${x.path}/${o.key.slice(o.of.key.length + 1)}` : x.path,
        ],
      };
  const repo =
    !o.of && o.repo && !o.repos
      ? [`仓库 ${o.repo}${o.repoDir ? ` 里的 ${o.repoDir}` : ''}`]
      : [];
  return {
    label,
    text: places
      .flatMap((x, i) => [
        i === 0 ? `[${label}] ${what}${at(x.device)}` : `也${at(x.device)}`,
        ...(i === 0 ? repo : []),
        ...paths(x).map((p) => `路径 ${p}`),
      ])
      .join('\n'),
  };
}

const heads = /^\[([^\]\n]+)\] /;

// projectsIn are the projects a quote names.
export function projectsIn(q: Quote): Named[] {
  if (q.kind !== 'project') return [];
  const out: Named[] = [];
  for (const line of q.text.split('\n')) {
    const label = heads.exec(line)?.[1];
    if (label) out.push({ label, text: line });
    else if (out.length) out[out.length - 1].text += `\n${line}`;
  }
  return out;
}

const quoteOf = (all: Named[], now: Date): Quote => {
  const when = localTime(now.toISOString());
  return {
    by: BY,
    ...(when ? { at: when } : {}),
    kind: 'project',
    chat: all.map((n) => n.label).join('、'),
    text: all.map((n) => n.text).join('\n'),
  };
};

// labelsOf are the names in a message's sentence that stand for projects.
export const labelsOf = (quotes: Quote[] | undefined): string[] =>
  (quotes ?? []).flatMap((q) => projectsIn(q).map((n) => n.label));

// withProject adds one more to what a message quotes: all projects are in one quote. label is what it is called in the
// sentence, where another one may have its name already. It is null when they would be too many.
export function withProject(
  quotes: Quote[],
  o: Offer,
  picked: string[] | undefined,
  now: Date,
): { quotes: Quote[]; label: string } | null {
  const had = quotes.flatMap(projectsIn);
  let add = refer(o, picked);
  const taken = (n: Named) =>
    had.some((h) => h.label === n.label && h.text !== n.text);
  if (taken(add)) {
    const more = picked?.map(one).join('、') ?? pathTail(o.places[0].path);
    const label = clip(`${o.name} · ${more}`);
    add = { label, text: add.text.replace(heads, () => `[${label}] `) };
  }
  const all = [...had.filter((h) => h.label !== add.label), add];
  if (all.length > MAX_PROJECTS) return null;
  const q = quoteOf(all, now);
  const i = quotes.findIndex((x) => x.kind === 'project');
  return {
    label: add.label,
    quotes: i < 0 ? [...quotes, q] : quotes.map((x, j) => (j === i ? q : x)),
  };
}

// referTo is withProject for a message that holds no more quotes than one may; problem says why it does not go.
export function referTo(
  quotes: Quote[],
  o: Offer,
  picked?: string[],
): { quotes: Quote[]; label: string; problem: string } {
  const next = withProject(quotes, o, picked, new Date());
  const problem = !next
    ? TOO_MANY_PROJECTS
    : next.quotes.length > MAX_QUOTES
      ? TOO_MANY_QUOTES
      : '';
  return next && !problem
    ? { ...next, problem }
    : { quotes, label: '', problem };
}

// inSentence leaves out the projects whose names the user took out of the sentence again: what is not read there is not
// sent either.
export function inSentence(quotes: Quote[], text: string): Quote[] {
  if (!quotes.some((q) => q.kind === 'project')) return quotes;
  let same = true;
  const out = quotes.flatMap((q) => {
    if (q.kind !== 'project') return [q];
    const all = projectsIn(q);
    const left = all.filter((n) => text.includes(`「${n.label}」`));
    if (left.length === all.length && all.length > 0) return [q];
    same = false;
    return left.length
      ? [
          {
            ...q,
            chat: left.map((n) => n.label).join('、'),
            text: left.map((n) => n.text).join('\n'),
          },
        ]
      : [];
  });
  return same ? quotes : out;
}

// asOfNow has a whole group be what is in it when the message is sent.
export function asOfNow(q: Quote, offers: Offer[]): Quote {
  if (q.kind !== 'project') return q;
  const all = projectsIn(q);
  const now = all.map((n) => {
    const o = offers.find((x) => x.repos && x.label === n.label);
    return o && / 整个项目组，/.test(n.text) ? refer(o) : n;
  });
  return now.every((n, i) => n.text === all[i].text)
    ? q
    : { ...q, text: now.map((n) => n.text).join('\n') };
}

export type Piece = { text: string; label?: string; at: number };

// pieces parts a sentence at the names that stand for projects; those are without their brackets in label.
export function pieces(text: string, labels: string[]): Piece[] {
  const out: Piece[] = [];
  let from = 0;
  const upTo = (to: number) => {
    if (to > from) out.push({ text: text.slice(from, to), at: from });
  };
  for (let i = text.indexOf('「'); i >= 0; i = text.indexOf('「', i + 1)) {
    if (i < from) continue;
    const label = labels.find((l) => text.startsWith(`「${l}」`, i));
    if (label === undefined) continue;
    upTo(i);
    from = i + label.length + 2;
    out.push({ text: text.slice(i, from), label, at: i });
  }
  upTo(text.length);
  return out;
}

// around is the name the cursor is in, not at an end of.
export const around = (
  text: string,
  labels: string[],
  caret: number,
): Piece | undefined =>
  pieces(text, labels).find(
    (p) =>
      p.label !== undefined && p.at < caret && caret < p.at + p.text.length,
  );

// takenWhole takes out all of a name of which a key took one character: it is one thing to the user. at is where the
// cursor is then. It is null when nothing of the kind happened.
export function takenWhole(
  before: string,
  after: string,
  labels: string[],
): { text: string; at: number } | null {
  if (after.length !== before.length - 1) return null;
  const hit = pieces(before, labels).find(
    (p) =>
      p.label !== undefined &&
      before.slice(0, p.at) === after.slice(0, p.at) &&
      before.slice(p.at + p.text.length) ===
        after.slice(p.at + p.text.length - 1) &&
      !after.startsWith(p.text, p.at),
  );
  return hit
    ? {
        text: before.slice(0, hit.at) + before.slice(hit.at + hit.text.length),
        at: hit.at,
      }
    : null;
}

// projectAbout is what a click on a name shows, in lines for the user.
export function projectAbout(
  quotes: Quote[] | undefined,
  label: string,
): string[] {
  const found = (quotes ?? [])
    .flatMap(projectsIn)
    .find((n) => n.label === label);
  return found ? found.text.replace(heads, '').split('\n') : [];
}

// noOffer says that no project is called q, and which devices may have one that cannot be seen now.
export const noOffer = (
  q: string,
  away: string[],
): { text: string; note: string } => ({
  text: q.trim() ? `没有找到叫「${q.trim()}」的项目` : '还没有项目',
  note: away.length
    ? `${away.map((d) => `「${d}」`).join('、')}现在离线，上面的可能找不到`
    : '',
});

// shownOf is how many of a list are there before it is unfolded: one alone is not folded away.
export const shownOf = (count: number, few: number, open: boolean): number =>
  open || count <= few + 1 ? count : few;
export const FEW_OFFERS = 4;
export const FEW_REPOS = 5;
