import { useEffect, useState } from 'react';
import {
  actionLabel,
  busyText,
  cutOffTitle,
  updateAction,
  updateText,
} from '../../shared/update';
import { ConfirmDialog } from './ConfirmDialog';
import type { AppUpdate } from './updater';

const PAGE = 'https://github.com/jinglu99/rift/releases/latest';

// useAppUpdate is a newer version of this app: off on the web and wherever the app cannot be replaced at all.
function useAppUpdate() {
  const [status, setStatus] = useState<AppUpdate>({ state: 'off' });
  const [asking, setAsking] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    void window.rift.appUpdate().then((s) => live && setStatus(s));
    const off = window.rift.onAppUpdate(setStatus);
    return () => {
      live = false;
      off();
    };
  }, []);
  const install = async (force: boolean) => {
    setAsking('');
    setError('');
    const r = await window.rift.installAppUpdate(force);
    if (r.busy) setAsking(busyText(r.busy));
    else if (r.error) setError(r.error);
  };
  return {
    status,
    error,
    install: () => void install(false),
    check: () => {
      setError('');
      void window.rift.checkAppUpdate().then(setStatus);
    },
    dialog: asking && (
      <ConfirmDialog
        title={cutOffTitle}
        body={`${asking}。`}
        confirmLabel="仍然更新"
        onConfirm={() => void install(true)}
        onCancel={() => setAsking('')}
      />
    ),
  };
}

const restart = '重启更新';

export function UpdateBannerView(props: {
  status: AppUpdate;
  error: string;
  onInstall: () => void;
}) {
  const { status } = props;
  if (status.state !== 'ready' && status.state !== 'installing') return null;
  const busy = status.state === 'installing';
  return (
    <div className="up-note" role="status">
      <span className="up-t">
        {busy
          ? `正在更新到 ${status.latest}`
          : `新版本 ${status.latest} 已准备好`}
        {props.error && <span className="up-e">{props.error}</span>}
      </span>
      {!busy && (
        <button
          type="button"
          className="btn primary sm"
          onClick={props.onInstall}
        >
          {restart}
        </button>
      )}
    </div>
  );
}

// UpdateBanner tells of a new version once it only takes a restart.
export function UpdateBanner() {
  const u = useAppUpdate();
  return (
    <>
      <UpdateBannerView
        status={u.status}
        error={u.error}
        onInstall={u.install}
      />
      {u.dialog}
    </>
  );
}

export function AppVersionView(props: {
  name: string;
  version: string;
  status: AppUpdate;
  error: string;
  onInstall: () => void;
  onCheck: () => void;
  onPage: () => void;
}) {
  const { status } = props;
  const act = updateAction(status);
  return (
    <>
      <div className="gr">
        {props.name}
        <span className="v">
          {props.version && updateText(props.version, status)}
        </span>
        {act && (
          <button
            type="button"
            className="btn secondary sm"
            onClick={
              status.manual
                ? props.onPage
                : act === 'install'
                  ? props.onInstall
                  : props.onCheck
            }
          >
            {status.manual
              ? '打开下载页'
              : act === 'install'
                ? restart
                : actionLabel[act]}
          </button>
        )}
      </div>
      {props.error && (
        <div className="gr form-err" role="alert">
          {props.error}
        </div>
      )}
    </>
  );
}

// AppVersion is this app's version and what can be done about it.
export function AppVersion(props: { name: string; version: string }) {
  const u = useAppUpdate();
  return (
    <>
      <AppVersionView
        {...props}
        status={u.status}
        error={u.error}
        onInstall={u.install}
        onCheck={u.check}
        onPage={() => void window.rift.openExternal(PAGE)}
      />
      {u.dialog}
    </>
  );
}
