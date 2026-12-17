import { useEffect, useState } from 'react';
import type { Device } from '../../shared/types';

// Folders the owner let this device's tasks read from an approval card, though they are not projects (decision 0115).
export function ReadDirsSection({ d }: { d: Device }) {
  const device = d.local ? '' : d.info.device_id;
  const [dirs, setDirs] = useState<string[]>();
  const [err, setErr] = useState('');

  useEffect(() => {
    let live = true;
    void window.rift.readDirs(device).then((r) => {
      if (!live) return;
      if (r.ok) setDirs(r.data.dirs ?? []);
      else setErr(r.error);
    });
    return () => {
      live = false;
    };
  }, [device]);

  const remove = async (dir: string) => {
    setErr('');
    const r = await window.rift.removeReadDir(device, dir);
    if (r.ok) setDirs(r.data.dirs ?? []);
    else setErr(r.error);
  };

  return (
    <>
      <div className="gh">只读目录</div>
      <div className="grp" role="group" aria-label="只读目录">
        {dirs?.length === 0 && (
          <div className="gr meta">
            还没有。任务要读项目以外的文件时，在确认卡片上选「以后都允许读」就会加到这里
          </div>
        )}
        {dirs?.map((dir) => (
          <div key={dir} className="gr ext-row">
            <span className="ext-main">
              <span className="ext-t">{dir}</span>
            </span>
            <button
              className="btn sm ghost"
              aria-label={`移除 ${dir}`}
              onClick={() => void remove(dir)}
            >
              移除
            </button>
          </div>
        ))}
      </div>
      {err && (
        <div className="gh-note form-err" role="alert">
          {err}
        </div>
      )}
      <div className="gh-note">
        这台设备上你自己的任务可以读这些目录里的文件，不能修改；分享给别人的不受影响。
      </div>
    </>
  );
}
