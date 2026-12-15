import type { WebviewTag } from 'electron';
import { useEffect, useRef, useState } from 'react';
import { Icon } from '../Icon';
import { isWeb } from '../platform';
import { browserPartition } from '../webview';
import { browserKey, browserUrl, loadAddress, saveAddress } from './browser';
import './browser.css';

// Electron's code for a navigation replaced by another one; not worth showing.
const ABORTED = -3;

// attached runs f on the webview, or gives undefined while it is not attached and ready yet.
function attached<T>(f: () => T): T | undefined {
  try {
    return f();
  } catch {
    return undefined;
  }
}

// BrowserPanel shows a web page, such as a local preview, for tasks running on this computer.
// visit opens a link from the conversation; onVisited is called once it is opened.
export function BrowserPanel({
  device,
  taskId,
  visit,
  onVisited,
}: {
  device: string;
  taskId: string;
  visit?: string | null;
  onVisited?: () => void;
}) {
  if (device !== '')
    return (
      <div className="pbody">
        <div className="insp-empty" role="status">
          {isWeb() ? (
            <>
              <div className="bnote-title">网页版暂不支持浏览器面板</div>
              任务的本地网页在它所在的设备上，要在那台设备的 Rift 桌面端里打开。
            </>
          ) : (
            <>
              <div className="bnote-title">暂时只能打开本机任务的网页</div>
              这个任务在另一台设备上运行，它的本地地址要经设备之间的网络转发才能打开，以后再支持。
            </>
          )}
        </div>
      </div>
    );
  return (
    <LocalBrowser
      device={device}
      taskId={taskId}
      visit={visit}
      onVisited={onVisited}
    />
  );
}

function LocalBrowser({
  device,
  taskId,
  visit,
  onVisited,
}: {
  device: string;
  taskId: string;
  visit?: string | null;
  onVisited?: () => void;
}) {
  const key = browserKey(device, taskId);
  const [src, setSrc] = useState(() => loadAddress(window.localStorage, key));
  const [address, setAddress] = useState(src ?? '');
  const [current, setCurrent] = useState(src);
  const [invalid, setInvalid] = useState(false);
  const [failed, setFailed] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [nav, setNav] = useState({ back: false, forward: false });
  const view = useRef<WebviewTag | null>(null);
  // Typed but not yet opened: a page moving on its own must not overwrite it.
  const edited = useRef(false);
  const mounted = src !== null;

  useEffect(() => {
    const wv = view.current;
    if (!wv) return;
    const sync = () => {
      const back = attached(() => wv.canGoBack());
      const forward = attached(() => wv.canGoForward());
      if (back !== undefined) setNav({ back, forward: forward ?? false });
    };
    const moved = (url: string) => {
      setCurrent(url);
      if (!edited.current) setAddress(url);
      saveAddress(window.localStorage, key, url);
      sync();
    };
    const onNavigate = (e: Electron.DidNavigateEvent) => moved(e.url);
    const onInPage = (e: Electron.DidNavigateInPageEvent) => {
      if (e.isMainFrame) moved(e.url);
    };
    const onStart = () => {
      setLoading(true);
      setFailed(null);
    };
    const onStop = () => {
      setLoading(false);
      sync();
    };
    const onFail = (e: Electron.DidFailLoadEvent) => {
      if (e.isMainFrame && e.errorCode !== ABORTED)
        setFailed(e.errorDescription || `错误 ${e.errorCode}`);
    };
    wv.addEventListener('dom-ready', sync);
    wv.addEventListener('did-navigate', onNavigate);
    wv.addEventListener('did-navigate-in-page', onInPage);
    wv.addEventListener('did-start-loading', onStart);
    wv.addEventListener('did-stop-loading', onStop);
    wv.addEventListener('did-fail-load', onFail);
    return () => {
      wv.removeEventListener('dom-ready', sync);
      wv.removeEventListener('did-navigate', onNavigate);
      wv.removeEventListener('did-navigate-in-page', onInPage);
      wv.removeEventListener('did-start-loading', onStart);
      wv.removeEventListener('did-stop-loading', onStop);
      wv.removeEventListener('did-fail-load', onFail);
    };
  }, [mounted, key]);

  const go = (input: string): boolean => {
    if (!input.trim()) return false;
    const url = browserUrl(input);
    setInvalid(url === null);
    if (!url) return false;
    edited.current = false;
    setFailed(null);
    setAddress(url);
    setCurrent(url);
    saveAddress(window.localStorage, key, url);
    const wv = view.current;
    // Before the page is attached its methods throw; setting src navigates instead.
    const started = wv && attached(() => wv.loadURL(url).catch(() => {}));
    if (!started) setSrc(url);
    return true;
  };
  const goRef = useRef(go);
  goRef.current = go;
  useEffect(() => {
    if (!visit) return;
    goRef.current(visit);
    onVisited?.();
  }, [visit, onVisited]);
  const act = (f: (wv: WebviewTag) => void) => () => {
    const wv = view.current;
    if (wv) attached(() => f(wv));
  };

  return (
    <>
      <div className="bbar">
        <button
          className="ibtn icon"
          aria-label="后退"
          title="后退"
          disabled={!nav.back}
          onClick={act((wv) => wv.goBack())}
        >
          <Icon name="back" />
        </button>
        <button
          className="ibtn icon"
          aria-label="前进"
          title="前进"
          disabled={!nav.forward}
          onClick={act((wv) => wv.goForward())}
        >
          <Icon name="chevron" />
        </button>
        {loading ? (
          <button
            className="ibtn icon"
            aria-label="停止"
            title="停止"
            onClick={act((wv) => wv.stop())}
          >
            <Icon name="close" />
          </button>
        ) : (
          <button
            className="ibtn icon"
            aria-label="刷新"
            title="刷新"
            disabled={!mounted}
            onClick={act((wv) => wv.reload())}
          >
            <Icon name="refresh" />
          </button>
        )}
        <input
          className="baddr"
          aria-label="地址"
          placeholder="输入网址，例如 localhost:3000"
          spellCheck={false}
          value={address}
          onChange={(e) => {
            setAddress(e.target.value);
            setInvalid(false);
            edited.current = true;
          }}
          onFocus={(e) => e.target.select()}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === 'Enter' && go(address)) e.currentTarget.blur();
            if (e.key === 'Escape' && current) {
              e.stopPropagation();
              edited.current = false;
              setAddress(current);
              setInvalid(false);
            }
          }}
        />
        <button
          className="ibtn icon"
          aria-label="在外部浏览器打开"
          title="在外部浏览器打开"
          disabled={!current}
          onClick={() => current && void window.rift.openExternal(current)}
        >
          <Icon name="external" />
        </button>
      </div>
      {invalid && (
        <div className="perr bmsg" role="alert">
          只能打开 http 或 https 网页
        </div>
      )}
      {failed && (
        <div className="perr bmsg" role="alert">
          打不开这个网页：{failed}
        </div>
      )}
      {mounted ? (
        <webview
          ref={(el) => {
            view.current = el as unknown as WebviewTag | null;
          }}
          className="bview"
          aria-label="网页"
          src={src}
          partition={browserPartition}
          {...({ allowpopups: 'true' } as object)}
        />
      ) : (
        <div className="pbody">
          <div className="insp-empty">
            在地址栏输入网址打开网页，比如本地预览
            <button
              className="blink"
              onClick={() => go('http://localhost:3000')}
            >
              http://localhost:3000
            </button>
          </div>
        </div>
      )}
    </>
  );
}
