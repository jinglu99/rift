import { useCallback, useEffect, useState } from 'react';
import type {
  AgentInfo,
  ErrorResponse,
  Project,
  ProjectRules,
} from '../../shared/types';
import {
  apart,
  type Draft,
  fileSays,
  holds,
  isDirty,
  lengthSays,
  openDraft,
  refresh,
  reread,
  type RuleCard,
  ruleCards,
  rulesNotes,
  rulesSummary,
  RULES_MAX,
  byteLength,
  saved,
} from '../../shared/projectrules';
import { Icon } from './Icon';
import './rules.css';

type Drafts = Record<string, Draft>;

// What was typed and not saved, by device and project group, for when the user comes back to the page.
const unsaved = new Map<string, Drafts>();
const keyOf = (device: string, path: string) => `${device}\n${path}`;

const isUnsaved = (device: string, path: string) =>
  Object.values(unsaved.get(keyOf(device, path)) ?? {}).some(holds);

// RulesRow leads from the page of a project group to its rules.
export function RulesRow(props: {
  project: Project;
  device: string;
  // Whether the device's riftd can read and write them.
  edits: boolean;
  onOpen: () => void;
}) {
  const { device, edits } = props;
  const { path } = props.project;
  const [rules, setRules] = useState<ProjectRules | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!edits) return;
    let gone = false;
    void window.rift.projectRules(device, path).then((r) => {
      if (gone) return;
      if (r.ok) setRules(r.data);
      else setError(r.error);
    });
    return () => {
      gone = true;
    };
  }, [device, path, edits]);
  const sum = rules && rulesSummary(rules, new Date());
  return (
    <div className="pfield" role="group" aria-label="规范">
      <label>规范</label>
      {!edits ? (
        <div className="meta">这台设备的 Rift 版本太旧，更新后才能改。</div>
      ) : (
        <>
          <div className="row rl-row">
            <span className="grow">
              {sum?.names && <span className="mono">{sum.names} </span>}
              <span className="meta">
                {error || (sum ? sum.says : '正在读取…')}
                {isUnsaved(device, path) && '，有没保存的改动'}
              </span>
            </span>
            <button className="btn secondary" onClick={props.onOpen}>
              {sum?.none ? '写规范' : '查看和修改'}
            </button>
          </div>
          <div className="meta">
            写给 Agent 的规矩，这个项目组的任务都会先读。
          </div>
        </>
      )}
    </div>
  );
}

// RulesPage reads and writes AGENTS.md and CLAUDE.md at the top of a project group (decision 0283).
export function RulesPage(props: {
  project: Project;
  device: string;
  online: boolean;
  edits: boolean;
  agents?: AgentInfo[];
}) {
  const { device, edits, online } = props;
  const { path } = props.project;
  const key = keyOf(device, path);
  const [rules, setRules] = useState<ProjectRules | null>(null);
  const [drafts, setDrafts] = useState<Drafts>({});
  const [error, setError] = useState('');

  const change = useCallback(
    (f: (d: Drafts) => Drafts) =>
      setDrafts((was) => {
        const next = f(was);
        unsaved.set(key, next);
        return next;
      }),
    [key],
  );
  const take = useCallback(
    (r: ProjectRules, f: (name: string, d: Draft | undefined) => Draft) => {
      setRules(r);
      change((was) => ({
        'AGENTS.md': f('AGENTS.md', was['AGENTS.md']),
        'CLAUDE.md': f('CLAUDE.md', was['CLAUDE.md']),
      }));
    },
    [change],
  );
  const load = useCallback(async () => {
    setError('');
    const r = await window.rift.projectRules(device, path);
    if (!r.ok) return setError(r.error);
    const file = { 'AGENTS.md': r.data.agents, 'CLAUDE.md': r.data.claude };
    const before = unsaved.get(key) ?? {};
    take(r.data, (name) => {
      const now = file[name as keyof typeof file];
      const d = before[name];
      if (!d) return openDraft(now);
      // Typed over what is there still: go on where it was left.
      return isDirty(d) && d.base.version === now.version
        ? { ...d, base: now, changed: false }
        : reread(d, now);
    });
  }, [device, path, key, take]);
  useEffect(() => {
    if (edits && online) void load();
  }, [edits, online, load]);

  if (!edits)
    return (
      <p className="rl-intro">
        这台设备的 Rift 版本太旧，更新后才能看和改这里的规范。
      </p>
    );
  if (!rules)
    return (
      <div className="rl-intro">
        {!online ? (
          '设备离线，上线后才能看和改这里的规范。'
        ) : error ? (
          <>
            <div className="form-err" role="alert">
              {error}
            </div>
            <button className="btn secondary" onClick={() => void load()}>
              重试
            </button>
          </>
        ) : (
          '正在读取…'
        )}
      </div>
    );

  const cards = ruleCards(rules);
  // A file that no longer counts stays for as long as it has something the user typed.
  for (const file of [rules.agents, rules.claude])
    if (
      !cards.some((c) => c.file.name === file.name) &&
      drafts[file.name] &&
      holds(drafts[file.name])
    )
      cards.push({ file, who: '' });

  return (
    <section aria-label="项目组的规范">
      <p className="rl-intro">
        写给 Agent
        的规矩，比如用什么语言回复、改完要跑什么检查。放在项目组最外层，对里面每个仓库都算数；各仓库自己的规范照旧，不在这里改。
      </p>
      {!online && (
        <div className="pv-banner rl-banner" role="alert">
          <Icon name="info" size={15} />
          <div>设备离线了，上线后才能保存。你写的还在这里。</div>
        </div>
      )}
      {apart(rules) && (
        <div className="pv-banner rl-banner" role="note">
          <Icon name="info" size={15} />
          <div>
            <b>这里有两份规范，两种 Agent 各读各的。</b>
            Rift 不会替你合并。想让它们读同一份：把要留的都写进
            AGENTS.md，再从文件夹里删掉 CLAUDE.md。
          </div>
        </div>
      )}
      {cards.map((card) => (
        <RuleEditor
          key={card.file.name}
          card={card}
          draft={drafts[card.file.name] ?? openDraft(card.file)}
          alone={cards.length === 1}
          device={device}
          path={path}
          online={online}
          onDraft={(f) =>
            change((was) => ({
              ...was,
              [card.file.name]: f(was[card.file.name] ?? openDraft(card.file)),
            }))
          }
          onRules={(r, f) => {
            const file = { 'AGENTS.md': r.agents, 'CLAUDE.md': r.claude };
            take(r, (name, d) => {
              const now = file[name as keyof typeof file];
              return d && name === card.file.name ? f(d, now) : refresh(d, now);
            });
          }}
        />
      ))}
      <ul className="rl-notes">
        {rulesNotes(rules, props.agents).map((n) => (
          <li key={n}>{n}</li>
        ))}
      </ul>
    </section>
  );
}

function RuleEditor(props: {
  card: RuleCard;
  draft: Draft;
  alone: boolean;
  device: string;
  path: string;
  online: boolean;
  onDraft: (f: (d: Draft) => Draft) => void;
  onRules: (r: ProjectRules, f: typeof reread) => void;
}) {
  const { card, draft, device, path, online } = props;
  const { name } = card.file;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [done, setDone] = useState(false);
  const [clearing, setClearing] = useState(false);
  const { base } = draft;
  const dirty = isDirty(draft);
  const blank = !draft.text.trim();
  const long = byteLength(draft.text) > RULES_MAX;
  const stuck =
    busy ||
    !online ||
    draft.changed ||
    !dirty ||
    long ||
    (blank && base.state === 'missing');

  const save = async (clear = false) => {
    if (blank && !clear) {
      setClearing(true);
      return;
    }
    setClearing(false);
    setBusy(true);
    setError('');
    setDone(false);
    const r = await window.rift.saveProjectRules(device, {
      path,
      file: name,
      text: draft.text,
      version: base.version ?? '',
      ...(clear ? { clear } : {}),
    });
    setBusy(false);
    if (r.ok) {
      setDone(true);
      props.onRules(r.data, saved);
      return;
    }
    if ((r.data as ErrorResponse | undefined)?.code === 'rules_changed')
      props.onDraft((d) => ({ ...d, changed: true }));
    else setError(r.error);
  };

  const again = async () => {
    setBusy(true);
    setError('');
    const r = await window.rift.projectRules(device, path);
    setBusy(false);
    if (r.ok) props.onRules(r.data, reread);
    else setError(r.error);
  };

  const foot = () => {
    if (busy) return '正在处理…';
    if (draft.changed) return '重新读取后才能保存，你写的不会丢';
    if (dirty && base.state === 'missing') return `会新建 ${path}/${name}`;
    if (dirty)
      return props.alone ? '有没保存的改动' : '有没保存的改动，只会改这一份';
    return base.state === 'missing' ? '' : '没有改动';
  };
  const length = lengthSays(name, draft.text);

  return (
    <div className="grp rl-card" role="group" aria-label={name}>
      <div className="rl-file">
        <b>{name}</b>
        <span className="meta">{fileSays(base, new Date())}</span>
        {base.state !== 'blocked' && <span className="rl-who">{card.who}</span>}
      </div>
      {draft.changed && (
        <div className="pv-banner rl-banner" role="alert">
          <Icon name="info" size={15} />
          <div>
            <b>没有保存。</b>你打开以后，这份文件被改过。
          </div>
          <button
            className="btn secondary"
            disabled={busy || !online}
            onClick={() => void again()}
          >
            重新读取
          </button>
        </div>
      )}
      {base.state === 'blocked' ? (
        <div className="rl-blocked">
          {base.problem}。要改请到那台电脑上，直接打开这个文件。
        </div>
      ) : (
        <textarea
          className="inp mono rl-text"
          aria-label={`${name} 的内容`}
          value={draft.text}
          spellCheck={false}
          onChange={(e) => {
            const text = e.target.value;
            setDone(false);
            setClearing(false);
            props.onDraft((d) => ({ ...d, text }));
          }}
        />
      )}
      {length && <div className="meta rl-line">{length}</div>}
      {card.note && <div className="meta rl-line">{card.note}</div>}
      {draft.kept.map((text, i) => (
        <div
          key={i}
          className="pfield rl-kept"
          role="group"
          aria-label="你刚才写的，还没保存"
        >
          <div className="row">
            <span className="meta grow">你刚才写的，还没保存</span>
            <button
              className="mm-link"
              onClick={() => void window.rift.copy(text)}
            >
              复制
            </button>
            <button
              className="mm-link"
              onClick={() =>
                props.onDraft((d) => ({
                  ...d,
                  kept: d.kept.filter((_, k) => k !== i),
                }))
              }
            >
              不要了
            </button>
          </div>
          <pre className="inp mono">{text}</pre>
        </div>
      ))}
      {error && (
        <div className="form-err rl-line" role="alert">
          {error}
        </div>
      )}
      {base.state !== 'blocked' &&
        (clearing ? (
          <div className="rl-foot">
            <span className="meta grow">
              {name} 会变成空的，里面原来的内容找不回来。
            </span>
            <button className="btn ghost" onClick={() => setClearing(false)}>
              取消
            </button>
            <button className="btn danger" onClick={() => void save(true)}>
              清空
            </button>
          </div>
        ) : (
          <div className="rl-foot">
            <button
              className="btn primary"
              disabled={stuck}
              onClick={() => void save()}
            >
              {props.alone ? '保存' : `保存 ${name}`}
            </button>
            {done && !dirty && !busy ? (
              <span className="rl-ok" role="status">
                <Icon name="check" size={14} />
                已保存，新开的任务会用上
              </span>
            ) : (
              <span className="meta">{foot()}</span>
            )}
          </div>
        ))}
    </div>
  );
}
