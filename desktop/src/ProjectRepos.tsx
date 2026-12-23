import { useEffect, useState } from 'react';
import type { Project, ProjectRepo } from '../../shared/types';
import type { Reply } from './riftd';
import { addresses, downloading } from '../../shared/groupworktree';

// useDownloads reads a device's projects again every two seconds while something downloads into the given one.
export function useDownloads(
  project: Project | undefined,
  reload: () => Promise<unknown>,
) {
  const busy = downloading(project);
  useEffect(() => {
    if (!busy) return;
    const timer = setInterval(() => void reload(), 2000);
    return () => clearInterval(timer);
  }, [busy, reload]);
}

const stateText = (r: ProjectRepo) =>
  r.state === 'ready'
    ? '已下载'
    : r.state === 'cloning'
      ? '正在下载…'
      : '下载失败';

// The repositories of a project group: how far each is, and adding more by address.
export function ProjectRepos(props: {
  project: Project;
  device: string;
  onChanged: () => Promise<unknown>;
}) {
  const { project, device } = props;
  const [urls, setUrls] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const repos = project.repos ?? [];

  const run = async (ask: Promise<Reply<Project>>) => {
    setBusy(true);
    setError('');
    const r = await ask;
    if (r.ok) await props.onChanged();
    else setError(r.error);
    setBusy(false);
    return r.ok;
  };
  const add = async (list: string[]) =>
    run(window.rift.addRepos(device, { path: project.path, urls: list }));

  return (
    <div className="pfield">
      <label id="project-repos">仓库（{repos.length}）</label>
      <ul className="repo-list" aria-labelledby="project-repos">
        {repos.map((r) => (
          <li key={r.name}>
            <span className="mono ell grow" title={r.url}>
              {r.name}
            </span>
            <span className="meta">{stateText(r)}</span>
            {r.state === 'failed' && (
              <button
                className="btn ghost"
                disabled={busy}
                aria-label={`重试下载 ${r.name}`}
                onClick={() => void add([r.url ?? ''])}
              >
                重试
              </button>
            )}
            {r.state !== 'ready' && (
              <button
                className="btn ghost"
                disabled={busy}
                aria-label={`不下载 ${r.name} 了`}
                onClick={() =>
                  void run(
                    window.rift.removeRepo(device, {
                      path: project.path,
                      name: r.name,
                    }),
                  )
                }
              >
                去掉
              </button>
            )}
            {r.error && <div className="repo-err">{r.error}</div>}
          </li>
        ))}
        {repos.length === 0 && <li className="meta">还没有仓库</li>}
      </ul>
      <textarea
        className="inp mono repo-add"
        aria-label="要添加的 git 地址"
        value={urls}
        spellCheck={false}
        placeholder="添加仓库：git 地址，每行一个"
        onChange={(e) => setUrls(e.target.value)}
      />
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      <div className="row">
        <button
          className="btn secondary"
          disabled={busy || addresses(urls).length === 0}
          onClick={() =>
            void add(addresses(urls)).then((ok) => {
              if (ok) setUrls('');
            })
          }
        >
          添加并下载
        </button>
        <span className="meta">
          不要的仓库直接从文件夹里删掉，Rift 不会删你的代码。
        </span>
      </div>
    </div>
  );
}
