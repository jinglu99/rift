import './refer.css';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { parted } from '../../shared/mention';
import {
  FEW_OFFERS,
  FEW_REPOS,
  noOffer,
  type Offer,
  offerSays,
  shownOf,
} from '../../shared/projectref';
import { slashKey } from '../../shared/slash';
import { Icon } from './Icon';
import type { useMention } from './MentionMenu';
import { ProjectIcon } from './ProjectIcon';

export type Whose = {
  // The boss, the device it is on, and those its work may be done on.
  boss: string;
  home: string;
  devices?: string[];
  // The devices that are away, by name.
  away: string[];
};

const Found = ({ name, q }: { name: string; q: string }) => {
  const [before, found, after] = parted(name, q);
  return (
    <>
      {before}
      {found && <mark>{found}</mark>}
      {after}
    </>
  );
};

// More unfolds what is left out of a list.
const More = (props: { text: string; onOpen: () => void }) => (
  <button
    type="button"
    className="ref-more"
    tabIndex={-1}
    onMouseDown={(e) => e.preventDefault()}
    onClick={props.onOpen}
  >
    {props.text}
    <Icon name="chevron" size={12} />
  </button>
);

const Keys = ({ keys }: { keys: [string, string][] }) => (
  <div className="ref-keys" aria-hidden>
    {keys.map(([key, does]) => (
      <span key={key}>
        <kbd>{key}</kbd>
        {does}
      </span>
    ))}
  </div>
);

// useRoom keeps the list below the top of the page, whatever is in it: what does not fit scrolls.
function useRoom() {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = box.current;
    const under = el?.offsetParent;
    if (!el || !under) return;
    const fit = () => {
      const head = under.closest('.main')?.querySelector('.head');
      const from = head?.getBoundingClientRect().bottom ?? 0;
      const room = under.getBoundingClientRect().top - from - 14;
      el.classList.toggle('low', room < 260);
      el.style.maxHeight = `${Math.max(160, Math.min(440, room))}px`;
    };
    fit();
    window.addEventListener('resize', fit);
    return () => window.removeEventListener('resize', fit);
  });
  return box;
}

// inSight keeps what the keys are at in sight, only when that moves, as in SlashMenu.
function useInSight(at: string) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current
      ?.querySelector('[aria-selected="true"]')
      ?.scrollIntoView({ block: 'nearest' });
  }, [at]);
  return box;
}

// ProjectMenu is what a "#" can become: the user's projects and project groups, and with a name also what is in them
// (decision 0294).
export function ProjectMenu(props: {
  mention: ReturnType<typeof useMention>;
  whose: Whose;
}) {
  const { mark, q, selected, refer, group, into, back } = props.mention;
  const rows = props.mention.rows.projects;
  const { whose } = props;
  const [all, setAll] = useState(false);
  useEffect(() => setAll(false), [q, mark]);
  const box = useInSight(`${selected} ${rows[0]?.key}`);
  const room = useRoom();
  if (mark !== '#') return null;
  if (group)
    return (
      <RepoPicker
        group={group}
        onPick={(some) => refer(group, some)}
        onBack={back}
      />
    );
  // The keys go on into what is folded away.
  const shown = shownOf(rows.length, FEW_OFFERS, all || selected >= FEW_OFFERS);
  const none = rows.length === 0 ? noOffer(q, whose.away) : null;
  const mixed = rows.some((r) => r.of);
  return (
    <div className="slash refer" ref={room}>
      <div className="ref-h">引用哪个项目</div>
      <div className="ref-list" role="listbox" aria-label="引用项目" ref={box}>
        {rows.slice(0, shown).map((o, i) => (
          <div
            key={o.key}
            role="option"
            aria-selected={i === selected}
            className={`ref-o${i === selected ? ' on' : ''}`}
            // Keeps focus in the textarea.
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => refer(o)}
          >
            <ProjectIcon name={o.name} size={17} />
            <span
              className="ref-w"
              title={o.places.map((x) => x.path).join('\n')}
            >
              <span className="ref-name">
                <Found name={o.name} q={q} />
              </span>
              <small>{offerSays(o, { ...whose, mixed })}</small>
            </span>
            {!!o.repos?.length && (
              <button
                type="button"
                className="ref-some"
                tabIndex={-1}
                aria-label={`从${o.name}里自选`}
                onClick={(e) => {
                  e.stopPropagation();
                  into(o);
                }}
              >
                自选
              </button>
            )}
          </div>
        ))}
      </div>
      {shown < rows.length && (
        <More
          text={`还有 ${rows.length - shown} 个项目`}
          onOpen={() => setAll(true)}
        />
      )}
      {none ? (
        <p className="mention-none" role="status">
          {none.text}
          {none.note && <small>{none.note}</small>}
        </p>
      ) : (
        <Keys
          keys={[
            ['↑ ↓', '移动'],
            ['回车', rows[selected]?.repos ? '选整组' : '选中'],
            ...(rows[selected]?.repos?.length
              ? [['→', '自选'] as [string, string]]
              : []),
            ['Esc', '关闭'],
          ]}
        />
      )}
    </div>
  );
}

// RepoPicker picks some of the repositories in a project group; all of them are to begin with.
function RepoPicker(props: {
  group: Offer;
  onPick: (some: string[]) => void;
  onBack: () => void;
}) {
  const { group, onPick, onBack } = props;
  const repos = group.repos ?? [];
  const [on, setOn] = useState<ReadonlySet<string>>(() => new Set(repos));
  const [q, setQ] = useState('');
  const [index, setIndex] = useState(0);
  const [all, setAll] = useState(false);
  const want = q.trim().toLowerCase();
  const rows = repos.filter((r) => r.toLowerCase().includes(want));
  const selected = Math.min(index, rows.length - 1);
  const shown = shownOf(rows.length, FEW_REPOS, all || selected >= FEW_REPOS);
  const box = useInSight(`${selected} ${rows[0]}`);
  const room = useRoom();
  // In the order they are listed, whatever order they were picked in.
  const picked = repos.filter((r) => on.has(r));
  const toggle = (r: string) => {
    const next = new Set(on);
    if (!next.delete(r)) next.add(r);
    setOn(next);
  };
  const add = () => picked.length > 0 && onPick(picked);
  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return;
    const { selectionStart, selectionEnd } = e.currentTarget;
    const left =
      e.key === 'ArrowLeft' && selectionStart === 0 && selectionEnd === 0;
    const a = slashKey(e.key, selected, rows.length);
    if (e.key === 'Escape' || left) onBack();
    else if (e.key === 'Enter') add();
    else if (e.key === ' ') {
      if (rows[selected]) toggle(rows[selected]);
    } else if (a?.kind === 'move') setIndex(a.index);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  return (
    <div
      className="slash refer"
      ref={room}
      role="group"
      aria-label={`从${group.name}里自选`}
    >
      <div className="ref-h">
        <span className="ref-name" role="status">
          {group.name}，{repos.length} 个里选了 {picked.length} 个
        </span>
        <span className="ref-all">
          <button type="button" onClick={() => setOn(new Set(repos))}>
            全选
          </button>
          <button type="button" onClick={() => setOn(new Set())}>
            全不选
          </button>
        </span>
      </div>
      <div className="ref-find">
        <Icon name="search" size={13} />
        <input
          autoFocus
          value={q}
          placeholder={`在${group.name}里找`}
          aria-label={`在${group.name}里找`}
          onChange={(e) => {
            setQ(e.target.value);
            setIndex(0);
          }}
          onKeyDown={onKeyDown}
        />
      </div>
      <div
        className="ref-list"
        role="listbox"
        aria-multiselectable
        aria-label={`${group.name}里的项目`}
        ref={box}
      >
        {rows.slice(0, shown).map((r, i) => (
          <div
            key={r}
            role="option"
            aria-selected={i === selected}
            aria-checked={on.has(r)}
            className={`ref-o${i === selected ? ' on' : ''}`}
            // Keeps focus where the user types.
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setIndex(i);
              toggle(r);
            }}
          >
            <span className={`ref-ck${on.has(r) ? ' y' : ''}`}>
              {on.has(r) && <Icon name="check" size={11} />}
            </span>
            <span className="ref-w ref-name">
              <Found name={r} q={q} />
            </span>
          </div>
        ))}
        {rows.length === 0 && (
          <p className="mention-none" role="status">
            没有找到叫「{q.trim()}」的
          </p>
        )}
      </div>
      {shown < rows.length && (
        <More
          text={`还有 ${rows.length - shown} 个`}
          onOpen={() => setAll(true)}
        />
      )}
      <div className="ref-acts">
        <button
          type="button"
          className="btn primary"
          disabled={picked.length === 0}
          onClick={add}
        >
          {picked.length === repos.length
            ? '加整组'
            : picked.length
              ? `加这 ${picked.length} 个`
              : '先勾一个'}
        </button>
        <button type="button" className="btn secondary" onClick={onBack}>
          取消
        </button>
      </div>
      <Keys
        keys={[
          ['↑ ↓', '移动'],
          ['空格', '勾选'],
          ['回车', '加上'],
          ['←', '返回'],
        ]}
      />
    </div>
  );
}
