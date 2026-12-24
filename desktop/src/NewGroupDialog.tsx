import { useEffect, useId, useRef, useState } from 'react';
import type { Project } from '../../shared/types';
import { FolderPicker } from './FolderPicker';
import { variant } from './variant';
import { addresses } from '../../shared/groupworktree';

// Where riftd puts a group when no folder is picked.
const usualPlace = `~/${variant.filesDir}/projects`;

// Makes a project group from git addresses on a device: riftd makes the folder and downloads into it (decision 0138).
export function NewGroupDialog(props: {
  device: string;
  deviceName: string;
  onCreated: (p: Project) => void;
  onCancel: () => void;
}) {
  const id = useId();
  const [name, setName] = useState('');
  const [parent, setParent] = useState('');
  const [urls, setUrls] = useState('');
  const [branch, setBranch] = useState('');
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const first = useRef<HTMLInputElement>(null);
  const cancel = useRef(props.onCancel);
  cancel.current = props.onCancel;

  useEffect(() => {
    // The folder picker on top has an Esc of its own.
    if (picking) return;
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      cancel.current();
    };
    window.addEventListener('keydown', key, true);
    return () => window.removeEventListener('keydown', key, true);
  }, [picking]);
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    first.current?.focus();
    return () => opener?.focus();
  }, []);

  const create = async () => {
    if (busy) return;
    setBusy(true);
    setError('');
    const r = await window.rift.addRepos(props.device, {
      name: name.trim(),
      ...(parent ? { parent } : {}),
      ...(branch.trim() ? { default_branch: branch.trim() } : {}),
      urls: addresses(urls),
    });
    setBusy(false);
    if (r.ok) props.onCreated(r.data);
    else setError(r.error);
  };

  return (
    <>
      <div className="dialog-scrim">
        <div
          className="dialog new-group"
          role="dialog"
          aria-modal="true"
          aria-labelledby={`${id}-t`}
        >
          <div className="dialog-title" id={`${id}-t`}>
            在「{props.deviceName}」上新建项目组
          </div>
          <div className="dialog-body">
            项目组是一个装着多个 git 仓库的文件夹，Agent
            可以同时改里面的几个仓库。创建后在后台下载。
          </div>
          <div className="pfield">
            <label htmlFor={`${id}-n`}>名称</label>
            <input
              id={`${id}-n`}
              ref={first}
              className="inp"
              value={name}
              maxLength={40}
              placeholder="也是文件夹的名字"
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="pfield">
            <label>放在哪个文件夹</label>
            <div className="row">
              <span className="mono grow ell" aria-label="放在哪个文件夹">
                {parent || usualPlace}
              </span>
              <button
                type="button"
                className="btn ghost"
                onClick={() => setPicking(true)}
              >
                选择文件夹…
              </button>
            </div>
          </div>
          <div className="pfield">
            <label htmlFor={`${id}-u`}>git 地址</label>
            <textarea
              id={`${id}-u`}
              className="inp mono"
              value={urls}
              spellCheck={false}
              placeholder={'每行一个，例如\ngit@github.com:team/api.git'}
              onChange={(e) => setUrls(e.target.value)}
            />
            <div className="meta">
              用这台设备上已有的 git 登录或 SSH
              密钥下载，地址里不要带密码或令牌。
            </div>
          </div>
          <div className="pfield">
            <label htmlFor={`${id}-b`}>默认分支</label>
            <input
              id={`${id}-b`}
              className="inp mono"
              value={branch}
              spellCheck={false}
              placeholder="不填就用每个仓库的主分支"
              onChange={(e) => setBranch(e.target.value)}
            />
          </div>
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
              disabled={busy || !name.trim() || addresses(urls).length === 0}
              onClick={() => void create()}
            >
              创建并下载
            </button>
          </div>
        </div>
      </div>
      {picking && (
        <FolderPicker
          device={props.device}
          deviceName={props.deviceName}
          title="选择放项目组的文件夹"
          body="Rift 会在里面新建一个以项目组名称命名的文件夹。"
          action="放在这里"
          onPick={async (path) => {
            setParent(path);
            setPicking(false);
            return '';
          }}
          onCancel={() => setPicking(false)}
        />
      )}
    </>
  );
}
