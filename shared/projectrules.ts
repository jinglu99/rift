import { relativeTime } from './format';
import type { AgentInfo, ProjectRules, RuleFile } from './types';

// The rules at the top of a project group (decision 0283): what of the two files is shown, who reads each, and what
// becomes of something typed while a file changes.

export const RULES_MAX = 256 * 1024;
// Antigravity leaves out the lines that go beyond this much of a file.
export const AGY_READS = 24_000;
// The first Claude Code that reads AGENTS.md where there is no CLAUDE.md.
const CLAUDE_READS = [2, 1, 277];

// A text field turns every line end into \n; riftd puts back what the file has.
const plain = (text = '') =>
  text.replaceAll('\r\n', '\n').replaceAll('\r', '\n');

export function byteLength(text: string): number {
  let n = 0;
  for (const c of text) {
    const at = c.codePointAt(0) ?? 0;
    n += at < 0x80 ? 1 : at < 0x800 ? 2 : at < 0x10000 ? 3 : 4;
  }
  return n;
}

export const lineCount = (text = '') => {
  const t = plain(text).replace(/\n$/, '');
  return t ? t.split('\n').length : 0;
};

// Draft is one file being edited: base as it was read, text as it is in the field. changed means that riftd would not
// save over what is there by now; kept are texts the user typed before the file was read again.
export type Draft = {
  base: RuleFile;
  text: string;
  changed: boolean;
  kept: string[];
};

export const openDraft = (file: RuleFile, kept: string[] = []): Draft => ({
  base: file,
  text: plain(file.text),
  changed: false,
  kept,
});

export const isDirty = (d: Draft) => d.text !== plain(d.base.text);
// Whether leaving d behind would lose something the user typed.
export const holds = (d: Draft) => isDirty(d) || d.kept.length > 0;

// reread shows what the file holds now. What the user typed is set aside unless the file has it.
export function reread(d: Draft, file: RuleFile): Draft {
  const aside =
    isDirty(d) && d.text.trim() !== '' && d.text !== plain(file.text);
  return openDraft(file, aside ? [...d.kept, d.text] : d.kept);
}

// refresh takes in a file read for another reason: one being edited stays as it is, so that a save notices.
export const refresh = (d: Draft | undefined, file: RuleFile): Draft =>
  !d ? openDraft(file) : isDirty(d) ? d : openDraft(file, d.kept);

// saved is d once riftd has the text, which may have been typed on since.
export const saved = (d: Draft, file: RuleFile): Draft => ({
  ...d,
  base: file,
  changed: false,
});

export type RuleCard = { file: RuleFile; who: string; note?: string };

const isBlank = (f: RuleFile) =>
  f.state === 'missing' || (f.state === 'ready' && !plain(f.text).trim());

// claudeAside is whether CLAUDE.md does not matter: Claude Code goes by AGENTS.md then.
export const claudeAside = (r: ProjectRules) =>
  r.claude_uses === 'only' || r.claude_uses === 'same' || isBlank(r.claude);

// ruleCards are the files to show, with who reads each.
export function ruleCards(r: ProjectRules): RuleCard[] {
  if (claudeAside(r))
    return [{ file: r.agents, who: 'Claude Code 和 Antigravity 都会读' }];
  if (r.agents.state === 'missing' && r.claude_uses !== 'also')
    return [
      {
        file: r.claude,
        who: '只有 Claude Code 读，Antigravity 读不到',
        note: '想让两种都读到，把文件名改成 AGENTS.md。',
      },
    ];
  return [
    {
      file: r.agents,
      who:
        r.claude_uses === 'also' ? 'Antigravity 会读' : '只有 Antigravity 读',
    },
    {
      file: r.claude,
      who: '只有 Claude Code 读',
      ...(r.claude_uses === 'also'
        ? {
            note: '单独开了工作目录的任务里，Claude Code 只读得到这份，读不到引用的 AGENTS.md。',
          }
        : {}),
    },
  ];
}

// apart is whether both agents have rules of their own, which Rift does not join.
export const apart = (r: ProjectRules) =>
  ruleCards(r).length > 1 && r.claude_uses !== 'also';

// fileSays is what is said of a file next to its name.
export function fileSays(f: RuleFile, now: Date): string {
  if (f.state === 'missing') return '还没有，保存后新建';
  if (f.state === 'blocked') return '';
  const n = lineCount(f.text);
  const lines = n ? `${n} 行` : '是空的';
  if (!f.changed_at) return lines;
  const at = relativeTime(f.changed_at, now);
  return `${lines}，${at.endsWith('分钟') ? `${at}前` : at}改过`;
}

// rulesSummary is the line on the project's page that leads to them.
export function rulesSummary(
  r: ProjectRules,
  now: Date,
): { names: string; says: string; none: boolean } {
  const shown = ruleCards(r).map((c) => c.file);
  const there = shown.filter((f) => f.state !== 'missing');
  if (!there.length) return { names: '', says: '还没有', none: true };
  const one = there[0];
  return {
    names: there.map((f) => f.name).join(' 和 '),
    says:
      there.length > 1
        ? '两份，两种 Agent 各读各的'
        : (one.problem ?? fileSays(one, now)),
    none: false,
  };
}

function versionOf(raw = ''): number[] | null {
  const m = /(\d+)\.(\d+)\.(\d+)/.exec(raw);
  return m ? m.slice(1).map(Number) : null;
}

// claudeTooOld says that the device's Claude Code does not read AGENTS.md by itself, or that it may not where its version
// is not known; null when it does, or is not there.
export function claudeTooOld(agents: AgentInfo[] | undefined): string | null {
  const cc = agents?.find((a) => a.kind === 'claude-code');
  if (!cc?.installed) return null;
  const v = versionOf(cc.version);
  if (!v) return 'Claude Code 要 2.1.277 或更新的版本才会读 AGENTS.md。';
  const i = v.findIndex((n, k) => n !== CLAUDE_READS[k]);
  if (i < 0 || v[i] > CLAUDE_READS[i]) return null;
  return `这台设备的 Claude Code 是 ${v.join('.')}，更新到 2.1.277 或更新的版本才会读 AGENTS.md。`;
}

// rulesNotes say when a change counts and what else to know.
export function rulesNotes(
  r: ProjectRules,
  agents: AgentInfo[] | undefined,
): string[] {
  const shown = ruleCards(r).map((c) => c.file.state);
  // There is nothing to save then.
  if (shown.every((s) => s === 'blocked')) return [];
  const first = shown.every((s) => s === 'missing');
  const old =
    claudeAside(r) && r.claude_uses !== 'same' ? claudeTooOld(agents) : null;
  return [
    first
      ? '保存后，新开的任务马上用上。正在做的任务可能看不到，要用上就新开一个。'
      : '保存后，新开的任务马上用上。正在做的任务可能过一阵才看到，要马上用上就新开一个。',
    '任务看到的就是这一份：任务改了它，这里也会变。',
    ...(old ? [old] : []),
  ];
}

// lengthSays warns of a text that is too long for riftd or for an agent.
export function lengthSays(name: string, text: string): string {
  const n = byteLength(text);
  if (n > RULES_MAX) return '超过 256 KB，太长了，存不下。';
  if (name === 'AGENTS.md' && n > AGY_READS)
    return 'Antigravity 只读前 24 KB（约 8,000 个汉字），后面的读不到。';
  return '';
}
