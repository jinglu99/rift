import type { WebviewTag } from 'electron';
import { useContext, useEffect, useRef, useState } from 'react';
import { Icon } from '../Icon';
import { isWeb } from '../platform';
import { partitionFor } from '../webview';
import { browserKey, browserUrl, loadAddress, saveAddress } from './browser';
import { isLocalUrl, portOf } from '../../../shared/localpage';
import { OpenedPages } from '../PortGrants';
import { PreviewPanel } from './PreviewPanel';
import { ShowPorts } from '../ports';
import { openHere, shownUrl } from './remotepage';
import type { PortMap } from '../../../shared/types';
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

type Props = {
  device: string;
  deviceName: string;
  taskId: string;
  visit?: string | null;
  onVisited?: () => void;
};

// BrowserPanel shows a web page, such as a local preview. A page served by the task's own device is reached through a
// port mapping (decision 0167); the address bar keeps saying where it is on that device.
// visit opens a link from the conversation; onVisited is called once it is opened.
export function BrowserPanel(props: Props) {
  if (isWeb()) return <PreviewPanel {...props} />;
  return <Browser {...props} />;
}

function Browser({ device, deviceName, taskId, visit, onVisited }: Props) {
  const key = browserKey(device, taskId);
  const [saved] = useState(() => loadAddress(window.localStorage, key));
  // What the webview loads; current and the address bar have the page's address on its own device.
  const [src, setSrc] = useState(device === '' ? saved : null);
  const [address, setAddress] = useState(saved ?? '');
  const [current, setCurrent] = useState(saved);
  const [moved, setMoved] = useState<PortMap | null>(null);
  const [connecting, setConnecting] = useState(false);
  const [sharing, setSharing] = useState(false);
  const maps = useRef(new Map<number, PortMap>());
  // Only the latest address asked for may open: reaching another device takes a moment.
  const asked = useRef(0);
  const [invalid, setInvalid] = useState(false);
  const [failed, setFailed] = useState<{
    error: string;
    full?: boolean;
  } | null>(null);
  const showPorts = useContext(ShowPorts);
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
    const arrived = (at: string) => {
      const url = shownUrl(device, at, maps.current.values());
      if (url === null) {
        // A link to another port of that device: what loaded, if anything, is this computer's.
        void goRef.current(at);
        return;
      }
      setCurrent(url);
      if (!edited.current) setAddress(url);
      saveAddress(window.localStorage, key, url);
      sync();
    };
    const onNavigate = (e: Electron.DidNavigateEvent) => arrived(e.url);
    const onInPage = (e: Electron.DidNavigateInPageEvent) => {
      if (e.isMainFrame) arrived(e.url);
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
      if (!e.isMainFrame || e.errorCode === ABORTED) return;
      setFailed({ error: e.errorDescription || `错误 ${e.errorCode}` });
      const url = shownUrl(device, e.validatedURL, maps.current.values());
      const at = asked.current;
      // The mapping only drops the connection; the device knows why.
      void openHere(
        window.rift.openPort,
        device,
        url ?? e.validatedURL,
        taskId,
      ).then((o) => !o.ok && at === asked.current && setFailed(o));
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
  }, [mounted, key, device, taskId]);

  const show = async (url: string, again: boolean) => {
    const at = ++asked.current;
    setConnecting(device !== '');
    const o = await openHere(window.rift.openPort, device, url, taskId);
    if (at !== asked.current) return;
    setConnecting(false);
    if (!o.ok) {
      setFailed(o);
      return;
    }
    if (o.map) maps.current.set(o.map.local_port, o.map);
    setMoved(o.map && o.map.local_port !== o.map.port ? o.map : null);
    const wv = view.current;
    if (again && wv && attached(() => wv.getURL()) === o.url) {
      attached(() => wv.reload());
      return;
    }
    // Before the page is attached its methods throw; setting src navigates instead.
    const started = wv && attached(() => wv.loadURL(o.url).catch(() => {}));
    if (!started) setSrc(o.url);
  };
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
    void show(url, false);
    return true;
  };
  // What this task had open on another device needs its port reached again first.
  useEffect(() => {
    if (device !== '' && saved && !visit) goRef.current(saved);
    // Only when the panel opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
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
            disabled={!current}
            onClick={() => {
              setFailed(null);
              // An unused port closes after a while, so another device's is asked for again.
              if (current && device !== '') void show(current, true);
              else act((wv) => wv.reload())();
            }}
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
          aria-label="开放给别人"
          title="开放给别人"
          aria-expanded={sharing}
          disabled={!current || !isLocalUrl(current)}
          onClick={() => setSharing((v) => !v)}
        >
          <Icon name="users" />
        </button>
        <button
          className="ibtn icon"
          aria-label="在外部浏览器打开"
          title="在外部浏览器打开"
          disabled={!current}
          onClick={() => {
            if (!current) return;
            void openHere(window.rift.openPort, device, current, taskId).then(
              (o) => (o.ok ? window.rift.openExternal(o.url) : setFailed(o)),
            );
          }}
        >
          <Icon name="external" />
        </button>
      </div>
      {sharing && current && isLocalUrl(current) && (
        <section className="bshare" aria-label="开放给别人">
          <OpenedPages device={device} port={portOf(current)} />
        </section>
      )}
      {device !== '' && (
        <div className="bfrom" role="status">
          {connecting
            ? `正在连接 ${deviceName}…`
            : `来自 ${deviceName}${
                moved
                  ? `，这台电脑的 ${moved.port} 端口被占用，改用 ${moved.local_port}`
                  : ''
              }`}
        </div>
      )}
      {invalid && (
        <div className="perr bmsg" role="alert">
          只能打开 http 或 https 网页
        </div>
      )}
      {failed && (
        <div className="perr bmsg" role="alert">
          打不开这个网页：{failed.error}
          {failed.full && showPorts && (
            <button className="btn secondary sm bports" onClick={showPorts}>
              查看端口转发
            </button>
          )}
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
          partition={partitionFor(device)}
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
