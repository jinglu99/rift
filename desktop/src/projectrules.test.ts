import { describe, expect, it } from 'vitest';
import {
  apart,
  byteLength,
  claudeTooOld,
  type Draft,
  fileSays,
  holds,
  isDirty,
  lengthSays,
  openDraft,
  refresh,
  reread,
  ruleCards,
  rulesNotes,
  rulesSummary,
  saved,
} from '../../shared/projectrules';
import type { AgentInfo, ProjectRules, RuleFile } from '../../shared/types';

const none = (name: string): RuleFile => ({ name, state: 'missing' });
const file = (name: string, text: string, version = 'v1'): RuleFile => ({
  name,
  state: 'ready',
  text,
  version,
});
const rules = (over: Partial<ProjectRules> = {}): ProjectRules => ({
  path: '/srv/team',
  agents: none('AGENTS.md'),
  claude: none('CLAUDE.md'),
  ...over,
});
const agents = file('AGENTS.md', '# 规范\n');
const claude = file('CLAUDE.md', '# Rules\n');
const shown = (r: ProjectRules) =>
  ruleCards(r).map((c) => `${c.file.name}：${c.who}`);

describe('which files are shown and who reads them', () => {
  const both = 'AGENTS.md：Claude Code 和 Antigravity 都会读';
  it.each<[string, Partial<ProjectRules>, string[]]>([
    ['neither is there', {}, [both]],
    ['only AGENTS.md', { agents }, [both]],
    [
      'only CLAUDE.md',
      { claude },
      ['CLAUDE.md：只有 Claude Code 读，Antigravity 读不到'],
    ],
    [
      'both, each on its own',
      { agents, claude },
      ['AGENTS.md：只有 Antigravity 读', 'CLAUDE.md：只有 Claude Code 读'],
    ],
    [
      'a CLAUDE.md that only names AGENTS.md',
      { agents, claude: file('CLAUDE.md', '@AGENTS.md'), claude_uses: 'only' },
      [both],
    ],
    [
      'one that names an AGENTS.md still to be written',
      { claude: file('CLAUDE.md', '@AGENTS.md'), claude_uses: 'only' },
      [both],
    ],
    [
      'a CLAUDE.md that is a link to AGENTS.md',
      {
        agents,
        claude: { name: 'CLAUDE.md', state: 'blocked', problem: '是符号链接' },
        claude_uses: 'same',
      },
      [both],
    ],
    [
      'an empty CLAUDE.md, which keeps Claude Code from nothing',
      { agents, claude: file('CLAUDE.md', ' \r\n') },
      [both],
    ],
    [
      'a CLAUDE.md with rules of its own that names AGENTS.md as well',
      { agents, claude, claude_uses: 'also' },
      ['AGENTS.md：Antigravity 会读', 'CLAUDE.md：只有 Claude Code 读'],
    ],
    [
      'a CLAUDE.md that riftd does not touch',
      {
        agents,
        claude: { name: 'CLAUDE.md', state: 'blocked', problem: '太长' },
      },
      ['AGENTS.md：只有 Antigravity 读', 'CLAUDE.md：只有 Claude Code 读'],
    ],
  ])('%s', (_, over, want) => {
    expect(shown(rules(over))).toEqual(want);
  });

  it('says that the named file is out of reach only where it is', () => {
    const note = (over: Partial<ProjectRules>) =>
      ruleCards(rules({ agents, claude, ...over }))[1].note ?? '';
    expect(note({ claude_uses: 'also' })).toContain('读不到引用的 AGENTS.md');
    expect(note({})).toBe('');
    expect(apart(rules({ agents, claude }))).toBe(true);
    expect(apart(rules({ agents, claude, claude_uses: 'also' }))).toBe(false);
    expect(apart(rules({ agents }))).toBe(false);
  });
});

describe('what the user typed', () => {
  const typed = (d: Draft, text: string): Draft => ({ ...d, text });

  it('is not a change when only the line ends differ', () => {
    const d = openDraft(file('AGENTS.md', '一\r\n二\r\n'));
    expect(d.text).toBe('一\n二\n');
    expect(isDirty(d)).toBe(false);
    expect(isDirty(typed(d, '一\n'))).toBe(true);
  });

  it('is set aside when the file is read again', () => {
    const d = {
      ...typed(openDraft(file('AGENTS.md', '旧')), '我写的'),
      changed: true,
    };
    const now = reread(d, file('AGENTS.md', '别人写的', 'v2'));
    expect(now).toEqual({
      base: file('AGENTS.md', '别人写的', 'v2'),
      text: '别人写的',
      changed: false,
      kept: ['我写的'],
    });
    const again = reread(typed(now, '又写的'), none('AGENTS.md'));
    expect(again.kept).toEqual(['我写的', '又写的']);
    expect(again.text).toBe('');
    expect(holds(again)).toBe(true);
  });

  it('is not set aside when the file has it, or there is none', () => {
    const d = openDraft(file('AGENTS.md', '旧'));
    const now = file('AGENTS.md', '新\r\n', 'v2');
    expect(reread(typed(d, '新\n'), now).kept).toEqual([]);
    expect(reread(typed(d, ''), now).kept).toEqual([]);
    expect(reread(d, now).kept).toEqual([]);
    expect(holds(reread(d, now))).toBe(false);
  });

  it('stays, with what it was typed over, when the other file is saved', () => {
    const d = typed(openDraft(claude), '我写的');
    expect(refresh(d, file('CLAUDE.md', '别人写的', 'v2'))).toBe(d);
    expect(refresh(openDraft(claude), file('CLAUDE.md', 'x', 'v2')).text).toBe(
      'x',
    );
    expect(refresh(undefined, claude).text).toBe('# Rules\n');
    expect(
      refresh({ ...openDraft(claude), kept: ['旧稿'] }, claude).kept,
    ).toEqual(['旧稿']);
  });

  it('stays when it was typed on while saving', () => {
    const d = typed(openDraft(none('AGENTS.md')), '一二');
    const after = saved(d, file('AGENTS.md', '一'));
    expect(after.text).toBe('一二');
    expect(isDirty(after)).toBe(true);
  });
});

describe('what is said of a file', () => {
  const now = new Date('2026-12-31T12:00:00');
  const at = (iso: string) =>
    fileSays({ ...agents, changed_at: new Date(iso).toISOString() }, now);
  it('counts lines and says when it changed', () => {
    expect(at('2026-12-31T11:59:40')).toBe('1 行，刚刚改过');
    expect(at('2026-12-31T11:58:00')).toBe('1 行，2 分钟前改过');
    expect(at('2026-12-28T09:00:00')).toBe('1 行，12月28日改过');
    expect(fileSays(file('AGENTS.md', '一\r\n\r\n三'), now)).toBe('3 行');
    expect(fileSays(file('AGENTS.md', ''), now)).toBe('是空的');
    expect(fileSays(none('AGENTS.md'), now)).toBe('还没有，保存后新建');
  });

  it('sums them up on the page of the project', () => {
    expect(rulesSummary(rules(), now)).toEqual({
      names: '',
      says: '还没有',
      none: true,
    });
    expect(rulesSummary(rules({ agents }), now)).toEqual({
      names: 'AGENTS.md',
      says: '1 行',
      none: false,
    });
    expect(rulesSummary(rules({ agents, claude }), now).names).toBe(
      'AGENTS.md 和 CLAUDE.md',
    );
    const linked = { name: 'AGENTS.md', state: 'blocked', problem: '是链接' };
    expect(rulesSummary(rules({ agents: linked as RuleFile }), now).says).toBe(
      '是链接',
    );
  });

  it('warns of what an agent does not read, by bytes', () => {
    expect(byteLength('a中é😀')).toBe(10);
    expect(lengthSays('AGENTS.md', '中'.repeat(8000))).toBe('');
    expect(lengthSays('AGENTS.md', '中'.repeat(8001))).toContain('前 24 KB');
    expect(lengthSays('CLAUDE.md', '中'.repeat(8001))).toBe('');
    expect(lengthSays('CLAUDE.md', 'x'.repeat(256 * 1024 + 1))).toContain(
      '存不下',
    );
  });
});

describe('when Claude Code does not read AGENTS.md', () => {
  const cc = (version?: string, installed = true): AgentInfo[] => [
    { kind: 'claude-code', installed, version, logged_in: true },
  ];
  it('goes by the version on that device', () => {
    expect(claudeTooOld(cc('2.1.276 (Claude Code)'))).toContain('2.1.276');
    for (const v of ['2.1.277', '2.1.348 (Claude Code)', '2.2.0', '3.0.0'])
      expect(claudeTooOld(cc(v))).toBeNull();
    expect(claudeTooOld(cc('2.0.900'))).toContain('2.0.900');
    expect(claudeTooOld(cc(undefined))).toContain('要 2.1.277');
    expect(claudeTooOld(cc(undefined, false))).toBeNull();
    expect(claudeTooOld(undefined)).toBeNull();
  });

  it('is said only where Claude Code depends on it', () => {
    const old = cc('2.1.100');
    const says = (over: Partial<ProjectRules>) =>
      rulesNotes(rules(over), old).some((n) => n.includes('2.1.277'));
    expect(says({ agents })).toBe(true);
    expect(says({ claude })).toBe(false);
    expect(says({ agents, claude })).toBe(false);
    expect(says({ agents, claude, claude_uses: 'same' })).toBe(false);
    expect(rulesNotes(rules({ agents }), cc('2.1.300'))).toHaveLength(2);
  });

  it('says nothing of saving where nothing can be saved', () => {
    const blocked: RuleFile = { name: 'AGENTS.md', state: 'blocked' };
    expect(rulesNotes(rules({ agents: blocked }), undefined)).toEqual([]);
  });

  it('says that a first file is only for tasks to come', () => {
    expect(rulesNotes(rules(), undefined)[0]).toContain('可能看不到');
    expect(rulesNotes(rules({ agents }), undefined)[0]).toContain('过一阵');
  });
});
