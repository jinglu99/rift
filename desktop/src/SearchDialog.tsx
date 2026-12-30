import { useEffect, useRef, useState } from 'react';
import { Icon } from './Icon';
import {
  asked,
  type DeviceResult,
  highlight,
  merge,
} from '../../shared/search';
import { taskKey } from '../../shared/state';
import { taskPlace } from '../../shared/chat';
import type { Place } from '../../shared/sameproject';
import './search.css';

// A project: its folders on whichever devices have it.
export type SearchScope = { name: string; places: Place[] };

function Marked({ text, q }: { text: string; q: string }) {
  return highlight(text, q).map((s, i) =>
    s.mark ? <mark key={i}>{s.text}</mark> : <span key={i}>{s.text}</span>,
  );
}

// SearchDialog asks every given device for tasks matching the query; each device searches its own
// conversation, so nothing but the results leaves it (decision 0054).
export function SearchDialog(props: {
  // The devices there are, in display order; '' is this device.
  devices: { id: string; online: boolean }[];
  deviceName: (device: string) => string;
  scope: SearchScope | null;
  projectName?: (device: string, workdir: string) => string | undefined;
  // What cannot be searched beside those devices, if anything.
  note?: string;
  onOpen: (key: string, seq: number) => void;
  onClose: () => void;
}) {
  const [query, setQuery] = useState('');
  const [scope, setScope] = useState(props.scope);
  const [results, setResults] = useState<Record<string, DeviceResult>>({});
  const [busy, setBusy] = useState(false);
  const [active, setActive] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const round = useRef(0);

  const { ask: targets, away } = asked(props.devices, scope?.places ?? null);
  const targetKey = JSON.stringify(targets);
  const q = query.trim();

  useEffect(() => input.current?.focus(), [scope]);

  useEffect(() => {
    const n = ++round.current;
    setActive(0);
    if (!q) {
      setResults({});
      setBusy(false);
      return;
    }
    setBusy(true);
    const t = setTimeout(() => {
      const got: Record<string, DeviceResult> = {};
      void Promise.all(
        targets.map(async (d) => {
          const r = await window.rift.search(
            d,
            q,
            scope?.places.filter((p) => p.device === d).map((p) => p.path),
          );
          got[d] = r.ok ? { hits: r.data } : { error: r.error };
        }),
      ).then(() => {
        if (n !== round.current) return;
        setResults(got);
        setBusy(false);
      });
    }, 200);
    return () => clearTimeout(t);
    // oxlint-disable-next-line react-hooks/exhaustive-deps -- targetKey stands for targets, which is new every time
  }, [q, targetKey, scope]);

  const { rows, failed: refused } = merge(targets, results);
  const failed = [
    ...refused,
    ...away.map((device) => ({ device, error: '这台设备现在离线' })),
  ];
  const open = (i: number) => {
    const row = rows[i];
    if (!row) return;
    props.onOpen(taskKey(row.device, row.hit.task.id), row.hit.seq);
  };

  return (
    <div
      className="search-backdrop"
      onMouseDown={(e) => e.target === e.currentTarget && props.onClose()}
    >
      <div
        className="search-box"
        role="dialog"
        aria-modal="true"
        aria-label="搜索任务"
      >
        <div className="search-field">
          <Icon name="search" size={16} />
          {scope && (
            <span className="search-scope">
              只搜 {scope.name}
              <button
                aria-label="搜索全部任务"
                title="搜索全部任务"
                onClick={() => setScope(null)}
              >
                <Icon name="close" size={12} />
              </button>
            </span>
          )}
          <input
            ref={input}
            aria-label="搜索内容"
            placeholder="按标题或对话内容搜索"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === 'Escape') {
                e.preventDefault();
                props.onClose();
              } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                e.preventDefault();
                if (!rows.length) return;
                const step = e.key === 'ArrowDown' ? 1 : -1;
                setActive((a) => (a + step + rows.length) % rows.length);
              } else if (e.key === 'Enter') {
                e.preventDefault();
                open(active);
              }
            }}
          />
        </div>
        {q && (
          <div className="search-results" role="listbox" aria-label="搜索结果">
            {rows.map((r, i) => (
              <button
                key={`${r.device}/${r.hit.task.id}`}
                role="option"
                aria-selected={i === active}
                className={`search-row${i === active ? ' on' : ''}`}
                onMouseEnter={() => setActive(i)}
                onClick={() => open(i)}
              >
                <span className="sr-title">
                  <Marked text={r.hit.task.title} q={q} />
                </span>
                <span className="sr-meta">
                  {taskPlace(
                    { ...r.hit.task, device: r.device, key: '' },
                    props.deviceName,
                    props.projectName,
                  )}
                </span>
                {r.hit.snippet && (
                  <span className="sr-snippet">
                    <Marked text={r.hit.snippet} q={q} />
                  </span>
                )}
              </button>
            ))}
            {busy && rows.length === 0 && (
              <div className="search-note">正在搜索…</div>
            )}
            {!busy && rows.length === 0 && targets.length > 0 && (
              <div className="search-note">
                {failed.length || props.note
                  ? '能搜到的设备上没有找到相关任务'
                  : '没有找到相关任务'}
              </div>
            )}
            {failed.map((f) => (
              <div key={f.device} className="search-note err" role="alert">
                {props.deviceName(f.device)}暂时搜不到：{f.error}
              </div>
            ))}
            {props.note && <div className="search-note">{props.note}</div>}
          </div>
        )}
      </div>
    </div>
  );
}
