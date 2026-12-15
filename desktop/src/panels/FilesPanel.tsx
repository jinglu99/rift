import { useCallback, useEffect, useState } from 'react';
import type { FileContent } from '../../../shared/types';
import { Icon } from '../Icon';
import { Markdown } from '../Markdown';
import { childPath, type DirState, gutter, preview, sizeText } from './files';

type Where = { device: string; taskId: string };

// FilesPanel browses the task's project read-only: a lazily read tree, and a preview for one file.
export function FilesPanel(props: Where) {
  const { device, taskId } = props;
  const [dirs, setDirs] = useState<Record<string, DirState>>({});
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [file, setFile] = useState<string | null>(null);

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
        onBack={() => setFile(null)}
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
                  className="arow frow"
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

function FilePreview(props: Where & { path: string; onBack: () => void }) {
  const { device, taskId, path } = props;
  const [f, setF] = useState<FileContent | null>(null);
  const [error, setError] = useState('');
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
      <div className="pbody" aria-label="文件预览">
        {error && (
          <div className="perr" role="alert">
            读不到文件：{error}
          </div>
        )}
        {!f && !error && <div className="pnote">读取中…</div>}
        {p?.as === 'code' && (
          <div className="fcode" aria-label="代码">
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
