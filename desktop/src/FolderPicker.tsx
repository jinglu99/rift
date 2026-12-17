import { useEffect, useId, useRef, useState } from 'react';
import type { FolderList } from '../../shared/types';
import { Icon } from './Icon';

// FolderPicker browses another device's folders so its owner can pick one there: by default to add it as a project
// (decision 0105).
export function FolderPicker(props: {
  device: string;
  deviceName: string;
  title?: string;
  body?: string;
  action?: string;
  // Resolves with an error to show, or '' once the project is added.
  onPick: (path: string) => Promise<string>;
  onCancel: () => void;
}) {
  const id = useId();
  const [path, setPath] = useState('');
  const [list, setList] = useState<FolderList | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const cancel = useRef(props.onCancel);
  cancel.current = props.onCancel;
  const { device } = props;

  useEffect(() => {
    let live = true;
    setError('');
    void window.rift.folders(device, path).then((r) => {
      if (!live) return;
      if (r.ok) setList(r.data);
      else setError(r.error);
    });
    return () => {
      live = false;
    };
  }, [device, path]);

  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      cancel.current();
    };
    window.addEventListener('keydown', key, true);
    return () => {
      window.removeEventListener('keydown', key, true);
      opener?.focus();
    };
  }, []);

  const add = async () => {
    if (!list || busy) return;
    setBusy(true);
    const err = await props.onPick(list.path);
    setBusy(false);
    if (err) setError(err);
  };

  return (
    <div className="dialog-scrim" onMouseDown={props.onCancel}>
      <div
        className="dialog folder-pick"
        role="dialog"
        aria-modal="true"
        aria-labelledby={`${id}-t`}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="dialog-title" id={`${id}-t`}>
          {props.title ?? `在「${props.deviceName}」上添加项目`}
        </div>
        <div className="dialog-body">
          {props.body ?? '选一个文件夹，Agent 就能读写它里面的文件。'}
        </div>
        <div className="folder-where">
          <button
            className="btn ghost"
            aria-label="上一级"
            title="上一级"
            disabled={!list?.parent}
            onClick={() => list?.parent && setPath(list.parent)}
          >
            <Icon name="up" size={13} />
          </button>
          <span className="folder-path" title={list?.path}>
            {list?.path ?? '正在读取…'}
          </span>
        </div>
        <ul className="folder-list" aria-label="文件夹">
          {list?.dirs.map((d) => (
            <li key={d.path}>
              <button className="folder-row" onClick={() => setPath(d.path)}>
                <Icon name="folder" size={14} />
                <span className="ell">{d.name}</span>
              </button>
            </li>
          ))}
          {list && list.dirs.length === 0 && (
            <li className="folder-empty">这里没有子文件夹</li>
          )}
        </ul>
        {error && (
          <div className="form-err" role="alert">
            {error}
          </div>
        )}
        <div className="dialog-acts">
          <button className="btn ghost" onClick={props.onCancel}>
            取消
          </button>
          <button
            className="btn primary"
            disabled={!list || busy}
            onClick={() => void add()}
          >
            {props.action ?? '添加这个文件夹'}
          </button>
        </div>
      </div>
    </div>
  );
}
