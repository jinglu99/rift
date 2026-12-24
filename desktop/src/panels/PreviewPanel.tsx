import { useEffect, useState } from 'react';
import { isLocalUrl } from '../../../shared/localpage';
import { browserKey, browserUrl, loadAddress, saveAddress } from './browser';
import './browser.css';

// PreviewPanel is the web app's stand-in for the browser panel: a browser cannot show another site safely inside a page
// that is logged in, so the server puts the page in a tab of its own (decision 0168).
export function PreviewPanel(props: {
  device: string;
  deviceName: string;
  taskId: string;
  visit?: string | null;
  onVisited?: () => void;
}) {
  const { device, deviceName, taskId, visit, onVisited } = props;
  const key = browserKey(device, taskId);
  const [address, setAddress] = useState(
    () => loadAddress(window.localStorage, key) ?? '',
  );
  const [problem, setProblem] = useState<string | null>(null);
  const [opening, setOpening] = useState(false);
  useEffect(() => {
    if (!visit) return;
    setAddress(visit);
    setProblem(null);
    onVisited?.();
  }, [visit, onVisited]);

  const open = async () => {
    const url = browserUrl(address);
    if (!url) return setProblem('只能打开 http 或 https 网页');
    setAddress(url);
    setProblem(null);
    saveAddress(window.localStorage, key, url);
    if (!isLocalUrl(url)) return void window.rift.openExternal(url);
    setOpening(true);
    setProblem((await window.rift.openPreview?.(device, url)) ?? null);
    setOpening(false);
  };
  return (
    <div className="pbody">
      <form
        className="bopen"
        onSubmit={(e) => {
          e.preventDefault();
          void open();
        }}
      >
        <input
          className="baddr"
          aria-label="地址"
          placeholder="输入网址，例如 localhost:3000"
          spellCheck={false}
          value={address}
          onChange={(e) => {
            setAddress(e.target.value);
            setProblem(null);
          }}
        />
        <button
          className="btn primary"
          type="submit"
          disabled={opening || !address.trim()}
        >
          {opening ? '正在打开…' : '在新标签页打开'}
        </button>
        {problem && (
          <div className="perr" role="alert">
            {problem}
          </div>
        )}
        <p className="bopen-note">
          打开 {deviceName} 上任务起的网页，由服务端转发，
          <b>服务端能看到网页内容</b>。
          拿到网址的人在有效期内都能打开，请不要转发给别人。
        </p>
      </form>
    </div>
  );
}
