import { useEffect, useState } from 'react';
import type { DeviceInfo } from './types';

const agentName = { 'claude-code': 'Claude Code', agy: 'Antigravity' } as const;

export function App() {
  const [info, setInfo] = useState<DeviceInfo | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    window.rift.info().then(setInfo, (e: Error) => setError(e.message));
  }, []);

  return (
    <div className="grid h-full grid-cols-[264px_1fr]">
      <aside className="border-r border-separator bg-fill/35 px-3 pt-12">
        <button className="h-9 w-full rounded-lg bg-ink px-3 text-left text-sm font-semibold text-white">
          新建任务
        </button>
      </aside>
      <main className="p-8">
        <h1 className="text-[15px] font-semibold">本机</h1>
        {error && (
          <p className="mt-4 text-sm text-attention">
            连不上本机后台服务 riftd：{error}
          </p>
        )}
        {info && (
          <div className="mt-4 max-w-md rounded-xl border border-separator bg-surface p-4">
            <div className="flex items-center gap-2">
              <span className="font-mono text-[15px] font-semibold">
                {info.name}
              </span>
              <span className="size-1.5 rounded-full bg-done" />
              <span className="ml-auto font-mono text-xs text-ink-3">
                {info.platform}
              </span>
            </div>
            <div className="mt-3 border-t border-separator pt-1.5">
              {(info.agents ?? []).map((a) => (
                <div
                  key={a.kind}
                  className="flex h-8 items-center gap-2 text-[13px]"
                >
                  {agentName[a.kind]}
                  <span className="font-mono text-xs text-ink-3">
                    {a.version}
                  </span>
                  <span className="ml-auto text-xs text-ink-3">
                    {a.installed
                      ? a.logged_in
                        ? '已登录'
                        : '已安装'
                      : '未安装'}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
      </main>
    </div>
  );
}
