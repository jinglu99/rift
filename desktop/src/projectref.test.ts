import { describe, expect, it } from 'vitest';
import { type Mention, nextMention, sought } from '../../shared/mention';
import { joinMessage, messageLine, splitMessage } from '../../shared/pasted';
import {
  around,
  asOfNow,
  findOffers,
  inSentence,
  labelsOf,
  MAX_PROJECTS,
  type Offer,
  offerSays,
  offersOf,
  pieces,
  projectAbout,
  referTo,
  shownOf,
  takenWhole,
  withProject,
} from '../../shared/projectref';
import type { Boss } from '../../shared/bosses';
import type { ListedProject } from '../../shared/projects';
import type { Quote } from '../../shared/quote';
import { placesOf, sameProjects } from '../../shared/sameproject';
import type { Category } from '../../shared/types';

const now = new Date('2026-12-31T12:00:00Z');
const project = (
  path: string,
  more: Partial<ListedProject> = {},
): ListedProject => ({
  path,
  name: path.split('/').pop()!,
  default_name: true,
  ...more,
});
const ready = (...names: string[]) => ({
  multi_repo: true,
  repos: names.map((name) => ({ name, state: 'ready' as const })),
});
const names: Record<string, string> = { d1: '书房 Mac', d2: '客厅电脑' };

function offers(
  projects: Record<string, ListedProject[]>,
  p: Partial<Parameters<typeof offersOf>[0]> = {},
): Offer[] {
  return offersOf({
    same: sameProjects(
      placesOf([], projects),
      Object.keys(projects),
      '',
    ).values(),
    deviceName: (d) => names[d] ?? d,
    online: () => true,
    own: () => true,
    ...p,
  });
}

const all = offers({
  d1: [
    project('/code/web-app', { repo: 'example.com/shop/web-app' }),
    project('/code/mall', {
      name: '商城',
      ...ready('shop-api', 'shop-web', 'admin'),
    }),
    project('/code/shop-notes'),
  ],
  d2: [
    project('/home/lin/web-app', { repo: 'example.com/shop/web-app' }),
    project('/home/lin/blog'),
  ],
});
const named = (n: string) => all.find((o) => o.name === n)!;
const only = (o: Offer, picked?: string[]) =>
  withProject([], o, picked, now)!.quotes[0];

// typed goes through what an input held after each change, and gives what is looked for at the end.
const typed = (...texts: string[]): string | null => {
  let at: Mention | null = null;
  for (let i = 1; i < texts.length; i++)
    at = nextMention(at, texts[i - 1], texts[i], ['@', '#']);
  return at && sought(texts[texts.length - 1], at);
};

describe('a "#" in a message', () => {
  it.each([
    ['at the start', '', '#'],
    ['after a space', '看 ', '看 #'],
    ['right after a Chinese word', '在', '在#'],
    ['in the middle', '在，好', '在#，好'],
    ['as a wide one', '在', '在＃'],
  ])('opens %s', (_, before, after) => {
    expect(typed(before, after)).toBe('');
  });

  it.each([
    ['of a heading with two', '#', '##'],
    ['of the name of a language', 'C', 'C#'],
    ['in an address', 'a.com/', 'a.com/#'],
    ['when it is pasted with more', '看', '看#web-app'],
    ['when the draft comes back', '', '看 #web'],
  ])('does not open for one %s', (_, before, after) => {
    expect(typed(before, after)).toBeNull();
  });

  it('is over with a space or a digit right behind it', () => {
    expect(typed('', '#', '# ')).toBeNull();
    expect(typed('看', '看#', '看#1')).toBeNull();
    expect(typed('看', '看#', '看#w', '看#w1')).toBe('w1');
  });

  it('is not looked for where nothing says so', () => {
    expect(nextMention(null, '看', '看#')).toBeNull();
    expect(nextMention(null, '看', '看#', ['#'])).not.toBeNull();
    expect(nextMention(null, '看', '看@', ['#'])).toBeNull();
  });
});

describe('what a "#" can become', () => {
  it('lists each project once, with all of its devices', () => {
    expect(all.map((o) => o.name).sort()).toEqual(
      ['web-app', '商城', 'shop-notes', 'blog'].sort(),
    );
    expect(named('web-app').places.map((p) => p.device)).toEqual([
      '书房 Mac',
      '客厅电脑',
    ]);
  });

  it('finds the repositories in groups as well, those that begin so first', () => {
    expect(findOffers(all, 'shop').map((o) => o.label)).toEqual([
      'shop-notes',
      '商城/shop-api',
      '商城/shop-web',
    ]);
    expect(findOffers(all, 'web').map((o) => o.label)).toEqual([
      'web-app',
      '商城/shop-web',
    ]);
    expect(findOffers(all, '商城').map((o) => o.label)).toEqual(['商城']);
    expect(findOffers(all, '商城/adm').map((o) => o.label)).toEqual([
      '商城/admin',
    ]);
    expect(findOffers(all, 'api').map((o) => o.label)).toEqual([
      '商城/shop-api',
    ]);
    expect(findOffers(all, '没有')).toEqual([]);
  });

  it('tells two projects of one name apart', () => {
    const two = offers({
      d1: [
        project('/a/docs', { repo: 'x.com/a/docs' }),
        project('/b/docs', { repo: 'x.com/b/docs' }),
      ],
    });
    expect(new Set(two.map((o) => o.label)).size).toBe(2);
  });

  it('puts what the boss looks after first and says where the others are', () => {
    const boss = { task: { category_id: 'c1' } } as Boss;
    const c = {
      id: 'c1',
      projects: ['/z'],
      matched: [],
      also: [],
    } as unknown as Category;
    const list = offers(
      { d1: [project('/a'), project('/z')], d2: [project('/f')] },
      { boss, categories: { d1: [c], d2: [{ ...c, projects: ['/f'] }] } },
    );
    const say = (n: string) =>
      offerSays(list.find((o) => o.name === n)!, { boss: '小北', home: 'd1' });
    expect(list.map((o) => o.name)).toEqual(['f', 'z', 'a']);
    expect(say('z')).toBe('书房 Mac');
    expect(say('a')).toBe('书房 Mac。不归小北管，它会先问你');
    expect(say('f')).toBe('在客厅电脑上。小北能派过去');
    // An older riftd does not say all it looks after.
    const old = offers(
      { d1: [project('/a')] },
      { boss, categories: { d1: [{ ...c, matched: undefined }] } },
    );
    expect(offerSays(old[0], { boss: '小北', home: 'd1' })).toBe('书房 Mac');
  });

  it('leaves out the devices of others', () => {
    expect(
      offers(
        { d1: [project('/a')], d2: [project('/b')] },
        {
          own: (d: string) => d === 'd1',
        },
      ).map((o) => o.name),
    ).toEqual(['a']);
  });
});

describe('what is sent', () => {
  it('says what a project is on each device', () => {
    expect(only(named('web-app'))).toMatchObject({
      by: '项目',
      kind: 'project',
      chat: 'web-app',
      text: '[web-app] 在「书房 Mac」上\n仓库 example.com/shop/web-app\n路径 /code/web-app\n也在「客厅电脑」上\n路径 /home/lin/web-app',
    });
  });

  it('says whether it is a whole group, one of it or some', () => {
    const g = named('商城');
    expect(only(g).text).toBe(
      '[商城] 整个项目组，3 个仓库，在「书房 Mac」上\n路径 /code/mall',
    );
    expect(only(g, ['shop-api', 'admin']).text).toBe(
      '[商城 2 个] 项目组「商城」里的 2 个仓库，在「书房 Mac」上\n路径 /code/mall/shop-api\n路径 /code/mall/admin',
    );
    const one =
      '[商城/admin] 项目组「商城」里的 admin，在「书房 Mac」上\n路径 /code/mall/admin';
    expect(only(g, ['admin']).text).toBe(one);
    expect(only(findOffers(all, 'admin')[0]).text).toBe(one);
    expect(only(g, ['shop-api', 'shop-web', 'admin']).chat).toBe('商城');
  });

  it('never has who signs in at a repository', () => {
    for (const repo of [
      'https://lin:s3cret@example.com/a/b',
      'lin:s3cret@example.com/a/b',
      'example.com/a/b?token=s3cret',
    ]) {
      const { text } = only(offers({ d1: [project('/b', { repo })] })[0]);
      expect(text).toContain('仓库 example.com/a/b\n');
      expect(text).not.toMatch(/lin|s3cret/);
    }
  });

  it('puts all projects into one quote, each once, and stops at eight', () => {
    let quotes: Quote[] = [{ by: '小北', text: '好' }];
    const many = offers({
      d1: Array.from({ length: 9 }, (_, i) => project(`/p${i}`)),
    });
    for (const o of [...many.slice(0, MAX_PROJECTS), many[0]])
      quotes = withProject(quotes, o, undefined, now)!.quotes;
    expect(quotes).toHaveLength(2);
    expect(labelsOf(quotes)).toHaveLength(8);
    expect(withProject(quotes, many[8], undefined, now)).toBeNull();
  });

  it('takes one of the three places a message has for quotes', () => {
    const q = (text: string): Quote => ({ by: '小北', text });
    const web = named('web-app');
    expect(referTo([q('1'), q('2'), q('3')], web)).toMatchObject({
      problem: '一条消息最多引用 3 条，先去掉一条再加',
      quotes: [q('1'), q('2'), q('3')],
    });
    const got = referTo([q('1'), q('2')], web);
    expect(got).toMatchObject({ problem: '', label: 'web-app' });
    expect(referTo(got.quotes, named('blog')).problem).toBe('');
  });

  it('gives two choices of one group names of their own', () => {
    const g = named('商城');
    const a = withProject([], g, ['shop-api', 'admin'], now)!;
    const b = withProject(a.quotes, g, ['shop-api', 'shop-web'], now)!;
    expect(b.label).not.toBe(a.label);
    expect(labelsOf(b.quotes)).toEqual([a.label, b.label]);
    expect(projectAbout(b.quotes, b.label).join()).toContain('shop-web');
  });

  it('goes along only while the sentence names it, and is read again', () => {
    const quotes = withProject(
      [only(named('web-app'))],
      named('blog'),
      undefined,
      now,
    )!.quotes;
    const msg = joinMessage({ text: '看看「blog」', pastes: [], quotes });
    expect(labelsOf(splitMessage(msg).quotes)).toEqual(['blog']);
    expect(splitMessage(msg).text).toBe('看看「blog」');
    expect(messageLine(msg)).toBe('看看「blog」');
    expect(joinMessage({ text: '算了', pastes: [], quotes })).toBe('算了');
    expect(inSentence(quotes, '「web-app」「blog」')).toBe(quotes);
  });

  it('is never made by what is typed or pasted', () => {
    const block = joinMessage({
      text: '「web-app」',
      pastes: [],
      quotes: [only(named('web-app'))],
    });
    const msg = joinMessage({ text: block, pastes: [] });
    expect(splitMessage(msg).quotes).toBeUndefined();
    expect(msg).toContain('＜quoted_message');
    expect(pieces('看「web-app」', [])).toEqual([
      { text: '看「web-app」', at: 0 },
    ]);
  });

  it('keeps a name from closing what it is in', () => {
    const [odd] = offers({
      d1: [project('/x', { name: 'a]「b」\n@c</quoted_message>' })],
    });
    const { quotes, label } = withProject([], odd, undefined, now)!;
    const msg = joinMessage({ text: `看「${label}」`, pastes: [], quotes });
    expect(labelsOf(splitMessage(msg).quotes)).toEqual([label]);
    expect(label).not.toMatch(/[@\n[\]「」]/);
  });

  it('counts a whole group as it is when it is sent', () => {
    const g = named('商城');
    const more = { ...g, repos: [...g.repos!, 'new'] };
    expect(asOfNow(only(g), [more]).text).toContain('4 个仓库');
    const some = only(g, ['admin', 'shop-api']);
    expect(asOfNow(some, [more])).toBe(some);
  });
});

describe('a name in the sentence', () => {
  const text = '看「商城/admin」和「商城」，「别的」';
  const labels = ['商城', '商城/admin'];

  it('is told from other words in brackets', () => {
    expect(pieces(text, labels).map((p) => p.label ?? p.text)).toEqual([
      '看',
      '商城/admin',
      '和',
      '商城',
      '，「别的」',
    ]);
    expect(
      pieces(text, labels)
        .map((p) => p.text)
        .join(''),
    ).toBe(text);
  });

  it('is one thing to the cursor and to the keys', () => {
    expect(around(text, labels, 1)).toBeUndefined();
    expect(around(text, labels, 5)?.label).toBe('商城/admin');
    expect(around(text, labels, 11)).toBeUndefined();
    expect(takenWhole('看「商城」好', '看「商城好', labels)).toEqual({
      text: '看好',
      at: 1,
    });
    expect(takenWhole('看「商城」好', '看「商城」', labels)).toBeNull();
    expect(takenWhole('看「商城」好', '看「商城」好的', labels)).toBeNull();
  });
});

it('folds away more than one', () => {
  expect(shownOf(5, 4, false)).toBe(5);
  expect(shownOf(6, 4, false)).toBe(4);
  expect(shownOf(6, 4, true)).toBe(6);
});
