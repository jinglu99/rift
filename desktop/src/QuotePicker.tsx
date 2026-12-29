import './search.css';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { Boss } from '../../shared/bosses';
import { bossy, byBoss } from '../../shared/bosses';
import { clockTime } from '../../shared/format';
import type { TaskHistory } from './history';
import { plainMessage } from '../../shared/pasted';
import {
  type Line,
  MAX_QUOTES,
  picturesNamed,
  type Quote,
  quotable,
  TOO_MANY_QUOTES,
  USER,
} from '../../shared/quote';
import {
  agentCalled,
  chatsToQuote,
  chosenNote,
  fromChat,
  strangerNote,
  strangers,
} from '../../shared/quotepick';
import { type DeviceResult, highlight, merge } from '../../shared/search';
import { conversation, type DeviceTask, taskKey } from '../../shared/state';
import { visibleEvents } from '../../shared/rewind';
import { hideTasks } from '../../shared/tasklink';
import { turnEnds, turnTimes } from '../../shared/turns';
import type { Event } from '../../shared/types';
import {
  facts,
  measure,
  talkIn,
  wholeNote,
  wholeQuote,
  wholeWarning,
} from '../../shared/wholechat';
import { Icon } from './Icon';
import { Markdown, MdImages, MdLinks } from './Markdown';
import { bringImages, SelectionBar } from './Quotes';

// Chats is what the picker knows of the user's conversations.
export type ChatsToQuote = {
  tasks: DeviceTask[];
  me: string;
  bosses: Boss[];
  online: (device: string) => boolean;
  deviceName: (device: string) => string;
  // Where a conversation is and what it is about.
  place: (t: DeviceTask) => string;
  events: (key: string) => Event[];
  complete: (key: string) => boolean;
  history: (key: string) => TaskHistory;
  // look has the conversation with this key loaded.
  look: (key: string) => void;
};

function Marked({ text, q }: { text: string; q: string }) {
  return highlight(text, q).map((s, i) =>
    s.mark ? <mark key={i}>{s.text}</mark> : <span key={i}>{s.text}</span>,
  );
}

// linesOf is what of a conversation can be quoted, by what is loaded of it.
export function linesOf(
  events: Event[],
  complete: boolean,
  agent: string,
): Line[] {
  const visible = visibleEvents(events);
  const items = conversation(visible);
  return quotable(
    items,
    turnEnds(items, turnTimes(visible).ended),
    new Map(visible.map((e) => [String(e.seq), e.ts])),
    complete,
    agent,
    plainMessage,
  );
}

// QuotePicker chooses what to quote: from this conversation or any other of the user's (decision 0232).
export function QuotePicker(props: {
  here: DeviceTask;
  chats: ChatsToQuote;
  // How many the message quotes already.
  had: number;
  onQuote: (quotes: Quote[]) => void;
  onClose: () => void;
}) {
  const { here, chats, had, onClose } = props;
  const { look } = chats;
  const [query, setQuery] = useState('');
  const [found, setFound] = useState<Record<string, DeviceResult>>({});
  const [searching, setSearching] = useState(false);
  const [at, setAt] = useState<{ key: string; seq?: number }>({
    key: here.key,
  });
  // Narrow windows show one side at a time.
  const [inside, setInside] = useState(false);
  const [chosen, setChosen] = useState<string[]>([]);
  // All of the conversation is to be quoted, not some of what was said in it.
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const q = query.trim();
  const round = useRef(0);

  useEffect(() => input.current?.focus(), []);
  useEffect(() => {
    look(at.key);
    return () => look('');
  }, [at.key, look]);

  const devices = [...new Set(chats.tasks.map((t) => t.device))];
  const near = devices.filter(chats.online);
  const nearKey = near.join('\n');
  useEffect(() => {
    const n = ++round.current;
    if (!q) return setFound({});
    setSearching(true);
    const t = setTimeout(() => {
      void Promise.all(
        nearKey.split('\n').map(async (d) => {
          const r = await window.rift.search(d, q);
          return [d, r.ok ? { hits: r.data } : { error: r.error }] as const;
        }),
      ).then((got) => {
        if (n !== round.current) return;
        setFound(Object.fromEntries(got));
        setSearching(false);
      });
    }, 200);
    return () => clearTimeout(t);
  }, [q, nearKey]);

  const task = chats.tasks.find((t) => t.key === at.key) ?? here;
  const history = chats.history(task.key);
  const events = chats.events(task.key);
  const complete = chats.complete(task.key);
  const lines = useMemo(
    () => linesOf(events, complete, agentCalled(task, chats.bosses)),
    [events, complete, task, chats.bosses],
  );
  const picked = lines.filter((l) => chosen.includes(l.key));
  const gave = useMemo(() => byBoss(chats.tasks), [chats.tasks]);
  const stranger = strangers(task, here, chats.bosses, gave);

  const open = (key: string, seq?: number) => {
    setAt({ key, seq });
    setChosen([]);
    setAll(false);
    setError('');
    setInside(true);
  };

  // A conversation opens at its end, or where the search found something.
  const shown = useRef('');
  const target = at.seq
    ? lines.findLast((l) => (l.quote.seq ?? Number(l.key)) <= at.seq!)
    : undefined;
  const { ensureEarlier } = history;
  const first = events[0]?.seq;
  useEffect(() => {
    if (!history.ready || !list.current) return;
    const want = `${at.key}/${at.seq ?? ''}`;
    if (shown.current === want) return;
    if (at.seq && !complete && (first ?? 0) > at.seq)
      return ensureEarlier(first!, complete);
    shown.current = want;
    const el =
      target &&
      list.current.querySelector(`[data-key="${CSS.escape(target.key)}"]`);
    if (el) el.scrollIntoView({ block: 'center' });
    else list.current.scrollTop = list.current.scrollHeight;
  }, [at, history.ready, complete, first, target, lines, ensureEarlier]);

  // An older page goes above what is read without moving it.
  const height = useRef({ first, height: 0 });
  useEffect(() => {
    const el = list.current;
    if (!el) return;
    const was = height.current;
    if (was.first && first && first < was.first && shown.current)
      el.scrollTop += el.scrollHeight - was.height;
    height.current = { first, height: el.scrollHeight };
  }, [first, lines]);

  const quote = async (quotes: Quote[]) => {
    if (busy || quotes.length === 0) return;
    if (had + quotes.length > MAX_QUOTES)
      return setError(chosenNote(had, quotes.length));
    setBusy(true);
    setError('');
    const got = [];
    let missed = 0;
    for (const x of quotes) {
      const q = fromChat(x, task, here);
      if (task.key === here.key) {
        got.push(q);
        continue;
      }
      const r = await bringImages(q, task, here);
      missed += r.missed;
      got.push(r.quote);
    }
    setBusy(false);
    if (missed > 0 && error === '') {
      // Said once; a second click goes on without them.
      return setError(
        `有 ${missed} 张图没能带过来，再点一次就只引用文字和其余的图`,
      );
    }
    props.onQuote(got);
  };

  const toggle = (key: string) =>
    setChosen((c) =>
      c.includes(key) ? c.filter((k) => k !== key) : [...c, key],
    );

  const agent = agentCalled(task, chats.bosses);
  const self = agentCalled(here, chats.bosses);
  // All of it has to be there to know what goes along.
  const { error: olderError } = history.earlier;
  useEffect(() => {
    if (all && history.ready && !complete && !olderError && first !== undefined)
      ensureEarlier(first, complete);
  }, [all, history.ready, complete, olderError, first, ensureEarlier]);
  const talk = useMemo(
    () => (all && complete ? talkIn(events, agent) : null),
    [all, complete, events, agent],
  );
  const whole = talk && measure(talk);
  const quoteAll = () => {
    if (!talk) return;
    if (had >= MAX_QUOTES) return setError(TOO_MANY_QUOTES);
    props.onQuote([
      wholeQuote(talk, { title: task.title, task: task.id }, new Date()),
    ]);
  };

  const { recent, bosses, away } = chatsToQuote(
    chats.tasks,
    here,
    chats.me,
    chats.online,
  );
  const { rows, failed } = merge(near, found);
  const offline = devices.filter((d) => !chats.online(d));
  const row = (t: DeviceTask, small: string, off = false) => (
    <button
      key={t.key}
      className={`pk-c${t.key === at.key ? ' on' : ''}`}
      aria-current={t.key === at.key}
      disabled={off}
      onClick={() => open(t.key)}
    >
      <b>{t.title}</b>
      <small>{small}</small>
    </button>
  );

  const move = (from: HTMLElement, step: number) => {
    const all = [
      ...(from
        .closest('.pk')
        ?.querySelectorAll<HTMLElement>(
          from.closest('.pk-l') ? '.pk-c:not(:disabled)' : '.pk-m input',
        ) ?? []),
    ];
    const i = all.indexOf(from);
    all[i < 0 ? (step > 0 ? 0 : all.length - 1) : i + step]?.focus();
  };

  return (
    <div
      className="search-backdrop"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div
        className={`pk${inside ? ' in' : ''}`}
        role="dialog"
        aria-modal="true"
        aria-label="引用"
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          const el = e.target as HTMLElement;
          if (e.key === 'Escape') {
            e.preventDefault();
            e.stopPropagation();
            onClose();
          } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
            e.preventDefault();
            move(el, e.key === 'ArrowDown' ? 1 : -1);
          } else if (e.key === 'ArrowRight' && el.closest('.pk-c')) {
            list.current
              ?.querySelector<HTMLElement>('.pk-m:last-child input')
              ?.focus();
          } else if (e.key === 'ArrowLeft' && el.closest('.pk-m')) {
            setInside(false);
            e.currentTarget
              .querySelector<HTMLElement>('.pk-c.on:not(:disabled)')
              ?.focus();
          } else if (e.key === 'Enter' && el.closest('.pk-m')) {
            e.preventDefault();
            void quote(picked.map((l) => l.quote));
          }
        }}
      >
        <div className="pk-l">
          <div className="search-field">
            <Icon name="search" size={15} />
            <input
              ref={input}
              aria-label="找一段对话"
              placeholder="按标题或内容搜索"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
          <div className="pk-chats">
            {q ? (
              <>
                {rows.map(({ device, hit }) => {
                  const key = taskKey(device, hit.task.id);
                  return (
                    <button
                      key={key}
                      className={`pk-c${key === at.key ? ' on' : ''}`}
                      onClick={() => open(key, hit.seq || undefined)}
                    >
                      <b>
                        <Marked text={hit.task.title} q={q} />
                      </b>
                      <small>
                        {hit.snippet ? (
                          <Marked text={hit.snippet} q={q} />
                        ) : (
                          chats.deviceName(device)
                        )}
                      </small>
                    </button>
                  );
                })}
                {rows.length === 0 && (
                  <p className="pk-none">
                    {searching ? '正在搜索…' : '没有找到相关的对话'}
                  </p>
                )}
                {[...failed.map((f) => f.device), ...offline].map((d) => (
                  <p key={d} className="pk-none">
                    「{chats.deviceName(d)}」现在连不上，没有搜它
                  </p>
                ))}
              </>
            ) : (
              <>
                <h4>这段对话</h4>
                {row(here, '你正在看的')}
                {recent.length > 0 && <h4>最近</h4>}
                {recent.map((t) => row(t, chats.place(t)))}
                {bosses.length > 0 && <h4>总管</h4>}
                {bosses.map((t) => row(t, chats.place(t)))}
                {away.length > 0 && <h4>现在打不开</h4>}
                {away.map((t) =>
                  row(t, `「${chats.deviceName(t.device)}」离线`, true),
                )}
              </>
            )}
          </div>
        </div>
        <div className="pk-r">
          <div className="pk-h">
            <button
              className="ibtn pk-back"
              aria-label="换一段对话"
              onClick={() => setInside(false)}
            >
              <Icon name="back" size={16} />
            </button>
            <b>{task.key === here.key ? '这段对话' : task.title}</b>
            {task.key !== here.key && (
              <span className="pk-seg" role="radiogroup" aria-label="引用多少">
                {[false, true].map((x) => (
                  <button
                    key={String(x)}
                    role="radio"
                    aria-checked={all === x}
                    onClick={() => {
                      setAll(x);
                      setError('');
                    }}
                  >
                    {x ? '整个对话' : '挑几条'}
                  </button>
                ))}
              </span>
            )}
            <button className="ibtn" aria-label="关闭" onClick={onClose}>
              <Icon name="close" size={14} />
            </button>
          </div>
          {all && (
            <Whole
              title={task.title}
              facts={whole && facts(whole, agent, new Date())}
              note={wholeNote(self, stranger, !!whole?.long)}
              warn={stranger && wholeWarning(self, bossy(here))}
              read={events.length}
              error={olderError || history.error}
              onRetry={olderError ? history.retryEarlier : history.retry}
            />
          )}
          <div
            className="pk-list"
            hidden={all}
            ref={list}
            onScroll={(e) => {
              if (
                e.currentTarget.scrollTop < 40 &&
                history.ready &&
                !complete &&
                first !== undefined
              )
                history.ensureEarlier(first, complete);
            }}
          >
            {history.error && (
              <p className="pk-none" role="alert">
                {history.error}{' '}
                <button className="pk-more" onClick={history.retry}>
                  重试
                </button>
              </p>
            )}
            {history.ready && !complete && (
              <button
                className="pk-none pk-more"
                disabled={history.earlier.loading}
                onClick={() =>
                  history.earlier.error
                    ? history.retryEarlier()
                    : first !== undefined && history.ensureEarlier(first, false)
                }
              >
                {history.earlier.loading
                  ? '正在加载更早的…'
                  : history.earlier.error
                    ? `${history.earlier.error}，重试`
                    : '加载更早的'}
              </button>
            )}
            {!history.ready && !history.error && (
              <p className="pk-none">正在加载…</p>
            )}
            {history.ready && lines.length === 0 && (
              <p className="pk-none">
                {complete ? '还没有可以引用的话' : '往上还有更早的'}
              </p>
            )}
            {lines.map((l) => (
              <LineRow
                key={l.key}
                l={l}
                on={chosen.includes(l.key)}
                hit={l === target}
                onToggle={() => toggle(l.key)}
              />
            ))}
          </div>
          <SelectionBar
            root={list}
            within=".pk-t"
            onQuote={(key, text) => {
              const l = lines.find((x) => x.key === key);
              if (!l) return;
              const { images: _, ...rest } = l.quote;
              void quote([{ ...rest, text }]);
            }}
          />
        </div>
        <div className="pk-f">
          <span className="grow" role={error ? 'alert' : 'status'}>
            {error ||
              (all
                ? had >= MAX_QUOTES
                  ? TOO_MANY_QUOTES
                  : '算 1 条'
                : stranger && picked.length > 0
                  ? strangerNote(stranger, self, bossy(here), picked.length)
                  : chosenNote(had, picked.length))}
          </span>
          <button className="btn secondary sm" onClick={onClose}>
            取消
          </button>
          {all ? (
            <button
              className="btn primary sm"
              disabled={!whole || whole.count === 0 || had >= MAX_QUOTES}
              onClick={quoteAll}
            >
              {stranger && whole
                ? `带整个对话，${whole.count} 条`
                : '引用整个对话'}
            </button>
          ) : (
            <button
              className="btn primary sm"
              disabled={
                busy || picked.length === 0 || had + picked.length > MAX_QUOTES
              }
              onClick={() => void quote(picked.map((l) => l.quote))}
            >
              {busy
                ? '正在带过来…'
                : picked.length
                  ? `引用 ${picked.length} 条`
                  : '引用'}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

// Whole says what goes along with all of a conversation.
function Whole(props: {
  title: string;
  // null while it is still being read.
  facts: [string, string][] | null;
  note: string;
  warn: string;
  read: number;
  error: string;
  onRetry: () => void;
}) {
  return (
    <div className="pk-whole">
      <h5>引用整个对话「{props.title}」</h5>
      <p>{props.note}</p>
      {props.facts ? (
        <dl>
          {props.facts.map(([what, how]) => (
            <div key={what}>
              <dt>{what}</dt>
              <dd>{how}</dd>
            </div>
          ))}
        </dl>
      ) : props.error ? (
        <p className="pk-reading" role="alert">
          没能读完这段对话：{props.error}{' '}
          <button className="pk-more" onClick={props.onRetry}>
            重试
          </button>
        </p>
      ) : (
        <p className="pk-reading" role="status">
          <span className="spin" aria-hidden />
          正在读完这段对话，已读 {props.read} 条记录…
        </p>
      )}
      {props.facts && props.warn && <p className="pk-warn">{props.warn}</p>}
    </div>
  );
}

// Longer than this, a message is cut short until the reader wants all of it.
const TALL = 260;

function LineRow(props: {
  l: Line;
  on: boolean;
  hit: boolean;
  onToggle: () => void;
}) {
  const { quote } = props.l;
  const [all, setAll] = useState(false);
  const text = hideTasks(quote.text);
  const long = text.length > TALL || text.split('\n').length > 6;
  const id = `pk-${props.l.key}`;
  return (
    <div className={`pk-m${props.on ? ' on' : ''}${props.hit ? ' hit' : ''}`}>
      <input
        id={id}
        type="checkbox"
        checked={props.on}
        onChange={props.onToggle}
      />
      <div>
        <label htmlFor={id}>
          {quote.by === USER
            ? '你'
            : quote.kind === 'task'
              ? `「${quote.by}」的回答`
              : quote.by}
          {quote.at && ` · ${clockTime(quote.at, new Date())}`}
        </label>
        <div className={`pk-t${all ? ' all' : ''}`} data-key={props.l.key}>
          {quote.by === USER ? (
            text
          ) : (
            <MdImages.Provider value={null}>
              <MdLinks.Provider value={null}>
                <div className="md">
                  <Markdown text={picturesNamed(text)} />
                </div>
              </MdLinks.Provider>
            </MdImages.Provider>
          )}
        </div>
        {long && (
          <button className="pk-more" onClick={() => setAll(!all)}>
            {all ? '收起' : '看全部'}
          </button>
        )}
      </div>
    </div>
  );
}
