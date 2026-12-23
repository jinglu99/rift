import { useCallback, useEffect, useRef, useState } from 'react';
import type { FileContent } from '../../../shared/types';
import { Icon } from '../Icon';
import { Markdown } from '../Markdown';
import {
  childPath,
  type DirState,
  gutter,
  LINE_PX,
  PAD_PX,
  preview,
  type Reveal,
  revealFolders,
  sizeText,
} from '../../../shared/files';

type Where = { device: string; taskId: string };

// FilesPanel browses the task's project read-only: a lazily read tree, and a preview for one file.
// reveal opens a path a conversation link points at; onRevealed is called once it is shown.
export function FilesPanel(
  props: Where & { reveal?: Reveal | null; onRevealed?: () => void },
) {
  const { device, taskId, reveal, onRevealed } = props;
  const [dirs, setDirs] = useState<Record<string, DirState>>({});
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [file, setFile] = useState<string | null>(null);
  const [line, setLine] = useState<number | undefined>();
  const [focus, setFocus] = useState('');
  const dirsRef = useRef(dirs);
  dirsRef.current = dirs;

  const load = useCallback(
    async (rel: string) => {
      setDirs((d) => ({ ...d, [rel]: { status: 'loading' } }));
      const r = await window.rift.listFiles(device, taskId, rel);
      setDirs((d) => ({
        ...d,
        [rel]: r.ok
          ? { status: 'ok', listing: r.data }
          : { status: 'error', error: r.error || '读不到这个文件夹' },
      }));
    },
    [device, taskId],
  );
  useEffect(() => {
    void load('');
  }, [load]);

  useEffect(() => {
    if (!reveal) return;
    const open = revealFolders(reveal);
    for (const d of open) if (!dirsRef.current[d]) void load(d);
    setExpanded((s) => new Set([...s, ...open]));
    if (reveal.kind === 'file') {
      setFile(reveal.rel);
      setLine(reveal.line);
    } else {
      setFile(null);
      setFocus(reveal.rel);
    }
    onRevealed?.();
  }, [reveal, load, onRevealed]);

  const toggle = (rel: string) => {
    if (!expanded.has(rel) && !dirs[rel]) void load(rel);
    setExpanded((s) => {
      const next = new Set(s);
      if (!next.delete(rel)) next.add(rel);
      return next;
    });
  };

  if (file !== null)
    return (
      <FilePreview
        device={device}
        taskId={taskId}
        path={file}
        line={line}
        onBack={() => {
          setFile(null);
          setLine(undefined);
        }}
      />
    );

  const renderDir = (rel: string, depth: number) => {
    const d = dirs[rel];
    const pad = { paddingLeft: 8 + depth * 16 };
    if (!d || d.status === 'loading')
      return (
        <div className="pnote frow-note" style={pad}>
          读取中…
        </div>
      );
    if (d.status === 'error')
      return (
        <div className="perr frow-note" role="alert" style={pad}>
          读不到这个文件夹：{d.error}
        </div>
      );
    const { entries, truncated } = d.listing;
    return (
      <>
        {entries.length === 0 && (
          <div className="pnote frow-note" style={pad}>
            空文件夹
          </div>
        )}
        {entries.map((e) => {
          const p = childPath(rel, e.name);
          if (e.kind === 'dir') {
            const open = expanded.has(p);
            return (
              <div key={p} role="group" aria-label={p}>
                <button
                  className={`arow frow${focus === p ? ' on' : ''}`}
                  ref={
                    focus === p
                      ? (el) => el?.scrollIntoView({ block: 'nearest' })
                      : undefined
                  }
                  style={pad}
                  aria-expanded={open}
                  onClick={() => toggle(p)}
                >
                  <span className={`fchev${open ? ' on' : ''}`}>
                    <Icon name="chevron" size={12} />
                  </span>
                  <Icon name="folder" />
                  <span className="n grow">{e.name}</span>
                </button>
                {open && renderDir(p, depth + 1)}
              </div>
            );
          }
          const other = e.kind === 'other';
          return (
            <button
              key={p}
              className="arow frow"
              style={pad}
              disabled={other}
              title={other ? '不能打开：链接指向项目外或已失效' : p}
              onClick={() => setFile(p)}
            >
              <span className="fchev" />
              <Icon name="file" />
              <span className="n grow">{e.name}</span>
              {!other && <span className="st tnum">{sizeText(e.size)}</span>}
            </button>
          );
        })}
        {truncated && (
          <div className="pnote frow-note" style={pad}>
            文件太多，只显示前 {entries.length} 项
          </div>
        )}
      </>
    );
  };

  return (
    <div className="pbody ftree" aria-label="项目文件">
      {renderDir('', 0)}
    </div>
  );
}

function FilePreview(
  props: Where & { path: string; line?: number; onBack: () => void },
) {
  const { device, taskId, path, line } = props;
  const [f, setF] = useState<FileContent | null>(null);
  const [error, setError] = useState('');
  const body = useRef<HTMLDivElement>(null);
  useEffect(() => {
    let live = true;
    void window.rift.readFile(device, taskId, path).then((r) => {
      if (!live) return;
      if (r.ok) setF(r.data);
      else setError(r.error || '读不到文件');
    });
    return () => {
      live = false;
    };
  }, [device, taskId, path]);
  const p = f && preview(f);
  const target = p?.as === 'code' && line ? line : 0;
  useEffect(() => {
    const el = body.current;
    const code = el?.querySelector<HTMLElement>('.fcode');
    if (!el || !code || !target) return;
    const top =
      code.getBoundingClientRect().top -
      el.getBoundingClientRect().top +
      el.scrollTop;
    el.scrollTop = Math.max(
      top + PAD_PX + (target - 1) * LINE_PX - el.clientHeight / 3,
      0,
    );
  }, [target]);
  return (
    <>
      <div className="adhead">
        <button className="ibtn" onClick={props.onBack}>
          <Icon name="back" />
          返回列表
        </button>
        <span className="dtitle grow" title={path}>
          {path}
        </span>
      </div>
      <div className="pbody" aria-label="文件预览" ref={body}>
        {error && (
          <div className="perr" role="alert">
            读不到文件：{error}
          </div>
        )}
        {!f && !error && <div className="pnote">读取中…</div>}
        {p?.as === 'code' && (
          <div className="fcode" aria-label="代码">
            {target > 0 && (
              <div
                className="fhl"
                aria-label={`第 ${target} 行`}
                style={{ top: PAD_PX + (target - 1) * LINE_PX }}
              />
            )}
            <pre className="fln" aria-hidden="true">
              {gutter(p.text)}
            </pre>
            <pre className="fsrc">{p.text}</pre>
          </div>
        )}
        {p?.as === 'markdown' && (
          <div className="md fmd" aria-label="Markdown 预览">
            <Markdown text={p.text} />
          </div>
        )}
        {p?.as === 'image' && <img className="fimg" src={p.src} alt={path} />}
        {p?.as === 'binary' && f && (
          <div className="pnote">
            这是二进制文件（{sizeText(f.size)}），不能预览
          </div>
        )}
        {p?.as === 'too_large' && f && (
          <div className="pnote">
            文件太大（{sizeText(f.size)}），不预览：文本超过 1 MB、图片超过 5 MB
            不显示
          </div>
        )}
      </div>
    </>
  );
}
